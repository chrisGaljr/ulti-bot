// Command ulti: play Ulti against two bots, or simulate bot-only games.
//
//	ulti play [-seed N] [-fast]
//	ulti sim  [-n 200] [-seed 1] [-v 1] [-fast] [-workers 0] [-model f]
//	ulti train [-n 2000] [-batch 100] [-model ulti_model.json] [-fast]
//	ulti eval [-n 600] [-model ulti_model.json] [-fast]
package main

import (
	"flag"
	"fmt"
	"math/rand"
	"os"
	"runtime"
	"sort"
	"sync"
	"time"

	"ulti/bot"
	"ulti/cards"
	"ulti/game"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "play":
		play(os.Args[2:])
	case "sim":
		sim(os.Args[2:])
	case "train":
		train(os.Args[2:])
	case "eval":
		eval(os.Args[2:])
	default:
		usage()
	}
}

func usage() {
	fmt.Println("Használat:\n  ulti play [-seed N] [-fast] [-model ulti_model.json] [-learn=true]\n  ulti sim [-n 200] [-seed 1] [-v 0] [-fast] [-workers 0] [-model f]\n  ulti train [-n 2000] [-batch 100] [-seed 1] [-model ulti_model.json] [-fast]\n  ulti eval [-n 600] [-seed 99] [-model ulti_model.json] [-fast]")
	os.Exit(2)
}

func play(args []string) {
	fs := flag.NewFlagSet("play", flag.ExitOnError)
	seed := fs.Int64("seed", time.Now().UnixNano(), "véletlen mag")
	fast := fs.Bool("fast", false, "gyorsabb, gyengébb botok")
	modelPath := fs.String("model", defaultModel, "tanult modell fájl (\"\" = nincs)")
	learn := fs.Bool("learn", true, "a botok tanuljanak a leosztásokból")
	fs.Parse(args)
	cfg := bot.DefaultConfig
	if *fast {
		cfg = bot.FastConfig
	}
	model := loadModel(*modelPath)
	rng := rand.New(rand.NewSource(*seed))
	reviewRng := rand.New(rand.NewSource(*seed + 3))
	human := NewHuman("Te")
	botA, botB := bot.New("Bot-Anna", *seed+1, cfg), bot.New("Bot-Béla", *seed+2, cfg)
	botA.SetModel(model)
	botB.SetModel(model)
	players := [3]game.Player{human, botA, botB}
	names := [3]string{}
	for i, p := range players {
		names[i] = p.Name()
	}
	human.names = names
	total := [3]int{}
	for dealer := 0; ; dealer = (dealer + 1) % 3 {
		d := &game.Deal{Players: players, Dealer: dealer}
		fmt.Println()
		res, err := d.Run(rng)
		if err != nil {
			fmt.Println("HIBA:", err)
			return
		}
		for i := range total {
			total[i] += res.Delta[i]
		}
		preds := append(append([]bot.Prediction(nil), botA.Predictions()...), botB.Predictions()...)
		if rv, ok := bot.ReviewDeal(d, preds, d.Holder != 0, reviewSamples, reviewRng); ok {
			fmt.Println(rv.Verdict(names))
			if *learn && *modelPath != "" {
				model.Learn(rv)
				if err := model.Save(*modelPath); err != nil {
					fmt.Println("HIBA a modell mentésekor:", err)
				}
			}
		}
		fmt.Printf("Állás: %s %+d, %s %+d, %s %+d\n", names[0], total[0], names[1], total[1], names[2], total[2])
		if !human.yesNo("Új leosztás?") {
			return
		}
	}
}

type dealStats struct {
	res                   game.Result
	bid                   *game.Bid
	bidder                int
	trump                 cards.Suit
	kontras               int
	kontraWon, kontraLost int // kontra'd components: won / lost by the bidder
	kComp                 [game.NumComponents][2]int
	dur                   time.Duration
	err                   error
	log                   []string
	selfRob               int
	bids                  int
	review                *bot.Review
}

func sim(args []string) {
	fs := flag.NewFlagSet("sim", flag.ExitOnError)
	n := fs.Int("n", 200, "leosztások száma")
	seed := fs.Int64("seed", 1, "véletlen mag")
	verbose := fs.Int("v", 0, "ennyi leosztás teljes naplóját írja ki")
	fast := fs.Bool("fast", false, "gyorsabb, gyengébb botok")
	workers := fs.Int("workers", 0, "párhuzamos szálak (0 = CPU-k száma)")
	kontra := fs.Float64("kontra", 0, "kontra küszöb (bukási valószínűség), 0 = alapértelmezett")
	modelPath := fs.String("model", "", "tanult modell használata (nem frissíti)")
	fs.Parse(args)
	model := loadModel(*modelPath)
	cfg := bot.DefaultConfig
	if *fast {
		cfg = bot.FastConfig
	}
	if *kontra > 0 {
		cfg.KontraProb = *kontra
	}
	if *workers <= 0 {
		*workers = runtime.NumCPU()
	}
	names := [3]string{"Bot-A", "Bot-B", "Bot-C"}
	results := make([]dealStats, *n)
	var wg sync.WaitGroup
	jobs := make(chan int)
	start := time.Now()
	for w := 0; w < *workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				results[i] = runOne(i, *seed, cfg, names, i < *verbose, [3]*bot.Model{model, model, model}, false)
			}
		}()
	}
	for i := 0; i < *n; i++ {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	elapsed := time.Since(start)

	for i := 0; i < *verbose && i < *n; i++ {
		for _, l := range results[i].log {
			fmt.Println(l)
		}
		fmt.Println()
	}
	report(results, names, elapsed)
}

func runOne(i int, seed int64, cfg bot.Config, names [3]string, keepLog bool, models [3]*bot.Model, review bool) dealStats {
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
	var st dealStats
	d.Log = func(e game.Event) {
		switch e.Kind {
		case game.EvKontra:
			st.kontras++
		case game.EvSelfRob:
			st.selfRob++
		case game.EvBid:
			st.bids++
		}
		if keepLog {
			st.log = append(st.log, game.Describe(e, names))
		}
	}
	t0 := time.Now()
	res, err := d.Run(rng)
	st.dur = time.Since(t0)
	st.err = err
	st.res = res
	st.bid = d.Bid
	st.bidder = d.Holder
	st.trump = d.Trump
	if err == nil {
		for _, p := range d.Bid.Parts {
			if d.Kontra[(d.Holder+1)%3][p.Comp] > 1 || d.Kontra[(d.Holder+2)%3][p.Comp] > 1 {
				if res.Comp[p.Comp] == game.Won {
					st.kontraWon++
					st.kComp[p.Comp][0]++
				} else {
					st.kontraLost++
					st.kComp[p.Comp][1]++
				}
			}
		}
		if e := checkInvariants(d); e != nil {
			st.err = e
		}
		if review && st.err == nil {
			var preds []bot.Prediction
			for _, b := range bots {
				preds = append(preds, b.Predictions()...)
			}
			st.review, _ = bot.ReviewDeal(d, preds, true, reviewSamples, rand.New(rand.NewSource(base+11)))
		}
	}
	return st
}

// checkInvariants verifies the finished deal is consistent.
func checkInvariants(d *game.Deal) error {
	r := d.Result
	if r.Delta[0]+r.Delta[1]+r.Delta[2] != 0 {
		return fmt.Errorf("nem nullaösszegű elszámolás: %v", r.Delta)
	}
	if r.GaveUp {
		return nil
	}
	ps := d.PS
	all := d.Talon
	tricks := 0
	for s := 0; s < 3; s++ {
		if ps.Hands[s] != 0 {
			return fmt.Errorf("maradt lap a kézben: %v", ps.Hands[s])
		}
		if all&ps.Taken[s] != 0 {
			return fmt.Errorf("duplikált lap")
		}
		all |= ps.Taken[s]
		tricks += ps.Tricks[s]
	}
	if all != cards.FullDeck || d.Talon.Count() != 2 {
		return fmt.Errorf("nem stimmel a 32 lap")
	}
	if tricks != 10 {
		return fmt.Errorf("ütések száma %d", tricks)
	}
	if r.BidderPoints+r.DefenderPoints < 90 {
		return fmt.Errorf("pontok összege kevesebb mint 90: %d+%d", r.BidderPoints, r.DefenderPoints)
	}
	return nil
}

func report(rs []dealStats, names [3]string, elapsed time.Duration) {
	type agg struct{ n, won, lost, sum int }
	byBid := map[*game.Bid]*agg{}
	var comp [game.NumComponents][2]int
	total := [3]int{}
	errs := 0
	kontras, giveUps, selfRobs, bids := 0, 0, 0, 0
	kWon, kLost := 0, 0
	var kComp [game.NumComponents][2]int
	var maxDur time.Duration
	for i, r := range rs {
		if r.err != nil {
			errs++
			fmt.Printf("HIBA a(z) %d. leosztásban: %v\n", i, r.err)
			continue
		}
		if r.dur > maxDur {
			maxDur = r.dur
		}
		a := byBid[r.bid]
		if a == nil {
			a = &agg{}
			byBid[r.bid] = a
		}
		a.n++
		a.sum += r.res.Delta[r.bidder]
		if r.res.Delta[r.bidder] > 0 {
			a.won++
		} else {
			a.lost++
		}
		for c := game.Component(0); c < game.NumComponents; c++ {
			switch r.res.Comp[c] {
			case game.Won:
				comp[c][0]++
			case game.Lost:
				comp[c][1]++
			}
		}
		for s := 0; s < 3; s++ {
			total[s] += r.res.Delta[s]
		}
		kontras += r.kontras
		kWon += r.kontraWon
		kLost += r.kontraLost
		for c := range kComp {
			kComp[c][0] += r.kComp[c][0]
			kComp[c][1] += r.kComp[c][1]
		}
		selfRobs += r.selfRob
		bids += r.bids
		if r.res.GaveUp {
			giveUps++
		}
	}
	fmt.Printf("=== Szimuláció: %d leosztás, %v (átl. %v / leosztás, max %v) ===\n",
		len(rs), elapsed.Round(time.Millisecond), (elapsed / time.Duration(max(1, len(rs)))).Round(time.Millisecond), maxDur.Round(time.Millisecond))
	fmt.Printf("Hibák / szabálysértések: %d\n", errs)
	fmt.Printf("Licitek összesen: %d, önrablás: %d, kontra: %d, feladás: %d\n", bids, selfRobs, kontras, giveUps)
	fmt.Printf("Kontrázott vállalások: felvevő teljesítette %d, bukta %d\n", kWon, kLost)
	for c := game.Component(0); c < game.NumComponents; c++ {
		if kComp[c][0]+kComp[c][1] > 0 {
			fmt.Printf("  kontrázott %-10s teljesítve %d, bukott %d\n", c, kComp[c][0], kComp[c][1])
		}
	}
	fmt.Println("\nVégső licitek (darab, felvevő nyert/vesztett, felvevő átl. eredménye):")
	keys := make([]*game.Bid, 0, len(byBid))
	for b := range byBid {
		keys = append(keys, b)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].ID < keys[j].ID })
	for _, b := range keys {
		a := byBid[b]
		fmt.Printf("  %-42s %4d   %4d / %-4d  %+6.2f\n", b.Name, a.n, a.won, a.lost, float64(a.sum)/float64(a.n))
	}
	fmt.Println("\nVállalások teljesítése (teljesítve / bukott):")
	for c := game.Component(0); c < game.NumComponents; c++ {
		if comp[c][0]+comp[c][1] > 0 {
			fmt.Printf("  %-10s %4d / %d\n", c, comp[c][0], comp[c][1])
		}
	}
	fmt.Printf("\nVégeredmény: %s %+d, %s %+d, %s %+d (összeg %d)\n",
		names[0], total[0], names[1], total[1], names[2], total[2], total[0]+total[1]+total[2])
}
