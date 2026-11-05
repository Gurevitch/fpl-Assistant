# FPL Assistant — handoff

State as of **2026-11-05**, before the GW10 deadline (**Fri 6 Nov, 18:30 UTC**).
Read this first in a new session, then refresh the live numbers — everything
below about prices, form and injuries goes stale within days.

## The team

**DeZerbi SZN**, entry **287571** (also in `.claude/fpl.json`). The manager is a
Tottenham fan and likes having Spurs players when the fixtures justify it.

| Season so far | GW1 | GW2 | GW3 | GW4 | GW5 | GW6 | GW7 | GW8 | GW9 |
|---|---|---|---|---|---|---|---|---|---|
| Points | 63 | 104 | 49 | 69 | 36 (−4) | 59 (WC) | 77 | 42 | 45 |
| Overall rank | 1.28M | 655k | 895k | 1.59M | 2.96M | 3.20M | 2.34M | 2.59M | 2.91M |

**Squad (GW10, saved lineup):**

| | Starting XI | Bench |
|---|---|---|
| GK | Raya (ARS) | Tzolakis (HUL) |
| DEF | De Cuyper (BHA), Calafiori (ARS), Van Hecke (TOT) | Gvardiol (MCI), Bogle (LEE) |
| MID | Groß (BHA), Kudus (TOT, **V**), Doku (MCI), Rogers (CHE), Tonali (TOT) | |
| FWD | Haaland (MCI, **C**), Kostoulas (BHA) | Gonzalo (FUL) |

- **Bank £3.8m.** GW10 free transfer already used (Egan → Van Hecke).
- **Club counts:** 3 each of Brighton, Man City and Spurs — all full. 2 Arsenal.
- **Chips left (first set, expire after GW19):** Free Hit, Bench Boost, Triple
  Captain. Wildcard 1 used in GW6. A second full set unlocks from GW20.

## The plan

**Transfer rules:** one free transfer a week; no hits unless an injured starter
has no cover. Sell order: injured → dead weight → players whose fixtures turn.

| GW | Move | Status |
|---|---|---|
| 9 | Saka (injured) → Tonali | ✅ done |
| 10 | Egan → Van Hecke | ✅ done |
| 11 | Gonzalo → a Villa forward (Villa had the best GW9–14 attacking run) | planned |
| 12 | Gvardiol or Doku → a Chelsea/Villa asset (City had the worst GW9–14 run) | planned |
| 13 | Spend the bank on a premium midfielder (Saka if fit, or similar) | planned |

**Chip calendar** (no doubles or blanks were scheduled up to GW19 as of 2026-10-26):

| GW | Chip | Reason |
|---|---|---|
| 11 | Free Hit | the squad's worst fixture week by the goals-based score |
| 15 | Triple Captain — Haaland | Chelsea at home, his best fixture before GW19 |
| 17 | Bench Boost (GW19 fallback) | the squad's second-easiest week |

If a blank gameweek appears, move the Free Hit to it; if a double appears, move
Triple Captain and Bench Boost to it. Recompute the weekly scores after every
transfer — they change as the squad does.

## How to do the weekly check

1. **Read the live team** from the user's logged-in Chrome (Claude in Chrome,
   "Browser 1"): `fetch('/api/my-team/287571/', {credentials:'include'})`. This
   is the only source of the pre-deadline squad, `selling_price` and bank. Never
   log in for the user.
2. **Fixtures by real goals**, not FDR: for attackers use goals the opponent
   concedes per game, for defenders goals the opponent scores.
3. **Search team news** for every doubt — FPL's flag lags by days.
4. **Look up European and cup fixtures** — the FPL API has none.
5. **Every transfer table** carries sell, buy, delta, bank after, transfers
   in/out/net, and the next three fixtures. See the `fpl-differentials` skill.

The two skills, `fpl-lineup-check` and `fpl-differentials`, hold the detail.

## Lessons from this season

- **FDR goes stale fast** — Hull were "FDR 2" with three clean sheets.
- **Check the median game, not the total** — Fernandes's "form 9.0" was 2, 23, 2, 2.
- **The user's team-news tips have been right more than once** (Kudus, Solanke,
  Van Hecke's injury, benching Bogle at Arsenal). Verify them, don't overrule them.
- **Don't exclude a club on feel** — Tavernier was ruled out on fixtures and
  scored 10.
- **Captaincy:** Haaland is the default (blanks least, ~78% owned), but in GW9 he
  scored 2 against Brighton while Rogers (vice) scored 9.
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
