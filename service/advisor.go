package service

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"ulti/cards"
	"ulti/game"
)

// Situation is a decision point described by a caller who runs its own
// table: the public history of the deal plus the deciding seat's cards.
type Situation struct {
	Decision string       // one of Decisions()
	Seat     int          // deciding seat
	Dealer   int          // dealer seat
	Private  game.Private // the seat's own cards
	Events   []game.Event // public history, in order
	Defender *int         // rekontra: the defender seat it is against
}

// Answer is the bot's decision. Only the fields of the requested decision
// are set; a non-nil empty slice means "none" (no announcement, no kontra).
type Answer struct {
	Decision string
	Take     *bool            // take_talon
	Discard  []cards.Card     // bid
	Bid      *game.Bid        // bid
	Suit     *cards.Suit      // trump
	GiveUp   *bool            // give_up
	Suits    []cards.Suit     // announce
	Comps    []game.Component // kontra / rekontra
	Card     *cards.Card      // play
	Text     string           // Hungarian summary
	Seed     int64            // bot seed used: same situation + seed = same answer
	Model    bool             // the learned model was used
	Elapsed  time.Duration    // computing time

	selfRob bool // take_talon: the question was önrablás (for the text)
}

// Advise answers a decision with a fresh bot: it rebuilds the deal from the
// situation, checks that the engine would ask this decision now, and lets
// the bot decide.
func Advise(s Situation, opts BotOptions) (a *Answer, err error) {
	start := time.Now()
	d, ok := lookup(s.Decision)
	if !ok {
		return nil, InputErrorf("unknown decision %q (valid: %s)", s.Decision, strings.Join(Decisions(), ", "))
	}
	if err := checkSeats(s); err != nil {
		return nil, err
	}
	if adj, ok := d.(situationAdjuster); ok {
		adj.adjust(&s)
	}
	st, err := game.Rebuild(s.Seat, s.Dealer, s.Private, s.Events)
	if err != nil {
		return nil, &RuleError{Msg: err.Error()}
	}
	if err := d.check(newTable(st, s)); err != nil {
		var in *InputError
		if errors.As(err, &in) {
			return nil, err
		}
		return nil, &RuleError{Msg: err.Error()}
	}
	p, seed, modelUsed := NewBot(opts)

	defer func() {
		if r := recover(); r != nil {
			a, err = nil, fmt.Errorf("the bot failed to decide: %v", r)
		}
	}()
	ans := d.decide(p, st.View, s)
	ans.Decision = d.name()
	ans.Text = d.describe(ans)
	ans.Seed, ans.Model = seed, modelUsed
	ans.Elapsed = time.Since(start)
	return &ans, nil
}

// checkSeats validates every seat number in the situation (0, 1 or 2).
func checkSeats(s Situation) error {
	bad := func(what string, v int) error {
		if v < 0 || v > 2 {
			return InputErrorf("%s must be 0, 1 or 2, got %d", what, v)
		}
		return nil
	}
	if err := bad("seat", s.Seat); err != nil {
		return err
	}
	if err := bad("dealer", s.Dealer); err != nil {
		return err
	}
	if s.Defender != nil {
		if err := bad("defender", *s.Defender); err != nil {
			return err
		}
	}
	for i, e := range s.Events {
		if err := bad(fmt.Sprintf("events[%d].seat", i), e.Seat); err != nil {
			return err
		}
		if err := bad(fmt.Sprintf("events[%d].target", i), e.Target); err != nil {
			return err
		}
	}
	return nil
}
