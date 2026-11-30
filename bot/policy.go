package bot

import (
	"math/rand"

	"ulti/cards"
	"ulti/game"
)

// The rollout policy is a fast, perfect-information heuristic used inside
// Monte Carlo simulations (each sampled world is fully known).

type mode int

const (
	modePoints mode = iota
	modeBetli
	modeDurch
)

func modeOf(b *game.Bid) mode {
	switch {
	case b.Has(game.Betli):
		return modeBetli
	case b.Has(game.Durchmars):
		return modeDurch
	}
	return modePoints
}

func same(a, b, bidder int) bool { return (a == bidder) == (b == bidder) }

// lowKey orders cards from "cheapest to give away" upwards.
func lowKey(ps *game.PlayState, c cards.Card) int {
	k := c.Points()*10 + c.Strength(ps.NoTrump())
	if !ps.NoTrump() && c.Suit() == ps.Trump {
		k += 60
	}
	return k
}

func pick(h cards.Hand, better func(a, b cards.Card) bool) cards.Card {
	var best cards.Card
	first := true
	for _, c := range h.Cards() {
		if first || better(c, best) {
			best, first = c, false
		}
	}
	return best
}

func lowest(ps *game.PlayState, h cards.Hand) cards.Card {
	return pick(h, func(a, b cards.Card) bool { return lowKey(ps, a) < lowKey(ps, b) })
}

func strongest(ps *game.PlayState, h cards.Hand) cards.Card {
	nt := ps.NoTrump()
	return pick(h, func(a, b cards.Card) bool {
		at := !nt && a.Suit() == ps.Trump
		bt := !nt && b.Suit() == ps.Trump
		if at != bt {
			return at
		}
		return a.Strength(nt) > b.Strength(nt)
	})
}

func weakest(ps *game.PlayState, h cards.Hand) cards.Card {
	nt := ps.NoTrump()
	return pick(h, func(a, b cards.Card) bool { return a.Strength(nt) < b.Strength(nt) })
}

// winners returns the cards of h that would currently win the trick.
func winners(ps *game.PlayState, h cards.Hand) cards.Hand {
	if ps.TrickN == 0 {
		return h
	}
	var out cards.Hand
	for _, c := range h.Cards() {
		t := *ps
		t.Trick[t.TrickN] = c
		t.TrickN++
		if t.WinningIndex() == t.TrickN-1 {
			out = out.Add(c)
		}
	}
	return out
}

// isMaster: no card of the same suit stronger than c is in any other hand.
func isMaster(ps *game.PlayState, seat int, c cards.Card) bool {
	nt := ps.NoTrump()
	for s := 0; s < 3; s++ {
		if s == seat {
			continue
		}
		for _, x := range ps.Hands[s].OfSuit(c.Suit()).Cards() {
			if x.Strength(nt) > c.Strength(nt) {
				return false
			}
		}
	}
	return true
}

// safeAfter: would card c (just added to the trick) still win after the
// remaining players respond with their best legal card?
func safeAfter(ps *game.PlayState, c cards.Card) bool {
	t := *ps
	t.Hands = ps.Hands
	t.Play(c)
	for t.TrickN != 0 && t.TrickN < 3 {
		seat := t.Turn
		if same(seat, ps.Turn, ps.Bidder) {
			t.Play(lowest(&t, t.Legal()))
			continue
		}
		w := winners(&t, t.Legal())
		if w != 0 {
			return false
		}
		t.Play(lowest(&t, t.Legal()))
	}
	return true
}

// RolloutMove chooses a card for the player to move.
func RolloutMove(ps *game.PlayState, rng *rand.Rand) cards.Card {
	legal := ps.Legal()
	if legal.Count() == 1 {
		return legal.Cards()[0]
	}
	switch modeOf(ps.Bid) {
	case modeBetli:
		return betliMove(ps, legal)
	case modeDurch:
		return durchMove(ps, legal)
	}
	return pointsMove(ps, legal, rng)
}

func pointsMove(ps *game.PlayState, legal cards.Hand, rng *rand.Rand) cards.Card {
	seat := ps.Turn
	bidder := ps.Bidder
	nt := ps.NoTrump()
	if ps.TrickN == 0 {
		opp := cards.Hand(0)
		for s := 0; s < 3; s++ {
			if !same(s, seat, bidder) {
				opp |= ps.Hands[s]
			}
		}
		if !nt {
			trumps := legal.OfSuit(ps.Trump)
			oppTrumps := opp.OfSuit(ps.Trump)
			if seat == bidder && trumps != 0 && oppTrumps != 0 {
				top := strongest(ps, trumps)
				if isMaster(ps, seat, top) {
					return top
				}
				if trumps.Count() >= 3 {
					return weakest(ps, trumps)
				}
			}
			if seat != bidder && ps.Bid.Has(game.Ulti) && trumps != 0 && ps.Hands[bidder].OfSuit(ps.Trump).Count() > 1 {
				return weakest(ps, trumps)
			}
		}
		// Masters in side suits, preferring ones with points.
		var masters cards.Hand
		for _, c := range legal.Cards() {
			if (nt || c.Suit() != ps.Trump) && isMaster(ps, seat, c) {
				masters = masters.Add(c)
			}
		}
		if masters != 0 {
			return pick(masters, func(a, b cards.Card) bool {
				if a.Points() != b.Points() {
					return a.Points() > b.Points()
				}
				return a.Strength(nt) > b.Strength(nt)
			})
		}
		// Otherwise a low card from the longest side suit.
		bestLen := -1
		var choice cards.Card
		for _, s := range cards.Suits {
			if !nt && s == ps.Trump {
				continue
			}
			h := legal.OfSuit(s)
			if h == 0 {
				continue
			}
			l := h.Count()*4 + rng.Intn(3)
			if l > bestLen {
				bestLen, choice = l, lowest(ps, h)
			}
		}
		if bestLen >= 0 {
			return choice
		}
		return lowest(ps, legal)
	}

	winSeat := ps.WinningSeat()
	last := ps.TrickN == 2
	teamWinning := same(winSeat, seat, bidder) && winSeat != seat
	w := winners(ps, legal)
	if teamWinning {
		partnerSafe := last
		if !last {
			nxt := (seat + 1) % 3
			partnerSafe = winners(ps, ps.LegalFor(ps.Hands[nxt])) == 0
		}
		nonWin := legal &^ w
		if partnerSafe {
			pool := nonWin
			if pool == 0 {
				pool = legal
			}
			return pick(pool, func(a, b cards.Card) bool {
				if a.Points() != b.Points() {
					return a.Points() > b.Points()
				}
				return lowKey(ps, a) < lowKey(ps, b)
			})
		}
		if nonWin != 0 {
			return lowest(ps, nonWin)
		}
		return lowest(ps, legal)
	}
	if w != 0 {
		if last {
			return lowest(ps, w)
		}
		var safe cards.Hand
		for _, c := range w.Cards() {
			if safeAfter(ps, c) {
				safe = safe.Add(c)
			}
		}
		if safe != 0 {
			return lowest(ps, safe)
		}
		nonWin := legal &^ w
		if nonWin != 0 {
			return lowest(ps, nonWin)
		}
		return lowest(ps, w)
	}
	return lowest(ps, legal)
}

func betliMove(ps *game.PlayState, legal cards.Hand) cards.Card {
	seat := ps.Turn
	bidder := ps.Bidder
	nt := true
	if seat == bidder {
		if ps.TrickN == 0 {
			// Safe lead: some opponent holds a higher card of that suit and must overtake.
			var safe cards.Hand
			for _, c := range legal.Cards() {
				for s := 0; s < 3; s++ {
					if s != seat && higherExists(ps.Hands[s], c, nt) {
						safe = safe.Add(c)
						break
					}
				}
			}
			if safe != 0 {
				return weakest(ps, safe)
			}
			return weakest(ps, legal)
		}
		w := winners(ps, legal)
		if nonWin := legal &^ w; nonWin != 0 {
			return strongest(ps, nonWin)
		}
		if ps.TrickN == 1 {
			nxt := (seat + 1) % 3
			var covered cards.Hand
			for _, c := range legal.Cards() {
				if higherExists(ps.Hands[nxt], c, nt) {
					covered = covered.Add(c)
				}
			}
			if covered != 0 {
				return strongest(ps, covered)
			}
		}
		return strongest(ps, legal)
	}
	// Defenders: look one trick ahead for a card that forces the bidder to win.
	var forcing cards.Hand
	for _, c := range legal.Cards() {
		t := *ps
		no := t.TrickNo
		t.Play(c)
		for t.TrickNo == no {
			tl := t.Legal()
			if tl.Count() == 1 {
				t.Play(tl.Cards()[0])
			} else if t.Turn == bidder {
				t.Play(betliMove(&t, tl))
			} else {
				t.Play(betliDefSimple(&t, tl))
			}
		}
		if t.Leader == bidder {
			forcing = forcing.Add(c)
		}
	}
	if forcing != 0 {
		return weakest(ps, forcing)
	}
	return betliDefSimple(ps, legal)
}

// betliDefSimple is the defenders' betli heuristic without lookahead.
func betliDefSimple(ps *game.PlayState, legal cards.Hand) cards.Card {
	bidder := ps.Bidder
	nt := true
	// Defenders try to force the bidder to take a trick.
	bh := ps.Hands[bidder]
	if ps.TrickN == 0 {
		var trap cards.Hand
		for _, c := range legal.Cards() {
			bs := bh.OfSuit(c.Suit())
			if bs != 0 && weakest(ps, bs).Strength(nt) > c.Strength(nt) {
				trap = trap.Add(c)
			}
		}
		if trap != 0 {
			return weakest(ps, trap)
		}
		var touch cards.Hand
		for _, c := range legal.Cards() {
			if bh.OfSuit(c.Suit()) != 0 {
				touch = touch.Add(c)
			}
		}
		if touch != 0 {
			return weakest(ps, touch)
		}
		return weakest(ps, legal)
	}
	bidderPlayed := false
	for i := 0; i < ps.TrickN; i++ {
		if ps.SeatOfTrickCard(i) == bidder {
			bidderPlayed = true
		}
	}
	if bidderPlayed {
		if ps.WinningSeat() == bidder {
			if nonWin := legal &^ winners(ps, legal); nonWin != 0 {
				return strongest(ps, nonWin)
			}
			return weakest(ps, legal)
		}
		return strongest(ps, legal) // trick already lost for the purpose; dump high cards
	}
	return weakest(ps, legal)
}

func higherExists(h cards.Hand, c cards.Card, nt bool) bool {
	for _, x := range h.OfSuit(c.Suit()).Cards() {
		if x.Strength(nt) > c.Strength(nt) {
			return true
		}
	}
	return false
}

func durchMove(ps *game.PlayState, legal cards.Hand) cards.Card {
	seat := ps.Turn
	bidder := ps.Bidder
	nt := ps.NoTrump()
	if seat == bidder {
		if ps.TrickN == 0 {
			if !nt {
				trumps := legal.OfSuit(ps.Trump)
				opp := ps.Hands[(seat+1)%3] | ps.Hands[(seat+2)%3]
				if trumps != 0 && opp.OfSuit(ps.Trump) != 0 {
					return strongest(ps, trumps)
				}
			}
			for _, c := range legal.Sorted(nt) {
				if (nt || c.Suit() != ps.Trump) && isMaster(ps, seat, c) {
					return c
				}
			}
			return strongest(ps, legal)
		}
		if w := winners(ps, legal); w != 0 {
			return strongest(ps, w)
		}
		return lowest(ps, legal)
	}
	if ps.TrickN == 0 {
		for _, c := range legal.Sorted(nt) {
			if isMaster(ps, seat, c) {
				return c
			}
		}
		return weakest(ps, legal)
	}
	if ps.WinningSeat() != bidder {
		return lowest(ps, legal)
	}
	if w := winners(ps, legal); w != 0 {
		return strongest(ps, w)
	}
	return lowest(ps, legal)
}
