package main

import (
	"context"
	"flag"
	"fmt"
	"math"
	"os"
	"time"

	"ulti/bot"
	"ulti/service"
)

const defaultModel = "ulti_model.json"

// loadModel loads a model file ("" = no model, nil). Exits on a broken file.
func loadModel(path string) *bot.Model {
	if path == "" {
		return nil
	}
	m, err := bot.LoadModel(path)
	if err != nil {
		fmt.Println("ERROR loading the model:", err)
		os.Exit(1)
	}
	return m
}

// train: bots play against each other, every deal is reviewed with all
// cards known, and the model learns from the reviews (batch by batch, so a
// batch always plays with a fixed model and learning order is deterministic).
func train(args []string) {
	fs := flag.NewFlagSet("train", flag.ExitOnError)
	n := fs.Int("n", 2000, "number of deals")
	batch := fs.Int("batch", 100, "learn and save after this many deals")
	seed := fs.Int64("seed", time.Now().UnixNano()%1000000, "random seed")
	modelPath := fs.String("model", defaultModel, "model file (\"\" = in memory only)")
	fast := fs.Bool("fast", true, "weaker but faster bots")
	workers := fs.Int("workers", 0, "parallel workers (0 = number of CPUs)")
	fs.Parse(args)
	cfg := bot.DefaultConfig
	if *fast {
		cfg = bot.FastConfig
	}
	model := loadModel(*modelPath)
	if model == nil {
		model = bot.NewModel()
	}
	names := service.BotNames
	models := [3]*bot.Model{model, model, model}
	results := make([]service.DealResult, *batch)
	fmt.Printf("Training: %d deals, seed %d, model %q\n", *n, *seed, *modelPath)
	fmt.Println("     deals |   bidder avg |  luck avg (|avg|)        |   play avg | losses: unlucky")
	start := time.Now()
	for from := 0; from < *n; from += *batch {
		to := min(from+*batch, *n)
		service.Parallel(context.Background(), from, to, *workers, func(i int) {
			results[i-from] = service.RunDeal(i, *seed, cfg, names, false, models, true)
		})
		var cnt, act, luck, absLuck, play, losses, unlucky float64
		for i := 0; i < to-from; i++ {
			r := results[i]
			if r.Err != nil {
				fmt.Printf("ERROR in deal %d: %v\n", from+i, r.Err)
				continue
			}
			rv := r.Review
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
				fmt.Println("ERROR saving the model:", err)
				os.Exit(1)
			}
		}
		if cnt > 0 {
			fmt.Printf("  %8d | %+12.2f | %+8.2f (%5.2f)         | %+10.2f | %3.0f: %3.0f\n",
				to, act/cnt, luck/cnt, absLuck/cnt, play/cnt, losses, unlucky)
		}
	}
	fmt.Printf("Done: %v\n\n", time.Since(start).Round(time.Second))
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
	n := fs.Int("n", 600, "number of deals")
	seed := fs.Int64("seed", 99, "random seed (preferably not the training seed)")
	modelPath := fs.String("model", defaultModel, "the model to evaluate")
	fast := fs.Bool("fast", true, "weaker but faster bots")
	workers := fs.Int("workers", 0, "parallel workers (0 = number of CPUs)")
	fs.Parse(args)
	cfg := bot.DefaultConfig
	if *fast {
		cfg = bot.FastConfig
	}
	model := loadModel(*modelPath)
	if model == nil {
		fmt.Println("Give a model to evaluate: -model file")
		os.Exit(2)
	}
	names := service.BotNames
	diff := make([]float64, *n)
	errs := make([]error, *n)
	service.Parallel(context.Background(), 0, *n, *workers, func(i int) {
		k := i % 3
		var with [3]*bot.Model
		with[k] = model
		a := service.RunDeal(i, *seed, cfg, names, false, with, false)
		b := service.RunDeal(i, *seed, cfg, names, false, [3]*bot.Model{}, false)
		if a.Err != nil || b.Err != nil {
			errs[i] = fmt.Errorf("%v / %v", a.Err, b.Err)
			return
		}
		diff[i] = float64(a.Res.Delta[k] - b.Res.Delta[k])
	})
	var cnt, sum, sq, changed float64
	for i, d := range diff {
		if errs[i] != nil {
			fmt.Printf("ERROR in deal %d: %v\n", i, errs[i])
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
	fmt.Printf("Model (%d deals learned) vs. plain bot, %d duplicate deals:\n", model.Deals, int(cnt))
	fmt.Printf("  different result in %.0f deals\n", changed)
	fmt.Printf("  average gain with the model: %+.3f points / deal (± %.3f, 95%%: %+.3f … %+.3f)\n",
		mean, se, mean-1.96*se, mean+1.96*se)
}
