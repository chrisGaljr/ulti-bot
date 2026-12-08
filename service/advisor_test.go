package service

import (
	"errors"
	"testing"

	"ulti/cards"
)

func TestRegistry(t *testing.T) {
	want := []string{"take_talon", "bid", "trump", "give_up", "announce", "kontra", "rekontra", "play"}
	got := Decisions()
	if len(got) != len(want) {
		t.Fatalf("decisions %v, want %v", got, want)
	}
	seen := map[string]bool{}
	for i, n := range got {
		if n != want[i] || seen[n] {
			t.Errorf("decision %d: %q (duplicate %v)", i, n, seen[n])
		}
		seen[n] = true
		if _, ok := lookup(n); !ok {
			t.Errorf("%q not found", n)
		}
	}
}

func TestAdviseDomain(t *testing.T) {
	seed := int64(1)
	opts := BotOptions{Seed: &seed, Fast: true}
	// Seat 1 bids first (dealer 0) with 12 cards.
	s := Situation{Decision: "bid", Seat: 1, Dealer: 0}
	for _, c := range []cards.Card{0, 1, 2, 3, 7, 15, 14, 13, 23, 22, 31, 30} {
		s.Private.Hand = s.Private.Hand.Add(c)
	}
	a, err := Advise(s, opts)
	if err != nil {
		t.Fatal(err)
	}
	if a.Bid == nil || len(a.Discard) != 2 || a.Text == "" || a.Decision != "bid" || a.Seed != 1 {
		t.Errorf("bad answer: %+v", a)
	}

	s.Decision = "dance"
	var in *InputError
	if _, err := Advise(s, opts); !errors.As(err, &in) {
		t.Errorf("unknown decision: %v", err)
	}
}
