package advice

import (
	"strings"
	"testing"

	"bitbucket.org/Local/fpl-assistant/backend/internal/model"
	"gorm.io/gorm"
)

// logAndSettle is the common setup: record projections, insert the gameweek's
// real returns, then settle.
func seedStat(t *testing.T, db *gorm.DB, playerID uint, event, pts, mins, defcon int) {
	t.Helper()
	err := db.Create(&model.PlayerGameweekStat{
		PlayerID: playerID, Event: event,
		TotalPoints: pts, Minutes: mins, DefensiveContribution: defcon,
	}).Error
	if err != nil {
		t.Fatalf("seed stat: %v", err)
	}
}

func TestLogProjections_IsIdempotent(t *testing.T) {
	db := newTestDB(t)
	seedBase(t, db)
	seedSquad(t, db, healthySquad())

	rec, err := Build(db, 999)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	n1, err := LogProjections(db, rec)
	if err != nil {
		t.Fatalf("first log: %v", err)
	}
	n2, err := LogProjections(db, rec)
	if err != nil {
		t.Fatalf("second log: %v", err)
	}
	if n1 != n2 {
		t.Errorf("counts differ: %d then %d", n1, n2)
	}

	var total int64
	db.Model(&model.ProjectionLog{}).Count(&total)
	if int(total) != n1 {
		t.Errorf("re-logging duplicated rows: %d in table, expected %d", total, n1)
	}
}

func TestLogProjections_CapturesComponents(t *testing.T) {
	db := newTestDB(t)
	seedBase(t, db)
	seedSquad(t, db, healthySquad())

	rec, _ := Build(db, 999)
	if _, err := LogProjections(db, rec); err != nil {
		t.Fatalf("log: %v", err)
	}

	var row model.ProjectionLog
	if err := db.Where("web_name = ?", "MID1").First(&row).Error; err != nil {
		t.Fatalf("load: %v", err)
	}
	// Team 1 is home with FDR 2 in the seeded fixtures.
	if row.FDR != 2 {
		t.Errorf("FDR = %d, want 2", row.FDR)
	}
	if !row.IsHome {
		t.Error("expected a home fixture")
	}
	if row.Base <= 0 {
		t.Errorf("base not captured: %.2f", row.Base)
	}
	if row.Difficulty <= 0 || row.MinutesF <= 0 {
		t.Errorf("multipliers not captured: difficulty %.2f minutes %.2f", row.Difficulty, row.MinutesF)
	}
	if row.Settled {
		t.Error("a fresh projection must not be settled")
	}
}

func TestSettleProjections_SkipsPlayersWithNoStats(t *testing.T) {
	db := newTestDB(t)
	seedBase(t, db)
	seedSquad(t, db, healthySquad())
	rec, _ := Build(db, 999)
	LogProjections(db, rec)

	// Only one player has a stat row for the gameweek.
	seedStat(t, db, 8, 1, 7, 90, 4) // MID1

	n, err := SettleProjections(db, 1)
	if err != nil {
		t.Fatalf("settle: %v", err)
	}
	if n != 1 {
		t.Errorf("settled %d, want 1 — players without stats must be left alone", n)
	}

	var unsettled int64
	db.Model(&model.ProjectionLog{}).Where("settled = ?", false).Count(&unsettled)
	if unsettled == 0 {
		t.Error("everything got settled; a missing stat row must not count as zero points")
	}
}

func TestSettleProjections_RecordsActualsAndDefconHit(t *testing.T) {
	db := newTestDB(t)
	seedBase(t, db)
	seedSquad(t, db, healthySquad())
	rec, _ := Build(db, 999)
	LogProjections(db, rec)

	// DEF1 is a defender: threshold 10. Give him 12 actions -> hit.
	seedStat(t, db, 3, 1, 6, 90, 12)
	// MID1 is a midfielder: threshold 12. Give him 9 -> miss.
	seedStat(t, db, 8, 1, 2, 90, 9)

	if _, err := SettleProjections(db, 1); err != nil {
		t.Fatalf("settle: %v", err)
	}

	var def, mid model.ProjectionLog
	db.Where("web_name = ?", "DEF1").First(&def)
	db.Where("web_name = ?", "MID1").First(&mid)

	if def.Actual == nil || *def.Actual != 6 {
		t.Errorf("DEF1 actual not recorded: %v", def.Actual)
	}
	if def.DefconHit == nil || !*def.DefconHit {
		t.Error("DEF1 had 12 actions against a threshold of 10 — should be a hit")
	}
	if mid.DefconHit == nil || *mid.DefconHit {
		t.Error("MID1 had 9 actions against a threshold of 12 — should be a miss")
	}
	if def.Error() != def.Projected-6 {
		t.Errorf("Error() = %.2f, want %.2f", def.Error(), def.Projected-6)
	}
}

func TestAccuracyReport_EmptyIsHonest(t *testing.T) {
	db := newTestDB(t)
	seedBase(t, db)

	rep, err := BuildAccuracyReport(db, 0)
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if rep.Settled != 0 {
		t.Errorf("settled = %d, want 0", rep.Settled)
	}
	if rep.Note == "" {
		t.Error("an empty report must explain why it is empty rather than showing zeros")
	}
}

func TestAccuracyReport_ComputesBiasAndBaseline(t *testing.T) {
	db := newTestDB(t)
	seedBase(t, db)

	// Hand-build logs so the arithmetic is checkable: every projection is 2
	// points above the actual, so bias must be exactly +2 and MAE exactly 2.
	for i := 1; i <= 12; i++ {
		actual := i % 5
		row := model.ProjectionLog{
			Event: 1, PlayerID: uint(i), EntryID: 999,
			WebName: "P", Position: "MID", DataMode: ModeInSeason,
			Projected: float64(actual) + 2, Fixtures: 1, FDR: 3, IsHome: true,
			Settled: true, Actual: &actual,
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed log: %v", err)
		}
	}

	rep, err := BuildAccuracyReport(db, 0)
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if rep.Settled != 12 {
		t.Fatalf("settled = %d, want 12", rep.Settled)
	}
	if rep.Overall.MAE != 2 {
		t.Errorf("MAE = %.2f, want 2.00", rep.Overall.MAE)
	}
	if rep.Overall.Bias != 2 {
		t.Errorf("bias = %.2f, want +2.00 (systematically optimistic)", rep.Overall.Bias)
	}
	if rep.BaselineMAE <= 0 {
		t.Error("baseline MAE not computed")
	}
	// A constant +2 offset is worse than predicting the mean, so the model
	// should be reported as NOT beating the baseline.
	if rep.BeatsBaseline {
		t.Errorf("model MAE %.2f vs baseline %.2f — should not claim to beat it",
			rep.Overall.MAE, rep.BaselineMAE)
	}
	var sawBias, sawBaseline bool
	for _, f := range rep.Findings {
		if strings.Contains(f, "optimistic") {
			sawBias = true
		}
		if strings.Contains(f, "no better than") {
			sawBaseline = true
		}
	}
	if !sawBias {
		t.Errorf("expected a finding naming the optimistic bias, got %v", rep.Findings)
	}
	if !sawBaseline {
		t.Errorf("expected a finding admitting it loses to the baseline, got %v", rep.Findings)
	}
}

func TestAccuracyReport_DefconCalibrationIgnoresNonPlayers(t *testing.T) {
	db := newTestDB(t)
	seedBase(t, db)

	mk := func(id uint, chance float64, mins, defcon int, hit bool) {
		a, m, d, h := 3, mins, defcon, hit
		row := model.ProjectionLog{
			Event: 1, PlayerID: id, EntryID: 999, WebName: "P", Position: "DEF",
			DataMode: ModeInSeason, Projected: 3, Fixtures: 1, FDR: 3,
			DefconChance: chance, DefconThreshold: 10,
			Settled: true, Actual: &a, ActualMinutes: &m, ActualDefcon: &d, DefconHit: &h,
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	// Two players who featured: one hit, one missed -> observed 0.50.
	mk(1, 0.55, 90, 12, true)
	mk(2, 0.55, 90, 4, false)
	// One who never played — must be excluded, since not playing is a minutes
	// error rather than a calibration error.
	mk(3, 0.55, 0, 0, false)

	rep, err := BuildAccuracyReport(db, 0)
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if len(rep.DefconCalibration) != 1 {
		t.Fatalf("want 1 band, got %d", len(rep.DefconCalibration))
	}
	b := rep.DefconCalibration[0]
	if b.N != 2 {
		t.Errorf("band n = %d, want 2 (the non-player must be excluded)", b.N)
	}
	if b.Observed != 0.5 {
		t.Errorf("observed = %.2f, want 0.50", b.Observed)
	}
}
