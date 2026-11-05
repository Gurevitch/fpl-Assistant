---
name: fpl-lineup-check
description: Check an FPL squad before a gameweek deadline and say whether the starting XI, captain or vice-captain should change. Use when the user asks about their FPL team, lineup, starting XI, who to start or bench, who to captain, whether anyone is injured or flagged, or whether they need to make changes before the deadline. Triggers on "check my team", "my FPL lineup", "should I change my XI", "who should I captain", "any injuries in my squad", "am I set for the deadline".
---

# FPL lineup check

Decide whether the user's starting XI needs changing before the next deadline,
and explain why in terms they can act on.

## Before anything else: know what season stage you are in

This is the single most common way to get this task wrong. **FPL's `form` field
reads `0.0` for every player before a season's first gameweek, and season totals
still show the *previous* season until GW1 is played.** A confident "based on
recent form" answer in that window is fabricated.

Always read `data_mode` from the advice response and let it govern your language:

| `data_mode` | What it means | How to talk about it |
|---|---|---|
| `preseason` | No gameweeks played. No recent-form data exists. | Say so plainly. Base advice on availability, fixture difficulty, FPL's `ep_next` projection and last season's minutes. Never claim a player is "in form". |
| `early_season` | 1–2 gameweeks played. | Flag the small sample. Two blanks is not a trend. |
| `in_season` | 3+ gameweeks played. | Recent form leads. Quote actual gameweek returns. |

## Step 1 — get the entry ID

The FPL entry ID is the number in `fantasy.premierleague.com/entry/<ID>/event/1`.

Check `.claude/fpl.json` first:

```bash
cat .claude/fpl.json 2>/dev/null
```

Expected shape: `{"entry_id": 1234567}`. If the file is absent, ask the user for
their entry ID and offer to save it there. Never guess an ID.

## Step 2 — make sure the backend is running with fresh data

```bash
curl -s -o /dev/null -w '%{http_code}' http://localhost:8080/v1/gameweeks
```

If that is not `200`, start the server (from the repo root, so the config path
resolves):

```bash
go run ./backend/cmd
```

Then refresh the FPL data. This is also what pulls injury news, so it matters:

```bash
curl -s -X POST --max-time 300 http://localhost:8080/v1/admin/import-fpl
```

## Step 3 — sync the squad

```bash
curl -s -X POST http://localhost:8080/v1/entry/<ENTRY_ID>/sync
```

Three outcomes:

- **`200`** — squad synced. Continue.
- **`202` with `"status":"profile_only"`** — FPL has not published picks yet.
  This is expected **before every deadline**, and especially before the season's
  first one: `/api/entry/{id}/event/{gw}/picks/` returns 404 until the deadline
  passes. Go to *Reading a squad before the deadline* below.
- **`401`** — a supplied session cookie was rejected.

### Reading a squad before the deadline

Picks only become public after the deadline. Before it, there are exactly two
honest options — offer both and let the user choose:

1. **Read it from their logged-in browser.** If the user is signed in to FPL in
   a browser you can drive, fetch it from the page context so their session
   cookie applies:

   ```js
   await fetch('/api/my-team/' + ENTRY_ID + '/', {credentials:'include'}).then(r => r.json())
   ```

   First confirm they are actually signed in — `/api/me/` returning
   `{"player":null}` means they are not, and the request will 403.

   **Never log in on the user's behalf and never ask for their FPL password.**
   If they are not signed in, ask them to sign in themselves, then retry.

2. **Have them read the 15 names off the FPL site** and analyse from that.

Do not present waiting as the only option, and do not silently analyse a stale
post-deadline squad as if it were current.

## Step 4 — get the recommendation

```bash
curl -s http://localhost:8080/v1/entry/<ENTRY_ID>/advice | python3 -m json.tool
```

Key response fields:

- `data_mode`, `data_mode_note` — govern your framing (see the table above)
- `changes_needed`, `swaps[]` — concrete out/in pairs with a `gain` and `reason`
- `squad[]` — per player: `score`, `base_score`, `status`, `news`, `blank`,
  `double`, `fixtures[]`, `recent_form[]`, `currently_starting`,
  `recommended_starting`, `reasons[]`
- `captain_id` / `captain_name` / `captain_note`, `vice_id` / `vice_name`
- `warnings[]` — injured, doubtful or blank players currently in the XI
- `recommended_formation` vs `current_formation`

## Step 5 — check price movement

```bash
curl -s http://localhost:8080/v1/entry/<ENTRY_ID>/price-watch | python3 -m json.tool
```

Returns `next_price_change`, `upcoming_changes`, `squad_rising`, `squad_falling`.

**First work out whether a price change can even happen before the deadline.**
Changes run overnight, so a Saturday-morning deadline usually has none between
now and kick-off. Compare `next_price_change` with the deadline and say which
it is:

- **No change before the deadline** — say so in one line and move on. Price is
  then irrelevant to today's XI; it only affects team value and the *next*
  transfer. Do not dress it up as urgent.
- **A change lands first** — then it is actionable, and the timing rules in the
  `fpl-differentials` skill apply (buy risers before, sell fallers before).

**Gotcha: `price-watch` is built from the *synced* squad, not the live one.**
Before a deadline the sync holds last gameweek's picks, so a player transferred
out still appears and a player just bought is missing entirely. Cross-check the
names against the live squad from Step 3 before reporting, and compute the
missing player's direction yourself from
`transfers_in_event − transfers_out_event` in `/v1/players`.

What is worth reporting, and what is not:

- **A rise on a player already owned is good news** — it grows team value.
  Never frame it as a reason to sell.
- **Heavy net outflow on an expensive owned player** is worth a flag, because
  the value loss is permanent once it drops. It is *not* by itself a reason to
  take a −4.
- **A rising player the user plans to buy** is the one genuinely time-sensitive
  case: every night of delay can cost £0.1m and may price them out.
- Direction is inferred from net transfers, not a published formula. Say
  "likely" and never state a rise as certain.

## Step 6 — report it

Lead with the verdict, not the method. Structure:

1. **One-line answer.** "Two changes needed before Friday" or "You're set — no
   changes needed."
2. **Urgent flags first.** Anyone injured, suspended or blanking who is
   currently starting. Quote the actual `news` string — "Groin injury - Unknown
   return date" is more useful than "he's flagged".
3. **The swaps**, as `OUT → IN`, each with its one-line reason and projected gain.
4. **Captain / vice**, with the reasoning.
5. **Price movement**, but only if it changes a decision — otherwise one line
   saying no change lands before the deadline.
6. **The deadline**, in the user's local time, and how long is left.

Rules of thumb:

- A swap worth under ~0.5 projected points is noise. Say it is marginal rather
  than presenting it as a required change.
- Never recommend benching a player purely on a low projection when they are
  fit and playing a normal fixture — say it is close and let the user decide.
- An injured or blanking starter is *always* worth flagging, however small the
  projected gain.
- Quote fixture difficulty in words as well as the number ("away at Liverpool,
  FDR 5 — very hard").
- If `warnings[]` is non-empty, never open with "no changes needed".
- **Never pick a captain off a season total or `form` alone — read
  `recent_form[]` game by game first.** Both fields hide their own shape:
  `form` is just a mean, so one 23-point week reads as "form 9.0" for a player
  whose other three games were 2, 2 and 2. Compare the *median* game. A spiky
  player is a fine differential punt and a bad armband.
- **Fixture difficulty is set preseason and goes stale fast.** Before leaning on
  an FDR, check what the opponent has actually conceded this season — a promoted
  side on FDR 2 that has kept three clean sheets is not an easy fixture, and a
  big club on FDR 4 that has shipped six is not a hard one. `ep_next` will not
  catch this either; it carries no fixture information at all.
- **For defenders and keepers, read the opponent's attack, not its defence.**
  "Goals the opponent concedes" is the attacker's number. A defender's clean
  sheet depends on how many the opponent *scores*. Leeds away at Arsenal is a bad
  week for a Leeds defender even if he is in form.

## Team news: FPL's flag is the last to know

`status` and `news` in the API usually lag real team news by one to three days,
and over an international break by longer. Before calling anyone fit or unfit:

- **Search the news for every doubt and every expected starter you are unsure
  of.** A national-team account and The Athletic reported a withdrawal hours
  before FPL showed anything; a manager confirmed a "several weeks" muscle
  injury while FPL still read 100%.
- **Weight sources:** the club or manager on the record > a national federation
  > The Athletic / beat reporters > predicted-XI sites > the user's general
  impression. A generic training video proves fitness, not selection.
- **Take the user's own team-news tips seriously and verify them** rather than
  dismissing them against season stats. This user was right about two starts the
  numbers did not predict. Past minutes describe the past; a manager saying "he
  starts" is about this week.
- **Check who the manager actually is before quoting one.** Do not name a
  manager from memory; search it.
- **After a midweek European game, expect rotation** and read several predicted
  XIs. Where they disagree, say so and give the split rather than picking one.
- **The FPL API has no European or cup fixtures — look them up.** Search the
  Champions League, Europa League, Conference League and League Cup schedules for
  every club involved in a decision. A Thursday Europa game before a weekend
  league match is the highest rotation risk; a weak European opponent often
  means the second string plays there (so a fringe player's minutes go to Europe,
  not the league). A free week before the gameweek is a real advantage.

### Use autosub as the hedge

When a starter's minutes are a coin flip, the answer is usually to start him and
make the right player **first on the bench**, not to bench him pre-emptively:

- If he does not play, the first eligible sub comes in automatically.
- **Formation constraints decide who "eligible" is.** With three defenders in
  the XI, a defender who does not play can only be replaced by a defender, so
  the best bench defender must sit ahead of the worst one.
- The only loss case is a short cameo (usually 1 point), which blocks the sub.
- **Once a deadline passes, the XI is locked** — a player injured afterwards is
  handled by autosub, and the transfer decision moves to the next gameweek.

## Related: squad building and price timing

This skill decides **who starts from the 15 already owned**. For finding *new*
players — low-owned picks that gain rank, DEFCON defenders, cheap enablers — and
for timing transfers around price changes, use the **`fpl-differentials`** skill
instead.

Two fields in the advice response bridge the two: each squad member carries
`defcon_per_90` / `defcon_hit_chance` (defensive-contribution points, which FPL's
own projection under-weights) and `ownership` / `price_direction`.

## Fallback: no backend

If the Go server cannot run, the same call can be made directly against FPL.
Note that `form` is `0.0` pre-season here too — the same `data_mode` caution
applies, and you must work it out yourself from whether any gameweek is
finished.

```bash
# Availability and projections for the whole game
curl -s -H 'User-Agent: Mozilla/5.0' \
  'https://fantasy.premierleague.com/api/bootstrap-static/' > /tmp/boot.json

# Public picks — only works once the gameweek deadline has passed
curl -s -H 'User-Agent: Mozilla/5.0' \
  "https://fantasy.premierleague.com/api/entry/<ENTRY_ID>/event/<GW>/picks/"
```

The fields that matter per player: `status` (`a` available, `d` doubtful,
`i` injured, `s` suspended, `u` unavailable), `news`,
`chance_of_playing_next_round`, `ep_next`, `starts`, `minutes`,
`expected_goal_involvements`.
