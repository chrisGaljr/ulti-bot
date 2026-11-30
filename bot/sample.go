package bot

import (
	"math/rand"

	"ulti/cards"
	"ulti/game"
)

// knowledge is what a seat can infer about hidden cards during play.
type knowledge struct {
	cannot   [3]cards.Hand // cards a seat certainly does not hold
	size     [3]int        // current hand sizes
	known    [3]cards.Hand // hands known exactly (own, or open in terített)
	hidden   [3]bool       // seats whose hand is not known
	playedBy [3]cards.Hand // cards each seat has played
	talon    cards.Hand    // known talon (bidder only)
	unknown  cards.Hand    // cards whose location is unknown
}

// infer replays the public card plays of the deal and derives void / "no
// higher card" constraints from the follow, trump and overtake rules.
func infer(v *game.View) knowledge {
	ps := v.Play
	var k knowledge
	replay := game.NewPlayState(ps.Bid, ps.Bidder, ps.Trump, [3]cards.Hand{cards.FullDeck, cards.FullDeck, cards.FullDeck})
	nt := replay.NoTrump()
	inPlay := false
	for _, e := range v.Events {
		if e.Kind == game.EvTrump {
			inPlay = true
		}
		if !inPlay || e.Kind != game.EvPlay {
			continue
		}
		s, c := e.Seat, e.Card
		if replay.TrickN > 0 {
			led := replay.Trick[0].Suit()
			best := replay.Trick[replay.WinningIndex()]
			if c.Suit() != led {
				k.cannot[s] |= cards.SuitMask(led)
				if !nt {
					if c.Suit() != replay.Trump {
						k.cannot[s] |= cards.SuitMask(replay.Trump)
					} else if best.Suit() == replay.Trump && c.Strength(false) < best.Strength(false) {
						k.cannot[s] |= higherInSuit(replay.Trump, best, false)
					}
				}
			} else if best.Suit() == led && c.Strength(nt) < best.Strength(nt) {
				k.cannot[s] |= higherInSuit(led, best, nt)
			}
		}
		if !nt && replay.UltiRule() && c == replay.TrumpSeven() {
			k.cannot[s] |= cards.SuitMask(replay.Trump)
		}
		replay.Play(c)
		k.playedBy[s] = k.playedBy[s].Add(c)
	}
	n := 10 - ps.TrickNo
	for s := 0; s < 3; s++ {
		k.size[s] = n
	}
	for i := 0; i < ps.TrickN; i++ {
		k.size[ps.SeatOfTrickCard(i)]--
	}
	k.known[v.Seat] = v.Hand
	for s := 0; s < 3; s++ {
		if v.Visible[s] {
			k.known[s] = ps.Hands[s]
		}
		k.hidden[s] = s != v.Seat && !v.Visible[s]
	}
	if v.Seat == ps.Bidder {
		k.talon = v.Talon
	}
	k.unknown = cards.FullDeck &^ ps.Played &^ k.talon
	for s := 0; s < 3; s++ {
		k.unknown &^= k.known[s]
	}
	return k
}

func higherInSuit(s cards.Suit, c cards.Card, nt bool) cards.Hand {
	var out cards.Hand
	for _, x := range cards.SuitMask(s).Cards() {
		if x.Strength(nt) > c.Strength(nt) {
			out = out.Add(x)
		}
	}
	return out
}

// sampleWorld deals the unknown cards to the hidden seats (and the talon, if
// the talon is unknown) respecting counts and constraints. Returns hands and
// the talon.
//
// When the bidder's hand is hidden, worlds are rejected (up to a limit) unless
// the bidder's original hand plausibly supports the bid: bots read the
// auction instead of assuming a random hand.
func sampleWorld(k *knowledge, v *game.View, rng *rand.Rand) ([3]cards.Hand, cards.Hand) {
	bidder := v.Play.Bidder
	if !k.hidden[bidder] {
		return sampleRaw(k, v, rng)
	}
	var hands [3]cards.Hand
	var talon cards.Hand
	for try := 0; try < 300; try++ {
		hands, talon = sampleRaw(k, v, rng)
		if feasible(v.Play.Bid, v.Play.Trump, hands[bidder]|k.playedBy[bidder]) {
			break
		}
	}
	return hands, talon
}

func sampleRaw(k *knowledge, v *game.View, rng *rand.Rand) ([3]cards.Hand, cards.Hand) {
	type slot struct {
		seat   int // 3 = talon
		need   int
		cannot cards.Hand
	}
	var slots []slot
	for s := 0; s < 3; s++ {
		if k.hidden[s] {
			slots = append(slots, slot{seat: s, need: k.size[s], cannot: k.cannot[s]})
		}
	}
	talonKnown := v.Seat == v.Play.Bidder
	if !talonKnown {
		slots = append(slots, slot{seat: 3, need: 2})
	}
	unknown := k.unknown.Cards()
	for attempt := 0; attempt < 60; attempt++ {
		ignore := attempt >= 50 // fall back to unconstrained
		rng.Shuffle(len(unknown), func(i, j int) { unknown[i], unknown[j] = unknown[j], unknown[i] })
		// Most constrained cards first.
		order := make([]cards.Card, len(unknown))
		copy(order, unknown)
		elig := func(c cards.Card) int {
			n := 0
			for _, sl := range slots {
				if ignore || !sl.cannot.Has(c) {
					n++
				}
			}
			return n
		}
		insertionSortBy(order, elig)
		var hands [3]cards.Hand
		var talon cards.Hand
		need := make([]int, len(slots))
		for i, sl := range slots {
			need[i] = sl.need
		}
		ok := true
		for _, c := range order {
			total := 0
			for i, sl := range slots {
				if need[i] > 0 && (ignore || !sl.cannot.Has(c)) {
					total += need[i]
				}
			}
			if total == 0 {
				ok = false
				break
			}
			r := rng.Intn(total)
			for i, sl := range slots {
				if need[i] > 0 && (ignore || !sl.cannot.Has(c)) {
					if r < need[i] {
						need[i]--
						if sl.seat == 3 {
							talon = talon.Add(c)
						} else {
							hands[sl.seat] = hands[sl.seat].Add(c)
						}
						break
					}
					r -= need[i]
				}
			}
		}
		if !ok {
			continue
		}
		for s := 0; s < 3; s++ {
			if !k.hidden[s] {
				hands[s] = k.known[s]
			}
		}
		if talonKnown {
			talon = k.talon
		}
		return hands, talon
	}
	panic("bot: could not sample a world")
}

func insertionSortBy(cs []cards.Card, key func(cards.Card) int) {
	keys := make([]int, len(cs))
	for i, c := range cs {
		keys[i] = key(c)
	}
	for i := 1; i < len(cs); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
			cs[j], cs[j-1] = cs[j-1], cs[j]
		}
	}
}
