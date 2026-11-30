package service

import "ulti/game"

// A decider handles one kind of decision end to end: when it may be asked,
// how the bot answers it, and how the answer reads in Hungarian. Adding a
// decision means writing a new decider and listing it in registry; nothing
// else changes.
type decider interface {
	name() string
	// check reports why the engine would not ask this decision now.
	check(t *table) error
	// decide asks the bot.
	decide(p game.Player, v *game.View, s Situation) Answer
	// describe renders the answer in Hungarian.
	describe(a Answer) string
}

// situationAdjuster is implemented by deciders that normalise the input
// before the deal is rebuilt.
type situationAdjuster interface {
	adjust(s *Situation)
}

// registry lists every decision, in the order of a deal.
var registry = []decider{
	takeTalon{}, chooseBid{}, chooseTrump{},
	giveUp{}, announce{}, kontra{}, rekontra{}, playCard{},
}

// Decisions lists the names of every supported decision.
func Decisions() []string {
	out := make([]string, len(registry))
	for i, d := range registry {
		out[i] = d.name()
	}
	return out
}

func lookup(name string) (decider, bool) {
	for _, d := range registry {
		if d.name() == name {
			return d, true
		}
	}
	return nil, false
}
