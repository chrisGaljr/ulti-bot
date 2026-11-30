// Package bot implements an Ulti player: heuristic hand evaluation for the
// auction and Monte Carlo simulation (sampling the hidden cards consistently
// with everything seen so far, then playing out with a fast heuristic) for
// bidding, kontra and card play.
package bot

import (
	"math/rand"
	"sort"

	"ulti/cards"
	"ulti/game"
)

// Config controls the bot's strength / speed trade-off.
type Config struct {
	PlayWorlds      int     // sampled worlds per card decision
	BidSamples      int     // rollouts per bid candidate (screening)
	TalonDraws      int     // imagined talons when deciding to pick up
	BidMargin       float64 // expected gain required to pick up the talon
	KontraProb      float64 // kontra if P(bidder fails) >= this
	PartiKontraProb float64 // stricter threshold for the parti (point fights are noisier)
	RekontraProb    float64 // rekontra if P(bidder wins) >= this
}

// DefaultConfig is a reasonable strength for interactive play.
var DefaultConfig = Config{PlayWorlds: 48, BidSamples: 24, TalonDraws: 8, BidMargin: 0.5, KontraProb: 0.7, PartiKontraProb: 0.85, RekontraProb: 0.78}

// FastConfig is weaker but quicker, for large simulations.
var FastConfig = Config{PlayWorlds: 16, BidSamples: 10, TalonDraws: 4, BidMargin: 0.5, KontraProb: 0.7, PartiKontraProb: 0.85, RekontraProb: 0.78}

// Bot is a computer player.
type Bot struct {
	name string
	rng  *rand.Rand
	cfg  Config

	planned *choice // decided in ChooseBid / TakeTalon, used by ChooseTrump

	model *Model       // learned corrections (nil: none)
	preds []Prediction // probability predictions made in the current deal
}

type choice struct {
	bid     *game.Bid
	trump   cards.Suit
	discard [2]cards.Card
	ev      float64
}

// New creates a bot.
func New(name string, seed int64, cfg Config) *Bot {
	return &Bot{name: name, rng: rand.New(rand.NewSource(seed)), cfg: cfg}
}

func (b *Bot) Name() string { return b.name }

// SetModel makes the bot use (but not update) a learned model.
func (b *Bot) SetModel(m *Model) { b.model = m }

// Predictions returns the win probabilities the bot used in this deal, for
// the post-deal review.
func (b *Bot) Predictions() []Prediction { return b.preds }

func (b *Bot) Notify(e game.Event) {
	if e.Kind == game.EvDeal {
		b.planned = nil
		b.preds = nil
	}
}

// record stores the raw estimates for the review and returns them corrected.
func (b *Bot) record(v *game.View, role int, won [game.NumComponents]float64) [game.NumComponents]float64 {
	for _, p := range v.Play.Bid.Parts {
		b.preds = append(b.preds, Prediction{Seat: v.Seat, Role: role, Comp: p.Comp, P: won[p.Comp]})
		won[p.Comp] = b.model.adjustProb(role, p.Comp, won[p.Comp])
	}
	return won
}

// ---------- announcements ----------

func pairs(h cards.Hand) []cards.Suit {
	var out []cards.Suit
	for _, s := range cards.Suits {
		if h.Has(cards.New(s, cards.Kiraly)) && h.Has(cards.New(s, cards.Felso)) {
			out = append(out, s)
		}
	}
	return out
}

// autoAnnounce: what a sensible player announces with hand h.
func autoAnnounce(bid *game.Bid, bidder, seat int, trump cards.Suit, h cards.Hand) []cards.Suit {
	if !game.AnnouncementsAllowed(bid, bidder, seat) {
		return nil
	}
	ps := pairs(h)
	switch {
	case bid.Has(game.Szaz40):
		for _, s := range ps {
			if s == trump {
				return []cards.Suit{s}
			}
		}
		return nil
	case bid.Has(game.Szaz20):
		if len(ps) > 0 {
			return ps[:1]
		}
		return nil
	}
	return ps
}

func (b *Bot) Announce(v *game.View) []cards.Suit {
	return autoAnnounce(v.Play.Bid, v.Play.Bidder, v.Seat, v.Play.Trump, v.Hand)
}

// ---------- simulation helpers ----------

func rollout(ps *game.PlayState, rng *rand.Rand) {
	for !ps.Done() {
		ps.Play(RolloutMove(ps, rng))
	}
}

func payoff(r *game.Result, seat, bidder int) float64 {
	if seat == bidder {
		return float64(r.Delta[seat])
	}
	partner := 3 - seat - bidder
	return float64(r.Delta[seat] + r.Delta[partner])
}

// annsFor builds announcements for a simulated world: those already made plus
// the ones still to come (defenders announce at their first card).
func annsFor(v *game.View, ps *game.PlayState) []game.Announcement {
	anns := append([]game.Announcement(nil), v.Ann...)
	if ps.TrickNo > 0 {
		return anns
	}
	// A seat announces just before its first card: skip seats that already
	// played or announced (the bidder too, if it has not announced yet —
	// e.g. when deciding whether to give up).
	done := map[int]bool{}
	for i := 0; i < ps.TrickN; i++ {
		done[ps.SeatOfTrickCard(i)] = true
	}
	for _, a := range v.Ann {
		done[a.Seat] = true
	}
	for s := 0; s < 3; s++ {
		if done[s] {
			continue
		}
		for _, su := range autoAnnounce(ps.Bid, ps.Bidder, s, ps.Trump, ps.Hands[s]) {
			anns = append(anns, game.Announcement{Seat: s, Suit: su})
		}
	}
	return anns
}

// ---------- card play ----------

func (b *Bot) PlayCard(v *game.View) cards.Card {
	legal := v.Play.Legal()
	if legal.Count() == 1 {
		return legal.Cards()[0]
	}
	k := infer(v)
	opts := legal.Cards()
	score := make([]float64, len(opts))
	for w := 0; w < b.cfg.PlayWorlds; w++ {
		hands, talon := sampleWorld(&k, v, b.rng)
		base := *v.Play
		base.Hands = hands
		anns := annsFor(v, &base)
		for i, c := range opts {
			ps := base
			ps.Play(c)
			rollout(&ps, b.rng)
			r := game.Score(&ps, anns, v.Kontra, talon)
			score[i] += payoff(&r, v.Seat, ps.Bidder) + 0.001*float64(teamPoints(&r, v.Seat, ps.Bidder))
		}
	}
	best := 0
	for i := range opts {
		if score[i] > score[best] {
			best = i
		}
	}
	return opts[best]
}

func teamPoints(r *game.Result, seat, bidder int) int {
	if seat == bidder {
		return r.BidderPoints
	}
	return r.DefenderPoints
}

// componentOdds estimates how often each bid component is won by the bidder.
// With strict set (defender's view), each world must also be one in which
// the bidder's hand would really have made the bid look profitable.
func (b *Bot) componentOdds(v *game.View, worlds int, strict bool) (won [game.NumComponents]float64, ev float64) {
	k := infer(v)
	for w := 0; w < worlds; w++ {
		var hands [3]cards.Hand
		var talon cards.Hand
		if strict && k.hidden[v.Play.Bidder] {
			hands, talon = b.plausibleWorld(&k, v)
		} else {
			hands, talon = sampleWorld(&k, v, b.rng)
		}
		ps := *v.Play
		ps.Hands = hands
		anns := annsFor(v, &ps)
		rollout(&ps, b.rng)
		r := game.Score(&ps, anns, v.Kontra, talon)
		for c := game.Component(0); c < game.NumComponents; c++ {
			if r.Comp[c] == game.Won {
				won[c]++
			}
		}
		ev += payoff(&r, v.Seat, ps.Bidder)
	}
	for c := range won {
		won[c] /= float64(worlds)
	}
	return won, ev / float64(worlds)
}

// plausibleWorld samples a world in which the bidder's original hand would
// have given the bid a positive expected value (a posterior on the auction).
func (b *Bot) plausibleWorld(k *knowledge, v *game.View) ([3]cards.Hand, cards.Hand) {
	bidder := v.Play.Bidder
	var bestH [3]cards.Hand
	var bestT cards.Hand
	bestEV := -1e9
	for try := 0; try < 12; try++ {
		hands, talon := sampleWorld(k, v, b.rng)
		orig := hands[bidder] | k.playedBy[bidder]
		others := cards.FullDeck &^ orig &^ talon
		ev := b.evalContract(bidder, orig, talon, others, v.Play.Bid, v.Play.Trump, 6) + b.model.BidCorrection(v.Play.Bid)
		if ev > 0 {
			return hands, talon
		}
		if ev > bestEV {
			bestEV, bestH, bestT = ev, hands, talon
		}
	}
	return bestH, bestT
}

func (b *Bot) Kontra(v *game.View) []game.Component {
	won, _ := b.componentOdds(v, 2*b.cfg.PlayWorlds, true)
	won = b.record(v, RoleDefender, won)
	var out []game.Component
	for _, p := range v.Play.Bid.Parts {
		if v.Kontra[v.Seat][p.Comp] != 1 {
			continue
		}
		th := b.cfg.KontraProb
		if p.Comp == game.Parti {
			th = b.cfg.PartiKontraProb
		}
		if 1-won[p.Comp] >= th {
			out = append(out, p.Comp)
		}
	}
	return out
}

func (b *Bot) Rekontra(v *game.View, defender int) []game.Component {
	won, _ := b.componentOdds(v, 2*b.cfg.PlayWorlds, false)
	won = b.record(v, RoleBidder, won)
	var out []game.Component
	for _, p := range v.Play.Bid.Parts {
		if v.Kontra[defender][p.Comp] == 2 && won[p.Comp] >= b.cfg.RekontraProb {
			out = append(out, p.Comp)
		}
	}
	return out
}

func (b *Bot) GiveUp(v *game.View) bool {
	won, ev := b.componentOdds(v, b.cfg.PlayWorlds, false)
	b.record(v, RoleBidder, won)
	ev += b.model.BidCorrection(v.Play.Bid)
	cost := -4 * float64(v.Play.Bid.Total())
	return ev < cost-0.5
}

func (b *Bot) ChooseTrump(v *game.View) cards.Suit {
	opts := game.TrumpOptions(v.Bid, v.Hand)
	if b.planned != nil && b.planned.bid == v.Bid {
		for _, o := range opts {
			if o == b.planned.trump {
				return o
			}
		}
	}
	others := cards.FullDeck &^ v.Hand &^ v.Talon
	best, bestEV := opts[0], -1e9
	for _, t := range opts {
		ev := b.evalContract(v.Seat, v.Hand, v.Talon, others, v.Bid, t, 2*b.cfg.BidSamples)
		if ev > bestEV {
			best, bestEV = t, ev
		}
	}
	return best
}

// ---------- auction ----------

// evalContract plays out a contract many times with random opponent hands
// (raw estimate: no learned correction).
func (b *Bot) evalContract(me int, hand, talon, others cards.Hand, bid *game.Bid, trump cards.Suit, n int) float64 {
	ev, _ := evalContract(b.rng, me, hand, talon, others, bid, trump, n)
	return ev
}

// evalContract returns the bidder's average result and how often each
// component was won.
func evalContract(rng *rand.Rand, me int, hand, talon, others cards.Hand, bid *game.Bid, trump cards.Suit, n int) (float64, [game.NumComponents]float64) {
	oc := others.Cards()
	o1, o2 := (me+1)%3, (me+2)%3
	total := 0.0
	var won [game.NumComponents]float64
	for i := 0; i < n; i++ {
		rng.Shuffle(len(oc), func(x, y int) { oc[x], oc[y] = oc[y], oc[x] })
		var hands [3]cards.Hand
		hands[me] = hand
		hands[o1] = cards.HandOf(oc[:10]...)
		hands[o2] = cards.HandOf(oc[10:20]...)
		ps := game.NewPlayState(bid, me, trump, hands)
		var anns []game.Announcement
		for s := 0; s < 3; s++ {
			for _, su := range autoAnnounce(bid, me, s, trump, hands[s]) {
				anns = append(anns, game.Announcement{Seat: s, Suit: su})
			}
		}
		rollout(&ps, rng)
		r := game.Score(&ps, anns, game.NewKontra(), talon)
		total += float64(r.Delta[me])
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

func trumpChoices(bid *game.Bid) []cards.Suit {
	switch {
	case bid.NoTrump:
		return []cards.Suit{cards.NoSuit}
	case bid.Red:
		return []cards.Suit{cards.Piros}
	}
	return []cards.Suit{cards.Makk, cards.Tok, cards.Zold}
}

// candidates lists (bid, trump, discard) options beating prev for a 12-card hand.
func candidates(hand12 cards.Hand, prev *game.Bid, relaxed bool) []choice {
	var out []choice
	for _, bid := range game.Bids {
		if !bid.Beats(prev) {
			continue
		}
		for _, t := range trumpChoices(bid) {
			disc := chooseDiscard(hand12, bid, t)
			h := hand12.Remove(disc[0]).Remove(disc[1])
			if !game.ValidBidForHand(bid, h) {
				continue
			}
			okTrump := false
			for _, o := range game.TrumpOptions(bid, h) {
				okTrump = okTrump || o == t
			}
			if !okTrump {
				continue
			}
			if !relaxed && !feasible(bid, t, h) {
				continue
			}
			out = append(out, choice{bid: bid, trump: t, discard: disc})
		}
	}
	return out
}

// bestBid evaluates candidate bids for a 12-card hand.
func (b *Bot) bestBid(me int, hand12 cards.Hand, prev *game.Bid, samples int) (choice, bool) {
	cs := candidates(hand12, prev, false)
	if len(cs) == 0 {
		cs = candidates(hand12, prev, true)
		if len(cs) == 0 {
			return choice{}, false
		}
		// Keep only the cheapest rangsor to limit forced-bid cost.
		sort.SliceStable(cs, func(i, j int) bool { return cs[i].bid.Rank < cs[j].bid.Rank })
		low := cs[0].bid.Rank
		n := 0
		for n < len(cs) && cs[n].bid.Rank == low {
			n++
		}
		cs = cs[:n]
	}
	others := cards.FullDeck &^ hand12
	for i := range cs {
		h := hand12.Remove(cs[i].discard[0]).Remove(cs[i].discard[1])
		cs[i].ev = b.evalContract(me, h, cards.HandOf(cs[i].discard[0], cs[i].discard[1]), others, cs[i].bid, cs[i].trump, samples) + b.model.BidCorrection(cs[i].bid)
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].ev > cs[j].ev })
	// Refine the leaders with more samples.
	top := 3
	if len(cs) < top {
		top = len(cs)
	}
	for i := 0; i < top; i++ {
		h := hand12.Remove(cs[i].discard[0]).Remove(cs[i].discard[1])
		more := b.evalContract(me, h, cards.HandOf(cs[i].discard[0], cs[i].discard[1]), others, cs[i].bid, cs[i].trump, 3*samples) + b.model.BidCorrection(cs[i].bid)
		cs[i].ev = (cs[i].ev + 3*more) / 4
	}
	best := cs[0]
	for i := 1; i < top; i++ {
		if cs[i].ev > best.ev {
			best = cs[i]
		}
	}
	return best, true
}

func (b *Bot) ChooseBid(v *game.View) ([2]cards.Card, *game.Bid) {
	if p := b.planned; p != nil && v.Hand.Has(p.discard[0]) && v.Hand.Has(p.discard[1]) && p.bid.Beats(v.Bid) && v.Hand.Count() == 12 {
		return p.discard, p.bid
	}
	c, ok := b.bestBid(v.Seat, v.Hand, v.Bid, b.cfg.BidSamples)
	if !ok {
		panic("bot: no legal bid available")
	}
	b.planned = &c
	return c.discard, c.bid
}

func (b *Bot) TakeTalon(v *game.View) bool {
	b.planned = nil
	if v.Holder == v.Seat {
		// Önrablás: compare keeping the current bid with the best higher bid.
		hand12 := v.Hand | v.Talon
		trump := cards.NoSuit
		opts := game.TrumpOptions(v.Bid, v.Hand)
		if len(opts) == 0 {
			return false
		}
		cur := -1e9
		others := cards.FullDeck &^ hand12
		for _, t := range opts {
			if ev := b.evalContract(v.Seat, v.Hand, v.Talon, others, v.Bid, t, b.cfg.BidSamples); ev > cur {
				cur, trump = ev, t
			}
		}
		cur += b.model.BidCorrection(v.Bid)
		best, ok := b.bestBid(v.Seat, hand12, v.Bid, b.cfg.BidSamples)
		if ok && best.ev > cur+1 {
			b.planned = &best
			return true
		}
		b.planned = &choice{bid: v.Bid, trump: trump}
		return false
	}
	// Imagine the possible talons and estimate the best achievable bid.
	unknown := (cards.FullDeck &^ v.Hand).Cards()
	sum := 0.0
	n := b.cfg.TalonDraws
	for i := 0; i < n; i++ {
		b.rng.Shuffle(len(unknown), func(x, y int) { unknown[x], unknown[y] = unknown[y], unknown[x] })
		hand12 := v.Hand.Add(unknown[0]).Add(unknown[1])
		c, ok := b.bestBid(v.Seat, hand12, v.Bid, (b.cfg.BidSamples+1)/2)
		if !ok {
			return false
		}
		sum += c.ev
	}
	return sum/float64(n) > b.cfg.BidMargin
}

// ---------- hand heuristics ----------

func topSequence(h cards.Hand, s cards.Suit, nt bool) int {
	n := 0
	for str := 7; str >= 0; str-- {
		found := false
		for _, c := range cards.SuitMask(s).Cards() {
			if c.Strength(nt) == str {
				found = h.Has(c)
			}
		}
		if !found {
			break
		}
		n++
	}
	return n
}

func durchLosers(h cards.Hand, trump cards.Suit) int {
	nt := trump == cards.NoSuit
	losers := 0
	for _, s := range cards.Suits {
		l := h.OfSuit(s).Count()
		if l == 0 {
			continue
		}
		top := topSequence(h, s, nt)
		if !nt && s == trump {
			need := 8 - l
			if need > l {
				need = l
			}
			if d := need - top; d > 0 {
				losers += d
			}
			continue
		}
		losers += l - top
	}
	return losers
}

func betliRisk(h cards.Hand) int {
	risk := 0
	for _, s := range cards.Suits {
		cs := h.OfSuit(s).Sorted(true) // strongest first
		n := len(cs)
		for i, c := range cs {
			idx := n - 1 - i // index from the bottom
			if c.Strength(true)-2*idx-1 > 0 {
				risk++
			}
		}
	}
	return risk
}

func countRank(h cards.Hand, r cards.Rank) int {
	n := 0
	for _, s := range cards.Suits {
		if h.Has(cards.New(s, r)) {
			n++
		}
	}
	return n
}

// feasible is a cheap filter before the Monte Carlo evaluation.
func feasible(bid *game.Bid, trump cards.Suit, h cards.Hand) bool {
	honors := countRank(h, cards.Asz) + countRank(h, cards.Tizes)
	for _, p := range bid.Parts {
		switch p.Comp {
		case game.Ulti:
			if h.OfSuit(trump).Count() < 4 {
				return false
			}
		case game.Szaz40:
			if !(h.Has(cards.New(trump, cards.Kiraly)) && h.Has(cards.New(trump, cards.Felso))) || honors < 3 {
				return false
			}
		case game.Szaz20:
			if len(pairs(h)) == 0 || honors < 4 {
				return false
			}
		case game.NegyAsz:
			if countRank(h, cards.Asz) < 3 {
				return false
			}
		case game.Durchmars:
			if durchLosers(h, trump) > 1 {
				return false
			}
		case game.Betli:
			if betliRisk(h) > 2 {
				return false
			}
		}
	}
	return true
}

// chooseDiscard picks the two cards to put into the talon for a contract.
func chooseDiscard(h cards.Hand, bid *game.Bid, trump cards.Suit) [2]cards.Card {
	nt := trump == cards.NoSuit
	key := map[cards.Card]int{}
	for _, c := range h.Cards() {
		s := c.Suit()
		suitLen := h.OfSuit(s).Count()
		switch {
		case bid.Has(game.Betli):
			cs := h.OfSuit(s).Sorted(true)
			idx := 0
			for i, x := range cs {
				if x == c {
					idx = len(cs) - 1 - i
				}
			}
			key[c] = -(c.Strength(true)-2*idx)*10 - c.Strength(true) // most dangerous first
		case bid.Has(game.Durchmars):
			k := c.Strength(nt) + suitLen
			if !nt && s == trump {
				k += 100
			}
			if topSequence(h, s, nt) > 0 {
				// cards in the top sequence are winners
				cs := h.OfSuit(s).Sorted(nt)
				for i := 0; i < topSequence(h, s, nt) && i < len(cs); i++ {
					if cs[i] == c {
						k += 50
					}
				}
			}
			key[c] = k
		default:
			k := c.Strength(nt) + 3*suitLen
			if !nt && s == trump {
				k += 100
			}
			if c.Points() > 0 {
				k += 60 // talon points go to the defenders
			}
			r := c.Rank()
			if (r == cards.Kiraly || r == cards.Felso) && h.Has(cards.New(s, cards.Kiraly)) && h.Has(cards.New(s, cards.Felso)) {
				k += 40
			}
			key[c] = k
		}
	}
	cs := h.Cards()
	sort.Slice(cs, func(i, j int) bool {
		if key[cs[i]] != key[cs[j]] {
			return key[cs[i]] < key[cs[j]]
		}
		return cs[i] < cs[j]
	})
	return [2]cards.Card{cs[0], cs[1]}
}
