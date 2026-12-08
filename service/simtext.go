package service

import (
	"fmt"
	"strings"
	"time"
)

// FormatSim renders a simulation report as `ulti sim` prints it (without the
// deal logs). The report is in English; game terms (bid and component names,
// kontra, önrablás, ...) stay Hungarian.
func FormatSim(r *SimReport) string {
	var b strings.Builder
	for _, e := range r.Errors {
		fmt.Fprintf(&b, "ERROR in deal %d: %v\n", e.Deal, e.Err)
	}
	fmt.Fprintf(&b, "=== Simulation: %d deals, %v (avg %v / deal, max %v) ===\n",
		r.Deals, r.Elapsed.Round(time.Millisecond), r.AvgDeal().Round(time.Millisecond), r.MaxDeal.Round(time.Millisecond))
	fmt.Fprintf(&b, "Errors / rule violations: %d\n", len(r.Errors))
	fmt.Fprintf(&b, "Bids in total: %d, önrablás: %d, kontra: %d, given up: %d\n", r.Bids, r.SelfRobs, r.Kontras, r.GiveUps)
	fmt.Fprintf(&b, "Kontra'd components: bidder won %d, lost %d\n", r.KontraWon, r.KontraLost)
	for _, k := range r.KontraByComponent {
		fmt.Fprintf(&b, "  kontra'd %-10s won %d, lost %d\n", k.Comp, k.Won, k.Lost)
	}
	fmt.Fprintln(&b, "\nFinal bids (count, bidder won/lost, bidder's average result):")
	for _, s := range r.FinalBids {
		fmt.Fprintf(&b, "  %-42s %4d   %4d / %-4d  %+6.2f\n", s.Bid.Name, s.Count, s.BidderWon, s.BidderLost, s.AvgBidder)
	}
	fmt.Fprintln(&b, "\nComponents (won / lost by the bidder):")
	for _, c := range r.Components {
		fmt.Fprintf(&b, "  %-10s %4d / %d\n", c.Comp, c.Won, c.Lost)
	}
	n, t := r.Names, r.Totals
	fmt.Fprintf(&b, "\nFinal score: %s %+d, %s %+d, %s %+d (sum %d)\n",
		n[0], t[0], n[1], t[1], n[2], t[2], t[0]+t[1]+t[2])
	return b.String()
}
