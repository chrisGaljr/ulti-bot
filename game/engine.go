package game

import (
	"fmt"
	"math/rand"

	"ulti/cards"
)

// EventKind identifies a public game event.
type EventKind int

const (
	EvDeal EventKind = iota
	EvBid
	EvPass
	EvSelfRob
	EvTrump
	EvGiveUp
	EvAnnounce
	EvKontra
	EvRekontra
	EvPlay
	EvTrick
	EvReveal
	EvResult
)

// Event is broadcast to every player (and loggers). Only public information.
type Event struct {
	Kind   EventKind
	Seat   int
	Bid    *Bid
	Card   cards.Card
	Suit   cards.Suit
	Ann    []Announcement
	Comps  []Component
	Target int // rekontra: defender seat the rekontra applies to
	Hands  [3]cards.Hand
	Result *Result
	Text   string
}

// View is everything a seat legitimately knows when asked for a decision.
type View struct {
	Seat      int
	Dealer    int
	Hand      cards.Hand
	Bid       *Bid // current (highest) bid, nil before the first bid
	Holder    int  // who holds the current bid (-1 before the first bid)
	Talon     cards.Hand
	Events    []Event // full public history of the deal
	Play      *PlayState
	Visible   [3]bool // hands shown (terített games after trick one)
	Kontra    Kontra
	Ann       []Announcement
	MyDiscard cards.Hand // the 2 cards this seat itself put into the talon last time
}

// Player is a seat at the table: a human or a bot.
type Player interface {
	Name() string
	// TakeTalon: pass (false) or pick up the talon to bid higher (true).
	// When v.Holder == v.Seat this is the önrablás question.
	TakeTalon(v *View) bool
	// ChooseBid is called with 12 cards; it returns the 2 cards to put down
	// and a bid that beats v.Bid (any bid if v.Bid == nil).
	ChooseBid(v *View) (discard [2]cards.Card, bid *Bid)
	// ChooseTrump picks the trump for non-piros trump bids (Makk, Tök or Zöld).
	ChooseTrump(v *View) cards.Suit
	// GiveUp lets the bidder abandon before the first card (paid kontra'd).
	GiveUp(v *View) bool
	// Announce returns 20/40 announcements (suits of király+felső pairs held).
	Announce(v *View) []cards.Suit
	// Kontra (defenders) returns the bid components to double.
	Kontra(v *View) []Component
	// Rekontra (bidder) returns the kontra'd components to redouble against a defender.
	Rekontra(v *View, defender int) []Component
	// PlayCard chooses a card from v.Play.Legal().
	PlayCard(v *View) cards.Card
	// Notify receives every public event.
	Notify(e Event)
}

// RuleError is returned when a player makes an illegal decision.
type RuleError struct {
	Seat int
	Msg  string
}

func (e *RuleError) Error() string {
	return fmt.Sprintf("szabálytalan lépés (%d. játékos): %s", e.Seat, e.Msg)
}

// Deal holds the whole state of one leosztás.
type Deal struct {
	Players     [3]Player
	Dealer      int
	Hands       [3]cards.Hand
	Talon       cards.Hand
	Bid         *Bid
	Holder      int
	Trump       cards.Suit
	PS          PlayState
	Kontra      Kontra
	Ann         []Announcement
	Events      []Event
	Visible     [3]bool
	Result      Result
	lastDiscard [3]cards.Hand
	// Log, if set, receives every event too (simulation/CLI output).
	Log func(Event)
}

func (d *Deal) emit(e Event) {
	d.Events = append(d.Events, e)
	for _, p := range d.Players {
		p.Notify(e)
	}
	if d.Log != nil {
		d.Log(e)
	}
}

func (d *Deal) view(seat int) *View {
	v := &View{
		Seat: seat, Dealer: d.Dealer, Hand: d.Hands[seat], Bid: d.Bid, Holder: d.Holder,
		Events: d.Events, Visible: d.Visible, Kontra: d.Kontra, Ann: d.Ann,
		MyDiscard: d.lastDiscard[seat],
	}
	if d.Bid != nil && d.Holder == seat {
		v.Talon = d.Talon
	}
	if d.PS.Bid != nil {
		ps := d.PS
		for s := 0; s < 3; s++ {
			if s != seat && !d.Visible[s] {
				ps.Hands[s] = 0 // hidden
			}
		}
		v.Play = &ps
		v.Hand = d.PS.Hands[seat]
	}
	return v
}

// DealCards shuffles, cuts and deals per §2: the player after the dealer gets
// 7 then 5, the others 5 and 5 (12/10/10).
func DealCards(rng *rand.Rand, dealer int) [3]cards.Hand {
	deck := cards.Deck()
	rng.Shuffle(len(deck), func(i, j int) { deck[i], deck[j] = deck[j], deck[i] })
	cut := 3 + rng.Intn(len(deck)-5) // at least 3 lifted, at least 3 remain
	deck = append(deck[cut:], deck[:cut]...)
	var hands [3]cards.Hand
	pos := 0
	give := func(seat, n int) {
		for i := 0; i < n; i++ {
			hands[seat] = hands[seat].Add(deck[pos])
			pos++
		}
	}
	first := (dealer + 1) % 3
	give(first, 7)
	give((first+1)%3, 5)
	give((first+2)%3, 5)
	give(first, 5)
	give((first+1)%3, 5)
	give((first+2)%3, 5)
	return hands
}

// ValidBidForHand checks hand-dependent restrictions on a bid made with the
// given 10-card hand: an ulti bidder must hold the trump 7 (agreed rule).
func ValidBidForHand(bid *Bid, hand cards.Hand) bool {
	if !bid.Has(Ulti) {
		return true
	}
	if bid.Red {
		return hand.Has(cards.New(cards.Piros, cards.Hetes))
	}
	for _, s := range []cards.Suit{cards.Makk, cards.Tok, cards.Zold} {
		if hand.Has(cards.New(s, cards.Hetes)) {
			return true
		}
	}
	return false
}

// TrumpOptions lists the legal trump suits for the bidder.
func TrumpOptions(bid *Bid, hand cards.Hand) []cards.Suit {
	if bid.NoTrump {
		return []cards.Suit{cards.NoSuit}
	}
	if bid.Red {
		return []cards.Suit{cards.Piros}
	}
	var out []cards.Suit
	for _, s := range []cards.Suit{cards.Makk, cards.Tok, cards.Zold} {
		if bid.Has(Ulti) && !hand.Has(cards.New(s, cards.Hetes)) {
			continue
		}
		out = append(out, s)
	}
	return out
}

// HigherBidExists reports whether any bid beats b.
func HigherBidExists(b *Bid) bool {
	for _, x := range Bids {
		if x.Beats(b) {
			return true
		}
	}
	return false
}

// CanOutbid reports whether a player holding hand can surely make a bid
// above prev after picking up the talon. Every higher bid may contain ulti
// (only above bid 53), and ulti needs the trump 7 in hand; then the talon is
// offered only if the player already holds a suitable 7.
func CanOutbid(prev *Bid, hand cards.Hand) bool {
	for _, b := range Bids {
		if b.Beats(prev) && ValidBidForHand(b, hand) {
			return true
		}
	}
	return false
}

// Run plays one complete deal and returns the settlement.
func (d *Deal) Run(rng *rand.Rand) (res Result, err error) {
	defer func() {
		if r := recover(); r != nil {
			if re, ok := r.(*RuleError); ok {
				err = re
				return
			}
			panic(r)
		}
	}()
	d.Hands = DealCards(rng, d.Dealer)
	d.Holder = -1
	d.Kontra = NewKontra()
	d.emit(Event{Kind: EvDeal, Seat: d.Dealer})
	d.auction()
	if d.runPlay() {
		d.emit(Event{Kind: EvResult, Result: &d.Result})
	}
	return d.Result, nil
}

func (d *Deal) fail(seat int, format string, a ...any) {
	panic(&RuleError{Seat: seat, Msg: fmt.Sprintf(format, a...)})
}

// takeAndBid lets seat pick up the talon and make a bid (§3(2),(5)).
func (d *Deal) takeAndBid(seat int, selfRob bool) {
	if d.Bid != nil {
		d.Hands[seat] |= d.Talon
		d.Talon = 0
	}
	if selfRob {
		d.emit(Event{Kind: EvSelfRob, Seat: seat})
	}
	disc, bid := d.Players[seat].ChooseBid(d.view(seat))
	h := d.Hands[seat]
	if disc[0] == disc[1] || !h.Has(disc[0]) || !h.Has(disc[1]) {
		d.fail(seat, "hibás talon: %v %v", disc[0], disc[1])
	}
	if bid == nil || !bid.Beats(d.Bid) {
		d.fail(seat, "a licit (%v) nem magasabb az előzőnél (%v)", bid, d.Bid)
	}
	h = h.Remove(disc[0]).Remove(disc[1])
	if !ValidBidForHand(bid, h) {
		d.fail(seat, "ultit csak adu hetessel lehet mondani")
	}
	d.Hands[seat] = h
	d.Talon = cards.HandOf(disc[0], disc[1])
	d.lastDiscard[seat] = d.Talon
	d.Bid, d.Holder = bid, seat
	d.emit(Event{Kind: EvBid, Seat: seat, Bid: bid})
}

// auction runs the licitálás (§3).
func (d *Deal) auction() {
	first := (d.Dealer + 1) % 3
	d.takeAndBid(first, false) // the 12-card player must bid (§3(10))
	seat := first
	passes := 0
	for {
		seat = (seat + 1) % 3
		if seat == d.Holder {
			// Two passes in a row: the holder may rob himself (önrablás, §3(8)).
			if !CanOutbid(d.Bid, d.Hands[seat]|d.Talon) || !d.Players[seat].TakeTalon(d.view(seat)) {
				return
			}
			d.takeAndBid(seat, true)
			passes = 0
			continue
		}
		if CanOutbid(d.Bid, d.Hands[seat]) && d.Players[seat].TakeTalon(d.view(seat)) {
			d.takeAndBid(seat, false)
			passes = 0
			continue
		}
		passes++
		d.emit(Event{Kind: EvPass, Seat: seat})
		_ = passes
	}
}

// runPlay performs the lejátszás. Returns false if nothing to report (never).
func (d *Deal) runPlay() bool {
	bidder := d.Holder
	bid := d.Bid
	hand := d.Hands[bidder]

	// Trump.
	opts := TrumpOptions(bid, hand)
	trump := opts[0]
	if len(opts) > 1 {
		trump = d.Players[bidder].ChooseTrump(d.view(bidder))
		ok := false
		for _, o := range opts {
			ok = ok || o == trump
		}
		if !ok {
			d.fail(bidder, "érvénytelen adu: %v", trump)
		}
	}
	if len(opts) == 0 {
		d.fail(bidder, "nincs választható adu")
	}
	d.Trump = trump
	d.PS = NewPlayState(bid, bidder, trump, d.Hands)
	d.emit(Event{Kind: EvTrump, Seat: bidder, Suit: trump, Bid: bid})

	// Giving up before the first card (§6(9)).
	if d.Players[bidder].GiveUp(d.view(bidder)) {
		d.Result = GiveUp(bid, bidder)
		d.emit(Event{Kind: EvGiveUp, Seat: bidder})
		return true
	}

	// Bidder's announcements, then the first card.
	d.announce(bidder)
	d.playOne()

	// Defenders: announcements and kontra at their first card (§6(7), §7).
	defs := Defenders(bidder)
	anyKontra := false
	for i, def := range defs {
		d.announce(def)
		comps := d.Players[def].Kontra(d.view(def))
		var applied []Component
		for _, c := range comps {
			if !bid.Has(c) {
				d.fail(def, "nem létező vállalást kontrázott: %v", c)
			}
			if bid.NoTrump {
				// Individual kontra in színtelen games (§7(5)).
				if d.Kontra[def][c] == 1 {
					d.Kontra[def][c] = 2
					applied = append(applied, c)
				}
			} else if d.Kontra[def][c] == 1 {
				// Kontra counts for both defenders (§7(4)).
				d.Kontra[defs[0]][c], d.Kontra[defs[1]][c] = 2, 2
				applied = append(applied, c)
			}
		}
		_ = i
		if len(applied) > 0 {
			anyKontra = true
			d.emit(Event{Kind: EvKontra, Seat: def, Comps: applied})
		}
		d.playOne()
	}
	// Rekontra before the first trick is taken (§7(6)).
	if anyKontra {
		targets := defs[:]
		if !bid.NoTrump {
			targets = defs[:1] // pair kontra: one rekontra decision covers both
		}
		for _, def := range targets {
			comps := d.Players[bidder].Rekontra(d.view(bidder), def)
			var applied []Component
			for _, c := range comps {
				if d.Kontra[def][c] != 2 {
					d.fail(bidder, "nem kontrázott vállalást rekontrázott: %v", c)
				}
				if bid.NoTrump {
					d.Kontra[def][c] = 4
				} else {
					d.Kontra[defs[0]][c], d.Kontra[defs[1]][c] = 4, 4
				}
				applied = append(applied, c)
			}
			if len(applied) > 0 {
				d.emit(Event{Kind: EvRekontra, Seat: bidder, Target: def, Comps: applied})
			}
		}
	}
	// Close trick 1 (playOne already resolved it when the third card fell).
	for !d.PS.Done() {
		d.playOne()
	}
	d.Result = Score(&d.PS, d.Ann, d.Kontra, d.Talon)
	return true
}

func (d *Deal) announce(seat int) {
	if !AnnouncementsAllowed(d.Bid, d.Holder, seat) {
		return
	}
	suits := d.Players[seat].Announce(d.view(seat))
	if len(suits) == 0 {
		return
	}
	h := d.PS.Hands[seat]
	seen := map[cards.Suit]bool{}
	var anns []Announcement
	for _, s := range suits {
		if s == cards.NoSuit || seen[s] {
			d.fail(seat, "hibás bemondás")
		}
		seen[s] = true
		if !h.Has(cards.New(s, cards.Kiraly)) || !h.Has(cards.New(s, cards.Felso)) {
			d.fail(seat, "nincs %v király-felső a kézben", s)
		}
		if d.Bid.Has(Szaz40) && s != d.Trump {
			d.fail(seat, "40-100-nál csak aduból lehet jelenteni")
		}
		anns = append(anns, Announcement{Seat: seat, Suit: s})
	}
	if (d.Bid.Has(Szaz40) || d.Bid.Has(Szaz20)) && len(anns) > 1 {
		d.fail(seat, "40-100/20-100-nál csak egy jelentés tehető")
	}
	d.Ann = append(d.Ann, anns...)
	d.emit(Event{Kind: EvAnnounce, Seat: seat, Ann: anns})
}

func (d *Deal) playOne() {
	seat := d.PS.Turn
	c := d.Players[seat].PlayCard(d.view(seat))
	if !d.PS.Legal().Has(c) {
		d.fail(seat, "szabálytalan lap: %v (szabályos: %v)", c, d.PS.Legal())
	}
	trickBefore := d.PS.TrickNo
	leader := d.PS.Leader
	d.PS.Play(c)
	d.emit(Event{Kind: EvPlay, Seat: seat, Card: c})
	if d.PS.TrickNo != trickBefore {
		d.emit(Event{Kind: EvTrick, Seat: d.PS.Leader, Target: leader})
		if trickBefore == 0 && d.Bid.Open {
			// Terített: after the first trick everyone's cards are open.
			d.Visible = [3]bool{true, true, true}
			d.emit(Event{Kind: EvReveal, Hands: d.PS.Hands})
		}
	}
}
