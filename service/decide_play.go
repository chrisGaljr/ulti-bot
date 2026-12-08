package service

import (
	"errors"
	"fmt"
	"strings"

	"ulti/cards"
	"ulti/game"
)

// giveUp: the bidder may abandon before the first card.
type giveUp struct{}

func (giveUp) name() string { return "give_up" }

func (giveUp) check(t *table) error {
	if err := t.inPlay(); err != nil {
		return err
	}
	if t.seat != t.ps.Bidder || t.ps.Played != 0 || t.st.Announced[t.seat] {
		return errors.New("feladni csak a felvevő tud, az első lap és a jelentés előtt")
	}
	return t.playHand()
}

func (giveUp) decide(p game.Player, v *game.View, _ Situation) Answer {
	g := p.GiveUp(v)
	return Answer{GiveUp: &g}
}

func (giveUp) describe(a Answer) string {
	if *a.GiveUp {
		return "Feladja a játékot"
	}
	return "Nem adja fel"
}

// announce: 20/40 announcements before the seat's first card.
type announce struct{}

func (announce) name() string { return "announce" }

func (announce) check(t *table) error {
	if err := t.inPlay(); err != nil {
		return err
	}
	if t.ps.TrickNo != 0 || t.ps.Turn != t.seat || t.st.Announced[t.seat] {
		return errors.New("jelenteni az első saját lap előtt lehet")
	}
	if !game.AnnouncementsAllowed(t.v.Bid, t.ps.Bidder, t.seat) {
		return errors.New("ebben a játékban ez a játékos nem jelenthet")
	}
	return t.playHand()
}

func (announce) decide(p game.Player, v *game.View, _ Situation) Answer {
	return Answer{Suits: append([]cards.Suit{}, p.Announce(v)...)}
}

func (announce) describe(a Answer) string {
	if len(a.Suits) == 0 {
		return "Nincs bemondás"
	}
	names := make([]string, len(a.Suits))
	for i, s := range a.Suits {
		names[i] = s.String()
	}
	return "Bemondja: " + strings.Join(names, ", ") + " király-felső"
}

// kontra: a defender doubles components before its first card.
type kontra struct{}

func (kontra) name() string { return "kontra" }

func (kontra) check(t *table) error {
	if err := t.inPlay(); err != nil {
		return err
	}
	if t.seat == t.ps.Bidder || t.ps.TrickNo != 0 || t.ps.Turn != t.seat {
		return errors.New("kontrát a védő mond, az első saját lapja előtt")
	}
	return t.playHand()
}

func (kontra) decide(p game.Player, v *game.View, _ Situation) Answer {
	return Answer{Comps: append([]game.Component{}, p.Kontra(v)...)}
}

func (kontra) describe(a Answer) string { return compsText("Kontra", a.Comps) }

// rekontra: the bidder redoubles kontra'd components against a defender.
type rekontra struct{}

func (rekontra) name() string { return "rekontra" }

func (rekontra) check(t *table) error {
	if err := t.inPlay(); err != nil {
		return err
	}
	if t.seat != t.ps.Bidder || t.ps.TrickNo != 1 || t.ps.TrickN != 0 {
		return errors.New("rekontrát a felvevő mond, az első ütés három lapja után")
	}
	def := t.s.Defender
	if def == nil {
		return InputErrorf("rekontra needs the defender it is against (defender)")
	}
	targets := game.RekontraTargets(t.v.Bid, t.ps.Bidder)
	ok := false
	for _, d := range targets {
		ok = ok || d == *def
	}
	if !ok {
		return fmt.Errorf("rekontra ebben a játékban csak ezek ellen kérdezhető: %v", targets)
	}
	kontrad := false
	for _, p := range t.v.Bid.Parts {
		kontrad = kontrad || t.v.Kontra[*def][p.Comp] == 2
	}
	if !kontrad {
		return errors.New("nincs kontrázott vállalás, amit rekontrázni lehetne")
	}
	return t.playHand()
}

func (rekontra) decide(p game.Player, v *game.View, s Situation) Answer {
	return Answer{Comps: append([]game.Component{}, p.Rekontra(v, *s.Defender)...)}
}

func (rekontra) describe(a Answer) string { return compsText("Rekontra", a.Comps) }

func compsText(word string, cs []game.Component) string {
	if len(cs) == 0 {
		return "Nincs " + strings.ToLower(word)
	}
	names := make([]string, len(cs))
	for i, c := range cs {
		names[i] = c.String()
	}
	return word + ": " + strings.Join(names, ", ")
}

// playCard: the seat to move plays a card.
type playCard struct{}

func (playCard) name() string { return "play" }

func (playCard) check(t *table) error {
	if err := t.inPlay(); err != nil {
		return err
	}
	if t.ps.Turn != t.seat {
		return fmt.Errorf("a(z) %d. játékos következik", t.ps.Turn)
	}
	if err := t.playHand(); err != nil {
		return err
	}
	if t.ps.Legal().Empty() {
		return errors.New("nincs szabályos lap a kézben")
	}
	return nil
}

func (playCard) decide(p game.Player, v *game.View, _ Situation) Answer {
	c := p.PlayCard(v)
	return Answer{Card: &c}
}

func (playCard) describe(a Answer) string { return "Kijátssza: " + a.Card.String() }
