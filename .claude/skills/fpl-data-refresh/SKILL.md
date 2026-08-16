---
name: fpl-data-refresh
description: Refresh the local FPL database from the official API — players, teams, fixtures, gameweeks, injury news and per-gameweek returns. Use when FPL data looks stale or missing, before analysing a squad, after a gameweek finishes, or when the user asks to update, re-import or sync FPL data. Triggers on "update the FPL data", "re-import", "refresh players", "the data looks old", "pull the latest scores".
---

# FPL data refresh

Bring the local database in line with the official FPL API.

## What gets imported

`POST /v1/admin/import-fpl` pulls, in order:

1. **Gameweeks** (`bootstrap-static.events`) — deadlines and which GW is next.
   Everything else keys off this.
2. **Teams**
3. **Players** — including `status`, `news`, `chance_of_playing_next_round`,
   `ep_next`, `minutes`, `starts` and expected-goal stats. The availability
   fields are what start/bench advice depends on.
4. **Fixtures** (`fixtures/?future=1`) with difficulty ratings
5. **Chips**
6. **Per-gameweek returns** via `/api/event/{gw}/live/` — one request per played
   gameweek, not one per player.

## Run it

The server must be started from the repo root so the config path resolves:

```bash
go run ./backend/cmd
```

Then, in another shell:

```bash
curl -s -X POST --max-time 300 http://localhost:8080/v1/admin/import-fpl
```

To refresh only the per-gameweek returns after matches finish:

```bash
curl -s -X POST http://localhost:8080/v1/admin/import-live
```

## Verify it worked

```bash
curl -s http://localhost:8080/v1/gameweeks | python3 -c "
import json,sys
for g in json.load(sys.stdin):
    if g['is_next'] or g['is_current']:
        print(g['name'], 'deadline', g['deadline_time'])
"
```

And confirm availability data is present — if every `status` is `a` and there
are no injuries at all, the import did not pick up the news fields:

```bash
curl -s http://localhost:8080/v1/players | python3 -c "
import json,sys,collections
ps=json.load(sys.stdin)
print(len(ps),'players')
print(collections.Counter(p['status'] for p in ps))
"
```

A healthy mid-season response has a few dozen players on `i`/`d`/`u`.

## Things worth knowing

- **The importer skips unchanged players.** Availability fields are part of the
  change comparison, so a fresh injury flag is never skipped. If you add new
  player fields, add them to that comparison in
  `backend/internal/fplimporter/fplImporter.go` or updates will be silently
  dropped.
- **`event/{gw}/live/` returns an empty list for unplayed gameweeks.** That is
  normal before a season starts, not an error.
- **FPL rejects Go's default User-Agent.** All outbound calls go through
  `getJSON` in `backend/internal/fplimporter/fplClient.go`, which sets one.
- **Before a season's first gameweek**, `form` is `0.0` and `total_points` /
  `minutes` still hold last season's numbers. The data is not stale — FPL has
  simply not reset it yet.
