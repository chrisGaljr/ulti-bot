// Package cards models the 32-card Hungarian deck used for Ulti.
package cards

import (
	"math/bits"
	"math/rand"
	"sort"
	"strings"
)

// Suit is one of the four Hungarian suits.
type Suit uint8

const (
	Piros Suit = iota
	Makk
	Tok
	Zold
	NoSuit Suit = 255
)

// Suits lists every suit in display order.
var Suits = [4]Suit{Piros, Makk, Tok, Zold}

func (s Suit) String() string {
	switch s {
	case Piros:
		return "Piros"
	case Makk:
		return "Makk"
	case Tok:
		return "Tök"
	case Zold:
		return "Zöld"
	}
	return "Színtelen"
}

// Rank is the face value of a card. The numeric order is the
// trump-game (színes) strength order: 7 < 8 < 9 < alsó < felső < király < 10 < ász.
type Rank uint8

const (
	Hetes Rank = iota
	Nyolcas
	Kilences
	Also
	Felso
	Kiraly
	Tizes
	Asz
)

func (r Rank) String() string {
	return [...]string{"hetes", "nyolcas", "kilences", "alsó", "felső", "király", "tízes", "ász"}[r]
}

// Short returns a compact rank label.
func (r Rank) Short() string {
	return [...]string{"7", "8", "9", "Al", "Fe", "Ki", "10", "Ász"}[r]
}

// Card is suit*8 + rank, 0..31.
type Card uint8

// New builds a card.
func New(s Suit, r Rank) Card { return Card(uint8(s)*8 + uint8(r)) }

func (c Card) Suit() Suit { return Suit(c / 8) }
func (c Card) Rank() Rank { return Rank(c % 8) }

func (c Card) String() string {
	return c.Suit().String() + " " + c.Rank().String()
}

// Short is e.g. "P-Ász", "Z-10".
func (c Card) Short() string {
	return c.Suit().String()[:1] + "-" + c.Rank().Short()
}

// Points is the card's value for counting: ász and tízes are 10, others 0.
func (c Card) Points() int {
	if r := c.Rank(); r == Asz || r == Tizes {
		return 10
	}
	return 0
}

// noTrumpOrder maps rank to strength in színtelen games
// (ász, király, felső, alsó, tízes, 9, 8, 7).
var noTrumpOrder = [8]int{0, 1, 2, 4, 5, 6, 3, 7}

// Strength returns the in-suit strength of the card.
func (c Card) Strength(noTrump bool) int {
	if noTrump {
		return noTrumpOrder[c.Rank()]
	}
	return int(c.Rank())
}

// Hand is a set of cards as a bitmask.
type Hand uint32

const FullDeck Hand = 0xFFFFFFFF

func (h Hand) Has(c Card) bool    { return h&(1<<c) != 0 }
func (h Hand) Add(c Card) Hand    { return h | 1<<c }
func (h Hand) Remove(c Card) Hand { return h &^ (1 << c) }
func (h Hand) Count() int         { return bits.OnesCount32(uint32(h)) }
func (h Hand) Empty() bool        { return h == 0 }

// SuitMask returns every card of a suit.
func SuitMask(s Suit) Hand { return Hand(0xFF) << (8 * uint(s)) }

// OfSuit returns the cards of the hand in suit s.
func (h Hand) OfSuit(s Suit) Hand { return h & SuitMask(s) }

// Cards lists the cards in ascending index order.
func (h Hand) Cards() []Card {
	out := make([]Card, 0, h.Count())
	for h != 0 {
		i := bits.TrailingZeros32(uint32(h))
		out = append(out, Card(i))
		h &= h - 1
	}
	return out
}

// Points sums the card points of the hand.
func (h Hand) Points() int {
	n := 0
	for _, r := range []Rank{Asz, Tizes} {
		for _, s := range Suits {
			if h.Has(New(s, r)) {
				n += 10
			}
		}
	}
	return n
}

// HandOf builds a hand from cards.
func HandOf(cs ...Card) Hand {
	var h Hand
	for _, c := range cs {
		h = h.Add(c)
	}
	return h
}

// Sorted returns the cards grouped by suit, strongest first in each suit.
func (h Hand) Sorted(noTrump bool) []Card {
	cs := h.Cards()
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].Suit() != cs[j].Suit() {
			return cs[i].Suit() < cs[j].Suit()
		}
		return cs[i].Strength(noTrump) > cs[j].Strength(noTrump)
	})
	return cs
}

func (h Hand) String() string {
	parts := []string{}
	for _, c := range h.Sorted(false) {
		parts = append(parts, c.Short())
	}
	return strings.Join(parts, " ")
}

// Random picks a uniformly random card from the hand (must be non-empty).
func (h Hand) Random(rng *rand.Rand) Card {
	n := rng.Intn(h.Count())
	for h != 0 {
		i := bits.TrailingZeros32(uint32(h))
		if n == 0 {
			return Card(i)
		}
		n--
		h &= h - 1
	}
	panic("cards: Random on empty hand")
}

// Deck returns the 32 cards in a fixed order.
func Deck() []Card {
	d := make([]Card, 32)
	for i := range d {
		d[i] = Card(i)
	}
	return d
}
