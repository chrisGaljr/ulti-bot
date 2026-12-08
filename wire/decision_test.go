package wire

import (
	"encoding/json"
	"errors"
	"math/rand"
	"reflect"
	"testing"

	"ulti/bot"
	"ulti/cards"
	"ulti/game"
	"ulti/service"
)

func ids(h cards.Hand) []int {
	out := []int{}
	for _, c := range h.Cards() {
		out = append(out, int(c))
	}
	return out
}

// eventsJSON converts the engine's public history to the wire format, the
// way a client keeping its own table would.
func eventsJSON(evs []game.Event) []EventJSON {
	out := []EventJSON{}
	for _, e := range evs {
		j := EventJSON{Kind: game.KindName(e.Kind), Seat: e.Seat, Target: e.Target}
		switch e.Kind {
		case game.EvBid:
			j.Bid = e.Bid.ID
		case game.EvTrump:
			if e.Suit != cards.NoSuit {
				s := int(e.Suit)
				j.Suit = &s
			}
		case game.EvAnnounce:
			for _, a := range e.Ann {
				j.Suits = append(j.Suits, int(a.Suit))
			}
		case game.EvKontra, game.EvRekontra:
			for _, c := range e.Comps {
				j.Components = append(j.Components, int(c))
			}
		case game.EvPlay:
			c := int(e.Card)
			j.Card = &c
		case game.EvReveal:
			for s := 0; s < 3; s++ {
				j.Hands = append(j.Hands, ids(e.Hands[s]))
			}
		}
		out = append(out, j)
	}
	return out
}

// remote is a seat whose every decision goes through Decide, with a JSON
// round trip of request and response, as an API client would see it.
type remote struct {
	t     *testing.T
	seed  int64
	calls map[string]int
}

func (r *remote) ask(decision string, v *game.View, defender *int) *DecisionResponse {
	r.t.Helper()
	r.seed++
	seed := r.seed
	req := DecisionRequest{Decision: decision, Seat: v.Seat, Dealer: v.Dealer, Hand: ids(v.Hand),
		Talon: ids(v.Talon), MyDiscard: ids(v.MyDiscard), Defender: defender,
		Events: eventsJSON(v.Events), Fast: true, Seed: &seed}
	raw, _ := json.Marshal(req)
	var back DecisionRequest
	if err := json.Unmarshal(raw, &back); err != nil {
		r.t.Fatal(err)
	}
	resp, err := Decide(back, nil)
	if err != nil {
		r.t.Fatalf("%s: %v\nrequest: %s", decision, err, raw)
	}
	raw, _ = json.Marshal(resp)
	var out DecisionResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		r.t.Fatal(err)
	}
	r.calls[decision]++
	return &out
}

func (r *remote) Name() string      { return "remote" }
func (r *remote) Notify(game.Event) {}
func (r *remote) TakeTalon(v *game.View) bool {
	return *r.ask("take_talon", v, nil).Take
}
func (r *remote) ChooseBid(v *game.View) ([2]cards.Card, *game.Bid) {
	a := r.ask("bid", v, nil)
	return [2]cards.Card{cards.Card(a.Discard[0].ID), cards.Card(a.Discard[1].ID)}, game.BidByID(a.Bid.ID)
}
func (r *remote) ChooseTrump(v *game.View) cards.Suit {
	a := r.ask("trump", v, nil)
	if a.Suit.ID < 0 {
		return cards.NoSuit
	}
	return cards.Suit(a.Suit.ID)
}
func (r *remote) GiveUp(v *game.View) bool { return *r.ask("give_up", v, nil).GiveUp }
func (r *remote) Announce(v *game.View) []cards.Suit {
	var out []cards.Suit
	for _, s := range *r.ask("announce", v, nil).Suits {
		out = append(out, cards.Suit(s.ID))
	}
	return out
}
func comps(a *DecisionResponse) []game.Component {
	var out []game.Component
	for _, c := range *a.Components {
		out = append(out, game.Component(c.ID))
	}
	return out
}
func (r *remote) Kontra(v *game.View) []game.Component { return comps(r.ask("kontra", v, nil)) }
func (r *remote) Rekontra(v *game.View, d int) []game.Component {
	return comps(r.ask("rekontra", v, &d))
}
func (r *remote) PlayCard(v *game.View) cards.Card {
	return cards.Card(r.ask("play", v, nil).Card.ID)
}

// Whole deals where one seat is played only through the stateless API:
// every answer must be accepted by the engine.
func TestDecideDrivesFullDeals(t *testing.T) {
	deals := 30
	if testing.Short() {
		deals = 6
	}
	rem := &remote{t: t, calls: map[string]int{}}
	for i := 0; i < deals; i++ {
		var ps [3]game.Player
		for s := 0; s < 3; s++ {
			ps[s] = bot.New("bot", int64(i*3+s), bot.FastConfig)
		}
		ps[i%3] = rem // rotate the remote seat through every position
		d := &game.Deal{Players: ps, Dealer: (i / 3) % 3}
		if _, err := d.Run(rand.New(rand.NewSource(int64(i)))); err != nil {
			t.Fatalf("deal %d: %v", i, err)
		}
	}
	for _, dec := range []string{"take_talon", "bid", "trump", "give_up", "announce", "kontra", "play"} {
		if rem.calls[dec] == 0 {
			t.Errorf("decision %q never exercised", dec)
		}
	}
	t.Logf("decisions: %v", rem.calls)
}

func TestDecideDeterministicWithSeed(t *testing.T) {
	seed := int64(42)
	// Seat 1 bids first (dealer 0) with 12 cards.
	req := DecisionRequest{Decision: "bid", Seat: 1, Dealer: 0, Seed: &seed, Fast: true,
		Hand: []int{0, 1, 2, 3, 7, 15, 14, 13, 23, 22, 31, 30}}
	a, err := Decide(req, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Decide(req, nil)
	if err != nil {
		t.Fatal(err)
	}
	a.ElapsedMS, b.ElapsedMS = 0, 0
	if !reflect.DeepEqual(a, b) {
		t.Errorf("same seed, different answers:\n%+v\n%+v", a, b)
	}
}

// Malformed requests are InputErrors (English, HTTP 400); well-formed
// requests describing a situation that breaks the rules are RuleErrors
// (Hungarian, HTTP 422).
func TestDecideRejectsBadInput(t *testing.T) {
	two, seven := 2, 7
	card := func(c int) *int { return &c }
	makk := 1
	bid1 := []EventJSON{{Kind: "bid", Seat: 1, Bid: 1}}
	// Seat 1 plays Parti in makk; seat 2 kontras; the first trick is complete.
	afterTrick1 := []EventJSON{{Kind: "bid", Seat: 1, Bid: 1}, {Kind: "pass", Seat: 2}, {Kind: "pass", Seat: 0},
		{Kind: "trump", Seat: 1, Suit: &makk}, {Kind: "play", Seat: 1, Card: card(15)},
		{Kind: "kontra", Seat: 2, Components: []int{0}}, {Kind: "play", Seat: 2, Card: card(8)},
		{Kind: "play", Seat: 0, Card: card(9)}}
	input := map[string]DecisionRequest{
		"unknown decision":      {Decision: "dance", Seat: 1},
		"bad card":              {Decision: "bid", Seat: 1, Hand: []int{40}},
		"duplicate card":        {Decision: "bid", Seat: 1, Hand: []int{3, 3}},
		"bad event kind":        {Decision: "take_talon", Seat: 2, Events: []EventJSON{{Kind: "jump"}}},
		"bad bid id":            {Decision: "take_talon", Seat: 2, Events: []EventJSON{{Kind: "bid", Seat: 1, Bid: 99}}},
		"seat out of range":     {Decision: "bid", Seat: 5},
		"event seat range":      {Decision: "take_talon", Seat: 2, Events: []EventJSON{{Kind: "bid", Seat: 4, Bid: 1}}},
		"defender out of range": {Decision: "rekontra", Seat: 1, Events: afterTrick1, Defender: &seven},
		"rekontra no defender":  {Decision: "rekontra", Seat: 1, Events: afterTrick1},
	}
	rule := map[string]DecisionRequest{
		"not first bidder": {Decision: "bid", Seat: 2, Hand: []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11}},
		"short hand":       {Decision: "bid", Seat: 1, Hand: []int{0, 1, 2}},
		"wrong turn":       {Decision: "take_talon", Seat: 0, Events: bid1, Hand: []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}},
		"play in auction":  {Decision: "play", Seat: 2, Events: bid1, Hand: []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}},
		"rekontra early":   {Decision: "rekontra", Seat: 1, Events: bid1, Defender: &two},
		"lower bid":        {Decision: "take_talon", Seat: 0, Events: []EventJSON{{Kind: "bid", Seat: 1, Bid: 5}, {Kind: "bid", Seat: 2, Bid: 1}}},
	}
	for name, req := range input {
		_, err := Decide(req, nil)
		var in *service.InputError
		if !errors.As(err, &in) {
			t.Errorf("%s: want InputError, got %T %v", name, err, err)
		}
	}
	for name, req := range rule {
		_, err := Decide(req, nil)
		var re *service.RuleError
		if !errors.As(err, &re) {
			t.Errorf("%s: want RuleError, got %T %v", name, err, err)
		}
	}
}
