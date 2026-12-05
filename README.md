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
ulti.exe advise req.json      # one bot decision for a JSON request (same as the API)
ulti.exe serve -addr :8080    # HTTP API for web / mobile clients
go test ./...                 # rule tests, engine fuzz test, bot tests, API tests
```

`play` uses and updates `ulti_model.json` by default (`-model ""` turns it off, `-learn=false`
only uses it). After every deal it prints a short review of the deal.

## Layout

| Package | Contents |
|---|---|
| `cards` | 32-card Hungarian deck, ranks (színes / színtelen order), bitmask hands |
| `game`  | licittábla (all 54 bids), dealing, auction, play rules, kontra, scoring, engine |
| `bot`   | computer player: heuristic + Monte Carlo |
| `service` | logic shared by the CLI and the API: bot decisions (one decider per decision), simulation |
| `wire`  | JSON format shared by the API and `ulti advise`: request/response types and conversion |
| `api`   | HTTP layer: routing, CORS, limits, errors (standard library only) |
| `cmd/ulti` | CLI: human player, simulator, `advise`, `serve` |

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


## HTTP API

`ulti serve` starts the API. The CLI and the API call the same `service` functions (and
`advise` and the API share the `wire` JSON format), so
`ulti sim` and `POST /api/v1/sim` produce identical results for the same parameters, and so
do `ulti advise` and `POST /api/v1/bot/decision`.

| Flag | Default | |
|---|---|---|
| `-addr` | `:8080` | listen address |
| `-model` | `ulti_model.json` | learned model, read-only (`""` = none) |
| `-cors` | `*` | allowed origins, comma separated (`""` = no CORS headers) |
| `-max-sim` | `2000` | largest `n` accepted by `/sim` |
| `-max-concurrent` | CPUs | decisions / simulations computed at once (others wait) |

| Endpoint | |
|---|---|
| `GET /api/v1/health` | `{"status":"ok","model_loaded":true}` |
| `GET /api/v1/meta` | every code: cards, suits, components, bids, decisions, event kinds |
| `POST /api/v1/bot/decision` | the bot's decision for one seat (stateless) |
| `POST /api/v1/sim` | bot-only simulation: `{"n":200,"seed":1,"verbose":0,"fast":false,"kontra":0,"use_model":false}` (defaults as `ulti sim`); returns the statistics as JSON plus the CLI's text report in `text` |

Errors are `{"error":{"code":"…","message":"…"}}`:

| HTTP | `code` | Language | When |
|---|---|---|---|
| 422 | `rule_violation` | Hungarian (player facing) | the request is well formed, but the game situation breaks the rules: wrong turn, wrong hand size, bid not high enough, … |
| 400 | `bad_request`, `bad_json` | English | malformed request: invalid JSON, unknown field, card id outside 0..31, seat outside 0..2, missing `defender`, … |
| 413 | `too_large` | English | body over 1 MiB |
| 404 | `not_found` | English | unknown endpoint |
| 503 | `busy`, `canceled` | English | the request was cancelled while waiting or running |
| 500 | `internal` | English | server failure |

**Language rule:** player-facing text is Hungarian: game narration, the decision `text`, the
`ulti play` dialogue and rule violations. Everything else (logs, CLI help, reports, technical
errors) is English, with the game's own terms kept in Hungarian (bid and component names, ulti,
adu, kontra, talon, önrablás, …).

**Codes.** Card `id` = suit × 8 + rank (suits: 0 Piros, 1 Makk, 2 Tök, 3 Zöld; ranks: 0 hetes,
1 nyolcas, 2 kilences, 3 alsó, 4 felső, 5 király, 6 tízes, 7 ász). Bids are the table's Ssz (1..54),
components 0 parti, 1 40-100, 2 20-100, 3 4 ász, 4 ulti, 5 betli, 6 durchmars. Responses include
the Hungarian names (`/meta` lists them all).

### Bot decisions

The client runs the table and asks the bot what a seat should do. The request carries the
public history of the deal plus that seat's own cards; the server rebuilds exactly the view the
engine would give the bot (checked against the engine on every decision of 5000 random deals),
validates it against the rules as far as public information allows, and answers with a fresh bot.

```json
{
  "decision": "play",
  "seat": 2, "dealer": 0,
  "hand": [1, 2, 8, 12, 14, 17, 20, 24, 26, 31],
  "talon": [],          // the 2 talon cards, when this seat holds the bid
  "my_discard": [],     // the 2 cards this seat itself put down last time
  "defender": null,     // rekontra only: the defender seat it is against
  "events": [
    {"kind": "bid", "seat": 1, "bid": 1},
    {"kind": "pass", "seat": 2},
    {"kind": "pass", "seat": 0},
    {"kind": "trump", "seat": 1, "suit": 1},
    {"kind": "play", "seat": 1, "card": 15}
  ],
  "fast": false,        // weaker but quicker bot
  "seed": 7,            // optional: same request + seed = same answer (returned if omitted)
  "use_model": true     // use the server's learned model (default true)
}
```

| `decision` | asked when | answer fields |
|---|---|---|
| `take_talon` | offered the talon (holder: önrablás) | `take` |
| `bid` | holding 12 cards (first bid, or after taking the talon) | `discard`, `bid` |
| `trump` | auction over, bidder | `suit` |
| `give_up` | bidder, before the first card | `give_up` |
| `announce` | before the seat's first card | `suits` |
| `kontra` | defender, before its first card | `components` |
| `rekontra` | bidder, after the first trick's 3 cards (`defender` required) | `components` |
| `play` | seat's turn | `card` |

Every answer also has `text` (Hungarian), `seed`, `model_used` and `elapsed_ms`.

Event kinds, in the order they happen: `bid` (seat, bid), `pass` (seat), `self_rob` (seat;
a `bid` by the same seat follows), `trump` (seat, suit; omit suit in színtelen games),
`give_up` (seat), `announce` (seat, suits), `kontra` (seat, components actually doubled),
`rekontra` (seat, target, components), `play` (seat, card), `reveal` (hands: all three hands,
required right after the first trick of a terített game). `deal`, `trick` and `result` are
accepted and ignored. The bidder must send `talon` from the trump decision on.

The API never changes the model file: learning from API games is not implemented yet.

**Adding a decision:** write a type implementing `decider` in `service` (rule check, bot call,
Hungarian text, all in one place) and add it to `registry` in `service/deciders.go`. If the answer
needs a new field, add it to `service.Answer` and to `wire.DecisionResponse`.

**Security:** not production ready yet. There is no authentication, rate limiting or TLS; put
the server behind a proxy or add these before exposing it publicly. In place: CORS allow-list,
1 MiB body limit, strict JSON (unknown fields rejected), simulation size limit, concurrency
limit, read timeouts, panic recovery, and clients cannot choose server file paths.
