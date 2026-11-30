package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"runtime"
	"sync"
	"time"

	"ulti/bot"
)

const (
	defaultModel  = "ulti_model.json"
	reviewSamples = 64 // play-outs per review estimate
)

// loadModel loads a model file ("" = no model, nil). Exits on a broken file.
func loadModel(path string) *bot.Model {
	if path == "" {
		return nil
	}
	m, err := bot.LoadModel(path)
	if err != nil {
		fmt.Println("HIBA a modell betöltésekor:", err)
		os.Exit(1)
	}
	return m
}

// parallel runs f(i) for i in [from, to) on the given number of workers.
func parallel(from, to, workers int, f func(i int)) {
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
		jobs <- i
	}
	close(jobs)
	wg.Wait()
}

// train: bots play against each other, every deal is reviewed with all
// cards known, and the model learns from the reviews (batch by batch, so a
// batch always plays with a fixed model and learning order is deterministic).
func train(args []string) {
	fs := flag.NewFlagSet("train", flag.ExitOnError)
	n := fs.Int("n", 2000, "leosztások száma")
	batch := fs.Int("batch", 100, "ennyi leosztásonként tanul és ment")
	seed := fs.Int64("seed", time.Now().UnixNano()%1000000, "véletlen mag")
	modelPath := fs.String("model", defaultModel, "modell fájl (\"\" = csak memóriában)")
	fast := fs.Bool("fast", true, "gyorsabb, gyengébb botok")
	workers := fs.Int("workers", 0, "párhuzamos szálak (0 = CPU-k száma)")
	fs.Parse(args)
	cfg := bot.DefaultConfig
	if *fast {
		cfg = bot.FastConfig
	}
	if *workers <= 0 {
		*workers = runtime.NumCPU()
	}
	model := loadModel(*modelPath)
	if model == nil {
		model = bot.NewModel()
	}
	names := [3]string{"Bot-A", "Bot-B", "Bot-C"}
	models := [3]*bot.Model{model, model, model}
	results := make([]dealStats, *batch)
	fmt.Printf("Tanítás: %d leosztás, mag %d, modell %q\n", *n, *seed, *modelPath)
	fmt.Println("  leosztás | felvevő átl. | szerencse átl. (|átl.|) | játék átl. | bukások: ebből pech")
	start := time.Now()
	for from := 0; from < *n; from += *batch {
		to := min(from+*batch, *n)
		parallel(from, to, *workers, func(i int) {
			results[i-from] = runOne(i, *seed, cfg, names, false, models, true)
		})
		var cnt, act, luck, absLuck, play, losses, unlucky float64
		for i := 0; i < to-from; i++ {
			r := results[i]
			if r.err != nil {
				fmt.Printf("HIBA a(z) %d. leosztásban: %v\n", from+i, r.err)
				continue
			}
			rv := r.review
			if rv == nil {
				continue
			}
			model.Learn(rv)
			cnt++
			act += rv.Actual
			luck += rv.Luck()
			absLuck += math.Abs(rv.Luck())
			play += rv.Play()
			if rv.Actual < 0 {
				losses++
				if rv.Luck() < 0 && rv.Luck() <= rv.Play() {
					unlucky++
				}
			}
		}
		if *modelPath != "" {
			if err := model.Save(*modelPath); err != nil {
				fmt.Println("HIBA a modell mentésekor:", err)
				os.Exit(1)
			}
		}
		if cnt > 0 {
			fmt.Printf("  %8d | %+12.2f | %+8.2f (%5.2f)         | %+10.2f | %3.0f: %3.0f\n",
				to, act/cnt, luck/cnt, absLuck/cnt, play/cnt, losses, unlucky)
		}
	}
	fmt.Printf("Kész: %v\n\n", time.Since(start).Round(time.Second))
	for _, l := range model.Summary() {
		fmt.Println(l)
	}
}

// eval measures whether the model helps, duplicate style: every deal is
// played twice with the same cards and bot seeds — once with one seat using
// the model (the others without), once with nobody using it — and the
// difference in that seat's result is averaged.
func eval(args []string) {
	fs := flag.NewFlagSet("eval", flag.ExitOnError)
	n := fs.Int("n", 600, "leosztások száma")
	seed := fs.Int64("seed", 99, "véletlen mag (lehetőleg ne a tanításé)")
	modelPath := fs.String("model", defaultModel, "a mérendő modell")
	fast := fs.Bool("fast", true, "gyorsabb, gyengébb botok")
	workers := fs.Int("workers", 0, "párhuzamos szálak (0 = CPU-k száma)")
	fs.Parse(args)
	cfg := bot.DefaultConfig
	if *fast {
		cfg = bot.FastConfig
	}
	if *workers <= 0 {
		*workers = runtime.NumCPU()
	}
	model := loadModel(*modelPath)
	if model == nil {
		fmt.Println("Adj meg egy modellt: -model fájl")
		os.Exit(2)
	}
	names := [3]string{"Bot-A", "Bot-B", "Bot-C"}
	diff := make([]float64, *n)
	errs := make([]error, *n)
	parallel(0, *n, *workers, func(i int) {
		k := i % 3
		var with [3]*bot.Model
		with[k] = model
		a := runOne(i, *seed, cfg, names, false, with, false)
		b := runOne(i, *seed, cfg, names, false, [3]*bot.Model{}, false)
		if a.err != nil || b.err != nil {
			errs[i] = fmt.Errorf("%v / %v", a.err, b.err)
			return
		}
		diff[i] = float64(a.res.Delta[k] - b.res.Delta[k])
	})
	var cnt, sum, sq, changed float64
	for i, d := range diff {
		if errs[i] != nil {
			fmt.Printf("HIBA a(z) %d. leosztásban: %v\n", i, errs[i])
			continue
		}
		cnt++
		sum += d
		sq += d * d
		if d != 0 {
			changed++
		}
	}
	mean := sum / cnt
	se := math.Sqrt((sq/cnt - mean*mean) / cnt)
	fmt.Printf("Modell (%d tanult leosztás) vs. alap bot, %d páros leosztás:\n", model.Deals, int(cnt))
	fmt.Printf("  eltérő eredmény: %.0f leosztásban\n", changed)
	fmt.Printf("  átlagos nyereség a modellel: %+.3f pont / leosztás (± %.3f, 95%%: %+.3f … %+.3f)\n",
		mean, se, mean-1.96*se, mean+1.96*se)
}
