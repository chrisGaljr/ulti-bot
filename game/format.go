package game

import (
	"fmt"
	"strings"

	"ulti/cards"
)

// Describe renders an event in Hungarian; names gives the seat names.
func Describe(e Event, names [3]string) string {
	n := func(s int) string { return names[s] }
	switch e.Kind {
	case EvDeal:
		return fmt.Sprintf("=== Új leosztás, oszt: %s ===", n(e.Seat))
	case EvBid:
		return fmt.Sprintf("%s licitál: %s (%s)", n(e.Seat), e.Bid.Name, e.Bid.ValueString())
	case EvPass:
		return fmt.Sprintf("%s: passz", n(e.Seat))
	case EvSelfRob:
		return fmt.Sprintf("%s önrablás: újra felveszi a talont", n(e.Seat))
	case EvTrump:
		if e.Suit == cards.NoSuit {
			return fmt.Sprintf("Felvevő: %s, játék: %s (színtelen)", n(e.Seat), e.Bid.Name)
		}
		return fmt.Sprintf("Felvevő: %s, játék: %s, adu: %s", n(e.Seat), e.Bid.Name, e.Suit)
	case EvGiveUp:
		return fmt.Sprintf("%s feladja a játékot", n(e.Seat))
	case EvAnnounce:
		parts := []string{}
		for _, a := range e.Ann {
			parts = append(parts, a.Suit.String())
		}
		return fmt.Sprintf("%s jelent: %s király-felső", n(e.Seat), strings.Join(parts, ", "))
	case EvKontra:
		return fmt.Sprintf("%s: kontra %s", n(e.Seat), compList(e.Comps))
	case EvRekontra:
		return fmt.Sprintf("%s: rekontra %s (%s ellen)", n(e.Seat), compList(e.Comps), n(e.Target))
	case EvPlay:
		return fmt.Sprintf("  %s: %s", n(e.Seat), e.Card)
	case EvTrick:
		return fmt.Sprintf("  -> az ütést %s viszi", n(e.Seat))
	case EvReveal:
		lines := []string{"Terített lapok:"}
		for s := 0; s < 3; s++ {
			lines = append(lines, fmt.Sprintf("  %s: %s", n(s), e.Hands[s]))
		}
		return strings.Join(lines, "\n")
	case EvResult:
		return DescribeResult(e.Result, names)
	}
	return ""
}

func compList(cs []Component) string {
	parts := []string{}
	for _, c := range cs {
		parts = append(parts, c.String())
	}
	return strings.Join(parts, ", ")
}

// DescribeResult renders the settlement.
func DescribeResult(r *Result, names [3]string) string {
	var b strings.Builder
	if !r.GaveUp {
		fmt.Fprintf(&b, "Pontok: felvevő %d, védők %d\n", r.BidderPoints, r.DefenderPoints)
	}
	for _, l := range r.Lines {
		fmt.Fprintf(&b, "  %-40s %s\n", l.Text, deltaStr(l.Delta, names))
	}
	fmt.Fprintf(&b, "Összesen: %s", deltaStr(r.Delta, names))
	return b.String()
}

func deltaStr(d [3]int, names [3]string) string {
	parts := []string{}
	for s := 0; s < 3; s++ {
		parts = append(parts, fmt.Sprintf("%s %+d", names[s], d[s]))
	}
	return strings.Join(parts, ", ")
}
