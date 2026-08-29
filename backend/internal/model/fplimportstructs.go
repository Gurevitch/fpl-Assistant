package model

import "time"

type FplResponse struct {
	Teams      []FplTeam     `json:"teams"`
	Players    []FplPlayer   `json:"elements"`
	Chips      []FplChip     `json:"chips"`
	Events     []FplEvent    `json:"events"`
	GameConfig FplGameConfig `json:"game_config"`
}

type FplTeam struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	ShortName string `json:"short_name"`
	Code      int    `json:"code"`
}

// FplEvent mirrors one entry of bootstrap-static's "events".
type FplEvent struct {
	ID                int        `json:"id"`
	Name              string     `json:"name"`
	DeadlineTime      *time.Time `json:"deadline_time"`
	Finished          bool       `json:"finished"`
	DataChecked       bool       `json:"data_checked"`
	IsPrevious        bool       `json:"is_previous"`
	IsCurrent         bool       `json:"is_current"`
	IsNext            bool       `json:"is_next"`
	AverageEntryScore int        `json:"average_entry_score"`
	HighestScore      *int       `json:"highest_score"`
	MostCaptained     *int       `json:"most_captained"`
}

// FplChip mirrors the FPL "chips" JSON
type FplChip struct {
	ID         int             `json:"id"`
	Name       string          `json:"name"`
	Number     int             `json:"number"`
	StartEvent int             `json:"start_event"`
	StopEvent  int             `json:"stop_event"`
	ChipType   string          `json:"chip_type"`
	Overrides  FplChipOverride `json:"overrides"`
}
type FplChipOverride struct {
	Rules          map[string]any `json:"rules"`           // usually empty or key:value (e.g. squad_squadsize)
	Scoring        map[string]any `json:"scoring"`         // usually empty
	ElementTypes   []int          `json:"element_types"`   // often []
	PickMultiplier *int           `json:"pick_multiplier"` // can be null
}
type FplPlayer struct {
	ID                int     `json:"id"`
	FirstName         string  `json:"first_name"`
	SecondName        string  `json:"second_name"`
	Team              int     `json:"team"`
	NowCost           float64 `json:"now_cost"`
	TotalPoints       int     `json:"total_points"`
	ElementType       int     `json:"element_type"`
	SelectedByPercent string  `json:"selected_by_percent"`
	TransfersIn       int     `json:"transfers_in"`
	TransfersInEvent  int     `json:"transfers_in_event"`
	TransfersOut      int     `json:"transfers_out"`
	TransfersOutEvent int     `json:"transfers_out_event"`
	ValueForm         string  `json:"value_form"`
	Form              string  `json:"form"`
	WebName           string  `json:"web_name"`
	EventPoints       int     `json:"event_points"`
	IctIndex          string  `json:"ict_index"`

	// Availability
	Status                   string     `json:"status"`
	News                     string     `json:"news"`
	NewsAdded                *time.Time `json:"news_added"`
	ChanceOfPlayingNextRound *int       `json:"chance_of_playing_next_round"`
	ChanceOfPlayingThisRound *int       `json:"chance_of_playing_this_round"`

	// Playing time. FPL sends points_per_game and the ep_* projections as
	// strings, so they are parsed rather than decoded numerically.
	Minutes       int    `json:"minutes"`
	Starts        int    `json:"starts"`
	PointsPerGame string `json:"points_per_game"`
	EpNext        string `json:"ep_next"`
	EpThis        string `json:"ep_this"`

	// Actual returns.
	GoalsScored int `json:"goals_scored"`
	Assists     int `json:"assists"`
	CleanSheets int `json:"clean_sheets"`
	Bonus       int `json:"bonus"`
	Bps         int `json:"bps"`

	// Underlying stats (also string-encoded).
	ExpectedGoals            string `json:"expected_goals"`
	ExpectedAssists          string `json:"expected_assists"`
	ExpectedGoalInvolvements string `json:"expected_goal_involvements"`
	ExpectedGoalsConceded    string `json:"expected_goals_conceded"`

	// Defensive contributions (DEFCON). Unlike the expected-goals family, the
	// per-90 fields here arrive as real JSON numbers rather than strings.
	DefensiveContribution      int     `json:"defensive_contribution"`
	DefensiveContributionPer90 float64 `json:"defensive_contribution_per_90"`

	ClearancesBlocksInterceptions int `json:"clearances_blocks_interceptions"`
	Tackles                       int `json:"tackles"`
	Recoveries                    int `json:"recoveries"`

	CleanSheetsPer90   float64 `json:"clean_sheets_per_90"`
	GoalsConcededPer90 float64 `json:"goals_conceded_per_90"`
	StartsPer90        float64 `json:"starts_per_90"`

	// Price movement. price_change_percent is string-encoded like the other
	// derived stats, despite the cost_change_* fields being plain integers.
	CostChangeEvent    int    `json:"cost_change_event"`
	CostChangeStart    int    `json:"cost_change_start"`
	PriceChangePercent string `json:"price_change_percent"`
}

// FplGameConfig carries the subset of bootstrap-static's game_config we use —
// principally the timestamps at which FPL applies price changes.
type FplGameConfig struct {
	Settings struct {
		PriceChangeDeadlines []time.Time `json:"price_change_deadlines"`
	} `json:"settings"`
}

type FplFixtureDTO struct {
	ID                   int        `json:"id"`
	Event                *int       `json:"event"`
	KickoffTime          *time.Time `json:"kickoff_time"`
	Started              bool       `json:"started"`
	Finished             bool       `json:"finished"`
	ProvisionalStartTime bool       `json:"provisional_start_time"`
	TeamA                int        `json:"team_a"`
	TeamAScore           *int       `json:"team_a_score"`
	TeamH                int        `json:"team_h"`
	TeamHScore           *int       `json:"team_h_score"`
	TeamADifficulty      int        `json:"team_a_difficulty"`
	TeamHDifficulty      int        `json:"team_h_difficulty"`
	Minutes              int        `json:"minutes"`
	PulseID              int        `json:"pulse_id"`
	Code                 int        `json:"code"`
}

// --- Entry (manager) endpoints -------------------------------------------

// FplEntryDTO is /api/entry/{id}/ — public, available year-round.
type FplEntryDTO struct {
	ID                  int    `json:"id"`
	Name                string `json:"name"`
	PlayerFirstName     string `json:"player_first_name"`
	PlayerLastName      string `json:"player_last_name"`
	SummaryOverallPoint int    `json:"summary_overall_points"`
	SummaryOverallRank  int    `json:"summary_overall_rank"`
	CurrentEvent        *int   `json:"current_event"`
	StartedEvent        int    `json:"started_event"`
	LastDeadlineBank    *int   `json:"last_deadline_bank"`  // tenths of £m
	LastDeadlineValue   *int   `json:"last_deadline_value"` // tenths of £m
}

// FplPicksDTO is /api/entry/{id}/event/{gw}/picks/ — public, but only once the
// gameweek deadline has passed. Before that it 404s.
type FplPicksDTO struct {
	ActiveChip *string      `json:"active_chip"`
	EntryHist  FplEntryHist `json:"entry_history"`
	Picks      []FplPick    `json:"picks"`
}

type FplEntryHist struct {
	Event      int `json:"event"`
	Points     int `json:"points"`
	Bank       int `json:"bank"`  // tenths of £m
	Value      int `json:"value"` // tenths of £m
	EventTrans int `json:"event_transfers"`
}

type FplPick struct {
	Element       int  `json:"element"`
	Position      int  `json:"position"`
	Multiplier    int  `json:"multiplier"`
	IsCaptain     bool `json:"is_captain"`
	IsViceCaptain bool `json:"is_vice_captain"`
	SellingPrice  int  `json:"selling_price"`  // my-team only, tenths of £m
	PurchasePrice int  `json:"purchase_price"` // my-team only, tenths of £m
}

// FplMyTeamDTO is /api/my-team/{id}/ — requires an authenticated session
// cookie, but unlike picks/ it is readable *before* the deadline.
type FplMyTeamDTO struct {
	Picks     []FplPick    `json:"picks"`
	Chips     []any        `json:"chips"`
	Transfers FplTransfers `json:"transfers"`
}

type FplTransfers struct {
	Cost      int `json:"cost"`
	Status    string
	Limit     *int `json:"limit"` // free transfers available; null when unlimited
	Made      int  `json:"made"`
	Bank      int  `json:"bank"`
	Value     int  `json:"value"`
	Freehits  int  `json:"-"`
	Wildcards int  `json:"-"`
}

// --- Live (per-gameweek) endpoint ----------------------------------------

// FplLiveDTO is /api/event/{gw}/live/ — every player's return for one
// gameweek in a single request.
type FplLiveDTO struct {
	Elements []FplLiveElement `json:"elements"`
}

type FplLiveElement struct {
	ID    int          `json:"id"`
	Stats FplLiveStats `json:"stats"`
}

type FplLiveStats struct {
	Minutes       int `json:"minutes"`
	TotalPoints   int `json:"total_points"`
	Starts        int `json:"starts"`
	GoalsScored   int `json:"goals_scored"`
	Assists       int `json:"assists"`
	CleanSheets   int `json:"clean_sheets"`
	GoalsConceded int `json:"goals_conceded"`
	Saves         int `json:"saves"`
	Bonus         int `json:"bonus"`
	Bps           int `json:"bps"`
	YellowCards   int `json:"yellow_cards"`
	RedCards      int `json:"red_cards"`

	ExpectedGoals            string `json:"expected_goals"`
	ExpectedAssists          string `json:"expected_assists"`
	ExpectedGoalInvolvements string `json:"expected_goal_involvements"`

	DefensiveContribution         int `json:"defensive_contribution"`
	ClearancesBlocksInterceptions int `json:"clearances_blocks_interceptions"`
	Tackles                       int `json:"tackles"`
	Recoveries                    int `json:"recoveries"`
}
