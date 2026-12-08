package bot

// Feedback loop: after every deal the bot reviews its own decisions with all
// cards known, and corrects the systematic errors of its estimates.
//
// A raw result is a bad teacher: a well-judged bid still loses when the
// cards lie badly, and a bad bid can win by luck. So each finished deal is
// split into three numbers (all from the bidder's side, without kontra):
//
//	Expected  what the bot estimated from its own hand when it bid
//	          (random opponent hands, fast play-out)           — raw estimate
//	Fair      the same play-out averaged over many runs on the REAL cards:
//	          what the deal was worth to anyone holding that hand
//	Actual    what really happened at the table
//
//	Luck = Fair - Expected     how good the hidden cards turned out to be
//	Play = Actual - Fair       how the real play differed from the estimate's
//	                           play on the same cards (no card luck in it)
//
// The bot's bias is E[Actual - Expected] = E[Play] + E[Luck]. E[Luck] is zero
// whenever the bot's picture of the hidden cards is right, so the luck term
// is learned slowly (strong shrinkage: it is mostly noise) while the play term,
// which carries no card luck, is learned quickly. A lost deal with a negative
// Luck and Play ≈ 0 therefore changes almost nothing: the bot judged it well
// and was unlucky.
//
// The same split is applied to the win probabilities behind kontra and
// rekontra: P(predicted) → P(on the real cards) → outcome.
//
// Corrections are always learned against the raw (uncorrected) estimates, so
// they do not feed back on themselves and converge to the estimator's bias.

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"sort"
	"strings"
	"sync"

	"ulti/cards"
	"ulti/game"
)

// Shrinkage strengths (pseudo-observations pulling a mean towards the prior).
const (
	kPlay   = 10.0 // play residual: low variance, learned fast
	kLuck   = 60.0 // luck residual: mostly noise, learned slowly
	kFamily = 15.0 // pull of a single bid towards its bid family
	maxN    = 3000 // older evidence is down-weighted beyond this many deals
)

// Role of the seat that made a probability prediction.
const (
	RoleBidder   = 0
	RoleDefender = 1
)

// Prediction is a win probability the bot used for a decision.
type Prediction struct {
	Seat int
	Role int
	Comp game.Component
	P    float64 // estimated P(bidder wins the component), raw
}

// Acc accumulates residuals.
type Acc struct {
	N      float64 `json:"n"`
	Play   float64 `json:"play"`  // Σ (actual - fair)
	Luck   float64 `json:"luck"`  // Σ (fair - expected)
	PlaySq float64 `json:"play2"` // Σ (actual - fair)²
	LuckSq float64 `json:"luck2"` // Σ (fair - expected)²
	Exp    float64 `json:"exp"`   // Σ expected
	Act    float64 `json:"act"`   // Σ actual
	Losses float64 `json:"losses"`
	// Losses the review judged unlucky rather than misplayed / misjudged.
	Unlucky float64 `json:"unlucky"`
}

func (a *Acc) add(play, luck, exp, act float64) {
	if a.N >= maxN {
		f := (maxN - 1) / a.N
		a.N, a.Play, a.Luck, a.PlaySq, a.LuckSq = a.N*f, a.Play*f, a.Luck*f, a.PlaySq*f, a.LuckSq*f
		a.Exp, a.Act, a.Losses, a.Unlucky = a.Exp*f, a.Act*f, a.Losses*f, a.Unlucky*f
	}
	a.N++
	a.Play += play
	a.Luck += luck
	a.PlaySq += play * play
	a.LuckSq += luck * luck
	a.Exp += exp
	a.Act += act
	if act < 0 {
		a.Losses++
		if luck < 0 && luck <= play {
			a.Unlucky++
		}
	}
}

// shrunk returns Σx/(n+k) shrunk towards prior: (Σx + k·prior)/(n+k).
func shrunk(sum, n, k, prior float64) float64 { return (sum + k*prior) / (n + k) }

// Model is the learned knowledge shared by bots. Safe for concurrent use.
type Model struct {
	mu       sync.RWMutex
	Deals    int                         `json:"deals"`
	Bids     map[int]*Acc                `json:"bids"`     // per bid ID, residuals / bid value
	Families map[int]*Acc                `json:"families"` // per bid family, residuals / bid value
	Comps    [2][game.NumComponents]*Acc `json:"comps"`    // per role & component, probabilities
}

// NewModel returns an empty model (no corrections).
func NewModel() *Model {
	m := &Model{Bids: map[int]*Acc{}, Families: map[int]*Acc{}}
	m.fill()
	return m
}

func (m *Model) fill() {
	if m.Bids == nil {
		m.Bids = map[int]*Acc{}
	}
	if m.Families == nil {
		m.Families = map[int]*Acc{}
	}
	for r := range m.Comps {
		for c := range m.Comps[r] {
			if m.Comps[r][c] == nil {
				m.Comps[r][c] = &Acc{}
			}
		}
	}
}

// family groups bids of the same shape (piros and normal variants share it,
// since residuals are stored relative to the bid value).
func family(b *game.Bid) int {
	k := 0
	for _, p := range b.Parts {
		k |= 1 << p.Comp
	}
	if b.NoTrump {
		k |= 1 << 8
	}
	if b.Open {
		k |= 1 << 9
	}
	return k
}

func familyName(k int) string {
	var parts []string
	for c := game.Component(0); c < game.NumComponents; c++ {
		if k&(1<<c) != 0 {
			parts = append(parts, c.String())
		}
	}
	s := strings.Join(parts, " + ")
	if k&(1<<8) != 0 {
		s += " (színtelen)"
	}
	if k&(1<<9) != 0 {
		s += " (terített)"
	}
	return s
}

func acc(mp map[int]*Acc, k int) *Acc {
	a := mp[k]
	if a == nil {
		a = &Acc{}
		mp[k] = a
	}
	return a
}

// BidCorrection is the learned bias of the raw contract estimate for bid,
// in points for the bidder. Zero for a nil or empty model.
func (m *Model) BidCorrection(bid *game.Bid) float64 {
	if m == nil {
		return 0
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.bidCorrection(bid)
}

func (m *Model) bidCorrection(bid *game.Bid) float64 {
	f := m.Families[family(bid)]
	b := m.Bids[bid.ID]
	var fp, fl float64
	if f != nil {
		fp = shrunk(f.Play, f.N, kPlay, 0)
		fl = shrunk(f.Luck, f.N, kLuck, 0)
	}
	bp, bl := fp, fl
	if b != nil {
		bp = shrunk(b.Play, b.N, kFamily, fp)
		bl = shrunk(b.Luck, b.N, kFamily, fl)
	}
	v := float64(bid.Total())
	c := (bp + bl) * v
	lim := 2 * v
	return math.Max(-lim, math.Min(lim, c))
}

// ProbCorrection is the learned bias of a raw win-probability estimate.
func (m *Model) ProbCorrection(role int, c game.Component) float64 {
	if m == nil {
		return 0
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	a := m.Comps[role][c]
	return shrunk(a.Play, a.N, kPlay, 0) + shrunk(a.Luck, a.N, kLuck, 0)
}

// adjustProb applies the learned calibration to a raw probability.
func (m *Model) adjustProb(role int, c game.Component, p float64) float64 {
	return math.Max(0, math.Min(1, p+m.ProbCorrection(role, c)))
}

// Learn adds a reviewed deal to the model.
func (m *Model) Learn(r *Review) {
	if m == nil || r == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Deals++
	if r.LearnBid {
		v := float64(r.Bid.Total())
		play, luck := r.Play()/v, r.Luck()/v
		acc(m.Families, family(r.Bid)).add(play, luck, r.Expected, r.Actual)
		acc(m.Bids, r.Bid.ID).add(play, luck, r.Expected, r.Actual)
	}
	for _, p := range r.Preds {
		if !r.Bid.Has(p.Comp) {
			continue
		}
		won := 0.0
		if r.Outcome[p.Comp] == game.Won {
			won = 1
		}
		m.Comps[p.Role][p.Comp].add(won-r.PFair[p.Comp], r.PFair[p.Comp]-p.P, p.P, won)
	}
}

// LoadModel reads a model file; a missing file gives an empty model.
func LoadModel(path string) (*Model, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return NewModel(), nil
	}
	if err != nil {
		return nil, err
	}
	m := NewModel()
	if err := json.Unmarshal(data, m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	m.fill()
	return m, nil
}

// Save writes the model atomically.
func (m *Model) Save(path string) error {
	m.mu.RLock()
	data, err := json.MarshalIndent(m, "", " ")
	m.mu.RUnlock()
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Summary describes what the model has learned, one line per entry (for the
// operator: English, with the game terms in Hungarian).
func (m *Model) Summary() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []string{fmt.Sprintf("Deals learned: %d", m.Deals)}
	out = append(out, "", "Bid families (n, expected / actual average, luck, play / bid value, lost: unlucky):")
	keys := make([]int, 0, len(m.Families))
	for k := range m.Families {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return m.Families[keys[i]].N > m.Families[keys[j]].N })
	for _, k := range keys {
		a := m.Families[k]
		out = append(out, fmt.Sprintf("  %-38s n=%5.0f  %+6.2f / %+6.2f  luck %+5.2f  play %+5.2f  %3.0f: %3.0f",
			familyName(k), a.N, a.Exp/a.N, a.Act/a.N, a.Luck/a.N, a.Play/a.N, a.Losses, a.Unlucky))
	}
	out = append(out, "", "Bid corrections (points for the bidder):")
	ids := make([]int, 0, len(m.Bids))
	for id := range m.Bids {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		b := game.BidByID(id)
		out = append(out, fmt.Sprintf("  %-42s n=%5.0f  correction %+6.2f", b.Name, m.Bids[id].N, m.bidCorrection(b)))
	}
	out = append(out, "", "Probability calibration (n, estimated → actual, correction):")
	for role, name := range []string{"bidder", "defender"} {
		for c := game.Component(0); c < game.NumComponents; c++ {
			a := m.Comps[role][c]
			if a.N == 0 {
				continue
			}
			corr := shrunk(a.Play, a.N, kPlay, 0) + shrunk(a.Luck, a.N, kLuck, 0)
			out = append(out, fmt.Sprintf("  %-8s %-10s n=%5.0f  %.2f → %.2f  %+.3f", name, c, a.N, a.Exp/a.N, a.Act/a.N, corr))
		}
	}
	return out
}

// ---------- review ----------

// Review is the post-mortem of one deal from the bidder's point of view.
type Review struct {
	Bidder   int
	Bid      *game.Bid
	Trump    cards.Suit
	Expected float64 // raw estimate from the bidder's hand
	Fair     float64 // value of the real cards
	Actual   float64 // real result, without kontra
	Outcome  [game.NumComponents]int8
	PFair    [game.NumComponents]float64 // P(bidder wins) on the real cards
	Preds    []Prediction
	LearnBid bool // the bidder was a bot, so its bid estimate is reviewed
}

func (r *Review) Luck() float64 { return r.Fair - r.Expected }
func (r *Review) Play() float64 { return r.Actual - r.Fair }

// Verdict explains the deal in one or two lines (Hungarian, like the CLI).
func (r *Review) Verdict(names [3]string) string {
	who := names[r.Bidder]
	head := fmt.Sprintf("Elemzés (%s, %s): várt %+.1f, a lapok értéke %+.1f, tényleges %+.1f (kontra nélkül)",
		who, r.Bid.Name, r.Expected, r.Fair, r.Actual)
	var why string
	switch {
	case r.Actual < 0 && r.Expected <= 0:
		why = "→ kényszerlicit: a felvevő eleve vesztésre számított (szerencse %+.1f, játék %+.1f)."
	case r.Actual < 0 && r.Luck() < 0 && r.Luck() <= r.Play():
		why = "→ jó döntés volt, rossz lapjárás: a bukás nagyrészt pech (szerencse %+.1f, játék %+.1f)."
	case r.Actual < 0 && r.Play() < r.Luck():
		why = "→ a lejátszás volt gyengébb a vártnál (szerencse %+.1f, játék %+.1f)."
	case r.Actual < 0:
		why = "→ túlértékelt licit (szerencse %+.1f, játék %+.1f)."
	case r.Luck() > -r.Play() && r.Luck() > 1:
		why = "→ nyert, de főleg a szerencsének köszönhetően (szerencse %+.1f, játék %+.1f)."
	default:
		why = "→ a becslés és a játék rendben volt (szerencse %+.1f, játék %+.1f)."
	}
	return head + "\n  " + fmt.Sprintf(why, r.Luck(), r.Play())
}

// ReviewDeal reviews a finished deal. preds are the probability predictions
// the bots made during it. learnBid says whether the bidder's estimate should
// be learned (false for human bidders). samples controls the accuracy.
func ReviewDeal(d *game.Deal, preds []Prediction, learnBid bool, samples int, rng *rand.Rand) (*Review, bool) {
	if d.Bid == nil || d.Result.GaveUp || !d.PS.Done() {
		return nil, false
	}
	bidder := d.Holder
	r := &Review{Bidder: bidder, Bid: d.Bid, Trump: d.Trump, Preds: preds, LearnBid: learnBid}
	hand := d.Hands[bidder]
	others := cards.FullDeck &^ hand &^ d.Talon
	r.Expected, _ = evalContract(rng, bidder, hand, d.Talon, others, d.Bid, d.Trump, samples)
	r.Fair, r.PFair = playOut(rng, bidder, d.Hands, d.Talon, d.Bid, d.Trump, samples)
	res := game.Score(&d.PS, d.Ann, game.NewKontra(), d.Talon)
	r.Actual = float64(res.Delta[bidder])
	r.Outcome = res.Comp
	return r, true
}

// playOut averages the fast play-out over n runs on fixed hands.
func playOut(rng *rand.Rand, bidder int, hands [3]cards.Hand, talon cards.Hand, bid *game.Bid, trump cards.Suit, n int) (float64, [game.NumComponents]float64) {
	var anns []game.Announcement
	for s := 0; s < 3; s++ {
		for _, su := range autoAnnounce(bid, bidder, s, trump, hands[s]) {
			anns = append(anns, game.Announcement{Seat: s, Suit: su})
		}
	}
	var won [game.NumComponents]float64
	total := 0.0
	for i := 0; i < n; i++ {
		ps := game.NewPlayState(bid, bidder, trump, hands)
		rollout(&ps, rng)
		r := game.Score(&ps, anns, game.NewKontra(), talon)
		total += float64(r.Delta[bidder])
		for c := range won {
			if r.Comp[c] == game.Won {
				won[c]++
			}
		}
	}
	for c := range won {
		won[c] /= float64(n)
	}
	return total / float64(n), won
}
