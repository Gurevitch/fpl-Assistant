package advice

import (
	"testing"
	"time"

	"bitbucket.org/Local/fpl-assistant/backend/internal/model"
)

func TestDefconThresholdByPosition(t *testing.T) {
	cases := map[string]int{"DEF": 10, "GK": 10, "MID": 12, "FWD": 12}
	for pos, want := range cases {
		if got := (model.Player{Position: pos}).DefconThreshold(); got != want {
			t.Errorf("%s threshold = %d, want %d", pos, got, want)
		}
	}
}

func TestDefconLikelihoodScalesWithRate(t *testing.T) {
	// A defender averaging well above the threshold of 10 should be far more
	// likely to hit it than one averaging below.
	high := model.Player{Position: "DEF", DefensiveContributionPer90: 14.0}
	mid := model.Player{Position: "DEF", DefensiveContributionPer90: 10.0}
	low := model.Player{Position: "DEF", DefensiveContributionPer90: 5.0}
	none := model.Player{Position: "DEF"}

	if !(high.DefconLikelihood() > mid.DefconLikelihood()) {
		t.Errorf("14/90 (%.2f) should beat 10/90 (%.2f)", high.DefconLikelihood(), mid.DefconLikelihood())
	}
	if !(mid.DefconLikelihood() > low.DefconLikelihood()) {
		t.Errorf("10/90 (%.2f) should beat 5/90 (%.2f)", mid.DefconLikelihood(), low.DefconLikelihood())
	}
	if none.DefconLikelihood() != 0 {
		t.Errorf("no data should give 0, got %.2f", none.DefconLikelihood())
	}
	// A player just under the threshold must not be zeroed out — 8.9 per 90
	// against a threshold of 10 still clears it regularly.
	nearMiss := model.Player{Position: "DEF", DefensiveContributionPer90: 8.9}
	if nearMiss.DefconLikelihood() < 0.2 {
		t.Errorf("8.9/90 vs threshold 10 should still be meaningful, got %.2f", nearMiss.DefconLikelihood())
	}
}

func TestDefconThresholdDiffersForMidfielders(t *testing.T) {
	// Identical rates should favour the defender, whose threshold is lower.
	def := model.Player{Position: "DEF", DefensiveContributionPer90: 11.0}
	mid := model.Player{Position: "MID", DefensiveContributionPer90: 11.0}
	if !(def.DefconLikelihood() > mid.DefconLikelihood()) {
		t.Errorf("same rate should favour DEF (%.2f) over MID (%.2f)",
			def.DefconLikelihood(), mid.DefconLikelihood())
	}
}

func TestExpectedDefconPointsCapped(t *testing.T) {
	p := model.Player{Position: "DEF", DefensiveContributionPer90: 20.0}
	if got := p.ExpectedDefconPoints(); got > 2.0 {
		t.Errorf("expected DEFCON points %.2f exceeds the 2-point award", got)
	}
}

func TestPriceDirection(t *testing.T) {
	cases := []struct {
		in, out int
		want    string
	}{
		{100000, 1000, "rise"},
		{1000, 100000, "fall"},
		{5000, 5000, "hold"},
		{0, 0, "hold"},
	}
	for _, c := range cases {
		p := model.Player{TransfersInEvent: c.in, TransfersOutEvent: c.out}
		if got := p.PriceDirection(); got != c.want {
			t.Errorf("in=%d out=%d → %q, want %q", c.in, c.out, got, c.want)
		}
	}
}

func TestIsDifferential(t *testing.T) {
	if !(model.Player{SelectedByPercent: 2.0}).IsDifferential() {
		t.Error("2% should be a differential")
	}
	if (model.Player{SelectedByPercent: 40.0}).IsDifferential() {
		t.Error("40% is not a differential")
	}
	// A zero reading means no data rather than "owned by nobody".
	if (model.Player{SelectedByPercent: 0}).IsDifferential() {
		t.Error("0% should not count as a differential")
	}
}

func TestFindDifferentials_ScreensOwnershipAndMinutes(t *testing.T) {
	db := newTestDB(t)
	seedBase(t, db)

	// Team 1 plays in GW1 (home, FDR 2). Team 5 blanks.
	players := []model.Player{
		// Ideal: unowned, nailed, heavy DEFCON.
		{ID: 101, WebName: "Cheap", FirstName: "A", LastName: "A", Position: "DEF", TeamID: 1,
			CurrentPrice: 4.5, StartPrice: 4.5, SelectedByPercent: 0.4, Status: "a",
			Starts: 34, Minutes: 3000, EpNext: 2.2, DefensiveContributionPer90: 13.0},
		// Too popular to be a differential.
		{ID: 102, WebName: "Popular", FirstName: "B", LastName: "B", Position: "DEF", TeamID: 1,
			CurrentPrice: 6.0, StartPrice: 6.0, SelectedByPercent: 45.0, Status: "a",
			Starts: 34, Minutes: 3000, EpNext: 3.0, DefensiveContributionPer90: 13.0},
		// Unowned but barely plays — must be screened out by MinStarts.
		{ID: 103, WebName: "Benchwarmer", FirstName: "C", LastName: "C", Position: "DEF", TeamID: 1,
			CurrentPrice: 4.0, StartPrice: 4.0, SelectedByPercent: 0.2, Status: "a",
			Starts: 3, Minutes: 300, EpNext: 1.0, DefensiveContributionPer90: 15.0},
		// Unowned and nailed, but injured.
		{ID: 104, WebName: "Injured", FirstName: "D", LastName: "D", Position: "DEF", TeamID: 1,
			CurrentPrice: 4.5, StartPrice: 4.5, SelectedByPercent: 0.5, Status: "i",
			Starts: 30, Minutes: 2700, EpNext: 2.0, DefensiveContributionPer90: 12.0},
		// Unowned and nailed, but their club has no GW1 fixture.
		{ID: 105, WebName: "Blanking", FirstName: "E", LastName: "E", Position: "DEF", TeamID: 5,
			CurrentPrice: 4.5, StartPrice: 4.5, SelectedByPercent: 0.3, Status: "a",
			Starts: 30, Minutes: 2700, EpNext: 2.0, DefensiveContributionPer90: 12.0},
	}
	for _, p := range players {
		if err := db.Create(&p).Error; err != nil {
			t.Fatalf("seed %s: %v", p.WebName, err)
		}
	}

	got, err := FindDifferentials(db, DifferentialOpts{MaxOwnership: 5, MinStarts: 15, Limit: 10})
	if err != nil {
		t.Fatalf("FindDifferentials: %v", err)
	}

	names := map[string]bool{}
	for _, d := range got {
		names[d.WebName] = true
	}
	if !names["Cheap"] {
		t.Error("the nailed unowned DEFCON defender should be returned")
	}
	for _, excluded := range []string{"Popular", "Benchwarmer", "Injured", "Blanking"} {
		if names[excluded] {
			t.Errorf("%s should have been screened out, got %v", excluded, names)
		}
	}
}

func TestFindDifferentials_RatingRewardsScarcity(t *testing.T) {
	db := newTestDB(t)
	seedBase(t, db)

	// Two otherwise identical players at different ownership levels.
	for _, p := range []model.Player{
		{ID: 201, WebName: "Rare", FirstName: "A", LastName: "A", Position: "DEF", TeamID: 1,
			CurrentPrice: 5.0, StartPrice: 5.0, SelectedByPercent: 0.3, Status: "a",
			Starts: 34, Minutes: 3000, EpNext: 2.5, DefensiveContributionPer90: 11.0},
		{ID: 202, WebName: "Common", FirstName: "B", LastName: "B", Position: "DEF", TeamID: 1,
			CurrentPrice: 5.0, StartPrice: 5.0, SelectedByPercent: 4.8, Status: "a",
			Starts: 34, Minutes: 3000, EpNext: 2.5, DefensiveContributionPer90: 11.0},
	} {
		if err := db.Create(&p).Error; err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	got, err := FindDifferentials(db, DifferentialOpts{MaxOwnership: 5, MinStarts: 15, Limit: 10})
	if err != nil {
		t.Fatalf("FindDifferentials: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("want 2 results, got %d", len(got))
	}
	if got[0].WebName != "Rare" {
		t.Errorf("the rarer player should rank first, got %q (ratings %.2f vs %.2f)",
			got[0].WebName, got[0].Rating, got[1].Rating)
	}
	// Equal projected score, so only the scarcity weighting should differ.
	if got[0].Score != got[1].Score {
		t.Errorf("scores should match (%.2f vs %.2f) — only rating should differ",
			got[0].Score, got[1].Score)
	}
}

func TestBuildPriceReport_SurfacesNextDeadline(t *testing.T) {
	db := newTestDB(t)
	seedBase(t, db)

	past := time.Now().Add(-24 * time.Hour)
	soon := time.Now().Add(6 * time.Hour)
	later := time.Now().Add(30 * time.Hour)

	rep, err := BuildPriceReport(db, 0, []time.Time{past, soon, later})
	if err != nil {
		t.Fatalf("BuildPriceReport: %v", err)
	}
	if rep.NextPriceChange == nil {
		t.Fatal("expected a next price change")
	}
	if !rep.NextPriceChange.Equal(soon) {
		t.Errorf("next change = %v, want %v (past deadlines must be dropped)", rep.NextPriceChange, soon)
	}
	if len(rep.UpcomingChanges) != 2 {
		t.Errorf("want 2 upcoming changes, got %d", len(rep.UpcomingChanges))
	}
}

func TestBuildPriceReport_FlagsFallingSquadPlayer(t *testing.T) {
	db := newTestDB(t)
	seedBase(t, db)
	seedSquad(t, db, healthySquad())

	// Push GK1 into heavy net transfers out.
	if err := db.Model(&model.Player{}).Where("id = ?", 1).
		Updates(map[string]any{"transfers_in_event": 100, "transfers_out_event": 200000}).Error; err != nil {
		t.Fatalf("update transfers: %v", err)
	}

	rep, err := BuildPriceReport(db, 999, []time.Time{time.Now().Add(3 * time.Hour)})
	if err != nil {
		t.Fatalf("BuildPriceReport: %v", err)
	}
	if len(rep.SquadFalling) == 0 {
		t.Fatal("expected the falling squad player to be flagged")
	}
	if rep.SquadFalling[0].WebName != "GK1" {
		t.Errorf("flagged %q, want GK1", rep.SquadFalling[0].WebName)
	}
	if len(rep.Warnings) == 0 {
		t.Error("expected a warning about the falling player")
	}
}
