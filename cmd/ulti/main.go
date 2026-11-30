// Command ulti: play Ulti against two bots, simulate bot-only games, or
// serve the bot over HTTP.
//
//	ulti play [-seed N] [-fast]
//	ulti sim  [-n 200] [-seed 1] [-v 1] [-fast] [-workers 0] [-model f]
//	ulti train [-n 2000] [-batch 100] [-model ulti_model.json] [-fast]
//	ulti eval [-n 600] [-model ulti_model.json] [-fast]
//	ulti advise [-model ulti_model.json] [request.json]
//	ulti serve [-addr :8080] [-model ulti_model.json]
//
// sim, advise and serve share their logic (package service) and advise and
// serve their JSON format (package wire): the API gives the same answers as
// the command line.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"os"
	"time"

	"ulti/bot"
	"ulti/game"
	"ulti/service"
	"ulti/wire"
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
	case "advise":
		advise(os.Args[2:])
	case "serve":
		serve(os.Args[2:])
	default:
		usage()
	}
}

func usage() {
	fmt.Println("Usage:\n  ulti play [-seed N] [-fast] [-model ulti_model.json] [-learn=true]\n  ulti sim [-n 200] [-seed 1] [-v 0] [-fast] [-workers 0] [-model f]\n  ulti train [-n 2000] [-batch 100] [-seed 1] [-model ulti_model.json] [-fast]\n  ulti eval [-n 600] [-seed 99] [-model ulti_model.json] [-fast]\n  ulti advise [-model ulti_model.json] [request.json]   (JSON request from a file or stdin)\n  ulti serve [-addr :8080] [-model ulti_model.json] [-cors *] [-max-sim 2000]\nRun a command with -h for its flags.")
	os.Exit(2)
}

func play(args []string) {
	fs := flag.NewFlagSet("play", flag.ExitOnError)
	seed := fs.Int64("seed", time.Now().UnixNano(), "random seed")
	fast := fs.Bool("fast", false, "weaker but faster bots")
	modelPath := fs.String("model", defaultModel, "learned model file (\"\" = none)")
	learn := fs.Bool("learn", true, "the bots learn from the deals (updates the model file)")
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
			fmt.Println("ERROR:", err)
			return
		}
		for i := range total {
			total[i] += res.Delta[i]
		}
		preds := append(append([]bot.Prediction(nil), botA.Predictions()...), botB.Predictions()...)
		if rv, ok := bot.ReviewDeal(d, preds, d.Holder != 0, service.ReviewSamples, reviewRng); ok {
			fmt.Println(rv.Verdict(names))
			if *learn && *modelPath != "" {
				model.Learn(rv)
				if err := model.Save(*modelPath); err != nil {
					fmt.Println("ERROR saving the model:", err)
				}
			}
		}
		fmt.Printf("Állás: %s %+d, %s %+d, %s %+d\n", names[0], total[0], names[1], total[1], names[2], total[2])
		if !human.yesNo("Új leosztás?") {
			return
		}
	}
}

func sim(args []string) {
	fs := flag.NewFlagSet("sim", flag.ExitOnError)
	n := fs.Int("n", service.DefaultSimDeals, "number of deals")
	seed := fs.Int64("seed", service.DefaultSimSeed, "random seed")
	verbose := fs.Int("v", 0, "print the full log of this many deals")
	fast := fs.Bool("fast", false, "weaker but faster bots")
	workers := fs.Int("workers", 0, "parallel workers (0 = number of CPUs)")
	kontra := fs.Float64("kontra", 0, "kontra threshold (probability the bidder fails), 0 = default")
	modelPath := fs.String("model", "", "use a learned model (read-only)")
	fs.Parse(args)
	r, err := service.Simulate(context.Background(), service.SimParams{
		N: *n, Seed: *seed, Verbose: *verbose, Fast: *fast, Workers: *workers, Kontra: *kontra,
		Model: loadModel(*modelPath),
	})
	if err != nil {
		fmt.Println("ERROR:", err)
		os.Exit(2)
	}
	for _, log := range r.Logs {
		for _, l := range log {
			fmt.Println(l)
		}
		fmt.Println()
	}
	fmt.Print(service.FormatSim(r))
}

// advise answers one bot decision request (the same JSON as the API's
// POST /api/v1/bot/decision) from a file or stdin.
func advise(args []string) {
	fs := flag.NewFlagSet("advise", flag.ExitOnError)
	modelPath := fs.String("model", defaultModel, "learned model file (\"\" = none)")
	fs.Parse(args)
	in := io.Reader(os.Stdin)
	if fs.NArg() > 0 {
		f, err := os.Open(fs.Arg(0))
		if err != nil {
			fmt.Fprintln(os.Stderr, "ERROR:", err)
			os.Exit(1)
		}
		defer f.Close()
		in = f
	}
	var req wire.DecisionRequest
	dec := json.NewDecoder(in)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		fmt.Fprintln(os.Stderr, "ERROR: invalid JSON request:", err)
		os.Exit(2)
	}
	resp, err := wire.Decide(req, loadModel(*modelPath))
	if err != nil {
		fmt.Fprintln(os.Stderr, "ERROR:", err)
		os.Exit(2)
	}
	out := json.NewEncoder(os.Stdout)
	out.SetIndent("", "  ")
	out.Encode(resp)
}
