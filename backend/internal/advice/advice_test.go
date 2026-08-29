package advice

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"bitbucket.org/Local/fpl-assistant/backend/internal/model"
	gormsqlite "gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// newTestDB builds an in-memory database with a squad shaped to exercise the
// interesting cases: an injured starter, a starter whose club has no fixture,
// and strong replacements sitting on the bench.
func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	db, err := gorm.Open(gormsqlite.Open("file::memory:?cache=shared&_pragma=foreign_keys(0)"),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open in-memory db: %v", err)
	}
	// Each test gets a private schema.
	db = db.Session(&gorm.Session{})
	if err := db.Exec("PRAGMA writable_schema = 0").Error; err != nil {
		t.Fatalf("pragma: %v", err)
	}

	if err := db.AutoMigrate(
		&model.Team{}, &model.Player{}, &model.Fixture{}, &model.Gameweek{},
		&model.PlayerGameweekStat{}, &model.UserTeam{}, &model.UserTeamPlayer{},
		&model.ProjectionLog{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// Start from a clean slate — the shared in-memory DB persists per process.
	for _, tbl := range []string{"teams", "Players", "fixtures", "gameweeks",
		"player_gameweek_stats", "user_teams", "user_team_players",
		"projection_logs"} {
		db.Exec("DELETE FROM " + tbl)
	}
	return db
}

func seedBase(t *testing.T, db *gorm.DB) {
	t.Helper()

	for i := 1; i <= 6; i++ {
		if err := db.Create(&model.Team{
			ID: uint(i), Name: fmt.Sprintf("Team %d", i),
			ShortName: fmt.Sprintf("T%d", i), Code: fmt.Sprintf("%d", i),
		}).Error; err != nil {
			t.Fatalf("seed team: %v", err)
		}
	}

	deadline := time.Now().Add(48 * time.Hour)
	if err := db.Create(&model.Gameweek{
		ID: 1, Name: "Gameweek 1", DeadlineTime: &deadline, IsNext: true,
	}).Error; err != nil {
		t.Fatalf("seed gameweek: %v", err)
	}

	// Teams 1-4 play in GW1. Teams 5 and 6 blank.
	fixtures := []model.Fixture{
		{ID: 1, Event: intPtr(1), TeamHID: 1, TeamAID: 2, TeamHDifficulty: 2, TeamADifficulty: 4},
		{ID: 2, Event: intPtr(1), TeamHID: 3, TeamAID: 4, TeamHDifficulty: 3, TeamADifficulty: 3},
	}
	for _, f := range fixtures {
		if err := db.Create(&f).Error; err != nil {
			t.Fatalf("seed fixture: %v", err)
		}
	}
}

type seedPlayer struct {
	id     uint
	name   string
	pos    string
	team   uint
	epNext float64
	status string
	chance *int
	start  bool // in the current XI
}

func seedSquad(t *testing.T, db *gorm.DB, players []seedPlayer) {
	t.Helper()

	team := model.UserTeam{ID: 1, EntryID: 999, UserName: "Tester", TeamName: "Test XI"}
	if err := db.Create(&team).Error; err != nil {
		t.Fatalf("seed user team: %v", err)
	}

	starterPos, benchPos := 1, 12
	for _, sp := range players {
		p := model.Player{
			ID: sp.id, FirstName: sp.name, LastName: sp.name, WebName: sp.name,
			TeamID: sp.team, Position: sp.pos, StartPrice: 5, CurrentPrice: 5,
			Status: sp.status, ChanceOfPlayingNextRound: sp.chance,
			EpNext: sp.epNext, PointsPerGame: sp.epNext,
			Minutes: 3000, Starts: 34,
		}
		if err := db.Create(&p).Error; err != nil {
			t.Fatalf("seed player %s: %v", sp.name, err)
		}

		pos := benchPos
		if sp.start {
			pos = starterPos
			starterPos++
		} else {
			benchPos++
		}
		if err := db.Create(&model.UserTeamPlayer{
			UserTeamID: team.ID, PlayerID: sp.id, IsStarting: sp.start,
			Position: pos, Multiplier: boolToMultiplier(sp.start),
		}).Error; err != nil {
			t.Fatalf("seed pick %s: %v", sp.name, err)
		}
	}
}

// A 2-5-5-3 squad: healthy XI, nothing to fix.
func healthySquad() []seedPlayer {
	return []seedPlayer{
		{1, "GK1", "GK", 1, 4.0, "a", nil, true},
		{2, "GK2", "GK", 3, 2.0, "a", nil, false},
		{3, "DEF1", "DEF", 1, 5.0, "a", nil, true},
		{4, "DEF2", "DEF", 1, 4.5, "a", nil, true},
		{5, "DEF3", "DEF", 3, 4.0, "a", nil, true},
		{6, "DEF4", "DEF", 3, 3.5, "a", nil, true},
		{7, "DEF5", "DEF", 4, 1.0, "a", nil, false},
		{8, "MID1", "MID", 1, 6.0, "a", nil, true},
		{9, "MID2", "MID", 2, 5.5, "a", nil, true},
		{10, "MID3", "MID", 3, 5.0, "a", nil, true},
		{11, "MID4", "MID", 4, 4.5, "a", nil, true},
		{12, "MID5", "MID", 4, 1.0, "a", nil, false},
		{13, "FWD1", "FWD", 1, 6.5, "a", nil, true},
		{14, "FWD2", "FWD", 3, 5.0, "a", nil, true},
		{15, "FWD3", "FWD", 4, 1.0, "a", nil, false},
	}
}

func TestBuild_HealthySquadNeedsNoChanges(t *testing.T) {
	db := newTestDB(t)
	seedBase(t, db)
	seedSquad(t, db, healthySquad())

	rec, err := Build(db, 999)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	if rec.Gameweek != 1 {
		t.Errorf("Gameweek = %d, want 1", rec.Gameweek)
	}
	if rec.DataMode != ModePreseason {
		t.Errorf("DataMode = %q, want %q", rec.DataMode, ModePreseason)
	}
	if len(rec.Swaps) != 0 {
		t.Errorf("expected no swaps, got %d: %+v", len(rec.Swaps), rec.Swaps)
	}
	if rec.ChangeNeed {
		t.Error("ChangeNeed = true, want false for an already-optimal XI")
	}
	if got := countRecommended(rec); got != 11 {
		t.Errorf("recommended XI has %d players, want 11", got)
	}
}

func TestBuild_BenchesInjuredStarter(t *testing.T) {
	db := newTestDB(t)
	seedBase(t, db)

	squad := healthySquad()
	// DEF1 is the best defender on paper but is injured; DEF5 is fit.
	squad[2].status = "i"
	squad[6].epNext = 4.8

	seedSquad(t, db, squad)

	rec, err := Build(db, 999)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	injured := findPlayer(t, rec, "DEF1")
	if injured.Score != 0 {
		t.Errorf("injured player scored %.2f, want 0", injured.Score)
	}
	if injured.RecommendedStarting {
		t.Error("injured player is still recommended to start")
	}
	if !rec.ChangeNeed || len(rec.Swaps) == 0 {
		t.Fatal("expected at least one swap for an injured starter")
	}
	if !hasWarningAbout(rec, "DEF1") {
		t.Errorf("expected a warning naming DEF1, got %v", rec.Warnings)
	}
}

func TestBuild_BenchesBlankGameweekPlayer(t *testing.T) {
	db := newTestDB(t)
	seedBase(t, db)

	squad := healthySquad()
	// Move MID1 to team 5, which has no GW1 fixture.
	squad[7].team = 5
	seedSquad(t, db, squad)

	rec, err := Build(db, 999)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	blank := findPlayer(t, rec, "MID1")
	if !blank.Blank {
		t.Error("MID1 should be flagged as blank")
	}
	if blank.Score != 0 {
		t.Errorf("blank player scored %.2f, want 0", blank.Score)
	}
	if blank.RecommendedStarting {
		t.Error("player with no fixture is still recommended to start")
	}
}

func TestBuild_DiscountsDoubtfulPlayer(t *testing.T) {
	db := newTestDB(t)
	seedBase(t, db)

	squad := healthySquad()
	chance := 25
	squad[12].status = "d" // FWD1
	squad[12].chance = &chance
	seedSquad(t, db, squad)

	rec, err := Build(db, 999)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	doubt := findPlayer(t, rec, "FWD1")
	if doubt.Score <= 0 {
		t.Errorf("doubtful player scored %.2f, want a positive discounted score", doubt.Score)
	}
	if doubt.Score >= doubt.BaseScore {
		t.Errorf("Score %.2f should be below BaseScore %.2f after a 25%% discount",
			doubt.Score, doubt.BaseScore)
	}
	if !hasWarningAbout(rec, "FWD1") {
		t.Errorf("expected a doubt warning naming FWD1, got %v", rec.Warnings)
	}
}

func TestBuild_RecommendsLegalFormation(t *testing.T) {
	db := newTestDB(t)
	seedBase(t, db)
	seedSquad(t, db, healthySquad())

	rec, err := Build(db, 999)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	var d, m, f int
	for _, p := range rec.Squad {
		if !p.RecommendedStarting {
			continue
		}
		switch p.Position {
		case "DEF":
			d++
		case "MID":
			m++
		case "FWD":
			f++
		}
	}
	if d < 3 || d > 5 {
		t.Errorf("illegal defender count %d", d)
	}
	if m < 2 || m > 5 {
		t.Errorf("illegal midfielder count %d", m)
	}
	if f < 1 || f > 3 {
		t.Errorf("illegal forward count %d", f)
	}
	if want := fmt.Sprintf("%d-%d-%d", d, m, f); rec.RecommendedFormation != want {
		t.Errorf("RecommendedFormation = %q, want %q", rec.RecommendedFormation, want)
	}
}

func TestBuild_CaptainIsTopScoringStarter(t *testing.T) {
	db := newTestDB(t)
	seedBase(t, db)
	seedSquad(t, db, healthySquad())

	rec, err := Build(db, 999)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	if rec.CaptainID == 0 {
		t.Fatal("no captain assigned")
	}
	capt := findPlayerByID(t, rec, rec.CaptainID)
	for _, p := range rec.Squad {
		if p.RecommendedStarting && p.Score > capt.Score {
			t.Errorf("captain %s (%.2f) is not the top starter — %s scores %.2f",
				capt.WebName, capt.Score, p.WebName, p.Score)
		}
	}
	if rec.ViceID == rec.CaptainID {
		t.Error("vice-captain must differ from captain")
	}
}

func TestBuild_UnsyncedEntryErrors(t *testing.T) {
	db := newTestDB(t)
	seedBase(t, db)

	if _, err := Build(db, 12345); err == nil {
		t.Fatal("expected an error for an entry with no stored squad")
	}
}

// --- helpers --------------------------------------------------------------

func countRecommended(rec *Recommendation) int {
	n := 0
	for _, p := range rec.Squad {
		if p.RecommendedStarting {
			n++
		}
	}
	return n
}

func findPlayer(t *testing.T, rec *Recommendation, name string) PlayerAdvice {
	t.Helper()
	for _, p := range rec.Squad {
		if p.WebName == name {
			return p
		}
	}
	t.Fatalf("player %s not found in recommendation", name)
	return PlayerAdvice{}
}

func findPlayerByID(t *testing.T, rec *Recommendation, id uint) PlayerAdvice {
	t.Helper()
	for _, p := range rec.Squad {
		if p.PlayerID == id {
			return p
		}
	}
	t.Fatalf("player id %d not found", id)
	return PlayerAdvice{}
}

func hasWarningAbout(rec *Recommendation, name string) bool {
	for _, w := range rec.Warnings {
		if strings.Contains(w, name) {
			return true
		}
	}
	return false
}

func intPtr(v int) *int { return &v }

func boolToMultiplier(starting bool) int {
	if starting {
		return 1
	}
	return 0
}
