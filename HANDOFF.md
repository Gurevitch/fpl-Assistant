# FPL Assistant — handoff

State as of **2026-11-29**, before the GW13 deadline (**Tue 1 Dec, 18:30 UTC**, a
midweek round). Read this first in a new session, then refresh the live numbers —
everything below about prices, form and injuries goes stale within days.

## The team

**DeZerbi SZN**, entry **287571** (also in `.claude/fpl.json`). The manager is a
Tottenham fan and likes having Spurs players when the fixtures justify it.

| Season so far | GW1 | GW2 | GW3 | GW4 | GW5 | GW6 | GW7 | GW8 | GW9 | GW10 | GW11 | GW12 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| Points | 63 | 104 | 49 | 69 | 36 (−4) | 59 (WC) | 77 | 42 | 45 | 45 | 29 | 34 (City v Arsenal live) |
| Overall rank | 1.28M | 655k | 895k | 1.59M | 2.96M | 3.20M | 2.34M | 2.59M | 2.91M | 3.60M | 3.96M | ~4.06M (live) |

**Squad (GW13, saved lineup):**

| | Starting XI | Bench |
|---|---|---|
| GK | Tzolakis (HUL) | Raya (ARS, shoulder 75%) |
| DEF | De Cuyper (BHA), Van Hecke (TOT), Calafiori (ARS) | Gvardiol (MCI), Bogle (LEE, **suspended GW13**) |
| MID | Wirtz (LIV), Kudus (TOT), Rogers (CHE), Groß (BHA), Okafor (LEE) | |
| FWD | Haaland (MCI), N.Jackson (AVL) | Kostoulas (BHA) |

- **Bank £2.1m.** GW13 free transfer used (Tonali → Wirtz at £7.6m).
- **Club counts:** 3 Brighton (full); 2 each Arsenal, Spurs, City, Leeds.
- **Chips left (first set, expire after GW19):** Free Hit, Bench Boost, Triple
  Captain. Wildcard 1 used in GW6. A second full set unlocks from GW20.

## The plan

**Transfer rules:** one free transfer a week; no hits unless an injured starter
has no cover — a £0.1m price rise is never worth a −4. Sell order: injured →
dead weight → players whose fixtures turn.

| GW | Move | Status |
|---|---|---|
| 11 | Gonzalo → N.Jackson | ✅ done |
| 12 | Doku → Okafor | ✅ done |
| 13 | Tonali → Wirtz | ✅ done |
| 14 | Kostoulas → McBurnie (HUL £5.5m); **Evanilson** (BOU £6.6m, expect £6.7m — 84% to a rise on LiveFPL 2026-11-29) if McBurnie gets a 5th yellow in GW13. Kostoulas is 57% to a fall; a £0.1m drop is no reason for a −4 | planned |
| 15 | Gvardiol → Hill (BOU) or Araujo (LIV) | planned |

**Chip calendar** (no doubles or blanks scheduled up to GW19 as of 2026-11-29):

| GW | Chip | Reason |
|---|---|---|
| 15 | Triple Captain — Haaland v Chelsea (H), or Wirtz v Leeds (H) | decide that week on form |
| 16 or 17 | Bench Boost | close on fixtures; pick nearer the time |
| 18 | Free Hit | the XI's worst fixture week (score 12.5 vs ~15 elsewhere) |

The Free Hit was planned for GW11 and dropped once a recheck showed GW11 was no
longer a bad week. **Recompute the weekly fixture scores after every transfer** —
the chip weeks move as the squad does. If a blank appears, move the Free Hit to
it; if a double appears, move Triple Captain and Bench Boost to it.

## How to do the weekly check

1. **Read the live team** from the user's logged-in Chrome (Claude in Chrome,
   "Browser 1"): `fetch('/api/my-team/287571/', {credentials:'include'})`. This
   is the only source of the pre-deadline squad, `selling_price` and bank. Never
   log in for the user.
2. **Fixtures by real goals**, not FDR: for attackers use goals the opponent
   concedes per game, for defenders goals the opponent scores.
3. **Search team news** for every doubt — FPL's flag lags by days.
4. **Check price predictions on [LiveFPL](https://www.livefpl.net/)** before any
   transfer where a rise or fall matters — net transfers alone only hint at it.
5. **Look up European and cup fixtures** — the FPL API has none.
6. **Every transfer table** carries sell, buy, delta, bank after, transfers
   in/out/net, and the next three fixtures. See the `fpl-differentials` skill.

The two skills, `fpl-lineup-check` and `fpl-differentials`, hold the detail.

## External sites

- **[LiveFPL](https://www.livefpl.net/)** — enter 287571. Live rank, effective
  ownership around your rank, the players hurting it, and **price-change progress**
  (% towards a rise or fall) for owned players and threats. The user's price source.
- **[FPL-Lad](https://www.fpl-lad.com/chat?teamId=287571)** — AI chat ("Alfie") on
  the user's account with weekly credits. A second opinion; verify before relaying.

Open both in the user's Chrome (Claude in Chrome) so they can watch.

## Lessons from this season

- **FDR goes stale fast** — Hull were "FDR 2" with three clean sheets.
- **Check the median game, not the total** — Fernandes's "form 9.0" was 2, 23, 2, 2.
- **The user's team-news tips have been right more than once** (Kudus, Solanke,
  Van Hecke's injury, benching Bogle at Arsenal). Verify them, don't overrule them.
- **Don't exclude a club on feel** — Tavernier was ruled out on fixtures and
  scored 10.
- **Captaincy:** Haaland is no longer the automatic pick — 2, 2, 2 in GW9-11 and
  away at Arsenal in GW12. Captain on the opponent's goals conceded each week.
  The user captained Okafor (a starting toss-up) in GW12 against advice; he
  played 69 minutes for 3.
- **FPL-Lad** (`fpl-lad.com/chat?teamId=287571`, the user's account, limited
  credits) is a useful second opinion; verify its claims before relaying them.
- **Gotchas:** team id 7 is Coventry, 9 is Everton; two players called "Palmer"
  — resolve squad members by id; the manager at City is Maresca, at Spurs De Zerbi.

## Code and repo

- `backend/` — Go service on `:8080` (`go run ./backend/cmd`). Endpoints used:
  `/v1/admin/import-fpl`, `/v1/entry/{id}/sync`, `/advice`, `/price-watch`,
  `/v1/differentials` (pass `min_starts=3` early in the season — the default of
  15 returns nothing).
- `backend/internal/watcher/watcher.go` — the alert watchlist, matched by
  `web_name`. Verify names against the DB when editing; renames break matching.
- Not done yet: a pre-rise price alert in the watcher (it only alerts after a
  change), and the local DB doesn't store match results.
