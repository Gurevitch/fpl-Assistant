package model

import "time"

// Gameweek mirrors an entry in bootstrap-static's "events" array. The app
// previously had no notion of gameweeks, so "the next GW" had to be guessed
// from fixtures. This makes it explicit.
type Gameweek struct {
	ID           int        `gorm:"primaryKey" json:"id"`
	Name         string     `gorm:"size:50" json:"name"`
	DeadlineTime *time.Time `json:"deadline_time"`
	Finished     bool       `json:"finished"`
	DataChecked  bool       `json:"data_checked"`
	IsPrevious   bool       `json:"is_previous"`
	IsCurrent    bool       `json:"is_current"`
	IsNext       bool       `json:"is_next"`

	AverageEntryScore int  `json:"average_entry_score"`
	HighestScore      *int `json:"highest_score"`
	MostCaptainedID   *int `json:"most_captained"`

	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"-"`
}

// PriceChangeDeadline is a timestamp at which FPL applies price changes,
// sourced from bootstrap-static's game_config.settings. Prices move overnight,
// so buying a rising target a day earlier is worth real money.
type PriceChangeDeadline struct {
	At time.Time `gorm:"primaryKey" json:"at"`
}

// NotifyState is the watcher's memory of what it last saw, so alerts fire on a
// real change rather than on every poll. Key is a stable identifier such as
// "player:514" or "deadline:2".
type NotifyState struct {
	Key       string    `gorm:"primaryKey;size:120" json:"key"`
	Value     string    `json:"value"`
	UpdatedAt time.Time `json:"updated_at"`
}

// PlayerGameweekStat is one player's return in one gameweek, sourced from
// /api/event/{gw}/live/. This is the table the "based on recent games" advice
// actually reads from — bootstrap's `form` field is only a 30-day average and
// is zeroed before a season starts.
type PlayerGameweekStat struct {
	PlayerID uint `gorm:"primaryKey;autoIncrement:false" json:"player_id"`
	Event    int  `gorm:"primaryKey;autoIncrement:false;index" json:"event"`

	Minutes     int `json:"minutes"`
	TotalPoints int `json:"total_points"`
	Starts      int `json:"starts"`

	GoalsScored   int `json:"goals_scored"`
	Assists       int `json:"assists"`
	CleanSheets   int `json:"clean_sheets"`
	GoalsConceded int `json:"goals_conceded"`
	Saves         int `json:"saves"`
	Bonus         int `json:"bonus"`
	Bps           int `json:"bps"`
	YellowCards   int `json:"yellow_cards"`
	RedCards      int `json:"red_cards"`

	ExpectedGoals            float64 `json:"expected_goals"`
	ExpectedAssists          float64 `json:"expected_assists"`
	ExpectedGoalInvolvements float64 `json:"expected_goal_involvements"`

	// DefensiveContribution is the count of qualifying defensive actions in
	// this gameweek. Stored so a DEFCON projection can be scored against what
	// actually happened rather than assumed correct.
	DefensiveContribution         int `json:"defensive_contribution"`
	ClearancesBlocksInterceptions int `json:"clearances_blocks_interceptions"`
	Tackles                       int `json:"tackles"`
	Recoveries                    int `json:"recoveries"`

	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"-"`
}
