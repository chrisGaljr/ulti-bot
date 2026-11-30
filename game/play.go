package game

import "ulti/cards"

// PlayState is the compact card-play state (lejátszás). It is used by the
// engine and copied by bots for their simulations, so it has no pointers
// except the immutable Bid.
type PlayState struct {
	Bid     *Bid
	Bidder  int
	Trump   cards.Suit // cards.NoSuit in színtelen games
	Hands   [3]cards.Hand
	Leader  int // who leads the current trick
	Turn    int // who plays next
	TrickNo int // 0..9; 10 means finished
	Trick   [3]cards.Card
	TrickN  int // cards in the current trick
	Taken   [3]cards.Hand
	Tricks  [3]int
	Played  cards.Hand // every card already played (incl. current trick)

	// Last trick bookkeeping, for ulti and the last-trick 10 points.
	LastWinner int
	LastCards  [3]cards.Card // card each seat played in the final trick
}

// NewPlayState starts the play with the bidder leading.
func NewPlayState(bid *Bid, bidder int, trump cards.Suit, hands [3]cards.Hand) PlayState {
	return PlayState{Bid: bid, Bidder: bidder, Trump: trump, Hands: hands, Leader: bidder, Turn: bidder, LastWinner: -1}
}

// NoTrump reports a színtelen game.
func (ps *PlayState) NoTrump() bool { return ps.Trump == cards.NoSuit }

// Done reports whether all ten tricks are played.
func (ps *PlayState) Done() bool { return ps.TrickNo >= 10 }

// UltiRule: when ulti is bid, nobody may play the trump 7 while holding
// another trump (§4(D)(4), applied to everybody, only in ulti games).
func (ps *PlayState) UltiRule() bool { return ps.Bid.Has(Ulti) }

// TrumpSeven returns the trump 7 card (only meaningful in trump games).
func (ps *PlayState) TrumpSeven() cards.Card { return cards.New(ps.Trump, cards.Hetes) }

// beats reports whether card a beats card b, given led suit.
func (ps *PlayState) beats(a, b cards.Card, led cards.Suit) bool {
	nt := ps.NoTrump()
	if !nt {
		at, bt := a.Suit() == ps.Trump, b.Suit() == ps.Trump
		if at != bt {
			return at
		}
		if at {
			return a.Strength(false) > b.Strength(false)
		}
	}
	if a.Suit() != b.Suit() {
		return a.Suit() == led // b off-suit cannot win
	}
	return a.Strength(nt) > b.Strength(nt)
}

// WinningIndex returns the index (0..TrickN-1, in play order) of the card
// currently winning the trick.
func (ps *PlayState) WinningIndex() int {
	led := ps.Trick[0].Suit()
	w := 0
	for i := 1; i < ps.TrickN; i++ {
		if ps.beats(ps.Trick[i], ps.Trick[w], led) {
			w = i
		}
	}
	return w
}

// WinningSeat returns the seat currently winning the trick.
func (ps *PlayState) WinningSeat() int {
	return (ps.Leader + ps.WinningIndex()) % 3
}

// higherInSuit returns the cards of hand h in suit s stronger than c.
func higherInSuit(h cards.Hand, s cards.Suit, c cards.Card, nt bool) cards.Hand {
	var out cards.Hand
	for _, x := range h.OfSuit(s).Cards() {
		if x.Strength(nt) > c.Strength(nt) {
			out = out.Add(x)
		}
	}
	return out
}

// LegalFor computes the legal cards for hand h in the current trick (§6(3),(4)).
func (ps *PlayState) LegalFor(h cards.Hand) cards.Hand {
	legal := h
	if ps.TrickN > 0 {
		nt := ps.NoTrump()
		led := ps.Trick[0].Suit()
		best := ps.Trick[ps.WinningIndex()]
		if follow := h.OfSuit(led); follow != 0 {
			// Must follow suit; must overtake if the trick is still won by the led suit.
			legal = follow
			if best.Suit() == led {
				if hi := higherInSuit(follow, led, best, nt); hi != 0 {
					legal = hi
				}
			}
		} else if !nt && h.OfSuit(ps.Trump) != 0 {
			// Must trump; must overtrump an already played trump if possible.
			trumps := h.OfSuit(ps.Trump)
			legal = trumps
			if best.Suit() == ps.Trump {
				if hi := higherInSuit(trumps, ps.Trump, best, false); hi != 0 {
					legal = hi
				}
			}
		}
	}
	if !ps.NoTrump() && ps.UltiRule() {
		seven := ps.TrumpSeven()
		if legal.Has(seven) && h.OfSuit(ps.Trump).Remove(seven) != 0 {
			legal = legal.Remove(seven)
		}
	}
	return legal
}

// Legal returns the legal cards of the player to move.
func (ps *PlayState) Legal() cards.Hand { return ps.LegalFor(ps.Hands[ps.Turn]) }

// Play plays card c for the player to move. It does not validate legality
// (use Legal first); the engine validates.
func (ps *PlayState) Play(c cards.Card) {
	seat := ps.Turn
	ps.Hands[seat] = ps.Hands[seat].Remove(c)
	ps.Played = ps.Played.Add(c)
	ps.Trick[ps.TrickN] = c
	ps.TrickN++
	if ps.TrickN < 3 {
		ps.Turn = (seat + 1) % 3
		return
	}
	w := ps.WinningSeat()
	for i := 0; i < 3; i++ {
		ps.Taken[w] = ps.Taken[w].Add(ps.Trick[i])
	}
	ps.Tricks[w]++
	if ps.TrickNo == 9 {
		ps.LastWinner = w
		for i := 0; i < 3; i++ {
			ps.LastCards[(ps.Leader+i)%3] = ps.Trick[i]
		}
	}
	ps.TrickNo++
	ps.TrickN = 0
	ps.Leader = w
	ps.Turn = w
}

// SeatOfTrickCard returns which seat played the i-th card of the current trick.
func (ps *PlayState) SeatOfTrickCard(i int) int { return (ps.Leader + i) % 3 }
