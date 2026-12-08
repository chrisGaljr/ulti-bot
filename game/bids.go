package game

import "strings"

// Component is one task (vállalkozás) inside a bid.
type Component uint8

const (
	Parti     Component = iota // Játék
	Szaz40                     // 40-100
	Szaz20                     // 20-100
	NegyAsz                    // 4 ász
	Ulti                       // Ultimó
	Betli                      // Betli / Rebetli / Terített betli
	Durchmars                  // any durchmars variant
	NumComponents
)

func (c Component) String() string {
	if c >= NumComponents {
		return "ismeretlen vállalás"
	}
	return [...]string{"parti", "40-100", "20-100", "4 ász", "ulti", "betli", "durchmars"}[c]
}

// Part is a component with its point value as given in the licittábla.
type Part struct {
	Comp  Component
	Value int
}

// Bid is a row of the official MAUSZ 2025 licittábla.
type Bid struct {
	ID      int    // Ssz, 1..54
	Rank    int    // Rangsor, 1..41
	Name    string // official name
	Red     bool   // piros: trump is Piros
	NoTrump bool   // színtelen (adu nélküli) game
	Open    bool   // terített: cards are laid open after the first trick
	Parts   []Part
}

// Total is the summed value ("Pont összesen").
func (b *Bid) Total() int {
	t := 0
	for _, p := range b.Parts {
		t += p.Value
	}
	return t
}

// Has reports whether the bid contains a component.
func (b *Bid) Has(c Component) bool {
	for _, p := range b.Parts {
		if p.Comp == c {
			return true
		}
	}
	return false
}

// Value returns the value of a component (0 if absent).
func (b *Bid) Value(c Component) int {
	for _, p := range b.Parts {
		if p.Comp == c {
			return p.Value
		}
	}
	return 0
}

// TrumpGame reports whether the game has a trump suit.
func (b *Bid) TrumpGame() bool { return !b.NoTrump }

// Beats reports whether b may be bid over prev. A bid must have a higher
// rangsor. Inside the shared rangsor 23 the table explicitly marks
// "Piros 40/100 + ulti" (29) as stronger than "Piros 40/100 + 4 ász" (28).
func (b *Bid) Beats(prev *Bid) bool {
	if prev == nil {
		return true
	}
	if b.Rank != prev.Rank {
		return b.Rank > prev.Rank
	}
	return b.ID == 29 && prev.ID == 28
}

func (b *Bid) String() string { return b.Name }

// ValueString renders the value like the table, e.g. "4+1 = 5".
func (b *Bid) ValueString() string {
	vs := []string{}
	for _, p := range b.Parts {
		vs = append(vs, itoa(p.Value))
	}
	if len(vs) == 1 {
		return vs[0]
	}
	return strings.Join(vs, "+") + " = " + itoa(b.Total())
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

func p(c Component, v int) Part { return Part{c, v} }

// Bids is the full licittábla (MAUSZ Játékszabályzat 2025), indexed by ID-1.
var Bids = []*Bid{
	{ID: 1, Rank: 1, Name: "Parti", Parts: []Part{p(Parti, 1)}},
	{ID: 2, Rank: 2, Name: "Piros parti", Red: true, Parts: []Part{p(Parti, 2)}},
	{ID: 3, Rank: 3, Name: "40-100", Parts: []Part{p(Szaz40, 4)}},
	{ID: 4, Rank: 4, Name: "4 ász", Parts: []Part{p(NegyAsz, 4), p(Parti, 1)}},
	{ID: 5, Rank: 5, Name: "Ulti", Parts: []Part{p(Ulti, 4), p(Parti, 1)}},
	{ID: 6, Rank: 6, Name: "Betli", NoTrump: true, Parts: []Part{p(Betli, 5)}},
	{ID: 7, Rank: 7, Name: "Durchmars", Parts: []Part{p(Durchmars, 6)}},
	{ID: 8, Rank: 7, Name: "Színtelen durchmars", NoTrump: true, Parts: []Part{p(Durchmars, 6)}},
	{ID: 9, Rank: 8, Name: "40-100 + 4 ász", Parts: []Part{p(Szaz40, 4), p(NegyAsz, 4)}},
	{ID: 10, Rank: 9, Name: "40-100 + ulti", Parts: []Part{p(Szaz40, 4), p(Ulti, 4)}},
	{ID: 11, Rank: 10, Name: "20-100", Parts: []Part{p(Szaz20, 8)}},
	{ID: 12, Rank: 10, Name: "Piros 40-100", Red: true, Parts: []Part{p(Szaz40, 8)}},
	{ID: 13, Rank: 11, Name: "Ulti + 4 ász", Parts: []Part{p(Ulti, 4), p(NegyAsz, 4), p(Parti, 1)}},
	{ID: 14, Rank: 12, Name: "Piros 4 ász", Red: true, Parts: []Part{p(NegyAsz, 8), p(Parti, 2)}},
	{ID: 15, Rank: 13, Name: "Piros ulti", Red: true, Parts: []Part{p(Ulti, 8), p(Parti, 2)}},
	{ID: 16, Rank: 14, Name: "40-100 + durchmars", Parts: []Part{p(Szaz40, 4), p(Durchmars, 6)}},
	{ID: 17, Rank: 14, Name: "Ulti + durchmars", Parts: []Part{p(Ulti, 4), p(Durchmars, 6)}},
	{ID: 18, Rank: 15, Name: "Rebetli", NoTrump: true, Parts: []Part{p(Betli, 10)}},
	{ID: 19, Rank: 16, Name: "40-100 + ulti + 4 ász", Parts: []Part{p(Szaz40, 4), p(Ulti, 4), p(NegyAsz, 4)}},
	{ID: 20, Rank: 17, Name: "20-100 + 4 ász", Parts: []Part{p(Szaz20, 8), p(NegyAsz, 4)}},
	{ID: 21, Rank: 18, Name: "20-100 + ulti", Parts: []Part{p(Szaz20, 8), p(Ulti, 4)}},
	{ID: 22, Rank: 19, Name: "Terített durchmars", Open: true, Parts: []Part{p(Durchmars, 12)}},
	{ID: 23, Rank: 19, Name: "Redurchmars", NoTrump: true, Parts: []Part{p(Durchmars, 12)}},
	{ID: 24, Rank: 19, Name: "Piros durchmars", Red: true, Parts: []Part{p(Durchmars, 12)}},
	{ID: 25, Rank: 20, Name: "40-100 + ulti + durchmars", Parts: []Part{p(Szaz40, 4), p(Ulti, 4), p(Durchmars, 6)}},
	{ID: 26, Rank: 21, Name: "20-100 + durchmars", Parts: []Part{p(Szaz20, 8), p(Durchmars, 6)}},
	{ID: 27, Rank: 22, Name: "20-100 + ulti + 4 ász", Parts: []Part{p(Szaz20, 8), p(Ulti, 4), p(NegyAsz, 4)}},
	{ID: 28, Rank: 23, Name: "Piros 40-100 + 4 ász", Red: true, Parts: []Part{p(Szaz40, 8), p(NegyAsz, 8)}},
	{ID: 29, Rank: 23, Name: "Piros 40-100 + ulti", Red: true, Parts: []Part{p(Szaz40, 8), p(Ulti, 8)}},
	{ID: 30, Rank: 23, Name: "40-100 + terített durchmars", Open: true, Parts: []Part{p(Szaz40, 4), p(Durchmars, 12)}},
	{ID: 31, Rank: 23, Name: "Ulti + terített durchmars", Open: true, Parts: []Part{p(Ulti, 4), p(Durchmars, 12)}},
	{ID: 32, Rank: 24, Name: "Piros 20-100", Red: true, Parts: []Part{p(Szaz20, 16)}},
	{ID: 33, Rank: 25, Name: "20-100 + ulti + durchmars", Parts: []Part{p(Szaz20, 8), p(Ulti, 4), p(Durchmars, 6)}},
	{ID: 34, Rank: 26, Name: "Piros ulti + 4 ász", Red: true, Parts: []Part{p(Ulti, 8), p(NegyAsz, 8), p(Parti, 2)}},
	{ID: 35, Rank: 27, Name: "40-100 + ulti + terített durchmars", Open: true, Parts: []Part{p(Szaz40, 4), p(Ulti, 4), p(Durchmars, 12)}},
	{ID: 36, Rank: 28, Name: "20-100 + terített durchmars", Open: true, Parts: []Part{p(Szaz20, 8), p(Durchmars, 12)}},
	{ID: 37, Rank: 28, Name: "Piros 40-100 + durchmars", Red: true, Parts: []Part{p(Szaz40, 8), p(Durchmars, 12)}},
	{ID: 38, Rank: 28, Name: "Piros ulti + durchmars", Red: true, Parts: []Part{p(Ulti, 8), p(Durchmars, 12)}},
	{ID: 39, Rank: 29, Name: "Terített betli", NoTrump: true, Open: true, Parts: []Part{p(Betli, 20)}},
	{ID: 40, Rank: 30, Name: "20-100 + ulti + terített durchmars", Open: true, Parts: []Part{p(Szaz20, 8), p(Ulti, 4), p(Durchmars, 12)}},
	{ID: 41, Rank: 30, Name: "Piros 40-100 + ulti + 4 ász", Red: true, Parts: []Part{p(Szaz40, 8), p(Ulti, 8), p(NegyAsz, 8)}},
	{ID: 42, Rank: 31, Name: "Piros 20-100 + 4 ász", Red: true, Parts: []Part{p(Szaz20, 16), p(NegyAsz, 8)}},
	{ID: 43, Rank: 32, Name: "Piros 20-100 + ulti", Red: true, Parts: []Part{p(Szaz20, 16), p(Ulti, 8)}},
	{ID: 44, Rank: 33, Name: "Piros terített durchmars", Red: true, Open: true, Parts: []Part{p(Durchmars, 24)}},
	{ID: 45, Rank: 33, Name: "Színtelen terített durchmars", NoTrump: true, Open: true, Parts: []Part{p(Durchmars, 24)}},
	{ID: 46, Rank: 34, Name: "Piros 40-100 + ulti + durchmars", Red: true, Parts: []Part{p(Szaz40, 8), p(Ulti, 8), p(Durchmars, 12)}},
	{ID: 47, Rank: 35, Name: "Piros 20-100 + durchmars", Red: true, Parts: []Part{p(Szaz20, 16), p(Durchmars, 12)}},
	{ID: 48, Rank: 36, Name: "Piros 20-100 + ulti + 4 ász", Red: true, Parts: []Part{p(Szaz20, 16), p(Ulti, 8), p(NegyAsz, 8)}},
	{ID: 49, Rank: 37, Name: "Piros 40-100 + terített durchmars", Red: true, Open: true, Parts: []Part{p(Szaz40, 8), p(Durchmars, 24)}},
	{ID: 50, Rank: 37, Name: "Piros ulti + terített durchmars", Red: true, Open: true, Parts: []Part{p(Ulti, 8), p(Durchmars, 24)}},
	{ID: 51, Rank: 38, Name: "Piros 20-100 + ulti + durchmars", Red: true, Parts: []Part{p(Szaz20, 16), p(Ulti, 8), p(Durchmars, 12)}},
	{ID: 52, Rank: 39, Name: "Piros 40-100 + ulti + terített durchmars", Red: true, Open: true, Parts: []Part{p(Szaz40, 8), p(Ulti, 8), p(Durchmars, 24)}},
	{ID: 53, Rank: 40, Name: "Piros 20-100 + terített durchmars", Red: true, Open: true, Parts: []Part{p(Szaz20, 16), p(Durchmars, 24)}},
	{ID: 54, Rank: 41, Name: "Piros 20-100 + ulti + terített durchmars", Red: true, Open: true, Parts: []Part{p(Szaz20, 16), p(Ulti, 8), p(Durchmars, 24)}},
}

// BidByID returns the table row with the given Ssz.
func BidByID(id int) *Bid {
	if id < 1 || id > len(Bids) {
		return nil
	}
	return Bids[id-1]
}
