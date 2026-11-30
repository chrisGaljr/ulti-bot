package bot

import (
	"math"
	"math/rand"
	"path/filepath"
	"testing"

	"ulti/game"
)

// Losing because of the cards must not teach the bot much; losing because the
// estimate was wrong must.
func TestLuckIsNotPunished(t *testing.T) {
	bid := game.BidByID(5) // Ulti
	rng := rand.New(rand.NewSource(1))

	unlucky := NewModel()
	for i := 0; i < 200; i++ {
		// Good estimate (+4), cards vary a lot around it, play matches the cards.
		fair := 4 + 12*rng.NormFloat64()
		unlucky.Learn(&Review{Bid: bid, Expected: 4, Fair: fair, Actual: fair, LearnBid: true})
	}
	misjudged := NewModel()
	for i := 0; i < 200; i++ {
		// Same cards, but the real play is consistently 3 points worse.
		fair := 4 + 12*rng.NormFloat64()
		misjudged.Learn(&Review{Bid: bid, Expected: 4, Fair: fair, Actual: fair - 3, LearnBid: true})
	}
	cu, cm := unlucky.BidCorrection(bid), misjudged.BidCorrection(bid)
	if math.Abs(cu) > 1.5 {
		t.Errorf("luck alone moved the estimate by %.2f", cu)
	}
	if cm > -2 {
		t.Errorf("a consistent 3-point misjudgement was learned as only %.2f", cm)
	}
}

func TestProbCalibration(t *testing.T) {
	m := NewModel()
	bid := game.BidByID(1)
	for i := 0; i < 300; i++ {
		// The bot says 40%, on the real cards it is 60%, and play agrees.
		r := &Review{Bid: bid, Preds: []Prediction{{Role: RoleDefender, Comp: game.Parti, P: 0.4}}}
		r.PFair[game.Parti] = 0.6
		if i%5 < 3 {
			r.Outcome[game.Parti] = game.Won
		} else {
			r.Outcome[game.Parti] = game.Lost
		}
		m.Learn(r)
	}
	if got := m.adjustProb(RoleDefender, game.Parti, 0.4); got < 0.52 || got > 0.62 {
		t.Errorf("calibrated 0.4 → %.3f, want about 0.6", got)
	}
}

func TestModelRoundTripAndReview(t *testing.T) {
	m := NewModel()
	rng := rand.New(rand.NewSource(3))
	reviewed := 0
	for i := 0; i < 6; i++ {
		d := &game.Deal{Dealer: i % 3}
		var bots [3]*Bot
		for s := range bots {
			bots[s] = New("b", int64(10*i+s), FastConfig)
			bots[s].SetModel(m)
			d.Players[s] = bots[s]
		}
		if _, err := d.Run(rng); err != nil {
			t.Fatal(err)
		}
		var preds []Prediction
		for _, b := range bots {
			preds = append(preds, b.Predictions()...)
		}
		r, ok := ReviewDeal(d, preds, true, 16, rng)
		if !ok {
			continue
		}
		if math.IsNaN(r.Expected) || math.IsNaN(r.Fair) {
			t.Fatal("NaN in review")
		}
		_ = r.Verdict([3]string{"a", "b", "c"})
		m.Learn(r)
		reviewed++
	}
	path := filepath.Join(t.TempDir(), "m.json")
	if err := m.Save(path); err != nil {
		t.Fatal(err)
	}
	m2, err := LoadModel(path)
	if err != nil {
		t.Fatal(err)
	}
	if m2.Deals != reviewed {
		t.Fatalf("loaded %d deals, saved %d", m2.Deals, reviewed)
	}
	for _, id := range []int{1, 5, 11} {
		b := game.BidByID(id)
		if m.BidCorrection(b) != m2.BidCorrection(b) {
			t.Errorf("bid %d correction changed after reload", id)
		}
	}
}
