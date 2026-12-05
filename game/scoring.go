package game

import (
	"fmt"

	"ulti/cards"
)

// Announcement is a 20 or 40 (király + felső of one suit held in hand).
type Announcement struct {
	Seat int
	Suit cards.Suit
}

// Value is 40 for the trump suit, else 20 — except in 20-100, where the
// single announced pair counts 20 even in trump (agreed rule).
func (a Announcement) Value(ps *PlayState) int {
	if !ps.NoTrump() && a.Suit == ps.Trump && !ps.Bid.Has(Szaz20) {
		return 40
	}
	return 20
}

// Kontra holds the multiplier (1, 2 = kontra, 4 = rekontra) for every
// defender seat and component. The bidder's row is unused.
type Kontra [3][NumComponents]int

// NewKontra returns all multipliers at 1.
func NewKontra() Kontra {
	var k Kontra
	for s := range k {
		for c := range k[s] {
			k[s][c] = 1
		}
	}
	return k
}

// ApplyKontra applies a defender's kontra on the given components (§7) and
// returns the components it actually doubled. In trump games the kontra
// counts for both defenders (§7(4)); in színtelen games it is individual
// (§7(5)). A component already doubled is skipped.
func ApplyKontra(k *Kontra, bid *Bid, bidder, def int, comps []Component) ([]Component, error) {
	defs := Defenders(bidder)
	if def != defs[0] && def != defs[1] {
		return nil, fmt.Errorf("csak védő kontrázhat")
	}
	var applied []Component
	for _, c := range comps {
		if !bid.Has(c) {
			return nil, fmt.Errorf("nem létező vállalást kontrázott: %v", c)
		}
		if k[def][c] != 1 {
			continue
		}
		if bid.NoTrump {
			k[def][c] = 2
		} else {
			k[defs[0]][c], k[defs[1]][c] = 2, 2
		}
		applied = append(applied, c)
	}
	return applied, nil
}

// ApplyRekontra applies the bidder's rekontra against defender def (§7(6))
// and returns the redoubled components. Every component must be kontra'd.
func ApplyRekontra(k *Kontra, bid *Bid, bidder, def int, comps []Component) ([]Component, error) {
	defs := Defenders(bidder)
	if def != defs[0] && def != defs[1] {
		return nil, fmt.Errorf("rekontra csak védő ellen adható")
	}
	var applied []Component
	for _, c := range comps {
		if c >= NumComponents || k[def][c] != 2 {
			return nil, fmt.Errorf("nem kontrázott vállalást rekontrázott: %v", c)
		}
		if bid.NoTrump {
			k[def][c] = 4
		} else {
			k[defs[0]][c], k[defs[1]][c] = 4, 4
		}
		applied = append(applied, c)
	}
	return applied, nil
}

// RekontraTargets lists the defenders the bidder is asked about: both in
// színtelen games, only the first in trump games (pair kontra: one rekontra
// decision covers both).
func RekontraTargets(bid *Bid, bidder int) []int {
	defs := Defenders(bidder)
	if bid.NoTrump {
		return defs[:]
	}
	return defs[:1]
}

// Line is one settlement item. Delta is per seat and sums to zero.
type Line struct {
	Text  string
	Delta [3]int
}

// Outcome of a component.
const (
	NotPlayed int8 = 0
	Won       int8 = 1
	Lost      int8 = -1
)

// Result is the settlement of one deal.
type Result struct {
	Delta          [3]int
	Lines          []Line
	BidderPoints   int // card points + last trick + valid announcements
	DefenderPoints int
	Comp           [NumComponents]int8 // per bid component: Won / Lost
	GaveUp         bool
}

type settler struct {
	r      *Result
	bidder int
}

// fromDefender moves amount from defender d to the bidder (negative: to defender).
func (s *settler) fromDefender(text string, d, amount int) {
	if amount == 0 {
		return
	}
	var l Line
	l.Text = text
	l.Delta[s.bidder] += amount
	l.Delta[d] -= amount
	s.add(l)
}

func (s *settler) add(l Line) {
	for i := 0; i < 3; i++ {
		s.r.Delta[i] += l.Delta[i]
	}
	s.r.Lines = append(s.r.Lines, l)
}

// Defenders returns the two defender seats in play order after the bidder.
func Defenders(bidder int) [2]int { return [2]int{(bidder + 1) % 3, (bidder + 2) % 3} }

// AnnouncementsAllowed reports which announcements a seat may make for the bid.
// Parti bids: any 20/40 by anyone. 40-100: only the bidder's trump 40.
// 20-100: only one 20 by the bidder. Otherwise none.
func AnnouncementsAllowed(bid *Bid, bidder, seat int) bool {
	if bid.NoTrump {
		return false
	}
	if bid.Has(Szaz40) || bid.Has(Szaz20) {
		return seat == bidder
	}
	return bid.Has(Parti)
}

// silentBase is the value of csendes ulti / csendes 4 ász (2, piros 4).
func silentBase(ps *PlayState) int {
	if ps.Trump == cards.Piros {
		return 4
	}
	return 2
}

// Points computes the bidder's and defenders' points (§4(A)(1),(2), §6(8)).
func Points(ps *PlayState, ann []Announcement, talon cards.Hand) (bidderPts, defPts int) {
	defs := Defenders(ps.Bidder)
	bidderPts = ps.Taken[ps.Bidder].Points()
	defPts = ps.Taken[defs[0]].Points() + ps.Taken[defs[1]].Points() + talon.Points()
	if ps.LastWinner == ps.Bidder {
		bidderPts += 10
	} else if ps.LastWinner >= 0 {
		defPts += 10
	}
	defTricks := ps.Tricks[defs[0]] + ps.Tricks[defs[1]]
	for _, a := range ann {
		if a.Seat == ps.Bidder {
			if ps.Tricks[ps.Bidder] > 0 {
				bidderPts += a.Value(ps)
			}
		} else if defTricks > 0 {
			defPts += a.Value(ps)
		}
	}
	return
}

// Score settles a fully played deal.
func Score(ps *PlayState, ann []Announcement, k Kontra, talon cards.Hand) Result {
	var r Result
	s := settler{r: &r, bidder: ps.Bidder}
	bid := ps.Bid
	defs := Defenders(ps.Bidder)
	bp, dp := Points(ps, ann, talon)
	r.BidderPoints, r.DefenderPoints = bp, dp
	red := ps.Trump == cards.Piros
	sb := silentBase(ps)

	kontraText := func(m int) string {
		switch m {
		case 2:
			return " (kontra)"
		case 4:
			return " (rekontra)"
		}
		return ""
	}

	for _, part := range bid.Parts {
		var won bool
		switch part.Comp {
		case Parti:
			won = bp > dp
		case Szaz40, Szaz20:
			won = bp >= 100
		case NegyAsz:
			won = true
			for _, su := range cards.Suits {
				if !ps.Taken[ps.Bidder].Has(cards.New(su, cards.Asz)) {
					won = false
				}
			}
		case Ulti:
			won = ps.LastWinner == ps.Bidder && ps.LastCards[ps.Bidder] == ps.TrumpSeven()
		case Betli:
			won = ps.Tricks[ps.Bidder] == 0
		case Durchmars:
			won = ps.Tricks[ps.Bidder] == 10
		}
		if won {
			r.Comp[part.Comp] = Won
		} else {
			r.Comp[part.Comp] = Lost
		}
		sign := 1
		verb := "teljesítve"
		if !won {
			sign = -1
			verb = "bukott"
		}
		for _, d := range defs {
			m := k[d][part.Comp]
			v := part.Value * m
			text := fmt.Sprintf("%s %s%s", part.Comp, verb, kontraText(m))
			if part.Comp == Parti {
				// Csendes 100 (§4(A)(5)): no kontra -> value doubles;
				// with kontra/rekontra -> kontra'd value + 2 (piros 4).
				hundred := (won && bp >= 100) || (!won && dp >= 100)
				if hundred {
					if m == 1 {
						v = part.Value * 2
					} else {
						v = part.Value*m + part.Value*2
					}
					text += ", csendes 100"
				}
			}
			s.fromDefender(text, d, sign*v)
			if part.Comp == Ulti && !won {
				// Extra penalty for a lost ulti, independent of kontra (§4(D)(3)).
				extra := 4
				if red {
					extra = 8
				}
				s.fromDefender("bukott ulti büntetés", d, -extra)
			}
		}
	}

	// Silent (csendes) bonuses only in trump games without durchmars.
	if bid.TrumpGame() && !bid.Has(Durchmars) {
		seven := ps.TrumpSeven()
		// Csendes ulti (§4(D)(1),(3)).
		if !bid.Has(Ulti) && ps.LastWinner >= 0 {
			for seat := 0; seat < 3; seat++ {
				if ps.LastCards[seat] != seven {
					continue
				}
				winner := ps.LastWinner
				if seat == ps.Bidder {
					amt := sb
					text := "csendes ulti"
					if winner != ps.Bidder {
						amt = -sb
						text = "bukott csendes ulti"
					}
					for _, d := range defs {
						s.fromDefender(text, d, amt)
					}
				} else {
					// Defender's seven: won by the defenders -> both defenders get the
					// bonus; captured by the bidder -> defenders pay (agreed rule).
					if winner != ps.Bidder {
						for _, d := range defs {
							s.fromDefender("védő csendes ulti", d, -sb)
						}
					} else {
						for _, d := range defs {
							s.fromDefender("védő bukott csendes ulti", d, sb)
						}
					}
				}
			}
		}
		// Csendes 4 ász (§4(C)(2)).
		if !bid.Has(NegyAsz) {
			aces := cards.HandOf(cards.New(cards.Piros, cards.Asz), cards.New(cards.Makk, cards.Asz),
				cards.New(cards.Tok, cards.Asz), cards.New(cards.Zold, cards.Asz))
			if ps.Taken[ps.Bidder]&aces == aces {
				for _, d := range defs {
					s.fromDefender("csendes 4 ász", d, sb)
				}
			}
			for _, d := range defs {
				if ps.Taken[d]&aces == aces {
					// Only the defender who took them is paid (agreed rule).
					s.fromDefender("védő csendes 4 ász", d, -sb)
				}
			}
		}
	}
	return r
}

// GiveUp settles a bid abandoned before the first card: the bidder pays
// the whole bid kontra'd (doubled) to each defender (§6(9)).
func GiveUp(bid *Bid, bidder int) Result {
	var r Result
	r.GaveUp = true
	s := settler{r: &r, bidder: bidder}
	for _, part := range bid.Parts {
		r.Comp[part.Comp] = Lost
	}
	for _, d := range Defenders(bidder) {
		s.fromDefender("feladott játék (kontrázva)", d, -2*bid.Total())
	}
	return r
}
