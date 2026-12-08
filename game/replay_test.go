package game

import (
	"math/rand"
	"reflect"
	"testing"

	"ulti/cards"
)

// checker wraps a player and, at every decision, rebuilds the view from the
// public history plus the seat's private cards. It must be identical to the
// view the engine handed out.
type checker struct {
	randomPlayer
	t     *testing.T
	calls *int
}

func (c *checker) check(v *View) *Rebuilt {
	c.t.Helper()
	*c.calls++
	got, err := Rebuild(v.Seat, v.Dealer, Private{Hand: v.Hand, Talon: v.Talon, MyDiscard: v.MyDiscard}, v.Events)
	if err != nil {
		c.t.Fatalf("rebuild failed: %v", err)
	}
	if !reflect.DeepEqual(got.View, v) {
		c.t.Fatalf("rebuilt view differs\n got: %+v\nwant: %+v", got.View, v)
	}
	return got
}

func (c *checker) TakeTalon(v *View) bool {
	if got := c.check(v); got.Next != v.Seat || got.MustBid {
		c.t.Fatalf("talon offered to seat %d, rebuilt next %d (must bid %v)", v.Seat, got.Next, got.MustBid)
	}
	return c.randomPlayer.TakeTalon(v)
}
func (c *checker) ChooseBid(v *View) ([2]cards.Card, *Bid) {
	got := c.check(v)
	if got.Next != v.Seat {
		c.t.Fatalf("bid by seat %d, rebuilt next %d", v.Seat, got.Next)
	}
	return c.randomPlayer.ChooseBid(v)
}
func (c *checker) ChooseTrump(v *View) cards.Suit {
	c.check(v)
	return c.randomPlayer.ChooseTrump(v)
}
func (c *checker) GiveUp(v *View) bool           { c.check(v); return c.randomPlayer.GiveUp(v) }
func (c *checker) Announce(v *View) []cards.Suit { c.check(v); return c.randomPlayer.Announce(v) }
func (c *checker) Kontra(v *View) []Component    { c.check(v); return c.randomPlayer.Kontra(v) }
func (c *checker) PlayCard(v *View) cards.Card {
	if got := c.check(v); got.Next != v.Seat {
		c.t.Fatalf("card by seat %d, rebuilt next %d", v.Seat, got.Next)
	}
	return c.randomPlayer.PlayCard(v)
}
func (c *checker) Rekontra(v *View, d int) []Component {
	c.check(v)
	return c.randomPlayer.Rekontra(v, d)
}

func TestRebuildMatchesEngine(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	calls := 0
	open := 0
	for i := 0; i < 5000; i++ {
		var ps [3]Player
		for s := range ps {
			ps[s] = &checker{randomPlayer: randomPlayer{rng: rand.New(rand.NewSource(int64(i*3 + s)))}, t: t, calls: &calls}
		}
		d := &Deal{Players: ps, Dealer: i % 3}
		if _, err := d.Run(rng); err != nil {
			t.Fatalf("deal %d: %v", i, err)
		}
		if d.Bid.Open {
			open++
		}
	}
	if open == 0 {
		t.Error("no terített deal exercised")
	}
	t.Logf("%d decisions checked", calls)
}

func TestRebuildRejects(t *testing.T) {
	bid := BidByID(1)
	cases := map[string][]Event{
		"lower bid":      {{Kind: EvBid, Seat: 1, Bid: BidByID(5)}, {Kind: EvBid, Seat: 2, Bid: bid}},
		"pass first":     {{Kind: EvPass, Seat: 1}},
		"wrong trump":    {{Kind: EvBid, Seat: 1, Bid: bid}, {Kind: EvTrump, Seat: 1, Suit: cards.NoSuit}},
		"trump by other": {{Kind: EvBid, Seat: 1, Bid: bid}, {Kind: EvTrump, Seat: 2, Suit: cards.Makk}},
		"wrong turn": {{Kind: EvBid, Seat: 1, Bid: bid}, {Kind: EvTrump, Seat: 1, Suit: cards.Makk},
			{Kind: EvPlay, Seat: 2, Card: 3}},
		"card twice": {{Kind: EvBid, Seat: 1, Bid: bid}, {Kind: EvTrump, Seat: 1, Suit: cards.Makk},
			{Kind: EvPlay, Seat: 1, Card: 3}, {Kind: EvPlay, Seat: 2, Card: 3}},
		"kontra by bidder": {{Kind: EvBid, Seat: 1, Bid: bid}, {Kind: EvTrump, Seat: 1, Suit: cards.Makk},
			{Kind: EvKontra, Seat: 1, Comps: []Component{Parti}}},
		"after give up": {{Kind: EvBid, Seat: 1, Bid: bid}, {Kind: EvTrump, Seat: 1, Suit: cards.Makk},
			{Kind: EvGiveUp, Seat: 1}},
	}
	for name, evs := range cases {
		if _, err := Rebuild(0, 0, Private{}, evs); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
