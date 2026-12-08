package service

import (
	"context"
	"fmt"
	"math/rand"
	"runtime"
	"sort"
	"sync"
	"time"

	"ulti/bot"
	"ulti/cards"
	"ulti/game"
)

// ReviewSamples is the number of play-outs per post-deal review estimate.
const ReviewSamples = 64

// Simulation defaults, shared by `ulti sim` and the API.
const (
	DefaultSimDeals = 200
	DefaultSimSeed  = 1
)

// BotNames are the seat names used in bot-only deals.
var BotNames = [3]string{"Bot-A", "Bot-B", "Bot-C"}

// DealResult is the outcome of one bot-only deal.
type DealResult struct {
	Res                   game.Result
	Bid                   *game.Bid
	Bidder                int
	Trump                 cards.Suit
	Kontras               int
	KontraWon, KontraLost int // kontra'd components: won / lost by the bidder
	KComp                 [game.NumComponents][2]int
	Dur                   time.Duration
	Err                   error
	Log                   []string
	SelfRob               int
	Bids                  int
	Review                *bot.Review
}

// RunDeal plays deal number i of a series. Everything random in it (cards and
// each bot) is seeded from seed and i only, so a deal is reproducible on its
// own, whatever the number of deals or workers. A panic inside the deal is
// recovered and reported as the result's Err, so that it cannot bring down a
// worker goroutine (and with it the whole process).
func RunDeal(i int, seed int64, cfg bot.Config, names [3]string, keepLog bool, models [3]*bot.Model, review bool) (st DealResult) {
	defer func() {
		if v := recover(); v != nil {
			st.Err = fmt.Errorf("panic in deal %d: %v", i, v)
		}
	}()
	base := seed*1000003 + int64(i)*7919
	rng := rand.New(rand.NewSource(base))
	var players [3]game.Player
	var bots [3]*bot.Bot
	for s := 0; s < 3; s++ {
		bots[s] = bot.New(names[s], base+int64(s)+1, cfg)
		bots[s].SetModel(models[s])
		players[s] = bots[s]
	}
	d := &game.Deal{Players: players, Dealer: i % 3}
	d.Log = func(e game.Event) {
		switch e.Kind {
		case game.EvKontra:
			st.Kontras++
		case game.EvSelfRob:
			st.SelfRob++
		case game.EvBid:
			st.Bids++
		}
		if keepLog {
			st.Log = append(st.Log, game.Describe(e, names))
		}
	}
	t0 := time.Now()
	res, err := d.Run(rng)
	st.Dur = time.Since(t0)
	st.Err = err
	st.Res = res
	st.Bid = d.Bid
	st.Bidder = d.Holder
	st.Trump = d.Trump
	if err == nil {
		for _, p := range d.Bid.Parts {
			if d.Kontra[(d.Holder+1)%3][p.Comp] > 1 || d.Kontra[(d.Holder+2)%3][p.Comp] > 1 {
				if res.Comp[p.Comp] == game.Won {
					st.KontraWon++
					st.KComp[p.Comp][0]++
				} else {
					st.KontraLost++
					st.KComp[p.Comp][1]++
				}
			}
		}
		if e := checkInvariants(d); e != nil {
			st.Err = e
		}
		if review && st.Err == nil {
			var preds []bot.Prediction
			for _, b := range bots {
				preds = append(preds, b.Predictions()...)
			}
			st.Review, _ = bot.ReviewDeal(d, preds, true, ReviewSamples, rand.New(rand.NewSource(base+11)))
		}
	}
	return st
}

// checkInvariants verifies the finished deal is consistent.
func checkInvariants(d *game.Deal) error {
	r := d.Result
	if r.Delta[0]+r.Delta[1]+r.Delta[2] != 0 {
		return fmt.Errorf("settlement is not zero-sum: %v", r.Delta)
	}
	if r.GaveUp {
		return nil
	}
	ps := d.PS
	all := d.Talon
	tricks := 0
	for s := 0; s < 3; s++ {
		if ps.Hands[s] != 0 {
			return fmt.Errorf("cards left in a hand: %v", ps.Hands[s])
		}
		if all&ps.Taken[s] != 0 {
			return fmt.Errorf("duplicate card")
		}
		all |= ps.Taken[s]
		tricks += ps.Tricks[s]
	}
	if all != cards.FullDeck || d.Talon.Count() != 2 {
		return fmt.Errorf("the 32 cards do not add up")
	}
	if tricks != 10 {
		return fmt.Errorf("%d tricks instead of 10", tricks)
	}
	if r.BidderPoints+r.DefenderPoints < 90 {
		return fmt.Errorf("card points add up to less than 90: %d+%d", r.BidderPoints, r.DefenderPoints)
	}
	return nil
}

// Parallel runs f(i) for i in [from, to) on the given number of workers
// (0 = number of CPUs). It stops handing out work once ctx is done.
func Parallel(ctx context.Context, from, to, workers int, f func(i int)) {
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	var wg sync.WaitGroup
	jobs := make(chan int)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				f(i)
			}
		}()
	}
	for i := from; i < to; i++ {
		select {
		case jobs <- i:
		case <-ctx.Done():
			i = to
		}
	}
	close(jobs)
	wg.Wait()
}

// SimParams configures a bot-only simulation.
type SimParams struct {
	N       int        // number of deals
	Seed    int64      // same seed (and settings): same deals and results
	Verbose int        // keep the full log of this many deals
	Fast    bool       // weaker but quicker bots
	Workers int        // parallel workers (0 = number of CPUs); never changes results
	Kontra  float64    // kontra threshold (P of bidder failing), 0 = default
	Model   *bot.Model // learned model used by all bots (nil = none)
}

// ComponentCount is a won / lost tally for a component.
type ComponentCount struct {
	Comp      game.Component
	Won, Lost int
}

// BidStat summarises the deals that ended with one bid.
type BidStat struct {
	Bid                          *game.Bid
	Count, BidderWon, BidderLost int
	AvgBidder                    float64 // bidder's average result
}

// DealError is a deal that broke a rule or an invariant.
type DealError struct {
	Deal int
	Err  error
}

// SimReport is the aggregated result of a simulation.
type SimReport struct {
	Deals             int
	Seed              int64
	Fast, ModelUsed   bool
	Elapsed, MaxDeal  time.Duration
	Errors            []DealError
	Bids, SelfRobs    int
	Kontras, GiveUps  int
	KontraWon         int // kontra'd components the bidder won
	KontraLost        int
	KontraByComponent []ComponentCount
	FinalBids         []BidStat // ordered by bid ID
	Components        []ComponentCount
	Names             [3]string
	Totals            [3]int
	Logs              [][]string // the first Verbose deals
}

// AvgDeal is the average wall time per deal.
func (r *SimReport) AvgDeal() time.Duration { return r.Elapsed / time.Duration(max(1, r.Deals)) }

// Simulate plays p.N bot-only deals and aggregates the results. It returns
// ctx's error if ctx ends first.
func Simulate(ctx context.Context, p SimParams) (*SimReport, error) {
	if p.N < 1 {
		return nil, InputErrorf("the number of deals (n) must be at least 1")
	}
	if p.Verbose < 0 || p.Kontra < 0 || p.Kontra > 1 {
		return nil, InputErrorf("invalid parameter: need verbose >= 0 and 0 <= kontra <= 1")
	}
	cfg := bot.DefaultConfig
	if p.Fast {
		cfg = bot.FastConfig
	}
	if p.Kontra > 0 {
		cfg.KontraProb = p.Kontra
	}
	models := [3]*bot.Model{p.Model, p.Model, p.Model}
	results := make([]DealResult, p.N)
	start := time.Now()
	Parallel(ctx, 0, p.N, p.Workers, func(i int) {
		results[i] = RunDeal(i, p.Seed, cfg, BotNames, i < p.Verbose, models, false)
	})
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r := aggregate(results, BotNames, time.Since(start))
	r.Seed, r.Fast, r.ModelUsed = p.Seed, p.Fast, p.Model != nil
	for i := 0; i < p.Verbose && i < p.N; i++ {
		r.Logs = append(r.Logs, results[i].Log)
	}
	return r, nil
}

func aggregate(rs []DealResult, names [3]string, elapsed time.Duration) *SimReport {
	type agg struct{ n, won, lost, sum int }
	byBid := map[*game.Bid]*agg{}
	var comp, kComp [game.NumComponents][2]int
	r := &SimReport{Deals: len(rs), Elapsed: elapsed, Names: names}
	for i, d := range rs {
		if d.Err != nil {
			r.Errors = append(r.Errors, DealError{Deal: i, Err: d.Err})
			continue
		}
		if d.Dur > r.MaxDeal {
			r.MaxDeal = d.Dur
		}
		a := byBid[d.Bid]
		if a == nil {
			a = &agg{}
			byBid[d.Bid] = a
		}
		a.n++
		a.sum += d.Res.Delta[d.Bidder]
		if d.Res.Delta[d.Bidder] > 0 {
			a.won++
		} else {
			a.lost++
		}
		for c := game.Component(0); c < game.NumComponents; c++ {
			switch d.Res.Comp[c] {
			case game.Won:
				comp[c][0]++
			case game.Lost:
				comp[c][1]++
			}
		}
		for s := 0; s < 3; s++ {
			r.Totals[s] += d.Res.Delta[s]
		}
		r.Kontras += d.Kontras
		r.KontraWon += d.KontraWon
		r.KontraLost += d.KontraLost
		for c := range kComp {
			kComp[c][0] += d.KComp[c][0]
			kComp[c][1] += d.KComp[c][1]
		}
		r.SelfRobs += d.SelfRob
		r.Bids += d.Bids
		if d.Res.GaveUp {
			r.GiveUps++
		}
	}
	for c := game.Component(0); c < game.NumComponents; c++ {
		if kComp[c][0]+kComp[c][1] > 0 {
			r.KontraByComponent = append(r.KontraByComponent, ComponentCount{c, kComp[c][0], kComp[c][1]})
		}
		if comp[c][0]+comp[c][1] > 0 {
			r.Components = append(r.Components, ComponentCount{c, comp[c][0], comp[c][1]})
		}
	}
	keys := make([]*game.Bid, 0, len(byBid))
	for b := range byBid {
		keys = append(keys, b)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].ID < keys[j].ID })
	for _, b := range keys {
		a := byBid[b]
		r.FinalBids = append(r.FinalBids, BidStat{Bid: b, Count: a.n, BidderWon: a.won,
			BidderLost: a.lost, AvgBidder: float64(a.sum) / float64(a.n)})
	}
	return r
}
