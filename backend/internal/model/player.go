package model

import (
	"time"
)

type Player struct {
	ID                uint    `gorm:"primaryKey"`
	FirstName         string  `gorm:"size:100;not null"`
	LastName          string  `gorm:"size:100;not null"`
	WebName           string  `gorm:"not null"`
	TeamID            uint    `gorm:"not null"`
	Position          string  `gorm:"size:10;not null"`
	StartPrice        float64 `gorm:"not null"`
	CurrentPrice      float64 `gorm:"not null"`
	SelectedByPercent float64 `gorm:"size:10"`
	TransfersIn       int
	TransfersInEvent  int
	TransfersOut      int
	TransfersOutEvent int
	EventPoints       int       `gorm:"not null" json:"event_points"`
	ValueForm         float64   `gorm:"size:10"`
	Form              string    `gorm:"size:10"`
	TotalPoints       int       `gorm:"not null"`
	CreatedAt         time.Time `gorm:"CreatedAt" json:"-"`
	UpdatedAt         time.Time `gorm:"UpdatedAt" json:"-"`
	PrettyUpdatedAt   string    `gorm:"-" json:"UpdatedAt"`
	IctIndex          string    `gorm:"IctIndex" json:"ict_index"`

	// --- Availability ---------------------------------------------------
	// Status is the FPL availability code and is the single most important
	// signal for a start/bench decision:
	//   a = available, d = doubtful, i = injured,
	//   s = suspended, u = unavailable (e.g. left the league), n = on loan
	Status                   string `gorm:"size:2;index" json:"status"`
	News                     string `json:"news"`
	NewsAdded                *time.Time
	ChanceOfPlayingNextRound *int `json:"chance_of_playing_next_round"`
	ChanceOfPlayingThisRound *int `json:"chance_of_playing_this_round"`

	// --- Playing-time & expectation -------------------------------------
	// Minutes/Starts/PointsPerGame reflect the season FPL is currently
	// reporting. Before a season kicks off these still hold the *previous*
	// season's totals, which is why the advice engine tracks DataMode.
	Minutes       int     `json:"minutes"`
	Starts        int     `json:"starts"`
	PointsPerGame float64 `json:"points_per_game"`

	// EpNext / EpThis are FPL's own expected-points numbers, and are the best
	// forward-looking figure available before any games are played.
	//
	// They are NOT fixture-aware. Measured on 2026-09-07, ep_next was exactly
	// equal to form for 604 of 654 players; the 50 exceptions were flagged or
	// injured, so the only adjustment FPL applies is for availability. A player
	// facing the league's meanest defence and one facing its leakiest carry the
	// same ep_next if their recent scoring matches.
	//
	// So ep_next must never be read as "expected points against this
	// opponent". The fixture signal comes from the difficulty multiplier
	// instead, which is why applying both is not double-counting.
	EpNext float64 `json:"ep_next"`
	EpThis float64 `json:"ep_this"`

	// --- Actual returns --------------------------------------------------
	GoalsScored int `json:"goals_scored"`
	Assists     int `json:"assists"`
	CleanSheets int `json:"clean_sheets"`
	Bonus       int `json:"bonus"`
	Bps         int `json:"bps"`

	// --- Underlying stats -----------------------------------------------
	ExpectedGoals            float64 `json:"expected_goals"`
	ExpectedAssists          float64 `json:"expected_assists"`
	ExpectedGoalInvolvements float64 `json:"expected_goal_involvements"`
	ExpectedGoalsConceded    float64 `json:"expected_goals_conceded"`

	// --- Defensive contributions (DEFCON) -------------------------------
	// DefensiveContribution is FPL's combined count of the actions that earn
	// DEFCON points: clearances, blocks, interceptions and tackles for
	// defenders, plus recoveries for midfielders and forwards.
	DefensiveContribution      int     `json:"defensive_contribution"`
	DefensiveContributionPer90 float64 `json:"defensive_contribution_per_90"`

	ClearancesBlocksInterceptions int `json:"clearances_blocks_interceptions"`
	Tackles                       int `json:"tackles"`
	Recoveries                    int `json:"recoveries"`

	CleanSheetsPer90   float64 `json:"clean_sheets_per_90"`
	GoalsConcededPer90 float64 `json:"goals_conceded_per_90"`
	StartsPer90        float64 `json:"starts_per_90"`

	// --- Price movement --------------------------------------------------
	// CostChangeEvent is this gameweek's price change in tenths of £m;
	// CostChangeStart is the total change since the season opened.
	CostChangeEvent    int     `json:"cost_change_event"`
	CostChangeStart    int     `json:"cost_change_start"`
	PriceChangePercent float64 `json:"price_change_percent"`

	// ElementType is the raw FPL position id (1=GK 2=DEF 3=MID 4=FWD).
	// Position above is the human-readable form derived from it.
	ElementType int `json:"element_type"`
}

// DEFCON thresholds. These are game rules rather than API-provided values, so
// they are encoded here: a defender needs 10 qualifying actions in a match to
// earn the 2-point bonus, while midfielders and forwards need 12 (their count
// also includes recoveries).
const (
	defconPointsAwarded  = 2
	defconThresholdDef   = 10
	defconThresholdOther = 12
)

// DefconThreshold is the number of defensive actions this player needs in a
// single match to earn DEFCON points.
func (p Player) DefconThreshold() int {
	switch p.Position {
	case "DEF", "GK":
		return defconThresholdDef
	default:
		return defconThresholdOther
	}
}

// DefconLikelihood estimates the chance of hitting the DEFCON threshold in a
// given match, from the player's per-90 rate.
//
// This is a rough model: match-by-match counts are roughly Poisson, so a player
// averaging exactly the threshold hits it around half the time. The ratio is
// mapped onto a shallow curve rather than treated as a hard cutoff, because a
// player averaging 8.9 against a threshold of 10 still clears it regularly.
func (p Player) DefconLikelihood() float64 {
	if p.DefensiveContributionPer90 <= 0 {
		return 0
	}
	ratio := p.DefensiveContributionPer90 / float64(p.DefconThreshold())
	switch {
	case ratio >= 1.4:
		return 0.85
	case ratio >= 1.2:
		return 0.70
	case ratio >= 1.0:
		return 0.55
	case ratio >= 0.85:
		return 0.35
	case ratio >= 0.7:
		return 0.20
	case ratio >= 0.5:
		return 0.08
	default:
		return 0.02
	}
}

// ExpectedDefconPoints is the DEFCON contribution to a player's projected
// score for one match.
func (p Player) ExpectedDefconPoints() float64 {
	return p.DefconLikelihood() * defconPointsAwarded
}

// NetTransfersEvent is transfers in minus out for the current gameweek. FPL
// moves prices off net transfer momentum, so a large positive number means a
// rise is likely and a large negative number means a fall.
func (p Player) NetTransfersEvent() int {
	return p.TransfersInEvent - p.TransfersOutEvent
}

// PriceDirection reports the likely next price move: "rise", "fall" or "hold".
// The thresholds are deliberately coarse — FPL never publishes the real
// formula, which also scales with a player's ownership base.
func (p Player) PriceDirection() string {
	net := p.NetTransfersEvent()
	switch {
	case net > 40000:
		return "rise"
	case net < -40000:
		return "fall"
	default:
		return "hold"
	}
}

// IsDifferential reports whether a player is owned by few enough managers to
// gain rank when they return. 5% is the conventional dividing line.
func (p Player) IsDifferential() bool {
	return p.SelectedByPercent > 0 && p.SelectedByPercent < 5.0
}

func (Player) TableName() string {
	return "Players"
}

// GoalInvolvementsPer90 is the rate that actually separates players whose
// minutes differ. Raw goal and assist totals flatter whoever played most.
func (p Player) GoalInvolvementsPer90() float64 {
	if p.Minutes == 0 {
		return 0
	}
	return float64(p.GoalsScored+p.Assists) / float64(p.Minutes) * 90
}

// ExpectedGoalInvolvementsPer90 is the same rate on underlying numbers, which
// is the more stable predictor of what a player will do next.
func (p Player) ExpectedGoalInvolvementsPer90() float64 {
	if p.Minutes == 0 {
		return 0
	}
	return p.ExpectedGoalInvolvements / float64(p.Minutes) * 90
}

// FinishingDelta is actual goal involvements minus expected. A large positive
// value means the player has been outscoring their chances, which historically
// regresses; a negative value suggests they are due.
func (p Player) FinishingDelta() float64 {
	return float64(p.GoalsScored+p.Assists) - p.ExpectedGoalInvolvements
}

// IsAvailable reports whether the player can be trusted to start. Doubtful
// players are treated as available here; the advice engine discounts them by
// ChanceOfPlayingNextRound rather than excluding them outright.
func (p Player) IsAvailable() bool {
	switch p.Status {
	case "i", "s", "u", "n":
		return false
	default:
		return true
	}
}

// AvailabilityFactor converts FPL's status/chance fields into a 0..1
// multiplier applied to a player's projected score.
func (p Player) AvailabilityFactor() float64 {
	switch p.Status {
	case "i", "s", "u", "n":
		return 0
	case "d":
		if p.ChanceOfPlayingNextRound != nil {
			return float64(*p.ChanceOfPlayingNextRound) / 100.0
		}
		// Flagged but no percentage published — treat as a coin flip.
		return 0.5
	default:
		if p.ChanceOfPlayingNextRound != nil && *p.ChanceOfPlayingNextRound < 100 {
			return float64(*p.ChanceOfPlayingNextRound) / 100.0
		}
		return 1
	}
}

// StatusLabel renders Status for humans.
func (p Player) StatusLabel() string {
	switch p.Status {
	case "a":
		return "available"
	case "d":
		return "doubtful"
	case "i":
		return "injured"
	case "s":
		return "suspended"
	case "u":
		return "unavailable"
	case "n":
		return "on loan"
	default:
		return "unknown"
	}
}
