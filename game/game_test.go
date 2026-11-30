package game

import (
	"math/rand"
	"testing"

	"ulti/cards"
)

func c(s cards.Suit, r cards.Rank) cards.Card { return cards.New(s, r) }

const (
	P = cards.Piros
	M = cards.Makk
	T = cards.Tok
	Z = cards.Zold
)

// ---------- bid table ----------

func TestBidTable(t *testing.T) {
	if len(Bids) != 54 {
		t.Fatalf("want 54 bids, got %d", len(Bids))
	}
	// Pont összesen column of the official table.
	totals := []int{1, 2, 4, 5, 5, 5, 6, 6, 8, 8, 8, 8, 9, 10, 10, 10, 10, 10, 12, 12, 12, 12, 12, 12, 14, 14, 16,
		16, 16, 16, 16, 16, 18, 18, 20, 20, 20, 20, 20, 24, 24, 24, 24, 24, 24, 28, 28, 32, 32, 32, 36, 40, 40, 48}
	for i, b := range Bids {
		if b.ID != i+1 {
			t.Errorf("bid %d has ID %d", i+1, b.ID)
		}
		if b.Total() != totals[i] {
			t.Errorf("%s: total %d, want %d", b.Name, b.Total(), totals[i])
		}
		if i > 0 && b.Rank < Bids[i-1].Rank {
			t.Errorf("%s: rangsor decreases", b.Name)
		}
	}
	cases := []struct {
		hi, lo int
		beats  bool
	}{
		{5, 4, true},    // ulti > 4 ász
		{4, 5, false},   // 4 ász < ulti
		{4, 3, true},    // 4 ász > 40-100
		{8, 7, false},   // színtelen durchmars == durchmars
		{7, 8, false},   //
		{11, 12, false}, // 20-100 == piros 40-100
		{29, 28, true},  // piros 40-100 + ulti > piros 40-100 + 4 ász (table note)
		{28, 29, false},
		{30, 29, false}, // same rangsor 23
		{10, 9, true},   // 40-100 ulti > 40-100 4 ász
		{6, 5, true},    // betli > ulti
		{54, 53, true},
	}
	for _, tc := range cases {
		if got := BidByID(tc.hi).Beats(BidByID(tc.lo)); got != tc.beats {
			t.Errorf("%s beats %s = %v, want %v", BidByID(tc.hi).Name, BidByID(tc.lo).Name, got, tc.beats)
		}
	}
	if BidByID(54).Total() != 48 {
		t.Error("largest bid must be worth 48")
	}
}

// ---------- dealing ----------

func TestDeal(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for dealer := 0; dealer < 3; dealer++ {
		h := DealCards(rng, dealer)
		first := (dealer + 1) % 3
		var all cards.Hand
		for s := 0; s < 3; s++ {
			want := 10
			if s == first {
				want = 12
			}
			if h[s].Count() != want {
				t.Errorf("seat %d got %d cards, want %d", s, h[s].Count(), want)
			}
			if all&h[s] != 0 {
				t.Error("overlapping hands")
			}
			all |= h[s]
		}
		if all != cards.FullDeck {
			t.Error("not all 32 cards dealt")
		}
	}
}

// ---------- play rules ----------

func state(bid int, trump cards.Suit, hands [3]cards.Hand) PlayState {
	return NewPlayState(BidByID(bid), 0, trump, hands)
}

func TestFollowAndOvertake(t *testing.T) {
	ps := state(1, M, [3]cards.Hand{
		cards.HandOf(c(Z, cards.Kiraly)),
		cards.HandOf(c(Z, cards.Hetes), c(Z, cards.Asz), c(Z, cards.Tizes), c(M, cards.Asz)),
		cards.HandOf(c(T, cards.Hetes)),
	})
	ps.Play(c(Z, cards.Kiraly))
	// Must follow zöld and overtake the király: 10 or ász (not the 7, not trump).
	if got, want := ps.Legal(), cards.HandOf(c(Z, cards.Asz), c(Z, cards.Tizes)); got != want {
		t.Errorf("legal %v, want %v", got, want)
	}
}

func TestMustTrumpAndOvertrump(t *testing.T) {
	ps := state(1, M, [3]cards.Hand{
		cards.HandOf(c(Z, cards.Kiraly)),
		cards.HandOf(c(M, cards.Felso), c(P, cards.Asz)),
		cards.HandOf(c(M, cards.Hetes), c(M, cards.Asz), c(P, cards.Hetes)),
	})
	ps.Play(c(Z, cards.Kiraly))
	// Void in zöld: must trump.
	if got := ps.Legal(); got != cards.HandOf(c(M, cards.Felso)) {
		t.Errorf("must trump, legal %v", got)
	}
	ps.Play(c(M, cards.Felso))
	// Void in zöld, trick trumped with felső: must overtrump with the ász.
	if got := ps.Legal(); got != cards.HandOf(c(M, cards.Asz)) {
		t.Errorf("must overtrump, legal %v", got)
	}
	ps.Play(c(M, cards.Asz))
	if ps.Leader != 2 || ps.Tricks[2] != 1 {
		t.Errorf("seat 2 should win the trick, leader %d", ps.Leader)
	}
}

func TestNoOvertakeWhenTrumped(t *testing.T) {
	ps := state(1, M, [3]cards.Hand{
		cards.HandOf(c(Z, cards.Kiraly)),
		cards.HandOf(c(M, cards.Hetes)),
		cards.HandOf(c(Z, cards.Hetes), c(Z, cards.Asz)),
	})
	ps.Play(c(Z, cards.Kiraly))
	ps.Play(c(M, cards.Hetes))
	// Trick is won by a trump: following zöld cannot win, any zöld is allowed.
	if got := ps.Legal(); got != cards.HandOf(c(Z, cards.Hetes), c(Z, cards.Asz)) {
		t.Errorf("legal %v", got)
	}
}

func TestNoTrumpOrder(t *testing.T) {
	// Betli: tízes is below alsó.
	ps := state(6, cards.NoSuit, [3]cards.Hand{
		cards.HandOf(c(Z, cards.Tizes)),
		cards.HandOf(c(Z, cards.Also), c(Z, cards.Kilences)),
		cards.HandOf(c(P, cards.Hetes)),
	})
	ps.Play(c(Z, cards.Tizes))
	if got := ps.Legal(); got != cards.HandOf(c(Z, cards.Also)) {
		t.Errorf("must overtake tízes with alsó in betli, legal %v", got)
	}
	ps.Play(c(Z, cards.Also))
	ps.Play(c(P, cards.Hetes)) // no trump in betli: anything
	if ps.Leader != 1 {
		t.Errorf("alsó should win, leader %d", ps.Leader)
	}
}

func TestUltiSevenRule(t *testing.T) {
	seven := c(M, cards.Hetes)
	// In an ulti game nobody may play the trump 7 while holding another trump.
	ps := state(5, M, [3]cards.Hand{
		cards.HandOf(seven, c(M, cards.Asz), c(Z, cards.Hetes)),
		cards.HandOf(c(M, cards.Nyolcas), c(M, cards.Kilences)), cards.HandOf(c(T, cards.Hetes)),
	})
	if ps.Legal().Has(seven) {
		t.Error("bidder may not lead the trump 7 while holding another trump")
	}
	// Defender with 7 + other trump, void in led suit.
	ps2 := state(5, Z, [3]cards.Hand{
		cards.HandOf(c(P, cards.Asz)),
		cards.HandOf(c(Z, cards.Hetes), c(Z, cards.Asz)), cards.HandOf(c(T, cards.Hetes)),
	})
	ps2.Play(c(P, cards.Asz))
	if got := ps2.Legal(); got != cards.HandOf(c(Z, cards.Asz)) {
		t.Errorf("defender must keep the trump 7, legal %v", got)
	}
	// Not an ulti game: the 7 is a normal card.
	ps3 := state(1, M, [3]cards.Hand{cards.HandOf(seven, c(M, cards.Asz)), 0, 0})
	if !ps3.Legal().Has(seven) {
		t.Error("trump 7 should be playable in a parti")
	}
	// Only trump left is the 7: allowed.
	ps4 := state(5, M, [3]cards.Hand{cards.HandOf(seven, c(Z, cards.Asz)), 0, 0})
	if !ps4.Legal().Has(seven) {
		t.Error("trump 7 is playable when no other trump is held")
	}
}

func TestValidBidForHand(t *testing.T) {
	h := cards.HandOf(c(Z, cards.Hetes))
	if !ValidBidForHand(BidByID(5), h) {
		t.Error("ulti with zöld 7 should be valid")
	}
	if ValidBidForHand(BidByID(15), h) {
		t.Error("piros ulti without piros 7 must be invalid")
	}
	if ValidBidForHand(BidByID(5), cards.HandOf(c(P, cards.Hetes))) {
		t.Error("plain ulti with only the piros 7 must be invalid")
	}
	if opts := TrumpOptions(BidByID(5), cards.HandOf(c(Z, cards.Hetes), c(M, cards.Asz))); len(opts) != 1 || opts[0] != Z {
		t.Errorf("ulti trump options %v", opts)
	}
}

// ---------- scoring ----------

// finished builds a finished PlayState with given taken cards / tricks.
func finished(bid int, trump cards.Suit, taken [3]cards.Hand, tricks [3]int, lastWinner int, last [3]cards.Card) *PlayState {
	ps := NewPlayState(BidByID(bid), 0, trump, [3]cards.Hand{})
	ps.Taken, ps.Tricks, ps.LastWinner, ps.LastCards, ps.TrickNo = taken, tricks, lastWinner, last, 10
	return &ps
}

func aces() cards.Hand {
	return cards.HandOf(c(P, cards.Asz), c(M, cards.Asz), c(T, cards.Asz), c(Z, cards.Asz))
}
func tens() cards.Hand {
	return cards.HandOf(c(P, cards.Tizes), c(M, cards.Tizes), c(T, cards.Tizes), c(Z, cards.Tizes))
}

var noLast = [3]cards.Card{c(T, cards.Kiraly), c(T, cards.Felso), c(T, cards.Also)}

func TestPartiWon(t *testing.T) {
	// Bidder: 3 aces + 2 tens + last trick = 60, defenders 30.
	b := cards.HandOf(c(P, cards.Asz), c(M, cards.Asz), c(T, cards.Asz), c(P, cards.Tizes), c(M, cards.Tizes))
	ps := finished(1, M, [3]cards.Hand{b, cards.HandOf(c(Z, cards.Asz), c(T, cards.Tizes)), cards.HandOf(c(Z, cards.Tizes))}, [3]int{6, 2, 2}, 0, noLast)
	r := Score(ps, nil, NewKontra(), 0)
	if r.BidderPoints != 60 || r.DefenderPoints != 30 {
		t.Errorf("points %d/%d", r.BidderPoints, r.DefenderPoints)
	}
	if r.Delta != [3]int{2, -1, -1} {
		t.Errorf("delta %v", r.Delta)
	}
}

func TestCsendes100(t *testing.T) {
	// Bidder takes 4 aces + 4 tens + last trick = 90, announces 20 => 110.
	// Bidder: 3 aces + 4 tens + last trick + 40 = 120; one defender takes the zöld ász.
	za := c(Z, cards.Asz)
	all := aces()&^cards.HandOf(za) | tens()
	mk := func(m int, bid int, trump cards.Suit) [3]int {
		ps := finished(bid, trump, [3]cards.Hand{all, cards.HandOf(za), 0}, [3]int{9, 1, 0}, 0, noLast)
		k := NewKontra()
		k[1][Parti], k[2][Parti] = m, m
		return Score(ps, []Announcement{{Seat: 0, Suit: trump}}, k, 0).Delta
	}
	if d := mk(1, 1, M); d != [3]int{4, -2, -2} {
		t.Errorf("csendes 100 no kontra: %v, want 2/defender", d)
	}
	if d := mk(2, 1, M); d != [3]int{8, -4, -4} {
		t.Errorf("csendes 100 kontra: %v, want 2+2=4/defender", d)
	}
	if d := mk(4, 1, M); d != [3]int{12, -6, -6} {
		t.Errorf("csendes 100 rekontra: %v, want 4+2=6/defender", d)
	}
	if d := mk(2, 2, P); d != [3]int{16, -8, -8} {
		t.Errorf("piros csendes 100 kontra: %v, want 4+4=8/defender", d)
	}
}

func TestDefendersCsendes100(t *testing.T) {
	// Defenders: 80 + last trick + a 20 = 110. Seat 1 also took all four aces silently.
	ps := finished(1, M, [3]cards.Hand{cards.HandOf(c(Z, cards.Hetes)), aces() | tens(), 0}, [3]int{1, 9, 0}, 1, noLast)
	r := Score(ps, []Announcement{{Seat: 1, Suit: T}}, NewKontra(), 0)
	if r.Delta != [3]int{-6, 4, 2} {
		t.Errorf("defenders' csendes 100: %v", r.Delta)
	}
}

func TestUltiScoring(t *testing.T) {
	seven := c(M, cards.Hetes)
	won := [3]cards.Card{seven, c(M, cards.Nyolcas), c(T, cards.Hetes)}
	// Ulti won, parti won.
	ps := finished(5, M, [3]cards.Hand{aces() | tens(), 0, 0}, [3]int{10, 0, 0}, 0, won)
	// ulti 4 + parti 1 + csendes 4 ász 2 per defender.
	if d := Score(ps, nil, NewKontra(), 0).Delta; d != [3]int{14, -7, -7} {
		t.Errorf("ulti won: %v", d)
	}
	// Ulti lost (7 captured), parti won: -(4+4) + 1 per defender.
	lost := [3]cards.Card{seven, c(M, cards.Asz), c(T, cards.Hetes)}
	ps = finished(5, M, [3]cards.Hand{aces() | tens(), cards.HandOf(seven), 0}, [3]int{9, 1, 0}, 1, lost)
	// -(4+4) + 1 + 2 (csendes 4 ász) = -5 per defender.
	if d := Score(ps, nil, NewKontra(), 0).Delta; d != [3]int{-10, 5, 5} {
		t.Errorf("ulti lost: %v", d)
	}
	// Kontra ulti, lost: -(8+4) + 1.
	k := NewKontra()
	k[1][Ulti], k[2][Ulti] = 2, 2
	if d := Score(ps, nil, k, 0).Delta; d != [3]int{-18, 9, 9} {
		t.Errorf("kontra ulti lost: %v", d)
	}
	// Piros ulti lost: -(8+8) + 2 per defender.
	pseven := c(P, cards.Hetes)
	ps = finished(15, P, [3]cards.Hand{aces() | tens(), cards.HandOf(pseven), 0}, [3]int{9, 1, 0}, 1,
		[3]cards.Card{pseven, c(P, cards.Asz), c(T, cards.Hetes)})
	// -(8+8) + 2 + 4 (piros csendes 4 ász) = -10 per defender.
	if d := Score(ps, nil, NewKontra(), 0).Delta; d != [3]int{-20, 10, 10} {
		t.Errorf("piros ulti lost: %v", d)
	}
}

func TestSilentUlti(t *testing.T) {
	seven := c(M, cards.Hetes)
	base := [3]cards.Hand{aces() | tens(), cards.HandOf(seven), 0}
	// Bidder wins last trick with trump 7 in a parti: +1 parti, +2 csendes ulti per defender.
	ps := finished(1, M, base, [3]int{9, 1, 0}, 0, [3]cards.Card{seven, c(T, cards.Hetes), c(T, cards.Nyolcas)})
	if d := Score(ps, nil, NewKontra(), 0).Delta; d != [3]int{10, -5, -5} { // parti 1 + ulti 2 + 4 ász 2
		t.Errorf("bidder silent ulti: %v", d)
	}
	// Bidder's 7 captured: parti +1, silent ulti -2, 4 ász +2 => +1.
	ps = finished(1, M, base, [3]int{9, 1, 0}, 1, [3]cards.Card{seven, c(M, cards.Asz), c(T, cards.Nyolcas)})
	if d := Score(ps, nil, NewKontra(), 0).Delta; d != [3]int{2, -1, -1} {
		t.Errorf("bidder lost silent ulti: %v", d)
	}
	// Defender wins with 7: both defenders +2.
	small := cards.HandOf(c(Z, cards.Asz))
	ps = finished(1, M, [3]cards.Hand{small, aces()&^small | tens(), 0}, [3]int{1, 9, 0}, 1,
		[3]cards.Card{c(T, cards.Kiraly), seven, c(T, cards.Felso)})
	r := Score(ps, nil, NewKontra(), 0)
	if r.Delta != [3]int{-6, 3, 3} { // parti lost -1, defenders' silent ulti -2 per defender
		t.Errorf("defender silent ulti: %v", r.Delta)
	}
	// Defender's 7 captured by the bidder: defenders pay 2 each.
	ps = finished(1, M, [3]cards.Hand{aces() | tens(), 0, 0}, [3]int{9, 1, 0}, 0,
		[3]cards.Card{c(M, cards.Nyolcas), seven, c(T, cards.Felso)})
	if d := Score(ps, nil, NewKontra(), 0).Delta; d != [3]int{10, -5, -5} { // parti 1 + 2 + 4 ász 2
		t.Errorf("defender lost silent ulti: %v", d)
	}
	// No silent ulti in durchmars.
	ps = finished(7, M, [3]cards.Hand{aces() | tens(), 0, 0}, [3]int{10, 0, 0}, 0, [3]cards.Card{seven, c(T, cards.Hetes), c(T, cards.Nyolcas)})
	if d := Score(ps, nil, NewKontra(), 0).Delta; d != [3]int{12, -6, -6} {
		t.Errorf("durchmars: %v", d)
	}
}

func TestSilent4Asz(t *testing.T) {
	// One defender takes all four aces: only he is paid 2 (agreed rule).
	ps := finished(3, M, [3]cards.Hand{tens(), aces(), 0}, [3]int{5, 5, 0}, 0, noLast)
	r := Score(ps, []Announcement{{Seat: 0, Suit: M}}, NewKontra(), 0)
	// 40-100: 40 + 40 + 10 = 90 < 100 => lost 4 per defender; plus silent 4 ász to seat 1.
	if r.Delta != [3]int{-10, 6, 4} {
		t.Errorf("defender silent 4 ász: %v", r.Delta)
	}
	// Bidder takes 4 aces silently in a parti.
	ps = finished(1, M, [3]cards.Hand{aces(), tens(), 0}, [3]int{5, 5, 0}, 0, noLast)
	r = Score(ps, nil, NewKontra(), 0)
	if r.Delta != [3]int{6, -3, -3} { // parti +1, csendes 4 ász +2
		t.Errorf("bidder silent 4 ász: %v", r.Delta)
	}
}

func TestAnnouncementNeedsTrick(t *testing.T) {
	// Defenders announce 40 but take no trick: it does not count.
	ps := finished(1, M, [3]cards.Hand{aces(), 0, 0}, [3]int{10, 0, 0}, 0, noLast)
	ann := []Announcement{{Seat: 1, Suit: M}}
	bp, dp := Points(ps, ann, tens())
	if bp != 50 || dp != 40 {
		t.Errorf("points %d/%d (talon counts for defenders, unearned 40 not)", bp, dp)
	}
}

func Test20_100(t *testing.T) {
	// 20-100 with the trump pair: still only 20 (agreed rule).
	all := aces() | tens()
	ps := finished(11, M, [3]cards.Hand{all &^ cards.HandOf(c(P, cards.Tizes)), cards.HandOf(c(P, cards.Tizes)), 0}, [3]int{9, 1, 0}, 0, noLast)
	r := Score(ps, []Announcement{{Seat: 0, Suit: M}}, NewKontra(), 0)
	if r.BidderPoints != 100 || r.Comp[Szaz20] != Won {
		t.Errorf("20-100: %d points, comp %d", r.BidderPoints, r.Comp[Szaz20])
	}
}

func TestBetliAndGiveUp(t *testing.T) {
	ps := finished(6, cards.NoSuit, [3]cards.Hand{0, aces(), tens()}, [3]int{0, 5, 5}, 1, noLast)
	k := NewKontra()
	k[2][Betli] = 2 // individual kontra in színtelen games
	if d := Score(ps, nil, k, 0).Delta; d != [3]int{15, -5, -10} {
		t.Errorf("betli with one kontra: %v", d)
	}
	if d := GiveUp(BidByID(5), 0).Delta; d != [3]int{-20, 10, 10} {
		t.Errorf("give up ulti: %v", d)
	}
}
