package game

import (
	"fmt"

	"ulti/cards"
)

// Private is what only the deciding seat knows about a deal.
type Private struct {
	Hand      cards.Hand // current hand (12 cards while choosing a bid)
	Talon     cards.Hand // the talon, if this seat holds the bid
	MyDiscard cards.Hand // the 2 cards this seat itself put into the talon last time
}

// Rebuilt is a deal reconstructed from its public history.
type Rebuilt struct {
	View *View
	// Next is the seat to act: in the auction the seat that bids, passes or
	// is offered the talon next (the holder: önrablás, or the trump choice
	// if it declines); during play the seat to play a card (View.Play.Turn).
	Next int
	// MustBid: the next seat has just picked up the talon (önrablás) and must
	// now put down two cards and bid.
	MustBid bool
	// Announced reports the seats that have already announced 20/40.
	Announced [3]bool
}

// Rebuild reconstructs the View the engine gives seat at a decision, from the
// deal's public history (actions) and the seat's private knowledge. This lets
// a stateless caller (e.g. an API client running its own table) ask a bot for
// a decision.
//
// actions are the public events in order, as the engine emits them. Events
// the engine derives itself (deal, trick, result) may be present and are
// ignored; they are regenerated. The history is checked against the rules
// as far as public information allows.
func Rebuild(seat, dealer int, priv Private, actions []Event) (*Rebuilt, error) {
	if seat < 0 || seat > 2 || dealer < 0 || dealer > 2 {
		return nil, fmt.Errorf("a játékos és az osztó helye 0, 1 vagy 2 lehet")
	}
	r := replay{
		bid: nil, holder: -1, kontra: NewKontra(), next: (dealer + 1) % 3,
		events: []Event{{Kind: EvDeal, Seat: dealer}},
	}
	for i, a := range actions {
		if err := r.apply(a); err != nil {
			return nil, fmt.Errorf("%d. esemény (%s): %w", i+1, KindName(a.Kind), err)
		}
	}
	if r.pendingReveal {
		return nil, fmt.Errorf("terített játékban az első ütés után a lapokat fel kell fedni (reveal esemény)")
	}
	if r.gaveUp {
		return nil, fmt.Errorf("a felvevő feladta a játékot, nincs több döntés")
	}
	if r.ps != nil && r.ps.Done() {
		return nil, fmt.Errorf("a leosztás véget ért, nincs több döntés")
	}
	if r.ps != nil && priv.Hand&r.ps.Played != 0 {
		return nil, fmt.Errorf("a kézben már kijátszott lap van: %v", priv.Hand&r.ps.Played)
	}
	if priv.Hand&priv.Talon != 0 {
		return nil, fmt.Errorf("ugyanaz a lap a kézben és a talonban: %v", priv.Hand&priv.Talon)
	}

	v := &View{
		Seat: seat, Dealer: dealer, Hand: priv.Hand, Bid: r.bid, Holder: r.holder,
		Events: r.events, Visible: r.visible, Kontra: r.kontra, Ann: r.ann,
		MyDiscard: priv.MyDiscard,
	}
	if r.bid != nil && r.holder == seat {
		v.Talon = priv.Talon
	}
	if r.ps != nil {
		ps := *r.ps
		for s := 0; s < 3; s++ {
			switch {
			case s == seat:
				ps.Hands[s] = priv.Hand
			case r.visible[s]:
				ps.Hands[s] = r.revealed[s] &^ ps.Played
			default:
				ps.Hands[s] = 0 // hidden
			}
		}
		v.Play = &ps
	}
	out := &Rebuilt{View: v, Next: r.next, MustBid: r.mustBid, Announced: r.announced}
	if r.ps != nil {
		out.Next = r.ps.Turn
	}
	return out, nil
}

// replay is the public state of a deal while its history is replayed.
type replay struct {
	bid           *Bid
	holder        int
	ps            *PlayState // nil until the trump is chosen
	kontra        Kontra
	ann           []Announcement
	announced     [3]bool
	visible       [3]bool
	revealed      [3]cards.Hand
	pendingReveal bool
	gaveUp        bool
	next          int  // auction: seat to act next
	mustBid       bool // auction: next seat robbed itself and must bid

	events []Event
}

func (r *replay) emit(e Event) { r.events = append(r.events, e) }

func validSeat(s int) error {
	if s < 0 || s > 2 {
		return fmt.Errorf("érvénytelen hely: %d", s)
	}
	return nil
}

func (r *replay) apply(a Event) error {
	switch a.Kind {
	case EvDeal, EvTrick, EvResult:
		return nil // derived by the engine, regenerated here
	}
	if r.gaveUp {
		return fmt.Errorf("a játék feladása után nem lehet több lépés")
	}
	if r.pendingReveal && a.Kind != EvReveal {
		return fmt.Errorf("terített játékban az első ütés után a lapok felfedése (reveal) következik")
	}
	if a.Kind != EvReveal {
		if err := validSeat(a.Seat); err != nil {
			return err
		}
	}
	switch a.Kind {
	case EvBid:
		if r.ps != nil {
			return fmt.Errorf("a licit már véget ért")
		}
		if a.Bid == nil {
			return fmt.Errorf("hiányzó licit")
		}
		if a.Seat != r.next {
			return fmt.Errorf("a(z) %d. játékos következik a licitben", r.next)
		}
		if !a.Bid.Beats(r.bid) {
			return fmt.Errorf("a licit (%v) nem magasabb az előzőnél (%v)", a.Bid, r.bid)
		}
		r.bid, r.holder = a.Bid, a.Seat
		r.next, r.mustBid = (a.Seat+1)%3, false
		r.emit(Event{Kind: EvBid, Seat: a.Seat, Bid: a.Bid})
	case EvPass:
		if r.ps != nil || r.bid == nil {
			return fmt.Errorf("passz csak a licit alatt, az első licit után lehet")
		}
		if a.Seat != r.next || a.Seat == r.holder || r.mustBid {
			return fmt.Errorf("a(z) %d. játékos nem passzolhat most", a.Seat)
		}
		r.next = (a.Seat + 1) % 3
		r.emit(Event{Kind: EvPass, Seat: a.Seat})
	case EvSelfRob:
		if r.ps != nil || r.bid == nil || a.Seat != r.holder || a.Seat != r.next || r.mustBid {
			return fmt.Errorf("önrablás csak a licit birtokosától, amikor rá kerül a sor")
		}
		r.mustBid = true
		r.emit(Event{Kind: EvSelfRob, Seat: a.Seat})
	case EvTrump:
		if r.ps != nil || r.bid == nil {
			return fmt.Errorf("adu csak a licit végén választható")
		}
		if a.Seat != r.holder {
			return fmt.Errorf("az adut a felvevő (%d) választja", r.holder)
		}
		if r.next != r.holder || r.mustBid {
			return fmt.Errorf("a licit még nem ért véget")
		}
		if err := checkTrump(r.bid, a.Suit); err != nil {
			return err
		}
		full := [3]cards.Hand{cards.FullDeck, cards.FullDeck, cards.FullDeck}
		ps := NewPlayState(r.bid, r.holder, a.Suit, full)
		r.ps = &ps
		r.emit(Event{Kind: EvTrump, Seat: r.holder, Suit: a.Suit, Bid: r.bid})
	case EvGiveUp:
		if r.ps == nil || a.Seat != r.ps.Bidder || r.ps.Played != 0 {
			return fmt.Errorf("feladni csak a felvevő tudja, az első lap előtt")
		}
		r.gaveUp = true
		r.emit(Event{Kind: EvGiveUp, Seat: a.Seat})
	case EvAnnounce:
		if err := r.announce(a); err != nil {
			return err
		}
	case EvKontra:
		if r.ps == nil || r.ps.TrickNo != 0 {
			return fmt.Errorf("kontra csak az első ütés alatt mondható")
		}
		applied, err := ApplyKontra(&r.kontra, r.bid, r.ps.Bidder, a.Seat, a.Comps)
		if err != nil {
			return err
		}
		if len(applied) > 0 {
			r.emit(Event{Kind: EvKontra, Seat: a.Seat, Comps: applied})
		}
	case EvRekontra:
		// The engine asks for rekontra once the first trick's three cards are
		// down, before anybody leads to the second trick.
		if r.ps == nil || r.ps.TrickNo != 1 || r.ps.TrickN != 0 || a.Seat != r.ps.Bidder {
			return fmt.Errorf("rekontrát csak a felvevő mondhat, az első ütés három lapja után")
		}
		applied, err := ApplyRekontra(&r.kontra, r.bid, r.ps.Bidder, a.Target, a.Comps)
		if err != nil {
			return err
		}
		if len(applied) > 0 {
			r.emit(Event{Kind: EvRekontra, Seat: a.Seat, Target: a.Target, Comps: applied})
		}
	case EvPlay:
		if err := r.play(a); err != nil {
			return err
		}
	case EvReveal:
		if !r.pendingReveal {
			return fmt.Errorf("lapfelfedés csak terített játékban, az első ütés után")
		}
		var all cards.Hand
		for s := 0; s < 3; s++ {
			h := a.Hands[s]
			if h.Count() != 9 || h&r.ps.Played != 0 || h&all != 0 {
				return fmt.Errorf("hibás felfedett lapok (%d. játékos): %v", s, h)
			}
			all |= h
		}
		r.pendingReveal = false
		r.visible = [3]bool{true, true, true}
		r.revealed = a.Hands
		r.emit(Event{Kind: EvReveal, Hands: a.Hands})
	default:
		return fmt.Errorf("ismeretlen eseménytípus")
	}
	return nil
}

func checkTrump(bid *Bid, s cards.Suit) error {
	switch {
	case bid.NoTrump:
		if s != cards.NoSuit {
			return fmt.Errorf("színtelen játékban nincs adu")
		}
	case bid.Red:
		if s != cards.Piros {
			return fmt.Errorf("piros játékban a piros az adu")
		}
	default:
		if s != cards.Makk && s != cards.Tok && s != cards.Zold {
			return fmt.Errorf("az adu makk, tök vagy zöld lehet")
		}
	}
	return nil
}

// hasPlayed reports whether seat already played in the first trick.
func (r *replay) hasPlayed(seat int) bool {
	for i := 0; i < r.ps.TrickN; i++ {
		if r.ps.SeatOfTrickCard(i) == seat {
			return true
		}
	}
	return false
}

func (r *replay) announce(a Event) error {
	ps := r.ps
	if ps == nil || ps.TrickNo != 0 || r.hasPlayed(a.Seat) || r.announced[a.Seat] {
		return fmt.Errorf("jelenteni csak az első saját lap előtt, egyszer lehet")
	}
	if !AnnouncementsAllowed(r.bid, ps.Bidder, a.Seat) {
		return fmt.Errorf("ebben a játékban ez a játékos nem jelenthet")
	}
	if len(a.Ann) == 0 {
		return fmt.Errorf("üres jelentés")
	}
	seen := map[cards.Suit]bool{}
	anns := make([]Announcement, 0, len(a.Ann))
	for _, x := range a.Ann {
		s := x.Suit
		if s > cards.Zold || seen[s] {
			return fmt.Errorf("hibás bemondás")
		}
		seen[s] = true
		if r.bid.Has(Szaz40) && s != ps.Trump {
			return fmt.Errorf("40-100-nál csak aduból lehet jelenteni")
		}
		k, f := cards.New(s, cards.Kiraly), cards.New(s, cards.Felso)
		if ps.Played.Has(k) || ps.Played.Has(f) {
			return fmt.Errorf("a %v király-felső egyik lapja már ki lett játszva", s)
		}
		anns = append(anns, Announcement{Seat: a.Seat, Suit: s})
	}
	if (r.bid.Has(Szaz40) || r.bid.Has(Szaz20)) && len(anns) > 1 {
		return fmt.Errorf("40-100/20-100-nál csak egy jelentés tehető")
	}
	r.announced[a.Seat] = true
	r.ann = append(r.ann, anns...)
	r.emit(Event{Kind: EvAnnounce, Seat: a.Seat, Ann: anns})
	return nil
}

func (r *replay) play(a Event) error {
	ps := r.ps
	if ps == nil || ps.Done() {
		return fmt.Errorf("most nem lehet lapot játszani")
	}
	if a.Seat != ps.Turn {
		return fmt.Errorf("a(z) %d. játékos következik, nem a(z) %d.", ps.Turn, a.Seat)
	}
	c := a.Card
	if c > 31 || ps.Played.Has(c) {
		return fmt.Errorf("érvénytelen vagy már kijátszott lap: %d", c)
	}
	if r.visible[a.Seat] {
		// Open hand: the card can be checked against the rules.
		h := r.revealed[a.Seat] &^ ps.Played
		if !ps.LegalFor(h).Has(c) {
			return fmt.Errorf("szabálytalan lap: %v (szabályos: %v)", c, ps.LegalFor(h))
		}
	}
	trickBefore, leader := ps.TrickNo, ps.Leader
	ps.Play(c)
	r.emit(Event{Kind: EvPlay, Seat: a.Seat, Card: c})
	if ps.TrickNo != trickBefore {
		r.emit(Event{Kind: EvTrick, Seat: ps.Leader, Target: leader})
		if trickBefore == 0 && r.bid.Open {
			r.pendingReveal = true
		}
	}
	return nil
}

// KindName is the stable API name of an event kind.
func KindName(k EventKind) string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}
	return "unknown"
}

// KindByName is the inverse of KindName.
func KindByName(name string) (EventKind, bool) {
	for i, n := range kindNames {
		if n == name {
			return EventKind(i), true
		}
	}
	return 0, false
}

var kindNames = [...]string{
	EvDeal: "deal", EvBid: "bid", EvPass: "pass", EvSelfRob: "self_rob", EvTrump: "trump",
	EvGiveUp: "give_up", EvAnnounce: "announce", EvKontra: "kontra", EvRekontra: "rekontra",
	EvPlay: "play", EvTrick: "trick", EvReveal: "reveal", EvResult: "result",
}
