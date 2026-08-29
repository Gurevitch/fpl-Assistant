package fplimporter

import (
	"context"
	"fmt"
	"log"
	"time"

	"bitbucket.org/Local/fpl-assistant/backend/internal/model"
	"bitbucket.org/Local/fpl-assistant/backend/internal/repository"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ImportLiveGameweek pulls every player's return for one gameweek from
// /api/event/{gw}/live/ — one request for all 500+ players, rather than one
// element-summary call each.
//
// The endpoint returns an empty element list for gameweeks that haven't been
// played, which is the normal case before a season starts.
func ImportLiveGameweek(ctx context.Context, db *gorm.DB, gw int) (int, error) {
	var live model.FplLiveDTO
	url := fmt.Sprintf("%s/event/%d/live/", fplBase, gw)
	if err := getJSON(ctx, url, "", &live); err != nil {
		return 0, fmt.Errorf("fetch live gw%d: %w", gw, err)
	}
	if len(live.Elements) == 0 {
		return 0, nil
	}

	rows := make([]model.PlayerGameweekStat, 0, len(live.Elements))
	for _, e := range live.Elements {
		s := e.Stats
		rows = append(rows, model.PlayerGameweekStat{
			PlayerID:      uint(e.ID),
			Event:         gw,
			Minutes:       s.Minutes,
			TotalPoints:   s.TotalPoints,
			Starts:        s.Starts,
			GoalsScored:   s.GoalsScored,
			Assists:       s.Assists,
			CleanSheets:   s.CleanSheets,
			GoalsConceded: s.GoalsConceded,
			Saves:         s.Saves,
			Bonus:         s.Bonus,
			Bps:           s.Bps,
			YellowCards:   s.YellowCards,
			RedCards:      s.RedCards,

			ExpectedGoals:            parseFloat(s.ExpectedGoals),
			ExpectedAssists:          parseFloat(s.ExpectedAssists),
			ExpectedGoalInvolvements: parseFloat(s.ExpectedGoalInvolvements),

			DefensiveContribution:         s.DefensiveContribution,
			ClearancesBlocksInterceptions: s.ClearancesBlocksInterceptions,
			Tackles:                       s.Tackles,
			Recoveries:                    s.Recoveries,
		})
	}

	err := db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "player_id"}, {Name: "event"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"minutes", "total_points", "starts", "goals_scored", "assists",
			"clean_sheets", "goals_conceded", "saves", "bonus", "bps",
			"yellow_cards", "red_cards",
			"expected_goals", "expected_assists", "expected_goal_involvements",
			"defensive_contribution", "clearances_blocks_interceptions", "tackles", "recoveries",
		}),
	}).CreateInBatches(&rows, 500).Error
	if err != nil {
		return 0, fmt.Errorf("upsert live gw%d: %w", gw, err)
	}
	return len(rows), nil
}

// ImportRecentGameweeks backfills per-gameweek stats for every gameweek that
// has started, newest first, stopping after `limit` gameweeks with data.
// Passing limit <= 0 imports all of them.
func ImportRecentGameweeks(ctx context.Context, db *gorm.DB, limit int) error {
	// Bind the cutoff as a parameter so this works on both SQLite and Postgres.
	var gws []model.Gameweek
	if err := db.Where("deadline_time IS NOT NULL AND deadline_time <= ?", time.Now()).
		Order("id DESC").Find(&gws).Error; err != nil {
		return fmt.Errorf("load gameweeks: %w", err)
	}

	imported := 0
	for _, gw := range gws {
		if limit > 0 && imported >= limit {
			break
		}
		n, err := ImportLiveGameweek(ctx, db, gw.ID)
		if err != nil {
			log.Printf("⚠️ live import failed for GW%d: %v", gw.ID, err)
			continue
		}
		if n > 0 {
			log.Printf("✅ Imported %d player rows for GW%d", n, gw.ID)
			imported++
		}
	}

	if imported == 0 {
		log.Println("ℹ️ No played gameweeks yet — no recent-form data available")
	}
	return nil
}

// ImportLiveForCurrentSeason is the convenience entry point used by the
// admin import route.
func ImportLiveForCurrentSeason(ctx context.Context) error {
	return ImportRecentGameweeks(ctx, repository.DB, 8)
}
