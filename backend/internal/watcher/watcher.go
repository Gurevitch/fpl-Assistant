// Package watcher polls FPL and pushes anything that changed to the manager's
// phone.
//
// The design is a state diff rather than a stream: each poll builds a signature
// per watched player, compares it with the signature stored last time, and only
// alerts on a real change. That makes the poll idempotent — restarting the
// server or polling twice never re-sends an alert.
package watcher

import (
	"context"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"bitbucket.org/Local/fpl-assistant/backend/internal/model"
	"bitbucket.org/Local/fpl-assistant/backend/internal/notify"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Watcher polls for changes and emits alerts.
type Watcher struct {
	DB       *gorm.DB
	Notifier notify.Notifier

	// EntryID scopes squad alerts to one manager's team.
	EntryID int

	// Watchlist is a set of web names to track even when not in the squad —
	// transfer targets, principally.
	Watchlist []string

	// DeadlineLead is how far ahead of a gameweek deadline to nudge.
	DeadlineLead time.Duration
}

// New builds a Watcher with sensible defaults, reading the watchlist from
// FPL_WATCHLIST (comma-separated web names).
func New(db *gorm.DB, n notify.Notifier, entryID int) *Watcher {
	// Transfer targets worth tracking even when not in the squad, kept as a code
	// default so alerts work with no configuration. FPL_WATCHLIST replaces the
	// list entirely when set.
	//
	// Targets only: watched() already picks up everyone in the squad, so an
	// owned player listed here is redundant.
	//
	// Matching is by web_name, which is NOT stable: FPL renamed Savinho to
	// "Sávio" when it processed his move to Tottenham, silently dropping him
	// from this list. If a watched player stops producing alerts, check their
	// current web_name before concluding nothing has changed.
	list := []string{
		// GW14 forward to replace Kostoulas (23 and 23 minutes in GW11-12, price
		// falling). Both are drawing transfers in, so expect a £0.1m rise before
		// GW14 — not worth a -4 to beat it while GW13's transfer went on Wirtz.
		//
		// McBurnie (HUL £5.5m) has the better GW13-15 run (NFO H, BOU A, TOT H;
		// opponents concede 1.21 a game) but sits on 4 yellow cards: one more
		// before GW19 is a one-match ban, so a GW13 booking flips the pick.
		// Evanilson (BOU £6.6m) never scored under 6 in GW7-12 but faces BHA H
		// and ARS A (0.82 a game) before COV H in GW16.
		"McBurnie", "Evanilson",

		// GW15 defender to replace Gvardiol (1, 2, 0, 1 and rarely starts). Hill
		// has played 90 every week and banks DEFCON; Araujo is the Liverpool
		// alternative at Gvardiol's exact price.
		"Hill", "Araujo",

		// Watched, not targeted: Saka is injured and falling; Gibbs-White is
		// rising and would be the next midfield option if Kudus is sold.
		"Saka", "Gibbs-White",
	}
	if raw := os.Getenv("FPL_WATCHLIST"); strings.TrimSpace(raw) != "" {
		list = nil
		for _, s := range strings.Split(raw, ",") {
			if s = strings.TrimSpace(s); s != "" {
				list = append(list, s)
			}
		}
	}
	return &Watcher{
		DB: db, Notifier: n, EntryID: entryID,
		Watchlist:    list,
		DeadlineLead: 4 * time.Hour,
	}
}

// Run polls every interval until ctx is cancelled.
func (w *Watcher) Run(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 15 * time.Minute
	}
	log.Printf("👀 Watcher started (every %s, channel %s)", interval, w.Notifier.Name())

	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			log.Println("👀 Watcher stopped")
			return
		case <-t.C:
			if err := w.Poll(ctx); err != nil {
				log.Printf("⚠️ watcher poll failed: %v", err)
			}
		}
	}
}

// Poll runs one comparison and sends any alerts.
func (w *Watcher) Poll(ctx context.Context) error {
	players, err := w.watched()
	if err != nil {
		return err
	}

	var alerts []notify.Alert
	for _, p := range players {
		prev, seen, err := w.loadState(playerKey(p.ID))
		if err != nil {
			return err
		}
		cur := signature(p)
		if !seen {
			// First sight of this player — record without alerting, so adding
			// someone to the watchlist does not fire a burst of noise.
			if err := w.saveState(playerKey(p.ID), cur); err != nil {
				return err
			}
			continue
		}
		if prev == cur {
			continue
		}
		alerts = append(alerts, diffAlerts(prev, cur, p)...)
		if err := w.saveState(playerKey(p.ID), cur); err != nil {
			return err
		}
	}

	if a, ok, err := w.deadlineAlert(); err != nil {
		return err
	} else if ok {
		alerts = append(alerts, a)
	}

	for _, a := range alerts {
		notify.LogFailure(w.Notifier.Name(), w.Notifier.SendAlert(ctx, a))
	}
	if len(alerts) > 0 {
		log.Printf("📣 Sent %d alert(s)", len(alerts))
	}
	return nil
}

// watched returns the squad plus the watchlist, de-duplicated.
func (w *Watcher) watched() ([]model.Player, error) {
	ids := map[uint]bool{}

	if w.EntryID > 0 {
		var team model.UserTeam
		if err := w.DB.Where("entry_id = ?", w.EntryID).First(&team).Error; err == nil {
			var picks []model.UserTeamPlayer
			w.DB.Where("user_team_id = ?", team.ID).Find(&picks)
			for _, p := range picks {
				ids[p.PlayerID] = true
			}
		}
	}

	var out []model.Player
	if len(ids) > 0 {
		keys := make([]uint, 0, len(ids))
		for id := range ids {
			keys = append(keys, id)
		}
		if err := w.DB.Where("id IN ?", keys).Find(&out).Error; err != nil {
			return nil, fmt.Errorf("load squad: %w", err)
		}
	}

	if len(w.Watchlist) > 0 {
		var extra []model.Player
		if err := w.DB.Where("web_name IN ?", w.Watchlist).Find(&extra).Error; err != nil {
			return nil, fmt.Errorf("load watchlist: %w", err)
		}
		for _, p := range extra {
			if !ids[p.ID] {
				out = append(out, p)
				ids[p.ID] = true
			}
		}
	}
	return out, nil
}

// signature captures every field worth alerting on. Order matters — it is
// parsed back out in diffAlerts.
func signature(p model.Player) string {
	chance := "-"
	if p.ChanceOfPlayingNextRound != nil {
		chance = fmt.Sprintf("%d", *p.ChanceOfPlayingNextRound)
	}
	// News stays last: parseSig splits with a limit, so any "|" inside the news
	// text lands in the final field instead of shifting every other one.
	return strings.Join([]string{
		p.Status,
		chance,
		fmt.Sprintf("%d", p.TeamID),
		fmt.Sprintf("%.1f", p.CurrentPrice),
		fmt.Sprintf("%d", p.Starts),
		p.News,
	}, "|")
}

type sig struct {
	status, chance, teamID, price, starts, news string
}

// parseSig rejects signatures written by an older field layout. Poll saves the
// new one straight after, so a layout change costs one silent cycle per player
// rather than a burst of bogus alerts.
func parseSig(s string) (sig, bool) {
	parts := strings.SplitN(s, "|", 6)
	if len(parts) != 6 {
		return sig{}, false
	}
	return sig{parts[0], parts[1], parts[2], parts[3], parts[4], parts[5]}, true
}

// diffAlerts turns a signature change into human-readable alerts.
func diffAlerts(prevRaw, curRaw string, p model.Player) []notify.Alert {
	prev, ok1 := parseSig(prevRaw)
	cur, ok2 := parseSig(curRaw)
	if !ok1 || !ok2 {
		return nil
	}

	var out []notify.Alert
	name := p.WebName

	// A club change is the transfer signal — this is what fires when FPL
	// reclassifies a player after a completed move.
	if prev.teamID != cur.teamID {
		out = append(out, notify.Alert{
			Kind:   notify.KindTransfer,
			Title:  fmt.Sprintf("🔁 %s has changed club in FPL", name),
			Detail: fmt.Sprintf("Now £%.1fm and eligible with his new team's fixtures.", p.CurrentPrice),
		})
	}

	// A bench player winning a starting spot is the buy trigger for the cheap,
	// low-owned targets on the watchlist — they never move on price, so without
	// this the watcher would stay silent through the only change that matters.
	// Compared as integers, since "10" sorts below "9" as a string.
	if prevStarts, err1 := strconv.Atoi(prev.starts); err1 == nil {
		if curStarts, err2 := strconv.Atoi(cur.starts); err2 == nil && prevStarts == 0 && curStarts > 0 {
			out = append(out, notify.Alert{
				Kind:  notify.KindTransfer,
				Title: fmt.Sprintf("🎬 %s has made his first start", name),
				Detail: fmt.Sprintf("£%.1fm, %.1f%% owned. Worth a look while he is still unowned.",
					p.CurrentPrice, p.SelectedByPercent),
			})
		}
	}

	if prev.status != cur.status {
		switch cur.status {
		case "a":
			out = append(out, notify.Alert{
				Kind:   notify.KindAvailability,
				Title:  fmt.Sprintf("✅ %s is available again", name),
				Detail: "The flag has been lifted.",
			})
		default:
			out = append(out, notify.Alert{
				Kind:   notify.KindAvailability,
				Title:  fmt.Sprintf("🚑 %s is now %s", name, p.StatusLabel()),
				Detail: fallback(p.News, "No details published."),
			})
		}
	} else if prev.chance != cur.chance && cur.status == "d" {
		out = append(out, notify.Alert{
			Kind:   notify.KindAvailability,
			Title:  fmt.Sprintf("⚠️ %s: chance of playing now %s%%", name, cur.chance),
			Detail: fallback(p.News, "No details published."),
		})
	} else if prev.news != cur.news && cur.news != "" {
		out = append(out, notify.Alert{
			Kind:   notify.KindAvailability,
			Title:  fmt.Sprintf("📰 News on %s", name),
			Detail: cur.news,
		})
	}

	if prev.price != cur.price {
		dir, icon := "fallen", "📉"
		if cur.price > prev.price {
			dir, icon = "risen", "📈"
		}
		out = append(out, notify.Alert{
			Kind:   notify.KindPrice,
			Title:  fmt.Sprintf("%s %s has %s to £%s", icon, name, dir, cur.price),
			Detail: fmt.Sprintf("Was £%s.", prev.price),
		})
	}

	return out
}

// deadlineAlert fires once per gameweek, DeadlineLead before the deadline.
func (w *Watcher) deadlineAlert() (notify.Alert, bool, error) {
	var gw model.Gameweek
	if err := w.DB.Where("is_next = ?", true).First(&gw).Error; err != nil {
		return notify.Alert{}, false, nil
	}
	if gw.DeadlineTime == nil {
		return notify.Alert{}, false, nil
	}

	left := time.Until(*gw.DeadlineTime)
	if left <= 0 || left > w.DeadlineLead {
		return notify.Alert{}, false, nil
	}

	key := fmt.Sprintf("deadline:%d", gw.ID)
	if _, seen, err := w.loadState(key); err != nil {
		return notify.Alert{}, false, err
	} else if seen {
		return notify.Alert{}, false, nil // already nudged for this gameweek
	}
	if err := w.saveState(key, gw.DeadlineTime.Format(time.RFC3339)); err != nil {
		return notify.Alert{}, false, err
	}

	return notify.Alert{
		Kind:  notify.KindDeadline,
		Title: fmt.Sprintf("⏰ %s deadline in %s", gw.Name, left.Round(time.Minute)),
		Detail: fmt.Sprintf("Deadline %s UTC. Reply here if you want the lineup checked.",
			gw.DeadlineTime.UTC().Format("Mon 2 Jan 15:04")),
	}, true, nil
}

func (w *Watcher) loadState(key string) (string, bool, error) {
	var row model.NotifyState
	err := w.DB.Where("key = ?", key).First(&row).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return "", false, nil
		}
		return "", false, fmt.Errorf("load notify state %q: %w", key, err)
	}
	return row.Value, true, nil
}

func (w *Watcher) saveState(key, value string) error {
	row := model.NotifyState{Key: key, Value: value, UpdatedAt: time.Now()}
	return w.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
	}).Create(&row).Error
}

func playerKey(id uint) string { return fmt.Sprintf("player:%d", id) }

func fallback(s, alt string) string {
	if strings.TrimSpace(s) == "" {
		return alt
	}
	return s
}
