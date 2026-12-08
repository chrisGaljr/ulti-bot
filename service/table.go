package service

import (
	"errors"
	"fmt"

	"ulti/game"
)

// table is the rebuilt deal as seen by the deciding seat, with the rule
// checks the deciders share.
type table struct {
	st   *game.Rebuilt
	v    *game.View
	ps   *game.PlayState // nil during the auction
	seat int
	s    Situation
}

func newTable(st *game.Rebuilt, s Situation) *table {
	return &table{st: st, v: st.View, ps: st.View.Play, seat: s.Seat, s: s}
}

func (t *table) needHand(n int) error {
	if c := t.v.Hand.Count(); c != n {
		return fmt.Errorf("ehhez a döntéshez %d lap kell a kézben, nem %d", n, c)
	}
	return nil
}

func (t *table) needTalon() error {
	if t.v.Talon.Count() != 2 {
		return errors.New("a licit birtokosának meg kell adni a 2 talonlapot (talon)")
	}
	return nil
}

// inAuction: the auction is running and the seat is to act.
func (t *table) inAuction() error {
	if t.ps != nil {
		return errors.New("a licit már véget ért")
	}
	if t.st.Next != t.seat {
		return fmt.Errorf("a licitben a(z) %d. játékos következik", t.st.Next)
	}
	return nil
}

// inPlay: the trump is chosen and the card play has started.
func (t *table) inPlay() error {
	if t.ps == nil {
		return errors.New("a lejátszás még nem kezdődött (hiányzik a trump esemény)")
	}
	return nil
}

// playHand checks the seat's hand during play: 10 cards minus the tricks
// played, minus a card already put on the current trick; the bidder must
// also give the talon.
func (t *table) playHand() error {
	n := 10 - t.ps.TrickNo
	for i := 0; i < t.ps.TrickN; i++ {
		if t.ps.SeatOfTrickCard(i) == t.seat {
			n--
		}
	}
	if err := t.needHand(n); err != nil {
		return err
	}
	if t.seat == t.ps.Bidder {
		return t.needTalon()
	}
	return nil
}
