# FPL Assistant — handoff

State as of **2026-12-04**, before the GW14 deadline (**Sat 5 Dec, 11:00 UTC / 13:00
Israel**). Read this first in a new session, then refresh the live numbers —
everything below about prices, form and injuries goes stale within days.

## The team

**DeZerbi SZN**, entry **287571** (also in `.claude/fpl.json`). The manager is a
Tottenham fan: likes Spurs players when fixtures justify it, and would rather not
start Arsenal defenders/keeper against Spurs. **Wants a comeback** from ~4M.

| GW | 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 | 9 | 10 | 11 | 12 | 13 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| Points | 63 | 104 | 49 | 69 | 36 (−4) | 59 (WC) | 77 | 42 | 45 | 45 | 29 | 42 | 46* |
| Overall rank | 1.28M | 655k | 895k | 1.59M | 2.96M | 3.20M | 2.34M | 2.59M | 2.91M | 3.60M | 3.96M | 4.26M | 4.03M* |

*GW13 not yet confirmed; Gvardiol's 8 should autosub in for Calafiori (0 mins).
GW13 captain Wirtz scored 10 (×2). GW12 captain Okafor scored 3 while Haaland got 9 —
that armband cost ~12 points.

**Squad (GW14, live team on 2026-12-03 — not yet final):**

| | Saved XI | Bench |
|---|---|---|
| GK | Tzolakis (HUL) | Raya (ARS) |
| DEF | De Cuyper (BHA), Van Hecke (TOT), Bogle (LEE), Gvardiol (MCI) | Calafiori (ARS) |
| MID | Kudus (TOT), Wirtz (LIV), Okafor (LEE) | Rogers (CHE), Groß (BHA) |
| FWD | Haaland (MCI, **C**), N.Jackson (AVL), Evanilson (BOU) | |

- **Bank £0.9m.** GW14 free transfer used: Kostoulas → Evanilson (McBurnie was booked
  in GW13 and is suspended until 14 Dec).
- **Club counts:** 2 each of Brighton, Spurs, City, Leeds, Arsenal; 1 each LIV, CHE, AVL, BOU, HUL.
- **Chips left (first set, expire after GW19):** Free Hit, Bench Boost, Triple Captain.

### Open GW14 decisions (finish before the deadline)
1. **Captain → Wirtz, vice → Haaland.** Agreed with the user and FPL-Lad (Wirtz 13, 14,
   7, 10 last four; chasing rank, Haaland is 76% owned). The saved team still shows
   Haaland (C) — confirm the user changed it.
2. **Groß or Kudus** in the last midfield slot. FPL-Lad: start Groß (4.6 xP, BHA set
   pieces at NFO) and bench Kudus (2.8 xP v ARS). The user leans Kudus for the derby.
   **Van Hecke and Kudus both played only 45 minutes v Fulham in GW13** — check why
   before deciding.
3. FPL-Lad wants Gvardiol (5.4 xP) **and** Groß starting, bench Kudus and Rogers.
4. Bench order: Raya · Calafiori (rotated in GW13, not injured), Rogers, Kudus/Groß.
5. Jackson is **not** captain: 2, 2, 2 in his last three despite good fixtures.

## The plan

**Transfer rules:** one free transfer a week; no hits unless an injured starter
has no cover — a £0.1m price rise is never worth a −4. Sell order: injured →
dead weight → players whose fixtures turn.

| GW | Move | Status |
|---|---|---|
| 11 | Gonzalo → N.Jackson | ✅ |
| 12 | Doku → Okafor | ✅ |
| 13 | Tonali → Wirtz | ✅ |
| 14 | Kostoulas → Evanilson | ✅ |
| 15 | Calafiori or Gvardiol → Hill (BOU) / Araujo (LIV); or roll | to decide |

**Chip calendar** (no doubles or blanks scheduled up to GW19 as of 2026-11-29):

| GW | Chip | Note |
|---|---|---|
| 15 | Triple Captain — Haaland v Chelsea (H), or Wirtz v Leeds (H) | decide that week; FPL-Lad leaned Wirtz |
| 16 or 17 | Bench Boost | pick nearer the time |
| 18 | Free Hit | the XI's worst fixture week |

Recompute the weekly fixture scores after every transfer — the chip weeks move as
the squad does. If a blank appears, move the Free Hit to it; if a double appears,
move Triple Captain and Bench Boost to it.

## How to do the weekly check

**Standing rule from the user (2026-12-03): every final call — transfer, XI,
captain, chip — is cross-checked with FPL-Lad and LiveFPL before it is presented.**
Show where they agree and disagree, then give a verdict.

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
