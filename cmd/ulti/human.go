package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"

	"ulti/cards"
	"ulti/game"
)

// Human is a terminal player.
type Human struct {
	name  string
	in    *bufio.Reader
	names [3]string
}

func NewHuman(name string) *Human { return &Human{name: name, in: bufio.NewReader(os.Stdin)} }

func (h *Human) Name() string { return h.name }

func (h *Human) Notify(e game.Event) {
	if s := game.Describe(e, h.names); s != "" {
		fmt.Println(s)
	}
}

func (h *Human) readLine(prompt string) string {
	fmt.Print(prompt)
	line, err := h.in.ReadString('\n')
	if err != nil && line == "" {
		fmt.Println("\nVége a bemenetnek, kilépés.")
		os.Exit(0)
	}
	return strings.TrimSpace(line)
}

func (h *Human) readInt(prompt string, lo, hi int) int {
	for {
		s := h.readLine(prompt)
		n, err := strconv.Atoi(s)
		if err == nil && n >= lo && n <= hi {
			return n
		}
		fmt.Printf("Adj meg egy számot %d és %d között.\n", lo, hi)
	}
}

func (h *Human) yesNo(prompt string) bool {
	for {
		s := strings.ToLower(h.readLine(prompt + " (i/n): "))
		if s == "i" || s == "igen" {
			return true
		}
		if s == "n" || s == "nem" {
			return false
		}
	}
}

func showHand(title string, hand cards.Hand, nt bool, legal ...cards.Hand) []cards.Card {
	cs := hand.Sorted(nt)
	fmt.Println(title)
	for i, c := range cs {
		mark := " "
		if len(legal) > 0 && legal[0].Has(c) {
			mark = "*"
		}
		fmt.Printf(" %s[%2d] %s\n", mark, i+1, c)
	}
	return cs
}

func (h *Human) TakeTalon(v *game.View) bool {
	showHand("A lapjaid:", v.Hand, false)
	if v.Holder == v.Seat {
		fmt.Printf("Mindenki passzolt a(z) %s licitedre. Talonod: %s\n", v.Bid.Name, v.Talon)
		return h.yesNo("Önrablás (felveszed újra a talont és többet vállalsz)?")
	}
	fmt.Printf("Jelenlegi licit: %s (%s), %s\n", v.Bid.Name, v.Bid.ValueString(), h.names[v.Holder])
	return h.yesNo("Felveszed a talont (különben passz)?")
}

func (h *Human) ChooseBid(v *game.View) ([2]cards.Card, *game.Bid) {
	cs := showHand("A 12 lapod:", v.Hand, false)
	var disc [2]cards.Card
	for {
		a := h.readInt("Első letett lap sorszáma: ", 1, len(cs))
		b := h.readInt("Második letett lap sorszáma: ", 1, len(cs))
		if a != b {
			disc = [2]cards.Card{cs[a-1], cs[b-1]}
			break
		}
		fmt.Println("Két különböző lapot tegyél le.")
	}
	rest := v.Hand.Remove(disc[0]).Remove(disc[1])
	var legal []*game.Bid
	for _, b := range game.Bids {
		if b.Beats(v.Bid) && game.ValidBidForHand(b, rest) {
			legal = append(legal, b)
		}
	}
	fmt.Println("Választható licitek:")
	for i, b := range legal {
		fmt.Printf("  [%2d] %-45s %s\n", i+1, b.Name, b.ValueString())
	}
	n := h.readInt("Licit sorszáma: ", 1, len(legal))
	return disc, legal[n-1]
}

func (h *Human) ChooseTrump(v *game.View) cards.Suit {
	opts := game.TrumpOptions(v.Bid, v.Hand)
	showHand("A lapjaid:", v.Hand, false)
	fmt.Println("Válassz adut:")
	for i, s := range opts {
		fmt.Printf("  [%d] %s\n", i+1, s)
	}
	return opts[h.readInt("Adu: ", 1, len(opts))-1]
}

func (h *Human) GiveUp(v *game.View) bool {
	return h.yesNo(fmt.Sprintf("Feladod a játékot (kontrázva fizetsz: %d / védő)?", 2*v.Bid.Total()))
}

func (h *Human) Announce(v *game.View) []cards.Suit {
	var out []cards.Suit
	for _, s := range cards.Suits {
		if v.Hand.Has(cards.New(s, cards.Kiraly)) && v.Hand.Has(cards.New(s, cards.Felso)) {
			if v.Bid.Has(game.Szaz40) && s != v.Play.Trump {
				continue
			}
			if (v.Bid.Has(game.Szaz40) || v.Bid.Has(game.Szaz20)) && len(out) == 1 {
				break
			}
			if h.yesNo(fmt.Sprintf("Bemondod a %s király-felsőt?", s)) {
				out = append(out, s)
			}
		}
	}
	return out
}

func (h *Human) Kontra(v *game.View) []game.Component {
	var out []game.Component
	for _, p := range v.Bid.Parts {
		if v.Kontra[v.Seat][p.Comp] != 1 {
			continue
		}
		if h.yesNo(fmt.Sprintf("Kontra %s?", p.Comp)) {
			out = append(out, p.Comp)
		}
	}
	return out
}

func (h *Human) Rekontra(v *game.View, def int) []game.Component {
	var out []game.Component
	for _, p := range v.Bid.Parts {
		if v.Kontra[def][p.Comp] == 2 && h.yesNo(fmt.Sprintf("Rekontra %s (%s ellen)?", p.Comp, h.names[def])) {
			out = append(out, p.Comp)
		}
	}
	return out
}

func (h *Human) PlayCard(v *game.View) cards.Card {
	ps := v.Play
	if ps.TrickN > 0 {
		parts := []string{}
		for i := 0; i < ps.TrickN; i++ {
			parts = append(parts, fmt.Sprintf("%s: %s", h.names[ps.SeatOfTrickCard(i)], ps.Trick[i]))
		}
		fmt.Println("Az asztalon:", strings.Join(parts, ", "))
	}
	for s := 0; s < 3; s++ {
		if s != v.Seat && v.Visible[s] {
			fmt.Printf("%s lapjai: %s\n", h.names[s], ps.Hands[s])
		}
	}
	legal := ps.Legal()
	cs := showHand(fmt.Sprintf("%d. ütés, a lapjaid (* = szabályos):", ps.TrickNo+1), v.Hand, ps.NoTrump(), legal)
	for {
		n := h.readInt("Kijátszandó lap sorszáma: ", 1, len(cs))
		if legal.Has(cs[n-1]) {
			return cs[n-1]
		}
		fmt.Println("Ez a lap most nem szabályos. Szabályos lapok:", legal)
	}
}
