package service

import (
	"errors"
	"fmt"

	"ulti/game"
)

// takeTalon: pass or pick up the talon (önrablás for the holder).
type takeTalon struct{}

func (takeTalon) name() string { return "take_talon" }

func (takeTalon) check(t *table) error {
	if err := t.inAuction(); err != nil {
		return err
	}
	if t.v.Bid == nil || t.st.MustBid {
		return errors.New("most licitálni kell, nem a talonról dönteni")
	}
	if err := t.needHand(10); err != nil {
		return err
	}
	h := t.v.Hand
	if t.v.Holder == t.seat {
		if err := t.needTalon(); err != nil {
			return err
		}
		h |= t.v.Talon
	}
	if !game.CanOutbid(t.v.Bid, h) {
		return errors.New("ezzel a kézzel nincs magasabb licit, a motor nem kérdezné meg")
	}
	return nil
}

func (takeTalon) decide(p game.Player, v *game.View, _ Situation) Answer {
	take := p.TakeTalon(v)
	return Answer{Take: &take, selfRob: v.Holder == v.Seat}
}

func (takeTalon) describe(a Answer) string {
	switch {
	case a.selfRob && *a.Take:
		return "Önrablás: újra felveszi a talont"
	case a.selfRob:
		return "Nem rabol, marad a licit"
	case *a.Take:
		return "Felveszi a talont"
	}
	return "Passz"
}

// chooseBid: with 12 cards, put down two and bid.
type chooseBid struct{}

func (chooseBid) name() string { return "bid" }

// adjust: the talon is already part of the 12-card hand.
func (chooseBid) adjust(s *Situation) { s.Private.Talon = 0 }

func (chooseBid) check(t *table) error {
	if err := t.inAuction(); err != nil {
		return err
	}
	if err := t.needHand(12); err != nil {
		return err
	}
	if !game.CanOutbid(t.v.Bid, t.v.Hand) {
		return errors.New("ezzel a kézzel nincs magasabb licit")
	}
	return nil
}

func (chooseBid) decide(p game.Player, v *game.View, _ Situation) Answer {
	disc, bid := p.ChooseBid(v)
	return Answer{Discard: disc[:], Bid: bid}
}

func (chooseBid) describe(a Answer) string {
	return fmt.Sprintf("Letesz: %s, %s; licitál: %s (%s)", a.Discard[0], a.Discard[1], a.Bid.Name, a.Bid.ValueString())
}

// chooseTrump: the bidder picks the trump after the auction.
type chooseTrump struct{}

func (chooseTrump) name() string { return "trump" }

func (chooseTrump) check(t *table) error {
	if t.ps != nil {
		return errors.New("az adu már ki van választva")
	}
	if t.v.Bid == nil || t.v.Holder != t.seat || t.st.Next != t.seat || t.st.MustBid {
		return errors.New("adut a licit végén a felvevő választ")
	}
	if err := t.needHand(10); err != nil {
		return err
	}
	if err := t.needTalon(); err != nil {
		return err
	}
	if len(game.TrumpOptions(t.v.Bid, t.v.Hand)) == 0 {
		return errors.New("ehhez a licithez nincs választható adu ezzel a kézzel")
	}
	return nil
}

func (chooseTrump) decide(p game.Player, v *game.View, _ Situation) Answer {
	s := p.ChooseTrump(v)
	return Answer{Suit: &s}
}

func (chooseTrump) describe(a Answer) string { return "Adu: " + a.Suit.String() }
