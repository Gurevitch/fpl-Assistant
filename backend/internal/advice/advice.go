// Package advice turns a stored squad plus imported FPL data into a concrete
// start/bench recommendation for the upcoming gameweek.
//
// The engine is deliberately explicit about *where its signal comes from*.
// Before a season's first ball is kicked there are no recent games, FPL's
// `form` field is 0.0 for every player, and the season totals still show the
// previous campaign. Pretending otherwise would produce confident nonsense, so
// the engine reports a DataMode and adjusts which inputs it trusts.
package advice

import (
	"fmt"
	"math"
	"sort"
	"time"

	"bitbucket.org/Local/fpl-assistant/backend/internal/model"
	"gorm.io/gorm"
)

// DataMode describes how much real evidence the recommendation rests on.
const (
	// ModePreseason means no gameweek has been played yet: advice is driven by
	// availability, fixtures and projections rather than form.
	ModePreseason = "preseason"
	// ModeEarly means fewer than three gameweeks are in the books, so recent
	// form is noisy and is blended heavily with projections.
	ModeEarly = "early_season"
	// ModeInSeason means there is enough history for form to lead.
	ModeInSeason = "in_season"
)

// recentWindow is how many played gameweeks count as "recent games".
const recentWindow = 5

// legalFormations lists every formation FPL permits (1 GK is implied).
var legalFormations = [][3]int{
	{3, 4, 3}, {3, 5, 2}, {4, 3, 3}, {4, 4, 2},
	{4, 5, 1}, {5, 2, 3}, {5, 3, 2}, {5, 4, 1},
}

// FixtureNote is one match a player's club plays in the target gameweek.
type FixtureNote struct {
	OpponentID    uint       `json:"opponent_id"`
	Opponent      string     `json:"opponent"`
	IsHome        bool       `json:"is_home"`
	Difficulty    int        `json:"difficulty"`
	KickoffTime   *time.Time `json:"kickoff_time"`
	DifficultyStr string     `json:"difficulty_label"`
}

// ScoreComponents records the inputs that produced a projection.
//
// Score is a product of these, so storing them alongside the projection is what
// makes the model falsifiable: if projections are systematically high we can
// see whether it is the fixture multiplier, the minutes discount or the base
// expectation that is wrong, instead of guessing.
type ScoreComponents struct {
	Base         float64 `json:"base"`
	Difficulty   float64 `json:"difficulty"`
	Home         float64 `json:"home"`
	Minutes      float64 `json:"minutes"`
	Availability float64 `json:"availability"`
	Defcon       float64 `json:"defcon"`

	// Fixtures is 0 for a blank, 1 normally, 2 for a double.
	Fixtures int `json:"fixtures"`
	// FDR is the difficulty of the first fixture, for bucketing error by FDR.
	FDR    int  `json:"fdr"`
	IsHome bool `json:"is_home"`
}

// GameweekReturn is a single past gameweek for a player.
type GameweekReturn struct {
	Event   int `json:"event"`
	Points  int `json:"points"`
	Minutes int `json:"minutes"`
	Starts  int `json:"starts"`
}

// PlayerAdvice is the engine's verdict on one squad member.
type PlayerAdvice struct {
	PlayerID uint    `json:"player_id"`
	WebName  string  `json:"web_name"`
	Position string  `json:"position"`
	TeamID   uint    `json:"team_id"`
	Team     string  `json:"team"`
	Price    float64 `json:"price"`

	// Score is projected points for the gameweek after every adjustment.
	Score float64 `json:"score"`
	// BaseScore is the pre-adjustment expectation, useful for explaining Score.
	BaseScore float64 `json:"base_score"`

	Status          string `json:"status"`
	StatusLabel     string `json:"status_label"`
	News            string `json:"news"`
	ChanceOfPlaying *int   `json:"chance_of_playing"`
	Available       bool   `json:"available"`

	Fixtures    []FixtureNote    `json:"fixtures"`
	Blank       bool             `json:"blank"`
	Double      bool             `json:"double"`
	RecentForm  []GameweekReturn `json:"recent_form"`
	RecentTotal int              `json:"recent_total"`

	// DefconPer90 and DefconHitChance expose the defensive-contribution
	// component of Score, which drives cheap-defender value.
	DefconPer90     float64 `json:"defcon_per_90"`
	DefconHitChance float64 `json:"defcon_hit_chance"`

	// Components breaks Score into its multiplicative parts so that when a
	// projection misses, the error can be attributed to a specific factor
	// rather than to the model as a whole.
	Components ScoreComponents `json:"components"`

	// Ownership and PriceDirection support differential and price decisions.
	Ownership      float64 `json:"ownership"`
	PriceDirection string  `json:"price_direction"`

	CurrentlyStarting   bool `json:"currently_starting"`
	RecommendedStarting bool `json:"recommended_starting"`
	IsCaptain           bool `json:"is_captain"`
	IsVice              bool `json:"is_vice"`

	Reasons []string `json:"reasons"`
}

// Swap is a recommended change to the starting XI.
type Swap struct {
	OutID   uint    `json:"out_id"`
	OutName string  `json:"out_name"`
	InID    uint    `json:"in_id"`
	InName  string  `json:"in_name"`
	Gain    float64 `json:"gain"`
	Reason  string  `json:"reason"`
}

// Recommendation is the full response.
type Recommendation struct {
	EntryID  int        `json:"entry_id"`
	TeamName string     `json:"team_name"`
	Gameweek int        `json:"gameweek"`
	Deadline *time.Time `json:"deadline"`

	DataMode        string `json:"data_mode"`
	DataModeNote    string `json:"data_mode_note"`
	GameweeksPlayed int    `json:"gameweeks_played"`

	CurrentFormation     string `json:"current_formation"`
	RecommendedFormation string `json:"recommended_formation"`

	Squad []PlayerAdvice `json:"squad"`
	Swaps []Swap         `json:"swaps"`

	CaptainID   uint   `json:"captain_id"`
	CaptainName string `json:"captain_name"`
	ViceID      uint   `json:"vice_id"`
	ViceName    string `json:"vice_name"`
	CaptainNote string `json:"captain_note"`

	Warnings   []string `json:"warnings"`
	ChangeNeed bool     `json:"changes_needed"`
	Summary    string   `json:"summary"`
}

// Build produces a recommendation for the given squad and gameweek.
func Build(db *gorm.DB, entryID int) (*Recommendation, error) {
	var team model.UserTeam
	if err := db.Where("entry_id = ?", entryID).First(&team).Error; err != nil {
		return nil, fmt.Errorf("no synced squad for entry %d: %w", entryID, err)
	}

	var picks []model.UserTeamPlayer
	if err := db.Where("user_team_id = ?", team.ID).Order("position ASC").Find(&picks).Error; err != nil {
		return nil, fmt.Errorf("load picks: %w", err)
	}
	if len(picks) == 0 {
		return nil, fmt.Errorf("entry %d has no stored picks — sync the squad first", entryID)
	}

	gw, deadline, err := targetGameweek(db)
	if err != nil {
		return nil, err
	}

	played, err := playedGameweeks(db)
	if err != nil {
		return nil, err
	}

	mode, note := classifyMode(len(played))

	teams, err := loadTeams(db)
	if err != nil {
		return nil, err
	}

	fixturesByTeam, err := loadGameweekFixtures(db, gw, teams)
	if err != nil {
		return nil, err
	}

	ids := make([]uint, 0, len(picks))
	for _, p := range picks {
		ids = append(ids, p.PlayerID)
	}

	var players []model.Player
	if err := db.Where("id IN ?", ids).Find(&players).Error; err != nil {
		return nil, fmt.Errorf("load players: %w", err)
	}
	byID := make(map[uint]model.Player, len(players))
	for _, p := range players {
		byID[p.ID] = p
	}

	recent, err := loadRecentForm(db, ids, played)
	if err != nil {
		return nil, err
	}

	rec := &Recommendation{
		EntryID:         entryID,
		TeamName:        team.TeamName,
		Gameweek:        gw,
		Deadline:        deadline,
		DataMode:        mode,
		DataModeNote:    note,
		GameweeksPlayed: len(played),
	}

	squad := make([]PlayerAdvice, 0, len(picks))
	for _, pick := range picks {
		p, ok := byID[pick.PlayerID]
		if !ok {
			rec.Warnings = append(rec.Warnings,
				fmt.Sprintf("Player %d is in your squad but missing from the local database — run an import.", pick.PlayerID))
			continue
		}
		squad = append(squad, evaluate(p, pick, teams, fixturesByTeam[p.TeamID], recent[p.ID], mode))
	}

	// Pick the best legal XI, then diff it against the current one.
	best, formation := bestXI(squad)
	for i := range squad {
		squad[i].RecommendedStarting = best[squad[i].PlayerID]
	}

	rec.Squad = squad
	rec.RecommendedFormation = formation
	rec.CurrentFormation = currentFormation(squad)
	rec.Swaps = buildSwaps(squad)
	rec.ChangeNeed = len(rec.Swaps) > 0

	assignCaptain(rec, squad)
	collectWarnings(rec, squad)
	rec.Summary = summarize(rec)

	return rec, nil
}

// evaluate scores one player for the target gameweek.
func evaluate(
	p model.Player,
	pick model.UserTeamPlayer,
	teams map[uint]model.Team,
	fixtures []FixtureNote,
	form []GameweekReturn,
	mode string,
) PlayerAdvice {
	a := PlayerAdvice{
		PlayerID:          p.ID,
		WebName:           p.WebName,
		Position:          p.Position,
		TeamID:            p.TeamID,
		Team:              teams[p.TeamID].ShortName,
		Price:             p.CurrentPrice,
		Status:            p.Status,
		StatusLabel:       p.StatusLabel(),
		News:              p.News,
		ChanceOfPlaying:   p.ChanceOfPlayingNextRound,
		Available:         p.IsAvailable(),
		Fixtures:          fixtures,
		Blank:             len(fixtures) == 0,
		Double:            len(fixtures) > 1,
		RecentForm:        form,
		CurrentlyStarting: pick.IsStarting,
		IsCaptain:         pick.IsCaptain,
		IsVice:            pick.IsVice,
	}

	for _, f := range form {
		a.RecentTotal += f.Points
	}

	base := baseExpectation(p, form, mode)
	a.BaseScore = round2(base)

	// A blank gameweek scores zero regardless of quality.
	if a.Blank {
		a.Score = 0
		a.Components = ScoreComponents{Base: round2(base), Fixtures: 0}
		a.Reasons = append(a.Reasons, "No fixture this gameweek — will score 0.")
		return a
	}

	availability := p.AvailabilityFactor()
	minutes := minutesFactor(p, form, mode)

	// Score every fixture separately so doubles accumulate correctly.
	//
	// DEFCON is added on top rather than folded into base: FPL's ep_next
	// under-weights defensive contributions, and for a tackle-heavy defender or
	// holding midfielder they can be the difference between a 2-point and a
	// 6-point return.
	total := 0.0
	for _, f := range fixtures {
		total += base * difficultyFactor(f.Difficulty) * homeFactor(f.IsHome)
		total += p.ExpectedDefconPoints()
	}
	a.Score = round2(total * availability * minutes)

	a.Components = ScoreComponents{
		Base:         round2(base),
		Difficulty:   difficultyFactor(fixtures[0].Difficulty),
		Home:         homeFactor(fixtures[0].IsHome),
		Minutes:      round2(minutes),
		Availability: round2(availability),
		Defcon:       round2(p.ExpectedDefconPoints()),
		Fixtures:     len(fixtures),
		FDR:          fixtures[0].Difficulty,
		IsHome:       fixtures[0].IsHome,
	}
	a.DefconPer90 = p.DefensiveContributionPer90
	a.DefconHitChance = round2(p.DefconLikelihood())
	a.Ownership = p.SelectedByPercent
	a.PriceDirection = p.PriceDirection()

	a.Reasons = explain(p, a, availability, minutes, mode)
	return a
}

// baseExpectation is the per-fixture points expectation before fixture,
// availability and minutes adjustments.
//
// Which inputs are trusted depends on how much of the season has been played:
// recent games lead once there is enough of them, and FPL's own ep_next
// projection carries the weight before that.
func baseExpectation(p model.Player, form []GameweekReturn, mode string) float64 {
	projection := p.EpNext
	if projection <= 0 {
		projection = p.PointsPerGame
	}

	if len(form) == 0 {
		if projection > 0 {
			return projection
		}
		// Last resort: previous-season scoring rate.
		return p.PointsPerGame
	}

	// Recency-weighted average of recent returns; the most recent gameweek
	// carries the most weight.
	var weighted, weights float64
	for i, f := range form {
		w := math.Pow(0.85, float64(i))
		weighted += float64(f.Points) * w
		weights += w
	}
	formAvg := 0.0
	if weights > 0 {
		formAvg = weighted / weights
	}

	switch mode {
	case ModeInSeason:
		return 0.7*formAvg + 0.3*projection
	case ModeEarly:
		return 0.45*formAvg + 0.55*projection
	default:
		return projection
	}
}

// difficultyFactor converts FPL's 1-5 fixture difficulty rating into a
// multiplier. FDR 3 is neutral.
func difficultyFactor(fdr int) float64 {
	switch fdr {
	case 1:
		return 1.25
	case 2:
		return 1.12
	case 3:
		return 1.0
	case 4:
		return 0.88
	case 5:
		return 0.75
	default:
		return 1.0
	}
}

func homeFactor(isHome bool) float64 {
	if isHome {
		return 1.04
	}
	return 0.96
}

// minutesFactor penalises players who are not nailed on to start. Before any
// games are played this leans on last season's starts-per-appearance ratio.
func minutesFactor(p model.Player, form []GameweekReturn, mode string) float64 {
	if mode != ModePreseason && len(form) > 0 {
		played, starts := 0, 0
		for _, f := range form {
			if f.Minutes > 0 {
				played++
			}
			if f.Starts > 0 {
				starts++
			}
		}
		if played == 0 {
			return 0.35 // hasn't featured at all recently
		}
		ratio := float64(starts) / float64(len(form))
		return 0.45 + 0.55*clamp(ratio, 0, 1)
	}

	// Preseason: approximate from last season's minutes.
	if p.Minutes <= 0 {
		// No track record — a genuine unknown, not necessarily bad.
		return 0.7
	}
	if p.Starts > 0 {
		avgMinutesPerStart := float64(p.Minutes) / float64(p.Starts)
		// ~30 starts of a 38-game season is a nailed-on regular.
		nailed := clamp(float64(p.Starts)/30.0, 0, 1)
		if avgMinutesPerStart < 60 {
			nailed *= 0.85
		}
		return 0.5 + 0.5*nailed
	}
	return 0.55
}

// explain produces the human-readable reasoning shown to the manager.
func explain(p model.Player, a PlayerAdvice, availability, minutes float64, mode string) []string {
	var out []string

	switch p.Status {
	case "i":
		out = append(out, fmt.Sprintf("🚑 Injured — %s", fallback(p.News, "no return date given")))
	case "s":
		out = append(out, fmt.Sprintf("🟥 Suspended — %s", fallback(p.News, "unavailable")))
	case "u":
		out = append(out, fmt.Sprintf("⛔ Unavailable — %s", fallback(p.News, "not in the game")))
	case "n":
		out = append(out, fmt.Sprintf("↪️ On loan / ineligible — %s", fallback(p.News, "")))
	case "d":
		pct := "unspecified"
		if p.ChanceOfPlayingNextRound != nil {
			pct = fmt.Sprintf("%d%%", *p.ChanceOfPlayingNextRound)
		}
		out = append(out, fmt.Sprintf("⚠️ Doubtful (%s chance) — %s", pct, fallback(p.News, "carrying a knock")))
	}

	for _, f := range a.Fixtures {
		venue := "away at"
		if f.IsHome {
			venue = "home to"
		}
		out = append(out, fmt.Sprintf("Fixture: %s %s (FDR %d — %s)", venue, f.Opponent, f.Difficulty, f.DifficultyStr))
	}
	if a.Double {
		out = append(out, "🔥 Double gameweek — two fixtures.")
	}

	if mode == ModePreseason {
		if p.EpNext > 0 {
			out = append(out, fmt.Sprintf("No games played yet; using FPL's projection of %.1f pts.", p.EpNext))
		}
		if p.Minutes > 0 {
			out = append(out, fmt.Sprintf("Last season: %d starts, %d minutes, %.1f pts/game.", p.Starts, p.Minutes, p.PointsPerGame))
		} else {
			out = append(out, "No Premier League minutes on record — an unknown quantity.")
		}
	} else if len(a.RecentForm) > 0 {
		out = append(out, fmt.Sprintf("Last %d GWs: %d pts total (%s).",
			len(a.RecentForm), a.RecentTotal, formatReturns(a.RecentForm)))
	}

	if minutes < 0.7 {
		out = append(out, "🔄 Rotation risk — not a guaranteed starter.")
	}
	if availability > 0 && availability < 1 {
		out = append(out, fmt.Sprintf("Score discounted to %.0f%% for availability.", availability*100))
	}
	return out
}

// bestXI selects the highest-scoring legal starting XI and returns the set of
// selected player ids along with the formation used.
func bestXI(squad []PlayerAdvice) (map[uint]bool, string) {
	byPos := map[string][]PlayerAdvice{}
	for _, p := range squad {
		byPos[p.Position] = append(byPos[p.Position], p)
	}
	for pos := range byPos {
		sort.SliceStable(byPos[pos], func(i, j int) bool {
			return byPos[pos][i].Score > byPos[pos][j].Score
		})
	}

	bestTotal := -1.0
	var bestSet map[uint]bool
	bestName := ""

	for _, f := range legalFormations {
		d, m, fw := f[0], f[1], f[2]
		if len(byPos["GK"]) < 1 || len(byPos["DEF"]) < d ||
			len(byPos["MID"]) < m || len(byPos["FWD"]) < fw {
			continue
		}
		total := byPos["GK"][0].Score
		set := map[uint]bool{byPos["GK"][0].PlayerID: true}
		for i := 0; i < d; i++ {
			total += byPos["DEF"][i].Score
			set[byPos["DEF"][i].PlayerID] = true
		}
		for i := 0; i < m; i++ {
			total += byPos["MID"][i].Score
			set[byPos["MID"][i].PlayerID] = true
		}
		for i := 0; i < fw; i++ {
			total += byPos["FWD"][i].Score
			set[byPos["FWD"][i].PlayerID] = true
		}
		if total > bestTotal {
			bestTotal, bestSet, bestName = total, set, fmt.Sprintf("%d-%d-%d", d, m, fw)
		}
	}

	if bestSet == nil {
		return map[uint]bool{}, ""
	}
	return bestSet, bestName
}

// buildSwaps pairs players who should come out with those who should come in,
// matching them by the size of the gain so the advice reads as concrete moves.
func buildSwaps(squad []PlayerAdvice) []Swap {
	var out, in []PlayerAdvice
	for _, p := range squad {
		switch {
		case p.CurrentlyStarting && !p.RecommendedStarting:
			out = append(out, p)
		case !p.CurrentlyStarting && p.RecommendedStarting:
			in = append(in, p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score < out[j].Score })
	sort.SliceStable(in, func(i, j int) bool { return in[i].Score > in[j].Score })

	n := len(out)
	if len(in) < n {
		n = len(in)
	}
	swaps := make([]Swap, 0, n)
	for i := 0; i < n; i++ {
		swaps = append(swaps, Swap{
			OutID:   out[i].PlayerID,
			OutName: out[i].WebName,
			InID:    in[i].PlayerID,
			InName:  in[i].WebName,
			Gain:    round2(in[i].Score - out[i].Score),
			Reason:  swapReason(out[i], in[i]),
		})
	}
	return swaps
}

func swapReason(out, in PlayerAdvice) string {
	switch {
	case out.Blank:
		return fmt.Sprintf("%s has no fixture this gameweek; %s does.", out.WebName, in.WebName)
	case !out.Available:
		return fmt.Sprintf("%s is %s. %s is fit and playing.", out.WebName, out.StatusLabel, in.WebName)
	case out.Status == "d":
		return fmt.Sprintf("%s is a doubt; %s is the safer start.", out.WebName, in.WebName)
	case in.Double:
		return fmt.Sprintf("%s has a double gameweek — two chances to score.", in.WebName)
	default:
		return fmt.Sprintf("%s projects %.1f pts vs %.1f for %s.", in.WebName, in.Score, out.Score, out.WebName)
	}
}

// assignCaptain picks the armband from the recommended XI, preferring a
// different fixture for the vice so one postponed match can't sink both.
func assignCaptain(rec *Recommendation, squad []PlayerAdvice) {
	starters := make([]PlayerAdvice, 0, 11)
	for _, p := range squad {
		if p.RecommendedStarting {
			starters = append(starters, p)
		}
	}
	sort.SliceStable(starters, func(i, j int) bool { return starters[i].Score > starters[j].Score })
	if len(starters) == 0 {
		return
	}

	cap := starters[0]
	rec.CaptainID, rec.CaptainName = cap.PlayerID, cap.WebName

	for _, p := range starters[1:] {
		if p.TeamID != cap.TeamID {
			rec.ViceID, rec.ViceName = p.PlayerID, p.WebName
			break
		}
	}
	if rec.ViceID == 0 && len(starters) > 1 {
		rec.ViceID, rec.ViceName = starters[1].PlayerID, starters[1].WebName
	}

	var currentCap string
	for _, p := range squad {
		if p.IsCaptain {
			currentCap = p.WebName
		}
	}
	switch {
	case currentCap == "":
		rec.CaptainNote = fmt.Sprintf("Captain %s (%.1f projected).", cap.WebName, cap.Score)
	case currentCap == cap.WebName:
		rec.CaptainNote = fmt.Sprintf("Keep the armband on %s — still the top projection at %.1f.", cap.WebName, cap.Score)
	default:
		rec.CaptainNote = fmt.Sprintf("Consider moving the armband from %s to %s (%.1f projected).", currentCap, cap.WebName, cap.Score)
	}
}

func collectWarnings(rec *Recommendation, squad []PlayerAdvice) {
	for _, p := range squad {
		if !p.Available && p.CurrentlyStarting {
			rec.Warnings = append(rec.Warnings,
				fmt.Sprintf("%s (%s) is %s and is currently in your XI: %s",
					p.WebName, p.Team, p.StatusLabel, fallback(p.News, "no details")))
		}
		if p.Blank && p.CurrentlyStarting {
			rec.Warnings = append(rec.Warnings,
				fmt.Sprintf("%s (%s) has no fixture in GW%d.", p.WebName, p.Team, rec.Gameweek))
		}
		if p.Status == "d" && p.CurrentlyStarting {
			pct := "unspecified"
			if p.ChanceOfPlaying != nil {
				pct = fmt.Sprintf("%d%%", *p.ChanceOfPlaying)
			}
			rec.Warnings = append(rec.Warnings,
				fmt.Sprintf("%s (%s) is a doubt (%s): %s", p.WebName, p.Team, pct, fallback(p.News, "no details")))
		}
	}
}

func summarize(rec *Recommendation) string {
	if len(rec.Swaps) == 0 {
		return fmt.Sprintf("No changes needed for GW%d — your current XI is already the highest-projecting legal lineup. %s",
			rec.Gameweek, rec.CaptainNote)
	}
	return fmt.Sprintf("%d change(s) recommended for GW%d, worth about %.1f projected points. %s",
		len(rec.Swaps), rec.Gameweek, totalGain(rec.Swaps), rec.CaptainNote)
}

func totalGain(swaps []Swap) float64 {
	t := 0.0
	for _, s := range swaps {
		t += s.Gain
	}
	return round2(t)
}

func currentFormation(squad []PlayerAdvice) string {
	d, m, f := 0, 0, 0
	for _, p := range squad {
		if !p.CurrentlyStarting {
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
	if d+m+f == 0 {
		return ""
	}
	return fmt.Sprintf("%d-%d-%d", d, m, f)
}

// --- data loading ---------------------------------------------------------

func targetGameweek(db *gorm.DB) (int, *time.Time, error) {
	var gw model.Gameweek
	if err := db.Where("is_next = ?", true).First(&gw).Error; err == nil {
		return gw.ID, gw.DeadlineTime, nil
	}
	if err := db.Where("is_current = ?", true).First(&gw).Error; err == nil {
		return gw.ID, gw.DeadlineTime, nil
	}
	// Fall back to the first gameweek whose deadline is still ahead of us.
	if err := db.Where("deadline_time > ?", time.Now()).Order("id ASC").First(&gw).Error; err == nil {
		return gw.ID, gw.DeadlineTime, nil
	}
	return 0, nil, fmt.Errorf("could not determine the upcoming gameweek — run an FPL import first")
}

func playedGameweeks(db *gorm.DB) ([]int, error) {
	var gws []model.Gameweek
	if err := db.Where("finished = ?", true).Order("id DESC").Find(&gws).Error; err != nil {
		return nil, fmt.Errorf("load played gameweeks: %w", err)
	}
	out := make([]int, 0, len(gws))
	for _, g := range gws {
		out = append(out, g.ID)
	}
	return out, nil
}

func classifyMode(played int) (string, string) {
	switch {
	case played == 0:
		return ModePreseason, "No gameweeks have been played yet, so there is no recent-form data. " +
			"Every player's `form` reads 0.0 and season totals still reflect last season. " +
			"This advice is based on availability, fixture difficulty, FPL's own projections and last season's minutes."
	case played < 3:
		return ModeEarly, fmt.Sprintf("Only %d gameweek(s) played — recent form is still a small sample, "+
			"so it is blended roughly half-and-half with projections.", played)
	default:
		return ModeInSeason, fmt.Sprintf("%d gameweeks played — recent form leads the projection.", played)
	}
}

func loadTeams(db *gorm.DB) (map[uint]model.Team, error) {
	var teams []model.Team
	if err := db.Find(&teams).Error; err != nil {
		return nil, fmt.Errorf("load teams: %w", err)
	}
	m := make(map[uint]model.Team, len(teams))
	for _, t := range teams {
		m[t.ID] = t
	}
	return m, nil
}

// loadGameweekFixtures maps each team id to the fixtures it plays in the
// gameweek. A team missing from the map has a blank; a team with two entries
// has a double.
func loadGameweekFixtures(db *gorm.DB, gw int, teams map[uint]model.Team) (map[uint][]FixtureNote, error) {
	var fixtures []model.Fixture
	if err := db.Where("event = ?", gw).Find(&fixtures).Error; err != nil {
		return nil, fmt.Errorf("load fixtures: %w", err)
	}

	out := map[uint][]FixtureNote{}
	for _, f := range fixtures {
		out[f.TeamHID] = append(out[f.TeamHID], FixtureNote{
			OpponentID:    f.TeamAID,
			Opponent:      teams[f.TeamAID].ShortName,
			IsHome:        true,
			Difficulty:    f.TeamHDifficulty,
			DifficultyStr: difficultyLabel(f.TeamHDifficulty),
			KickoffTime:   f.KickoffTime,
		})
		out[f.TeamAID] = append(out[f.TeamAID], FixtureNote{
			OpponentID:    f.TeamHID,
			Opponent:      teams[f.TeamHID].ShortName,
			IsHome:        false,
			Difficulty:    f.TeamADifficulty,
			DifficultyStr: difficultyLabel(f.TeamADifficulty),
			KickoffTime:   f.KickoffTime,
		})
	}
	return out, nil
}

// loadRecentForm returns each player's returns over the most recent played
// gameweeks, newest first.
func loadRecentForm(db *gorm.DB, ids []uint, played []int) (map[uint][]GameweekReturn, error) {
	out := map[uint][]GameweekReturn{}
	if len(played) == 0 || len(ids) == 0 {
		return out, nil
	}

	window := played
	if len(window) > recentWindow {
		window = window[:recentWindow]
	}

	var stats []model.PlayerGameweekStat
	if err := db.Where("player_id IN ? AND event IN ?", ids, window).
		Order("event DESC").Find(&stats).Error; err != nil {
		return nil, fmt.Errorf("load recent form: %w", err)
	}
	for _, s := range stats {
		out[s.PlayerID] = append(out[s.PlayerID], GameweekReturn{
			Event:   s.Event,
			Points:  s.TotalPoints,
			Minutes: s.Minutes,
			Starts:  s.Starts,
		})
	}
	for id := range out {
		sort.SliceStable(out[id], func(i, j int) bool { return out[id][i].Event > out[id][j].Event })
	}
	return out, nil
}

// --- small helpers --------------------------------------------------------

func difficultyLabel(fdr int) string {
	switch fdr {
	case 1:
		return "very easy"
	case 2:
		return "easy"
	case 3:
		return "average"
	case 4:
		return "hard"
	case 5:
		return "very hard"
	default:
		return "unknown"
	}
}

func formatReturns(rs []GameweekReturn) string {
	s := ""
	for i, r := range rs {
		if i > 0 {
			s += ", "
		}
		s += fmt.Sprintf("GW%d: %d", r.Event, r.Points)
	}
	return s
}

func fallback(s, alt string) string {
	if s == "" {
		return alt
	}
	return s
}

func clamp(v, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, v))
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
