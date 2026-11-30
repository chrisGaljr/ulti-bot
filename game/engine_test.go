package game

import (
	"math/rand"
	"testing"

	"ulti/cards"
)

// randomPlayer makes random but legal decisions, to exercise every engine path.
type randomPlayer struct{ rng *rand.Rand }

func (r *randomPlayer) Name() string         { return "random" }
func (r *randomPlayer) Notify(Event)         {}
func (r *randomPlayer) TakeTalon(*View) bool { return r.rng.Intn(3) == 0 }

func (r *randomPlayer) ChooseBid(v *View) ([2]cards.Card, *Bid) {
	for try := 0; ; try++ {
		if try > 10000 {
			panic("random player found no legal bid")
		}
		cs := v.Hand.Cards()
		r.rng.Shuffle(len(cs), func(i, j int) { cs[i], cs[j] = cs[j], cs[i] })
		disc := [2]cards.Card{cs[0], cs[1]}
		rest := v.Hand.Remove(cs[0]).Remove(cs[1])
		var legal []*Bid
		for _, b := range Bids {
			if b.Beats(v.Bid) && ValidBidForHand(b, rest) && len(TrumpOptions(b, rest)) > 0 {
				legal = append(legal, b)
			}
		}
		if len(legal) > 0 {
			// Favour low bids so auctions run longer.
			return disc, legal[r.rng.Intn(1+r.rng.Intn(len(legal)))]
		}
	}
}

func (r *randomPlayer) ChooseTrump(v *View) cards.Suit {
	o := TrumpOptions(v.Bid, v.Hand)
	return o[r.rng.Intn(len(o))]
}
func (r *randomPlayer) GiveUp(*View) bool { return r.rng.Intn(20) == 0 }
func (r *randomPlayer) Announce(v *View) []cards.Suit {
	var out []cards.Suit
	for _, s := range cards.Suits {
		if v.Hand.Has(cards.New(s, cards.Kiraly)) && v.Hand.Has(cards.New(s, cards.Felso)) {
			if v.Bid.Has(Szaz40) && s != v.Play.Trump {
				continue
			}
			if (v.Bid.Has(Szaz40) || v.Bid.Has(Szaz20)) && len(out) == 1 {
				continue
			}
			out = append(out, s)
		}
	}
	return out
}
func (r *randomPlayer) Kontra(v *View) []Component {
	var out []Component
	for _, p := range v.Bid.Parts {
		if r.rng.Intn(3) == 0 {
			out = append(out, p.Comp)
		}
	}
	return out
}
func (r *randomPlayer) Rekontra(v *View, d int) []Component {
	var out []Component
	for _, p := range v.Bid.Parts {
		if v.Kontra[d][p.Comp] == 2 && r.rng.Intn(2) == 0 {
			out = append(out, p.Comp)
		}
	}
	return out
}
func (r *randomPlayer) PlayCard(v *View) cards.Card {
	if v.Play.Hands[v.Seat] != v.Hand {
		panic("view hand mismatch")
	}
	for s := 0; s < 3; s++ {
		if s != v.Seat && !v.Visible[s] && v.Play.Hands[s] != 0 {
			panic("hidden hand leaked into the view")
		}
	}
	return v.Play.Legal().Random(r.rng)
}

func TestEngineFuzz(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	seen := map[int]bool{}
	selfRob, giveUp, rekontra := 0, 0, 0
	for i := 0; i < 20000; i++ {
		var ps [3]Player
		for s := range ps {
			ps[s] = &randomPlayer{rng: rand.New(rand.NewSource(int64(i*3 + s)))}
		}
		d := &Deal{Players: ps, Dealer: i % 3}
		d.Log = func(e Event) {
			switch e.Kind {
			case EvSelfRob:
				selfRob++
			case EvRekontra:
				rekontra++
			}
		}
		res, err := d.Run(rng)
		if err != nil {
			t.Fatalf("deal %d: %v", i, err)
		}
		seen[d.Bid.ID] = true
		if res.Delta[0]+res.Delta[1]+res.Delta[2] != 0 {
			t.Fatalf("deal %d not zero-sum: %v", i, res.Delta)
		}
		if res.GaveUp {
			giveUp++
			continue
		}
		var all cards.Hand
		tricks := 0
		for s := 0; s < 3; s++ {
			all |= d.PS.Taken[s]
			tricks += d.PS.Tricks[s]
		}
		if all|d.Talon != cards.FullDeck || tricks != 10 || d.Talon.Count() != 2 {
			t.Fatalf("deal %d: cards not accounted for", i)
		}
		if res.BidderPoints+res.DefenderPoints < 90 {
			t.Fatalf("deal %d: points %d+%d", i, res.BidderPoints, res.DefenderPoints)
		}
	}
	if len(seen) != len(Bids) {
		t.Errorf("only %d of %d bids were played", len(seen), len(Bids))
	}
	if selfRob == 0 || giveUp == 0 || rekontra == 0 {
		t.Errorf("paths not exercised: önrablás %d, feladás %d, rekontra %d", selfRob, giveUp, rekontra)
	}
}

// A cheating player that plays an illegal card must be caught.
type cheater struct{ randomPlayer }

func (c *cheater) PlayCard(v *View) cards.Card {
	illegal := v.Hand &^ v.Play.Legal()
	if illegal != 0 {
		return illegal.Cards()[0]
	}
	return v.Play.Legal().Cards()[0]
}

func TestIllegalCardRejected(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	caught := false
	for i := 0; i < 200 && !caught; i++ {
		var ps [3]Player
		for s := range ps {
			ps[s] = &cheater{randomPlayer{rng: rand.New(rand.NewSource(int64(i*3 + s)))}}
		}
		d := &Deal{Players: ps, Dealer: 0}
		if _, err := d.Run(rng); err != nil {
			if _, ok := err.(*RuleError); ok {
				caught = true
			}
		}
	}
	if !caught {
		t.Error("illegal card was never rejected")
	}
}
