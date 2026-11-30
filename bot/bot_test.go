package bot

import (
	"math/rand"
	"testing"

	"ulti/cards"
	"ulti/game"
)

// checker wraps a bot and, at every card decision, verifies that the
// sampled worlds are consistent with the true (hidden) hands' constraints:
// right sizes, no overlap, no seen card, and the true hands satisfy the
// inferred "cannot hold" constraints.
type checker struct {
	*Bot
	t    *testing.T
	deal *game.Deal
}

func (c *checker) PlayCard(v *game.View) cards.Card {
	k := infer(v)
	for s := 0; s < 3; s++ {
		if c.deal.PS.Hands[s]&k.cannot[s] != 0 {
			c.t.Fatalf("inference wrong: seat %d holds %v but inferred cannot %v", s, c.deal.PS.Hands[s], k.cannot[s])
		}
	}
	for i := 0; i < 5; i++ {
		hands, talon := sampleWorld(&k, v, c.rng)
		var all cards.Hand
		for s := 0; s < 3; s++ {
			if hands[s].Count() != c.deal.PS.Hands[s].Count() {
				c.t.Fatalf("seat %d sampled %d cards, has %d", s, hands[s].Count(), c.deal.PS.Hands[s].Count())
			}
			if all&hands[s] != 0 {
				c.t.Fatal("overlapping sampled hands")
			}
			all |= hands[s]
		}
		if all&talon != 0 || talon.Count() != 2 || (all|talon)&v.Play.Played != 0 {
			c.t.Fatal("bad talon / played card in sample")
		}
		if hands[v.Seat] != v.Hand {
			c.t.Fatal("own hand changed in sample")
		}
	}
	return c.Bot.PlayCard(v)
}

func TestBotsPlayFullDeals(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	for i := 0; i < 30; i++ {
		d := &game.Deal{Dealer: i % 3}
		for s := 0; s < 3; s++ {
			d.Players[s] = &checker{Bot: New("b", int64(i*3+s), FastConfig), t: t, deal: d}
		}
		res, err := d.Run(rng)
		if err != nil {
			t.Fatalf("deal %d: %v", i, err)
		}
		if res.Delta[0]+res.Delta[1]+res.Delta[2] != 0 {
			t.Fatalf("not zero-sum")
		}
	}
}

func TestDiscardKeepsPoints(t *testing.T) {
	// For a parti, the bot should not put an ász or tízes into the talon
	// when it has worthless cards to discard.
	h := cards.HandOf(
		cards.New(cards.Makk, cards.Asz), cards.New(cards.Makk, cards.Tizes), cards.New(cards.Makk, cards.Kiraly),
		cards.New(cards.Makk, cards.Hetes), cards.New(cards.Piros, cards.Asz), cards.New(cards.Piros, cards.Tizes),
		cards.New(cards.Tok, cards.Asz), cards.New(cards.Tok, cards.Nyolcas), cards.New(cards.Zold, cards.Kilences),
		cards.New(cards.Zold, cards.Hetes), cards.New(cards.Zold, cards.Tizes), cards.New(cards.Tok, cards.Tizes))
	d := chooseDiscard(h, game.BidByID(1), cards.Makk)
	for _, c := range d {
		if c.Points() > 0 {
			t.Errorf("discarded a point card %v", c)
		}
	}
	// For an ulti the trump 7 must stay.
	d = chooseDiscard(h, game.BidByID(5), cards.Makk)
	for _, c := range d {
		if c == cards.New(cards.Makk, cards.Hetes) {
			t.Error("discarded the ulti seven")
		}
	}
}
