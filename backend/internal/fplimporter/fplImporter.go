package fplimporter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"bitbucket.org/Local/fpl-assistant/backend/internal/model"
	"bitbucket.org/Local/fpl-assistant/backend/internal/repository"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const fplFixturesURL = "https://fantasy.premierleague.com/api/fixtures/?future=1"
const fplPlayersURL = "https://fantasy.premierleague.com/api/bootstrap-static/"

func ImportFPLData(ctx context.Context) error {
	resp, err := http.Get(fplPlayersURL)
	if err != nil {
		return fmt.Errorf("❌ failed to fetch FPL data: %w", err)
	}
	defer resp.Body.Close()

	var data model.FplResponse
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return fmt.Errorf("❌ failed to decode response: %w", err)
	}

	db := repository.DB

	if err := importEvents(db, data.Events); err != nil {
		return fmt.Errorf("❌ insert gameweeks failed: %w", err)
	}
	log.Println("✅ Gameweeks imported")

	for _, t := range data.Teams {
		team := model.Team{
			ID:        uint(t.ID),
			Name:      t.Name,
			ShortName: t.ShortName,
			Code:      fmt.Sprintf("%d", t.Code),
		}
		if err := db.Save(&team).Error; err != nil {
			return fmt.Errorf("❌ insert team failed: %w", err)
		}
	}
	log.Println("✅ Teams imported")

	err = importPlayers(db, data.Players)
	if err != nil {
		return fmt.Errorf("❌ insert players failed: %w", err)
	}

	log.Println("✅ Players imported")

	if err := ImportFixtures(ctx, db); err != nil {
		return fmt.Errorf("❌ insert fixtures failed: %w", err)
	}
	log.Println("✅ Fixtures imported")

	if err := importChips(db, data.Chips); err != nil {
		return fmt.Errorf("❌ insert chips failed: %w", err)
	}
	log.Println("✅ Chips imported")

	if err := importPriceChangeDeadlines(db, data.GameConfig.Settings.PriceChangeDeadlines); err != nil {
		return fmt.Errorf("❌ insert price change deadlines failed: %w", err)
	}
	log.Printf("✅ Price change deadlines imported (%d)", len(data.GameConfig.Settings.PriceChangeDeadlines))

	return nil
}

func importPriceChangeDeadlines(db *gorm.DB, deadlines []time.Time) error {
	if len(deadlines) == 0 {
		return nil
	}
	rows := make([]model.PriceChangeDeadline, 0, len(deadlines))
	for _, d := range deadlines {
		rows = append(rows, model.PriceChangeDeadline{At: d})
	}
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error
}

// LoadPriceChangeDeadlines returns every stored price-change timestamp in
// chronological order.
func LoadPriceChangeDeadlines(db *gorm.DB) ([]time.Time, error) {
	var rows []model.PriceChangeDeadline
	if err := db.Order("at ASC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("load price change deadlines: %w", err)
	}
	out := make([]time.Time, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.At)
	}
	return out, nil
}

func importPlayers(db *gorm.DB, players []model.FplPlayer) error {
	for _, p := range players {
		currentPrice := p.NowCost / 10.0
		selectedPercent, _ := strconv.ParseFloat(p.SelectedByPercent, 64)
		valueForm, _ := strconv.ParseFloat(p.ValueForm, 64)

		player := model.Player{
			ID:                uint(p.ID),
			FirstName:         p.FirstName,
			LastName:          p.SecondName,
			TeamID:            uint(p.Team),
			Position:          mapPosition(p.ElementType),
			StartPrice:        currentPrice,
			CurrentPrice:      currentPrice,
			TotalPoints:       p.TotalPoints,
			Form:              p.Form,
			SelectedByPercent: selectedPercent,
			TransfersIn:       p.TransfersIn,
			TransfersInEvent:  p.TransfersInEvent,
			TransfersOut:      p.TransfersOut,
			TransfersOutEvent: p.TransfersOutEvent,
			WebName:           p.WebName,
			ValueForm:         valueForm,
			EventPoints:       p.EventPoints,
			UpdatedAt:         time.Now(),
			CreatedAt:         time.Now(),
			IctIndex:          p.IctIndex,

			Status:                   p.Status,
			News:                     p.News,
			NewsAdded:                p.NewsAdded,
			ChanceOfPlayingNextRound: p.ChanceOfPlayingNextRound,
			ChanceOfPlayingThisRound: p.ChanceOfPlayingThisRound,

			Minutes:       p.Minutes,
			Starts:        p.Starts,
			PointsPerGame: parseFloat(p.PointsPerGame),
			EpNext:        parseFloat(p.EpNext),
			EpThis:        parseFloat(p.EpThis),

			GoalsScored: p.GoalsScored,
			Assists:     p.Assists,
			CleanSheets: p.CleanSheets,
			Bonus:       p.Bonus,
			Bps:         p.Bps,

			ExpectedGoals:            parseFloat(p.ExpectedGoals),
			ExpectedAssists:          parseFloat(p.ExpectedAssists),
			ExpectedGoalInvolvements: parseFloat(p.ExpectedGoalInvolvements),
			ExpectedGoalsConceded:    parseFloat(p.ExpectedGoalsConceded),

			DefensiveContribution:         p.DefensiveContribution,
			DefensiveContributionPer90:    p.DefensiveContributionPer90,
			ClearancesBlocksInterceptions: p.ClearancesBlocksInterceptions,
			Tackles:                       p.Tackles,
			Recoveries:                    p.Recoveries,
			CleanSheetsPer90:              p.CleanSheetsPer90,
			GoalsConcededPer90:            p.GoalsConcededPer90,
			StartsPer90:                   p.StartsPer90,

			CostChangeEvent:    p.CostChangeEvent,
			CostChangeStart:    p.CostChangeStart,
			PriceChangePercent: parseFloat(p.PriceChangePercent),

			ElementType: p.ElementType,
		}

		var existing model.Player
		err := db.First(&existing, player.ID).Error

		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("❌ failed to lookup player: %w", err)
		}

		if err == nil {
			// Keep original start price
			player.StartPrice = existing.StartPrice

			// Check if any tracked fields changed. Availability fields are
			// included deliberately: a fresh injury flag must never be skipped.
			if existing.TeamID == player.TeamID &&
				existing.Position == player.Position &&
				existing.CurrentPrice == player.CurrentPrice &&
				existing.TotalPoints == player.TotalPoints &&
				existing.Form == player.Form &&
				existing.SelectedByPercent == player.SelectedByPercent &&
				existing.TransfersIn == player.TransfersIn &&
				existing.TransfersInEvent == player.TransfersInEvent &&
				existing.TransfersOut == player.TransfersOut &&
				existing.TransfersOutEvent == player.TransfersOutEvent &&
				existing.ValueForm == player.ValueForm &&
				existing.EventPoints == player.EventPoints &&
				existing.IctIndex == player.IctIndex &&
				existing.Status == player.Status &&
				existing.News == player.News &&
				eqIntPtr(existing.ChanceOfPlayingNextRound, player.ChanceOfPlayingNextRound) &&
				existing.Minutes == player.Minutes &&
				existing.Starts == player.Starts &&
				existing.PointsPerGame == player.PointsPerGame &&
				existing.EpNext == player.EpNext &&
				existing.ExpectedGoalInvolvements == player.ExpectedGoalInvolvements &&
				existing.GoalsScored == player.GoalsScored &&
				existing.Assists == player.Assists &&
				existing.Bonus == player.Bonus &&
				existing.DefensiveContribution == player.DefensiveContribution &&
				existing.CostChangeEvent == player.CostChangeEvent &&
				existing.CostChangeStart == player.CostChangeStart {
				continue // ✅ Skip if unchanged
			}

			if err := db.Save(&player).Error; err != nil {
				return fmt.Errorf("❌ failed to update player: %w", err)
			}
			log.Printf("🔁 Updated: %s %s", player.FirstName, player.LastName)
		} else {
			if err := db.Create(&player).Error; err != nil {
				return fmt.Errorf("❌ failed to insert player: %w", err)
			}
			log.Printf("➕ Inserted: %s %s", player.FirstName, player.LastName)
		}
	}
	return nil
}

// parseFloat tolerates the empty strings and "None" values FPL occasionally
// returns in place of a number.
func parseFloat(s string) float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return f
}

func eqIntPtr(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func importEvents(db *gorm.DB, events []model.FplEvent) error {
	if len(events) == 0 {
		return nil
	}
	rows := make([]model.Gameweek, 0, len(events))
	for _, e := range events {
		rows = append(rows, model.Gameweek{
			ID:                e.ID,
			Name:              e.Name,
			DeadlineTime:      e.DeadlineTime,
			Finished:          e.Finished,
			DataChecked:       e.DataChecked,
			IsPrevious:        e.IsPrevious,
			IsCurrent:         e.IsCurrent,
			IsNext:            e.IsNext,
			AverageEntryScore: e.AverageEntryScore,
			HighestScore:      e.HighestScore,
			MostCaptainedID:   e.MostCaptained,
		})
	}
	return db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"name", "deadline_time", "finished", "data_checked",
			"is_previous", "is_current", "is_next",
			"average_entry_score", "highest_score", "most_captained_id",
		}),
	}).Create(&rows).Error
}

func importChips(db *gorm.DB, chips []model.FplChip) error {
	for _, c := range chips {
		ovBytes, err := json.Marshal(c.Overrides)
		if err != nil {
			return fmt.Errorf("marshal overrides: %w", err)
		}
		row := model.Chip{
			ID:         uint(c.ID),
			Name:       c.Name,
			Number:     c.Number,
			StartEvent: c.StartEvent,
			StopEvent:  c.StopEvent,
			ChipType:   c.ChipType,
			CreatedAt:  time.Now(),
			Overrides:  datatypes.JSON(ovBytes),
		}
		if err := db.Save(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

func ImportFixtures(ctx context.Context, db *gorm.DB) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, fplFixturesURL, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("fetch fixtures: %w", err)
	}
	defer resp.Body.Close()

	var rowsDTO []model.FplFixtureDTO
	if err := json.NewDecoder(resp.Body).Decode(&rowsDTO); err != nil {
		return fmt.Errorf("decode fixtures: %w", err)
	}

	rows := make([]model.Fixture, 0, len(rowsDTO))
	for _, fx := range rowsDTO {
		rows = append(rows, model.Fixture{
			ID:                   fx.ID,
			Event:                fx.Event,
			KickoffTime:          fx.KickoffTime,
			Started:              fx.Started,
			Finished:             fx.Finished,
			ProvisionalStartTime: fx.ProvisionalStartTime,
			TeamHID:              uint(fx.TeamH), // ← uses Team.ID you already saved
			TeamAID:              uint(fx.TeamA),
			TeamHScore:           fx.TeamHScore,
			TeamAScore:           fx.TeamAScore,
			TeamHDifficulty:      fx.TeamHDifficulty,
			TeamADifficulty:      fx.TeamADifficulty,
			Minutes:              fx.Minutes,
			PulseID:              fx.PulseID,
			Code:                 fx.Code,
		})
	}

	// Upsert on fixture ID so re-runs are safe
	return db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"event", "kickoff_time", "started", "finished", "provisional_start_time",
			"team_h_id", "team_a_id", "team_h_score", "team_a_score",
			"team_h_difficulty", "team_a_difficulty", "minutes", "pulse_id", "code",
		}),
	}).Create(&rows).Error
}
func mapPosition(elementType int) string {
	switch elementType {
	case 1:
		return "GK"
	case 2:
		return "DEF"
	case 3:
		return "MID"
	case 4:
		return "FWD"
	default:
		return "UNK"
	}
}
