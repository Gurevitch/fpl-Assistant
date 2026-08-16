package fplimporter

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"bitbucket.org/Local/fpl-assistant/backend/internal/model"
	"bitbucket.org/Local/fpl-assistant/backend/internal/repository"
	"gorm.io/gorm"
)

// ImportEntry syncs a manager's FPL squad into UserTeam / UserTeamPlayer.
//
// It reads the squad from whichever source is actually available:
//
//   - /api/entry/{id}/event/{gw}/picks/ is public but only after the gameweek
//     deadline has passed. Before the season's first deadline it returns 404.
//   - /api/my-team/{id}/ is readable before the deadline but needs a logged-in
//     session cookie, supplied via the optional cookie argument.
//
// When neither is available the entry's public profile is still stored, and
// ErrNotAvailableYet is returned so the caller can fall back to a hand-built
// squad rather than reporting a hard failure.
func ImportEntry(ctx context.Context, entryID int, cookie string) (*model.UserTeam, error) {
	db := repository.DB

	var entry model.FplEntryDTO
	if err := getJSON(ctx, fmt.Sprintf("%s/entry/%d/", fplBase, entryID), "", &entry); err != nil {
		return nil, fmt.Errorf("fetch entry %d: %w", entryID, err)
	}

	team := model.UserTeam{
		EntryID:       entryID,
		UserName:      fmt.Sprintf("%s %s", entry.PlayerFirstName, entry.PlayerLastName),
		TeamName:      entry.Name,
		ManagerName:   fmt.Sprintf("%s %s", entry.PlayerFirstName, entry.PlayerLastName),
		OverallPoints: entry.SummaryOverallPoint,
		OverallRank:   entry.SummaryOverallRank,
	}
	if entry.LastDeadlineBank != nil {
		team.Bank = float64(*entry.LastDeadlineBank) / 10.0
	}
	if entry.LastDeadlineValue != nil {
		team.SquadValue = float64(*entry.LastDeadlineValue) / 10.0
	}

	// Reuse the existing row for this entry so the primary key is stable.
	var existing model.UserTeam
	err := db.Where("entry_id = ?", entryID).First(&existing).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("lookup user team: %w", err)
	}
	if err == nil {
		team.ID = existing.ID
		team.SyncedEvent = existing.SyncedEvent
	}

	picks, syncedEvent, pickErr := fetchPicks(ctx, entryID, cookie)

	if pickErr == nil {
		now := time.Now()
		team.LastSyncedAt = &now
		team.SyncedEvent = &syncedEvent
		if picks.EntryHist.Bank > 0 || picks.EntryHist.Value > 0 {
			team.Bank = float64(picks.EntryHist.Bank) / 10.0
			team.SquadValue = float64(picks.EntryHist.Value) / 10.0
		}
	}

	if err := db.Save(&team).Error; err != nil {
		return nil, fmt.Errorf("save user team: %w", err)
	}

	if pickErr != nil {
		// Profile stored; squad simply isn't readable yet.
		return &team, pickErr
	}

	if err := replacePicks(db, team.ID, picks.Picks); err != nil {
		return nil, err
	}

	log.Printf("✅ Synced entry %d (%s) — %d picks for GW%d", entryID, team.TeamName, len(picks.Picks), syncedEvent)
	return &team, nil
}

// fetchPicks tries the authenticated my-team endpoint first when a cookie is
// supplied, since it reflects pre-deadline changes, then falls back to the
// public picks endpoint for the most recent finished gameweek.
func fetchPicks(ctx context.Context, entryID int, cookie string) (model.FplPicksDTO, int, error) {
	if cookie != "" {
		var mt model.FplMyTeamDTO
		err := getJSON(ctx, fmt.Sprintf("%s/my-team/%d/", fplBase, entryID), cookie, &mt)
		if err == nil && len(mt.Picks) > 0 {
			gw := nextGameweekID(ctx)
			return model.FplPicksDTO{Picks: mt.Picks}, gw, nil
		}
		if err != nil && !errors.Is(err, ErrNeedsAuth) {
			log.Printf("⚠️ my-team fetch failed, falling back to public picks: %v", err)
		}
	}

	gw, ok := latestPublishedGameweek(ctx)
	if !ok {
		return model.FplPicksDTO{}, 0, ErrNotAvailableYet
	}

	var picks model.FplPicksDTO
	url := fmt.Sprintf("%s/entry/%d/event/%d/picks/", fplBase, entryID, gw)
	if err := getJSON(ctx, url, cookie, &picks); err != nil {
		return model.FplPicksDTO{}, 0, err
	}
	return picks, gw, nil
}

// replacePicks swaps a team's 15 players atomically so a partial failure can't
// leave a half-written squad behind.
func replacePicks(db *gorm.DB, userTeamID uint, picks []model.FplPick) error {
	if len(picks) == 0 {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_team_id = ?", userTeamID).Delete(&model.UserTeamPlayer{}).Error; err != nil {
			return fmt.Errorf("clear old picks: %w", err)
		}
		rows := make([]model.UserTeamPlayer, 0, len(picks))
		for _, p := range picks {
			rows = append(rows, model.UserTeamPlayer{
				UserTeamID:    userTeamID,
				PlayerID:      uint(p.Element),
				IsCaptain:     p.IsCaptain,
				IsVice:        p.IsViceCaptain,
				IsStarting:    p.Position <= 11,
				Position:      p.Position,
				Multiplier:    p.Multiplier,
				SellingPrice:  float64(p.SellingPrice) / 10.0,
				PurchasePrice: float64(p.PurchasePrice) / 10.0,
			})
		}
		return tx.Create(&rows).Error
	})
}

// latestPublishedGameweek returns the most recent gameweek whose deadline has
// passed, which is the newest one with public picks.
func latestPublishedGameweek(ctx context.Context) (int, bool) {
	_ = ctx
	var gw model.Gameweek
	err := repository.DB.
		Where("deadline_time IS NOT NULL AND deadline_time <= ?", time.Now()).
		Order("id DESC").First(&gw).Error
	if err != nil {
		return 0, false
	}
	return gw.ID, true
}

// nextGameweekID returns the upcoming gameweek, defaulting to 1 before a season
// starts.
func nextGameweekID(ctx context.Context) int {
	_ = ctx
	var gw model.Gameweek
	if err := repository.DB.Where("is_next = ?", true).First(&gw).Error; err == nil {
		return gw.ID
	}
	if err := repository.DB.Where("is_current = ?", true).First(&gw).Error; err == nil {
		return gw.ID
	}
	return 1
}
