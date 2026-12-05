package service

import (
	"time"

	"ulti/bot"
	"ulti/game"
)

// BotOptions selects how the advising bot is built.
type BotOptions struct {
	Seed     *int64     // nil: a new seed from the clock (returned in the answer)
	Fast     bool       // weaker but quicker bot
	UseModel bool       // use Model when it is set
	Model    *bot.Model // learned model (nil: none)
}

// NewBot builds the bot that answers one decision. It returns the seed it
// used and whether the learned model is in use.
func NewBot(o BotOptions) (p game.Player, seed int64, modelUsed bool) {
	seed = time.Now().UnixNano()
	if o.Seed != nil {
		seed = *o.Seed
	}
	cfg := bot.DefaultConfig
	if o.Fast {
		cfg = bot.FastConfig
	}
	b := bot.New("bot", seed, cfg)
	modelUsed = o.UseModel && o.Model != nil
	if modelUsed {
		b.SetModel(o.Model)
	}
	return b, seed, modelUsed
}
