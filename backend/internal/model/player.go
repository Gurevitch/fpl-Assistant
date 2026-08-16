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

	// EpNext / EpThis are FPL's own expected-points projections. They are the
	// most useful forward-looking number available before any games are played.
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

	// ElementType is the raw FPL position id (1=GK 2=DEF 3=MID 4=FWD).
	// Position above is the human-readable form derived from it.
	ElementType int `json:"element_type"`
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
