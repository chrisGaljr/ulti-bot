package wire

import (
	"ulti/bot"
	"ulti/game"
	"ulti/service"
)

// DecisionRequest asks the bot what seat should do now. The caller runs the
// table; the request carries the public history plus the seat's own cards.
type DecisionRequest struct {
	Decision  string      `json:"decision"`
	Seat      int         `json:"seat"`
	Dealer    int         `json:"dealer"`
	Hand      []int       `json:"hand"`                 // seat's current cards (12 for "bid")
	Talon     []int       `json:"talon,omitempty"`      // the 2 talon cards, when seat holds the bid
	MyDiscard []int       `json:"my_discard,omitempty"` // the 2 cards seat itself put down last time
	Defender  *int        `json:"defender,omitempty"`   // rekontra: the defender seat it is against
	Events    []EventJSON `json:"events"`
	Fast      bool        `json:"fast,omitempty"`      // weaker but quicker bot
	Seed      *int64      `json:"seed,omitempty"`      // fixed seed: same request, same answer
	UseModel  *bool       `json:"use_model,omitempty"` // use the learned model (default true)
}

// DecisionResponse is the bot's decision. Only the fields of the requested
// decision are set.
type DecisionResponse struct {
	Decision   string           `json:"decision"`
	Seat       int              `json:"seat"`
	Take       *bool            `json:"take,omitempty"`       // take_talon
	Discard    []CardJSON       `json:"discard,omitempty"`    // bid
	Bid        *BidJSON         `json:"bid,omitempty"`        // bid
	Suit       *SuitJSON        `json:"suit,omitempty"`       // trump
	GiveUp     *bool            `json:"give_up,omitempty"`    // give_up
	Suits      *[]SuitJSON      `json:"suits,omitempty"`      // announce (empty: none)
	Components *[]ComponentJSON `json:"components,omitempty"` // kontra / rekontra (empty: none)
	Card       *CardJSON        `json:"card,omitempty"`       // play
	Text       string           `json:"text"`                 // Hungarian summary
	Seed       int64            `json:"seed"`
	ModelUsed  bool             `json:"model_used"`
	ElapsedMS  int64            `json:"elapsed_ms"`
}

// Decide decodes a request, asks service.Advise and encodes the answer.
// model is the learned model available to the bot (nil: none).
func Decide(req DecisionRequest, model *bot.Model) (*DecisionResponse, error) {
	s, err := req.situation()
	if err != nil {
		return nil, err
	}
	opts := service.BotOptions{Seed: req.Seed, Fast: req.Fast, Model: model,
		UseModel: req.UseModel == nil || *req.UseModel}
	a, err := service.Advise(s, opts)
	if err != nil {
		return nil, err
	}
	return newDecisionResponse(req.Seat, a), nil
}

func (req DecisionRequest) situation() (service.Situation, error) {
	s := service.Situation{Decision: req.Decision, Seat: req.Seat, Dealer: req.Dealer, Defender: req.Defender}
	var err error
	if s.Private.Hand, err = parseHand(req.Hand, "hand"); err != nil {
		return s, err
	}
	if s.Private.Talon, err = parseHand(req.Talon, "talon"); err != nil {
		return s, err
	}
	if s.Private.MyDiscard, err = parseHand(req.MyDiscard, "my_discard"); err != nil {
		return s, err
	}
	s.Events = make([]game.Event, 0, len(req.Events))
	for i, e := range req.Events {
		ge, err := e.toGame()
		if err != nil {
			return s, inputErr("events[%d]: %v", i, err)
		}
		s.Events = append(s.Events, ge)
	}
	return s, nil
}

// newDecisionResponse encodes every answer field that is set; it does not
// depend on which decision was asked.
func newDecisionResponse(seat int, a *service.Answer) *DecisionResponse {
	r := &DecisionResponse{Decision: a.Decision, Seat: seat, Take: a.Take, GiveUp: a.GiveUp,
		Text: a.Text, Seed: a.Seed, ModelUsed: a.Model, ElapsedMS: a.Elapsed.Milliseconds()}
	for _, c := range a.Discard {
		r.Discard = append(r.Discard, cardJSON(c))
	}
	if a.Bid != nil {
		b := bidJSON(a.Bid)
		r.Bid = &b
	}
	if a.Suit != nil {
		s := suitJSON(*a.Suit)
		r.Suit = &s
	}
	if a.Suits != nil {
		ss := []SuitJSON{}
		for _, s := range a.Suits {
			ss = append(ss, suitJSON(s))
		}
		r.Suits = &ss
	}
	if a.Comps != nil {
		cs := compsJSON(a.Comps)
		r.Components = &cs
	}
	if a.Card != nil {
		c := cardJSON(*a.Card)
		r.Card = &c
	}
	return r
}
