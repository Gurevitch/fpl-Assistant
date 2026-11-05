---
name: fpl-differentials
description: Find low-owned FPL players who can still return points — via defensive contributions (DEFCON), clean sheets, goals and assists — and time transfers around price changes. Use when the user wants to gain rank, close a gap on rivals, find differentials or punts, spot cheap enablers, or asks about price rises and falls. Triggers on "differentials", "low owned", "gain rank", "close the gap", "who's under the radar", "defcon", "defensive contributions", "cheap defender", "price rise", "price change", "will he go up", "sell before he drops".
---

# FPL differentials and price timing

Two jobs: find players who gain the user *rank* rather than just points, and make
sure transfers happen on the right side of a price change.

## The core idea: rank is relative

Points alone don't move a manager up. If a 70%-owned player hauls, the whole
field hauls with them and nothing changes. A 2%-owned player doing the same gains
ground on 98% of managers.

So the target is **projected return weighted by scarcity of ownership** — but only
after a minutes screen. This is the trap to avoid:

> **An unowned player who doesn't start is not a differential. It's a wasted slot.**

Always check `starts` before getting excited about a low ownership number. Below
~20 starts in a full season, treat any pick as a punt and say so.

## Where cheap points actually come from

Managers reach for goals and assists, but for a £5.0m defender those are the
*least* likely source. Rank them in this order:

1. **DEFCON (defensive contributions)** — the most underrated source of cheap,
   repeatable points, and the one FPL's own `ep_next` under-weights.
2. **Clean sheets** — 4 points for defenders and keepers, driven by fixture.
3. **Bonus / BPS** — defenders who rack up clearances often top BPS in low-scoring
   games. Check season `bonus`.
4. **Goals and assists** — real for attacking wing-backs, rare for centre-backs.

### DEFCON: how it works

FPL awards **2 points** for hitting a threshold of defensive actions in a match:

| Position | Threshold | Actions counted |
|---|---|---|
| DEF (and GK) | **10** | clearances, blocks, interceptions, tackles |
| MID / FWD | **12** | the above **plus recoveries** |

These thresholds are game rules and are *not* exposed by the API — they're
encoded in `Player.DefconThreshold()` in `backend/internal/model/player.go`.

The field that matters is **`defensive_contribution_per_90`**. Compare it to the
threshold:

- **≥ 1.4× threshold** → clears it ~85% of matches. Excellent, ~1.7 pts/game.
- **≥ 1.2×** → ~70%
- **≥ 1.0×** → ~55%
- **0.85–1.0×** → ~35%. Still useful — do not dismiss a defender on 8.9 per 90.
- **< 0.7×** → not a DEFCON asset; judge them on clean sheets instead.

A defender averaging 12+ per 90 at £5.0m is adding roughly 1.4 points a game
before a single clean sheet or goal. That's the engine of a cheap differential.

## Finding them

```bash
curl -s 'http://localhost:8080/v1/differentials?position=DEF&max_own=5&limit=10&entry=<ENTRY_ID>' \
  | python3 -m json.tool
```

Parameters: `max_own` (percent, default 5), `max_price` (£m), `position`
(GK/DEF/MID/FWD), `min_starts` (default 15), `limit` (default 15), `entry`
(excludes players already owned, so the list is actionable).

Each result carries `score`, `rating` (score weighted for scarcity),
`defcon_per_90`, `defcon_threshold`, `defcon_hit_chance`, `clean_sheet_odds`,
`xgi_per_90`, `starts`, `price_direction` and a `reasons[]` array.

**Rank by `rating`, but always read `starts` and `defcon_hit_chance` before
recommending.** The engine screens blanks and unavailable players already.

## Price changes — timing is money

Prices move **overnight**, at the timestamps FPL publishes in
`game_config.settings.price_change_deadlines` (imported into the
`price_change_deadlines` table).

```bash
curl -s http://localhost:8080/v1/entry/<ENTRY_ID>/price-watch | python3 -m json.tool
```

Returns `next_price_change`, `upcoming_changes`, `squad_rising`,
`squad_falling`, `top_risers`, `top_fallers`.

How to advise:

- **Buying a riser? Buy before the change.** Waiting a night costs £0.1m and can
  price you out of the player entirely.
- **Selling a faller? Sell before the change.** Once it drops you lose squad
  value permanently.
- **A rise on a player already owned is good news** — it grows team value. Never
  frame it as a reason to sell.
- **`element_sell_at_purchase_price` is `false`**, so a manager only recoups
  **50% of any profit** when selling. A £0.2m rise returns £0.1m on sale.
- Price direction here is inferred from **net transfers this gameweek**
  (`transfers_in_event − transfers_out_event`). FPL never publishes the real
  formula and it scales with ownership, so treat "rise"/"fall" as a strong hint,
  not a guarantee. Say so.

**Before a season's first deadline, prices are frozen and all transfer counts are
zero** — so `price_direction` will read `hold` for everyone and the report will
say as much. That's correct behaviour, not a bug. Do not invent price pressure
that the data doesn't show.

## How to present differentials

1. **Lead with the pick and why it scores**, not the ownership figure. "12.7
   defensive actions per 90 against a threshold of 10 — clears it ~70% of
   matches" is the argument. "Only 0.3% owned" is the payoff.
2. **State the minutes risk in the same breath.** A 0.3%-owned defender with 23
   starts is a different proposition from one with 37.
3. **Give the fixture in words** — "home to Leeds, FDR 2" — not just a number.
4. **Recommend at most two or three.** A list of ten differentials is a research
   dump, not advice.
5. **Never suggest going differential on the captaincy** unless the user asks.
   Rank is lost fastest by missing what the field captains.
6. **Always show the money: sell price, buy price, delta, and bank after.**
   Every comparison table of transfer candidates needs these columns, because
   the delta is what decides whether a move is even legal — and whether it funds
   or blocks the *next* one. A shortlist that reads well on points and turns out
   to be £0.6m short has wasted the user's time.

   ```
   OUT              IN                  SELL    BUY     DELTA    BANK AFTER
   Szoboszlai       Janelt (BRE)        £7.0m   £5.0m   +£2.0m   £2.9m
   Szoboszlai       Gibbs-White (NFO)   £7.0m   £7.9m   −£0.9m   £0.0m
   ```

   Rules for getting the numbers right:

   - **Sell price is NOT `now_cost`.** Use `selling_price` from the `my-team`
     endpoint: only 50% of any rise since purchase is recouped, so a player who
     rose £0.2m sells £0.1m below his listed price.
   - **Budget is `selling_price + bank`**, and `bank` is in tenths.
   - **Flag a negative delta that empties the bank**, because it silently kills
     any queued move that needed headroom. Say which one it blocks.
   - A positive delta is a real benefit, not loose change — name what it funds.
   - **Half of a rise, rounded down.** A player up £0.1m sells for exactly what
     you paid; he must rise £0.2m before you see £0.1m. Say so when the listed
     prices make a squad look richer than it is.

7. **Show the market and the run-in next to the money.** Each row also carries
   **transfers in, transfers out and the net** for this gameweek, and the **next
   three fixtures** with each opponent's goals per game. The net is the price
   signal; the fixtures are the reason. Note how many hours the gameweek's
   transfer counter has been running — a day-old net is a direction, not a
   prediction.

   Add a **midweek** column: the European or cup game each club plays before
   the gameweek (none / Tue / Wed / Thu, and the opponent). The FPL API does not
   carry these fixtures, so search for them.

8. **Check the three-per-club limit before naming a target**, not after. The
   best name on a shortlist is often illegal because the user is already full
   at that club; drop it and say why in one line.

9. **Sell a newly injured player before FPL flags him.** Once the flag appears
   the price falls within a night or two. If the injury is confirmed by a
   reliable source and the transfer is free, do it straight away; a player
   already locked into a past deadline still scores (or autosubs) for that week.

## Guardrails

- Don't chase ownership for its own sake. A 40%-owned player who is simply better
  is the right pick; differentials are for the margins of a squad, not its core.
- Don't recommend a differential the user already owns — pass `entry` to exclude.
- Three players per club is the hard limit; check the squad before suggesting a
  third from one team.
- If the user's squad has no weak slot, say so rather than manufacturing a
  transfer.
