package wire

import (
	"ulti/service"
)

// SimRequest is the body of a simulation request. Omitted fields take the
// defaults of `ulti sim`.
type SimRequest struct {
	N        *int    `json:"n"`         // default service.DefaultSimDeals
	Seed     *int64  `json:"seed"`      // default service.DefaultSimSeed
	Verbose  int     `json:"verbose"`   // full log of this many deals
	Fast     bool    `json:"fast"`      // weaker but quicker bots
	Kontra   float64 `json:"kontra"`    // kontra threshold, 0 = default
	UseModel bool    `json:"use_model"` // use the server's learned model
}

// Params converts the request to simulation parameters (without a model).
func (r SimRequest) Params() service.SimParams {
	p := service.SimParams{N: service.DefaultSimDeals, Seed: service.DefaultSimSeed,
		Verbose: r.Verbose, Fast: r.Fast, Kontra: r.Kontra}
	if r.N != nil {
		p.N = *r.N
	}
	if r.Seed != nil {
		p.Seed = *r.Seed
	}
	return p
}

// CountJSON is a won / lost tally for a component.
type CountJSON struct {
	Component ComponentJSON `json:"component"`
	Won       int           `json:"won"`
	Lost      int           `json:"lost"`
}

// BidStatJSON summarises the deals that ended with one bid.
type BidStatJSON struct {
	Bid        BidJSON `json:"bid"`
	Count      int     `json:"count"`
	BidderWon  int     `json:"bidder_won"`
	BidderLost int     `json:"bidder_lost"`
	AvgBidder  float64 `json:"avg_bidder_result"`
}

// SeatTotalJSON is a seat's total result.
type SeatTotalJSON struct {
	Seat   int    `json:"seat"`
	Name   string `json:"name"`
	Points int    `json:"points"`
}

// DealErrorJSON reports a deal that broke a rule or an invariant.
type DealErrorJSON struct {
	Deal    int    `json:"deal"`
	Message string `json:"message"`
}

// SimResponse is a simulation report.
type SimResponse struct {
	Deals             int             `json:"deals"`
	Seed              int64           `json:"seed"`
	Fast              bool            `json:"fast"`
	ModelUsed         bool            `json:"model_used"`
	ElapsedMS         int64           `json:"elapsed_ms"`
	AvgDealMS         int64           `json:"avg_deal_ms"`
	MaxDealMS         int64           `json:"max_deal_ms"`
	Errors            []DealErrorJSON `json:"errors"`
	Bids              int             `json:"bids"`
	SelfRobs          int             `json:"self_robs"`
	Kontras           int             `json:"kontras"`
	GiveUps           int             `json:"give_ups"`
	KontraWon         int             `json:"kontra_won"`
	KontraLost        int             `json:"kontra_lost"`
	KontraByComponent []CountJSON     `json:"kontra_by_component"`
	FinalBids         []BidStatJSON   `json:"final_bids"`
	Components        []CountJSON     `json:"components"`
	Totals            []SeatTotalJSON `json:"totals"`
	Logs              [][]string      `json:"logs,omitempty"`
	Text              string          `json:"text"` // the report as `ulti sim` prints it
}

// NewSimResponse encodes a simulation report.
func NewSimResponse(r *service.SimReport) *SimResponse {
	out := &SimResponse{
		Deals: r.Deals, Seed: r.Seed, Fast: r.Fast, ModelUsed: r.ModelUsed,
		ElapsedMS: r.Elapsed.Milliseconds(), AvgDealMS: r.AvgDeal().Milliseconds(), MaxDealMS: r.MaxDeal.Milliseconds(),
		Errors: []DealErrorJSON{}, Bids: r.Bids, SelfRobs: r.SelfRobs, Kontras: r.Kontras, GiveUps: r.GiveUps,
		KontraWon: r.KontraWon, KontraLost: r.KontraLost,
		KontraByComponent: countsJSON(r.KontraByComponent), FinalBids: []BidStatJSON{},
		Components: countsJSON(r.Components), Logs: r.Logs, Text: service.FormatSim(r),
	}
	for _, e := range r.Errors {
		out.Errors = append(out.Errors, DealErrorJSON{Deal: e.Deal, Message: e.Err.Error()})
	}
	for _, b := range r.FinalBids {
		out.FinalBids = append(out.FinalBids, BidStatJSON{Bid: bidJSON(b.Bid), Count: b.Count,
			BidderWon: b.BidderWon, BidderLost: b.BidderLost, AvgBidder: b.AvgBidder})
	}
	for s := 0; s < 3; s++ {
		out.Totals = append(out.Totals, SeatTotalJSON{Seat: s, Name: r.Names[s], Points: r.Totals[s]})
	}
	return out
}

func countsJSON(cs []service.ComponentCount) []CountJSON {
	out := []CountJSON{}
	for _, c := range cs {
		out = append(out, CountJSON{Component: compJSON(c.Comp), Won: c.Won, Lost: c.Lost})
	}
	return out
}
