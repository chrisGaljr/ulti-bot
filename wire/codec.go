// Package wire is the JSON format shared by the HTTP API and the command
// line's `advise`: request and response types and their conversion to and
// from the domain types of package service. It contains no game logic.
//
// Cards, suits, components and bids are identified by numeric codes (see
// Meta); responses also carry the Hungarian names and texts.
package wire

import (
	"fmt"

	"ulti/cards"
	"ulti/game"
	"ulti/service"
)

var inputErr = service.InputErrorf

// CardJSON describes a card. ID is suit*8 + rank (0..31).
type CardJSON struct {
	ID   int    `json:"id"`
	Code string `json:"code"` // e.g. "P-Ász"
	Name string `json:"name"` // e.g. "Piros ász"
}

// SuitJSON describes a suit (0 Piros, 1 Makk, 2 Tök, 3 Zöld).
type SuitJSON struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// ComponentJSON describes a bid component (vállalás).
type ComponentJSON struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// PartJSON is a component of a bid with its value.
type PartJSON struct {
	Component ComponentJSON `json:"component"`
	Value     int           `json:"value"`
}

// BidJSON describes a row of the licittábla.
type BidJSON struct {
	ID      int        `json:"id"`
	Rank    int        `json:"rank"`
	Name    string     `json:"name"`
	Value   string     `json:"value"` // e.g. "4+1 = 5"
	Total   int        `json:"total"`
	Red     bool       `json:"red"`
	NoTrump bool       `json:"no_trump"`
	Open    bool       `json:"open"`
	Parts   []PartJSON `json:"parts"`
}

func cardJSON(c cards.Card) CardJSON {
	return CardJSON{ID: int(c), Code: c.Short(), Name: c.String()}
}

func cardsJSON(h cards.Hand) []CardJSON {
	out := []CardJSON{}
	for _, c := range h.Sorted(false) {
		out = append(out, cardJSON(c))
	}
	return out
}

func suitJSON(s cards.Suit) SuitJSON {
	if s == cards.NoSuit {
		return SuitJSON{ID: -1, Name: s.String()}
	}
	return SuitJSON{ID: int(s), Name: s.String()}
}

func compJSON(c game.Component) ComponentJSON {
	return ComponentJSON{ID: int(c), Name: c.String()}
}

func compsJSON(cs []game.Component) []ComponentJSON {
	out := []ComponentJSON{}
	for _, c := range cs {
		out = append(out, compJSON(c))
	}
	return out
}

func bidJSON(b *game.Bid) BidJSON {
	out := BidJSON{ID: b.ID, Rank: b.Rank, Name: b.Name, Value: b.ValueString(), Total: b.Total(),
		Red: b.Red, NoTrump: b.NoTrump, Open: b.Open}
	for _, p := range b.Parts {
		out.Parts = append(out.Parts, PartJSON{Component: compJSON(p.Comp), Value: p.Value})
	}
	return out
}

// ---------- decoding (input codes → game types) ----------

func parseCard(id int) (cards.Card, error) {
	if id < 0 || id > 31 {
		return 0, inputErr("invalid card id %d (valid: 0..31)", id)
	}
	return cards.Card(id), nil
}

func parseHand(ids []int, what string) (cards.Hand, error) {
	var h cards.Hand
	for _, id := range ids {
		c, err := parseCard(id)
		if err != nil {
			return 0, inputErr("%s: %v", what, err)
		}
		if h.Has(c) {
			return 0, inputErr("%s: duplicate card id %d", what, int(c))
		}
		h = h.Add(c)
	}
	return h, nil
}

func parseSuit(id int) (cards.Suit, error) {
	if id < 0 || id > 3 {
		return 0, inputErr("invalid suit id %d (valid: 0..3)", id)
	}
	return cards.Suit(id), nil
}

func parseComps(ids []int) ([]game.Component, error) {
	var out []game.Component
	for _, id := range ids {
		if id < 0 || id >= int(game.NumComponents) {
			return nil, inputErr("invalid component id %d (valid: 0..%d)", id, game.NumComponents-1)
		}
		out = append(out, game.Component(id))
	}
	return out, nil
}

// EventJSON is one public event of the deal, in the order they happened.
// Which fields are used depends on Kind:
//
//	bid       seat, bid (1..54)
//	pass      seat
//	self_rob  seat (önrablás: the holder picks up the talon again; a bid follows)
//	trump     seat, suit (omit or null in színtelen games)
//	give_up   seat
//	announce  seat, suits
//	kontra    seat, components (as applied)
//	rekontra  seat, target (defender seat), components
//	play      seat, card
//	reveal    hands (terített games: all three hands right after the first trick)
//
// deal, trick and result events are accepted and ignored (they are derived).
type EventJSON struct {
	Kind       string  `json:"kind"`
	Seat       int     `json:"seat"`
	Bid        int     `json:"bid,omitempty"`
	Card       *int    `json:"card,omitempty"`
	Suit       *int    `json:"suit,omitempty"`
	Suits      []int   `json:"suits,omitempty"`
	Components []int   `json:"components,omitempty"`
	Target     int     `json:"target,omitempty"`
	Hands      [][]int `json:"hands,omitempty"`
}

func (e EventJSON) toGame() (game.Event, error) {
	k, ok := game.KindByName(e.Kind)
	if !ok {
		return game.Event{}, inputErr("unknown event kind %q", e.Kind)
	}
	ev := game.Event{Kind: k, Seat: e.Seat, Target: e.Target}
	var err error
	switch k {
	case game.EvBid:
		if ev.Bid = game.BidByID(e.Bid); ev.Bid == nil {
			return ev, inputErr("invalid bid id %d (valid: 1..%d)", e.Bid, len(game.Bids))
		}
	case game.EvTrump:
		ev.Suit = cards.NoSuit
		if e.Suit != nil {
			if ev.Suit, err = parseSuit(*e.Suit); err != nil {
				return ev, err
			}
		}
	case game.EvAnnounce:
		for _, id := range e.Suits {
			s, err := parseSuit(id)
			if err != nil {
				return ev, err
			}
			ev.Ann = append(ev.Ann, game.Announcement{Seat: e.Seat, Suit: s})
		}
	case game.EvKontra, game.EvRekontra:
		if ev.Comps, err = parseComps(e.Components); err != nil {
			return ev, err
		}
	case game.EvPlay:
		if e.Card == nil {
			return ev, inputErr("play event without a card")
		}
		if ev.Card, err = parseCard(*e.Card); err != nil {
			return ev, err
		}
	case game.EvReveal:
		if len(e.Hands) != 3 {
			return ev, inputErr("reveal event needs exactly 3 hands")
		}
		for s := 0; s < 3; s++ {
			if ev.Hands[s], err = parseHand(e.Hands[s], fmt.Sprintf("hands[%d]", s)); err != nil {
				return ev, err
			}
		}
	}
	return ev, nil
}

// ---------- reference data ----------

// MetaJSON lists every code used by the API.
type MetaJSON struct {
	Cards      []CardJSON      `json:"cards"`
	Suits      []SuitJSON      `json:"suits"`
	Components []ComponentJSON `json:"components"`
	Bids       []BidJSON       `json:"bids"`
	Decisions  []string        `json:"decisions"`
	EventKinds []string        `json:"event_kinds"`
}

// Meta returns the reference data (cards, suits, components, bids).
func Meta() MetaJSON {
	m := MetaJSON{Decisions: service.Decisions()}
	for _, c := range cards.Deck() {
		m.Cards = append(m.Cards, cardJSON(c))
	}
	for _, s := range cards.Suits {
		m.Suits = append(m.Suits, suitJSON(s))
	}
	for c := game.Component(0); c < game.NumComponents; c++ {
		m.Components = append(m.Components, compJSON(c))
	}
	for _, b := range game.Bids {
		m.Bids = append(m.Bids, bidJSON(b))
	}
	for k := game.EvDeal; k <= game.EvResult; k++ {
		m.EventKinds = append(m.EventKinds, game.KindName(k))
	}
	return m
}
