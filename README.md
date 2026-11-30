# Ulti bot (Go)

Ulti card game engine + computer player, following the **MAUSZ Játékszabályzat 2025**
(https://magyarultiszovetseg.hu/szovetseg/dokumentumok/ → "2025. JÁTÉKSZABÁLYOK-RENONSZOK").
The extracted rule text and the official bid table are in `docs/`.

## Usage

```
go build -o ulti.exe ./cmd/ulti

ulti.exe play                 # you (seat 0) against two bots, Hungarian UI
ulti.exe play -fast           # weaker but faster bots
ulti.exe sim -n 500 -seed 1   # bot-only simulation with statistics
ulti.exe sim -n 20 -v 3       # also print the full log of the first 3 deals
ulti.exe train -n 3000        # bots play each other and learn (writes ulti_model.json)
ulti.exe eval -n 1500         # does the model help? duplicate deals, model vs no model
ulti.exe sim -model ulti_model.json   # simulation with the learned model
go test ./...                 # rule tests, engine fuzz test, bot tests
```

`play` uses and updates `ulti_model.json` by default (`-model ""` turns it off, `-learn=false`
only uses it). After every deal it prints a short review of the deal.

## Layout

| Package | Contents |
|---|---|
| `cards` | 32-card Hungarian deck, ranks (színes / színtelen order), bitmask hands |
| `game`  | licittábla (all 54 bids), dealing, auction, play rules, kontra, scoring, engine |
| `bot`   | computer player: heuristic + Monte Carlo |
| `cmd/ulti` | CLI: human player and simulator |

## Rules implemented

- Deal 7+5 / 5+5 / 5+5 (12/10/10), forehand must bid; talon pick-up, passes, re-entry after
  a pass, önrablás (repeatable), auction ends after two consecutive passes (§2–3).
- All 54 bids with their values and rangsor (equal rangsor cannot be overbid; "Piros 40-100 +
  ulti" beats "Piros 40-100 + 4 ász" as noted in the table).
- Follow suit, must overtake, must trump, must overtrump; színtelen order (10 under alsó) (§6).
- Terített games: all hands are shown after the first trick.
- Announcements: parti — any 20/40 by anyone (counts only if that side took a trick);
  40-100 — only the bidder's trump 40; 20-100 — one 20 by the bidder.
- Kontra per component; pair kontra in trump games, individual kontra in színtelen games;
  rekontra by the bidder before the first trick is taken (§7).
- Giving up before the first card: whole bid paid kontra'd (§6(9)).
- Settlement: each defender pays the bidder (or is paid) the component value × multiplier.
- Ulti failure extra penalty 4 (piros 8), not multiplied by kontra (§4(D)(3)).
- Csendes 100, csendes ulti, csendes 4 ász (see below).
- No renonsz handling is needed: the engine rejects illegal moves (`RuleError`).

## Decisions agreed where the rulebook is silent or ambiguous

| Topic | Decision |
|---|---|
| Settlement | Each defender pays the bidder the value (bidder +2×, defenders −1× each); reverse on failure. |
| Trump 7 rule (§4(D)(4)) | Only in games where ulti was bid, applies to **everybody**: nobody may play the trump 7 while holding another trump. |
| Ulti bid | The ulti bidder must hold the trump 7 (bid rejected otherwise). |
| Csendes 100 with kontra | No kontra: parti value doubles. Kontra/rekontra: kontra'd value + 2 (piros + 4). |
| 20-100 | Exactly one 20, any suit; a trump pair still counts only 20. |
| Defender's trump 7 lost in last trick | Defenders pay the bidder 2 each (piros 4). |
| Csendes ulti in durchmars | Not scored. |
| Defender's csendes 4 ász | Only the defender who took all four aces is paid 2 (piros 4). |

Additional implementation choices (no rule text covers them):

- A failed csendes ulti counts only if the trump 7 is captured by the **other side**.
- Silent bonuses (csendes ulti / 4 ász) apply only in trump games without durchmars; csendes 100
  only where parti is part of the bid. No csendes durchmars (not in the rulebook).
- The talon is offered only if the player can make a legal higher bid. This matters only above
  bid 53, where the only higher bid contains piros ulti and so needs the piros 7.
- Card play: the engine validates every card, bid and kontra and stops the deal with a
  `RuleError` on any violation.

## The bot

- **Card play:** a few dozen "worlds" of the hidden cards are sampled. Each world is consistent
  with everything seen: voids, failures to overtake, the trump-7 rule, the talon, and the auction
  (the bidder's hand must plausibly support the bid). Every legal card is played out in each world
  with a fast heuristic policy, and the card with the best average score wins.
- **Bidding:** for each bid that beats the current one and each trump suit, a heuristic picks the
  two cards to discard and a quick filter drops hopeless options. The rest are evaluated by
  simulation. To decide on picking up the talon, the bot imagines possible talon cards.
- **Kontra / rekontra:** estimated success probability from auction-aware simulations; thresholds
  were calibrated by simulation (kontra at ≥70% estimated failure, parti ≥85%; rekontra at ≥78%).
- `bot.DefaultConfig` (interactive) and `bot.FastConfig` (large simulations).

## Feedback loop (learning from played deals)

Losing a deal does not mean the bot judged it badly, and winning does not mean it judged
it well. So the bot does not learn from the raw result. After each deal it reviews the
bidder's decision with all cards known and splits the result (without kontra) into:

| | Meaning |
|---|---|
| **Expected** | the bot's own estimate from its hand when it bid (random opponent hands) |
| **Fair** | the same fast play-out averaged over many runs on the **real** cards: what the deal was worth |
| **Actual** | what really happened |
| Luck = Fair − Expected | how well the hidden cards fell. Zero on average if the bot's picture is right |
| Play = Actual − Fair | how the real play differed from the estimate's play **on the same cards** (no card luck in it) |

The learned bias is E[Play] + E[Luck]. The play term is learned quickly. The luck term is
heavily shrunk, because it is mostly noise. So a lost deal with strongly negative luck and
Play ≈ 0 barely changes anything. Corrections are kept per bid family and per bid (stored
relative to the bid value, so the piros and normal variants share evidence). They are always
measured against the **raw** estimate, so they cannot feed on themselves. They are added to the
bid evaluation (which bid to make, picking up the talon, önrablás, giving up, and the defenders'
model of what the bidder holds).

The same split calibrates the win probabilities behind kontra / rekontra: predicted P →
P on the real cards → outcome, per component and per role (bidder / defender).

Code: `bot/learn.go` (model, review), `cmd/ulti/learn.go` (`train`, `eval`).

