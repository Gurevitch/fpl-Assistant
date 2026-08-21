package advice

import (
	"fmt"
	"sort"
	"time"

	"bitbucket.org/Local/fpl-assistant/backend/internal/model"
	"gorm.io/gorm"
)

// DifferentialOpts filters the search for low-owned picks.
type DifferentialOpts struct {
	// MaxOwnership in percent. 5.0 is the conventional differential line.
	MaxOwnership float64
	// MaxPrice in £m. Zero means no cap.
	MaxPrice float64
	// Position filters to one of GK/DEF/MID/FWD. Empty means all.
	Position string
	// MinStarts screens out players who never play. Rotation is the main way a
	// differential pick fails: an unowned player who does not start is not a
	// differential, just a wasted slot.
	MinStarts int
	// Limit caps the number of results.
	Limit int
	// ExcludeIDs skips players already in the squad.
	ExcludeIDs []uint
}

func (o *DifferentialOpts) applyDefaults() {
	if o.MaxOwnership <= 0 {
		o.MaxOwnership = 5.0
	}
	if o.MinStarts <= 0 {
		o.MinStarts = 15
	}
	if o.Limit <= 0 {
		o.Limit = 15
	}
}

// DifferentialPick is one low-owned candidate and the reasons it could return.
type DifferentialPick struct {
	PlayerID  uint    `json:"player_id"`
	WebName   string  `json:"web_name"`
	Position  string  `json:"position"`
	Team      string  `json:"team"`
	Price     float64 `json:"price"`
	Ownership float64 `json:"ownership"`

	// Score is projected points for the upcoming gameweek, on the same scale
	// the lineup advice uses.
	Score float64 `json:"score"`

	// Upside decomposes where those points would come from.
	AttackingUpside float64 `json:"attacking_upside"`
	DefconUpside    float64 `json:"defcon_upside"`
	CleanSheetOdds  float64 `json:"clean_sheet_odds"`

	// Underlying rates.
	GoalInvolvementsPer90 float64 `json:"goal_involvements_per_90"`
	XGIPer90              float64 `json:"xgi_per_90"`
	DefconPer90           float64 `json:"defcon_per_90"`
	DefconThreshold       int     `json:"defcon_threshold"`
	DefconHitChance       float64 `json:"defcon_hit_chance"`
	IctPer90              float64 `json:"ict_per_90"`
	Bonus                 int     `json:"bonus"`

	Starts int `json:"starts"`

	Fixtures []FixtureNote `json:"fixtures"`

	// PriceDirection is "rise", "fall" or "hold" based on transfer momentum.
	PriceDirection  string `json:"price_direction"`
	NetTransfers    int    `json:"net_transfers_event"`
	CostChangeStart int    `json:"cost_change_start"`

	// Rating ranks candidates: projected return weighted up for being
	// unowned, because the point of a differential is rank gain, not raw points.
	Rating float64 `json:"rating"`

	Reasons []string `json:"reasons"`
}

// FindDifferentials returns low-owned players who project to return points in
// the upcoming gameweek.
//
// The premise is that rank is relative: a 70%-owned player returning well keeps
// you level with the field, while a 3%-owned player doing the same gains ground
// on almost everyone. So candidates are ranked by projected return *weighted by
// how few managers own them* — but only after passing a minutes screen, since an
// unowned player who does not start is simply a wasted slot.
func FindDifferentials(db *gorm.DB, opts DifferentialOpts) ([]DifferentialPick, error) {
	opts.applyDefaults()

	gw, _, err := targetGameweek(db)
	if err != nil {
		return nil, err
	}

	teams, err := loadTeams(db)
	if err != nil {
		return nil, err
	}
	fixturesByTeam, err := loadGameweekFixtures(db, gw, teams)
	if err != nil {
		return nil, err
	}

	q := db.Where("selected_by_percent > 0 AND selected_by_percent < ?", opts.MaxOwnership).
		Where("status = ?", "a").
		Where("starts >= ?", opts.MinStarts)
	if opts.MaxPrice > 0 {
		q = q.Where("current_price <= ?", opts.MaxPrice)
	}
	if opts.Position != "" {
		q = q.Where("position = ?", opts.Position)
	}
	if len(opts.ExcludeIDs) > 0 {
		q = q.Where("id NOT IN ?", opts.ExcludeIDs)
	}

	var players []model.Player
	if err := q.Find(&players).Error; err != nil {
		return nil, fmt.Errorf("query differentials: %w", err)
	}

	out := make([]DifferentialPick, 0, len(players))
	for _, p := range players {
		fixtures := fixturesByTeam[p.TeamID]
		if len(fixtures) == 0 {
			continue // blank gameweek — no way to return
		}
		out = append(out, buildDifferential(p, teams, fixtures))
	}

	sort.SliceStable(out, func(i, j int) bool { return out[i].Rating > out[j].Rating })
	if len(out) > opts.Limit {
		out = out[:opts.Limit]
	}
	return out, nil
}

func buildDifferential(p model.Player, teams map[uint]model.Team, fixtures []FixtureNote) DifferentialPick {
	d := DifferentialPick{
		PlayerID:              p.ID,
		WebName:               p.WebName,
		Position:              p.Position,
		Team:                  teams[p.TeamID].ShortName,
		Price:                 p.CurrentPrice,
		Ownership:             p.SelectedByPercent,
		GoalInvolvementsPer90: round2(p.GoalInvolvementsPer90()),
		XGIPer90:              round2(p.ExpectedGoalInvolvementsPer90()),
		DefconPer90:           p.DefensiveContributionPer90,
		DefconThreshold:       p.DefconThreshold(),
		DefconHitChance:       p.DefconLikelihood(),
		Bonus:                 p.Bonus,
		Starts:                p.Starts,
		Fixtures:              fixtures,
		PriceDirection:        p.PriceDirection(),
		NetTransfers:          p.NetTransfersEvent(),
		CostChangeStart:       p.CostChangeStart,
	}

	// Attacking and DEFCON upside are accumulated per fixture so a double
	// gameweek counts twice.
	for _, f := range fixtures {
		adj := difficultyFactor(f.Difficulty) * homeFactor(f.IsHome)
		d.AttackingUpside += p.ExpectedGoalInvolvementsPer90() * 4.0 * adj
		d.DefconUpside += p.ExpectedDefconPoints()
		if p.Position == "DEF" || p.Position == "GK" {
			d.CleanSheetOdds += cleanSheetOdds(f.Difficulty, p.GoalsConcededPer90)
		}
	}

	// Clean sheets are worth 4 to defenders and keepers, 1 to midfielders.
	csPoints := d.CleanSheetOdds * 4.0

	base := p.EpNext
	if base <= 0 {
		base = p.PointsPerGame
	}
	// EpNext already embeds some of this, so the components are blended rather
	// than summed outright — otherwise DEFCON-heavy defenders double-count.
	projected := 0.6*base + 0.4*(d.AttackingUpside+d.DefconUpside+csPoints)

	minutes := minutesFactor(p, nil, ModePreseason)
	d.Score = round2(projected * p.AvailabilityFactor() * minutes)

	d.AttackingUpside = round2(d.AttackingUpside)
	d.DefconUpside = round2(d.DefconUpside)
	d.CleanSheetOdds = round2(d.CleanSheetOdds)
	d.IctPer90 = 0 // populated by caller when ICT is available as a number

	// Rating: projected score scaled by scarcity of ownership. A 1%-owned
	// player gets roughly a 1.5x weighting over a 5%-owned one, which is enough
	// to break ties toward the genuine differential without letting an unowned
	// bad player outrank a good one.
	scarcity := 1.0 + clamp((5.0-p.SelectedByPercent)/5.0, 0, 1)*0.5
	d.Rating = round2(d.Score * scarcity)

	d.Reasons = differentialReasons(p, d)
	return d
}

// cleanSheetOdds approximates the chance of a clean sheet from fixture
// difficulty, nudged by how leaky the team has been.
func cleanSheetOdds(fdr int, goalsConcededPer90 float64) float64 {
	var base float64
	switch fdr {
	case 1:
		base = 0.50
	case 2:
		base = 0.40
	case 3:
		base = 0.30
	case 4:
		base = 0.20
	case 5:
		base = 0.13
	default:
		base = 0.28
	}
	// A team shipping over 1.5 a game is a worse bet than its FDR implies.
	if goalsConcededPer90 > 1.5 {
		base *= 0.8
	} else if goalsConcededPer90 > 0 && goalsConcededPer90 < 1.0 {
		base *= 1.2
	}
	return clamp(base, 0.05, 0.65)
}

func differentialReasons(p model.Player, d DifferentialPick) []string {
	var r []string

	r = append(r, fmt.Sprintf("Only %.1f%% owned — a return here gains ground on the field.", p.SelectedByPercent))

	if d.DefconHitChance >= 0.35 {
		r = append(r, fmt.Sprintf(
			"DEFCON: %.1f defensive actions per 90 against a threshold of %d — clears it roughly %.0f%% of matches (+%.1f pts).",
			p.DefensiveContributionPer90, p.DefconThreshold(), d.DefconHitChance*100, d.DefconUpside))
	} else if p.DefensiveContributionPer90 > 0 {
		r = append(r, fmt.Sprintf(
			"DEFCON unlikely: %.1f per 90 vs a threshold of %d.",
			p.DefensiveContributionPer90, p.DefconThreshold()))
	}

	if d.CleanSheetOdds >= 0.3 {
		r = append(r, fmt.Sprintf("Clean-sheet chance around %.0f%% (+%.1f pts).", d.CleanSheetOdds*100, d.CleanSheetOdds*4))
	}

	if p.ExpectedGoalInvolvementsPer90() >= 0.35 {
		r = append(r, fmt.Sprintf("Genuine attacking threat: %.2f xGI per 90.", p.ExpectedGoalInvolvementsPer90()))
	}

	if p.Bonus >= 12 {
		r = append(r, fmt.Sprintf("%d bonus points last season — a strong BPS floor.", p.Bonus))
	}

	if p.Starts >= 30 {
		r = append(r, fmt.Sprintf("Nailed: %d starts.", p.Starts))
	} else if p.Starts < 20 {
		r = append(r, fmt.Sprintf("⚠️ Rotation risk: only %d starts.", p.Starts))
	}

	for _, f := range d.Fixtures {
		venue := "away at"
		if f.IsHome {
			venue = "home to"
		}
		r = append(r, fmt.Sprintf("Fixture: %s %s (FDR %d — %s).", venue, f.Opponent, f.Difficulty, f.DifficultyStr))
	}

	switch d.PriceDirection {
	case "rise":
		r = append(r, fmt.Sprintf("📈 Price rising — net +%d transfers this gameweek. Buy sooner.", d.NetTransfers))
	case "fall":
		r = append(r, fmt.Sprintf("📉 Price falling — net %d transfers this gameweek.", d.NetTransfers))
	}

	return r
}

// --- Price watch ----------------------------------------------------------

// PriceMove is one player's price situation.
type PriceMove struct {
	PlayerID     uint    `json:"player_id"`
	WebName      string  `json:"web_name"`
	Team         string  `json:"team"`
	Position     string  `json:"position"`
	Price        float64 `json:"price"`
	Direction    string  `json:"direction"`
	NetTransfers int     `json:"net_transfers_event"`
	// CostChangeStart is the total move since the season opened, in tenths of £m.
	CostChangeStart int    `json:"cost_change_start"`
	InSquad         bool   `json:"in_squad"`
	Note            string `json:"note"`
}

// PriceReport summarises price pressure on a squad and across the game.
type PriceReport struct {
	EntryID int `json:"entry_id"`

	// NextPriceChange is when FPL next applies price changes. Changes are
	// applied nightly, so a player you intend to buy can cost more tomorrow.
	NextPriceChange *time.Time  `json:"next_price_change"`
	UpcomingChanges []time.Time `json:"upcoming_changes"`

	// Squad players under price pressure.
	SquadRising  []PriceMove `json:"squad_rising"`
	SquadFalling []PriceMove `json:"squad_falling"`

	// The sharpest movers across the whole game, for transfer timing.
	TopRisers  []PriceMove `json:"top_risers"`
	TopFallers []PriceMove `json:"top_fallers"`

	Warnings []string `json:"warnings"`
	Summary  string   `json:"summary"`
}

// BuildPriceReport reports which of a manager's players are about to change
// price, and which players across the game are moving.
//
// Price matters for two reasons: a falling player erodes squad value, and a
// rising target costs more the longer you wait. FPL applies changes overnight,
// so timing a transfer by a day is worth real money.
func BuildPriceReport(db *gorm.DB, entryID int, deadlines []time.Time) (*PriceReport, error) {
	rep := &PriceReport{EntryID: entryID}

	now := time.Now()
	for _, d := range deadlines {
		if d.After(now) {
			rep.UpcomingChanges = append(rep.UpcomingChanges, d)
		}
	}
	if len(rep.UpcomingChanges) > 0 {
		rep.NextPriceChange = &rep.UpcomingChanges[0]
	}

	teams, err := loadTeams(db)
	if err != nil {
		return nil, err
	}

	squadIDs := map[uint]bool{}
	if entryID > 0 {
		var team model.UserTeam
		if err := db.Where("entry_id = ?", entryID).First(&team).Error; err == nil {
			var picks []model.UserTeamPlayer
			db.Where("user_team_id = ?", team.ID).Find(&picks)
			for _, p := range picks {
				squadIDs[p.PlayerID] = true
			}
		}
	}

	var players []model.Player
	if err := db.Find(&players).Error; err != nil {
		return nil, fmt.Errorf("load players for price report: %w", err)
	}

	toMove := func(p model.Player) PriceMove {
		return PriceMove{
			PlayerID:        p.ID,
			WebName:         p.WebName,
			Team:            teams[p.TeamID].ShortName,
			Position:        p.Position,
			Price:           p.CurrentPrice,
			Direction:       p.PriceDirection(),
			NetTransfers:    p.NetTransfersEvent(),
			CostChangeStart: p.CostChangeStart,
			InSquad:         squadIDs[p.ID],
		}
	}

	var risers, fallers []PriceMove
	for _, p := range players {
		m := toMove(p)
		switch m.Direction {
		case "rise":
			risers = append(risers, m)
			if m.InSquad {
				m.Note = "Already yours — the rise adds squad value."
				rep.SquadRising = append(rep.SquadRising, m)
			}
		case "fall":
			fallers = append(fallers, m)
			if m.InSquad {
				m.Note = "Losing value. Sell before the drop if you were moving them on anyway."
				rep.SquadFalling = append(rep.SquadFalling, m)
				rep.Warnings = append(rep.Warnings, fmt.Sprintf(
					"%s (%s) is losing value — net %d transfers out.", p.WebName, m.Team, -m.NetTransfers))
			}
		}
	}

	sort.SliceStable(risers, func(i, j int) bool { return risers[i].NetTransfers > risers[j].NetTransfers })
	sort.SliceStable(fallers, func(i, j int) bool { return fallers[i].NetTransfers < fallers[j].NetTransfers })
	rep.TopRisers = trimMoves(risers, 10)
	rep.TopFallers = trimMoves(fallers, 10)

	switch {
	case len(rep.UpcomingChanges) == 0:
		rep.Summary = "No price changes scheduled. Before a season opens FPL freezes prices, " +
			"so transfer timing costs nothing yet."
	case len(risers) == 0 && len(fallers) == 0:
		rep.Summary = fmt.Sprintf("Next price change %s. No player currently has enough transfer "+
			"momentum to move — likely because the season has not started and transfer counts are still zero.",
			rep.NextPriceChange.Format("Mon 2 Jan 15:04 MST"))
	default:
		rep.Summary = fmt.Sprintf("Next price change %s. %d players trending up, %d trending down; "+
			"%d of yours rising, %d falling.",
			rep.NextPriceChange.Format("Mon 2 Jan 15:04 MST"),
			len(risers), len(fallers), len(rep.SquadRising), len(rep.SquadFalling))
	}

	return rep, nil
}

func trimMoves(m []PriceMove, n int) []PriceMove {
	if len(m) > n {
		return m[:n]
	}
	return m
}
