package model

import "time"

// ProjectionLog is one player's projected score for one gameweek, recorded
// before the gameweek is played and settled against the real return afterwards.
//
// Without this the advice engine is unfalsifiable: it emits confident numbers
// and never discovers when they are wrong. Storing the projection *and* the
// components that produced it is what allows error to be attributed — a
// systematic over-projection could be the fixture multiplier, the minutes
// discount or the base expectation, and those need different fixes.
type ProjectionLog struct {
	ID uint `gorm:"primaryKey" json:"id"`

	// The three together are unique: re-running the advice for a gameweek
	// updates the existing row rather than appending a duplicate, since the
	// advice is regenerated repeatedly before a deadline and only the final
	// version is the one acted on.
	Event    int  `gorm:"uniqueIndex:idx_proj_unique,priority:1;not null" json:"event"`
	PlayerID uint `gorm:"uniqueIndex:idx_proj_unique,priority:2;not null" json:"player_id"`

	// EntryID scopes a projection to the squad it was made for. Zero means it
	// was a general projection rather than one about a specific manager's team.
	EntryID int `gorm:"uniqueIndex:idx_proj_unique,priority:3" json:"entry_id"`

	WebName  string  `gorm:"size:64" json:"web_name"`
	Position string  `gorm:"size:10" json:"position"`
	Price    float64 `json:"price"`

	// Projected is the engine's score. DataMode records how much evidence it
	// rested on, so preseason guesses are not judged against in-season ones.
	Projected float64 `json:"projected"`
	DataMode  string  `gorm:"size:20" json:"data_mode"`

	// Components of the projection.
	Base         float64 `json:"base"`
	Difficulty   float64 `json:"difficulty"`
	Home         float64 `json:"home"`
	MinutesF     float64 `json:"minutes_factor"`
	Availability float64 `json:"availability"`
	DefconPts    float64 `json:"defcon_points"`

	// DefconChance is the modelled probability of clearing the DEFCON
	// threshold, kept separately so the bands can be calibrated.
	DefconChance    float64 `json:"defcon_chance"`
	DefconThreshold int     `json:"defcon_threshold"`

	Fixtures int  `json:"fixtures"`
	FDR      int  `json:"fdr"`
	IsHome   bool `json:"is_home"`
	Started  bool `json:"started_in_xi"`

	// --- filled in when the gameweek is settled -------------------------
	Settled       bool       `gorm:"index" json:"settled"`
	Actual        *int       `json:"actual"`
	ActualMinutes *int       `json:"actual_minutes"`
	ActualDefcon  *int       `json:"actual_defcon"`
	DefconHit     *bool      `json:"defcon_hit"`
	SettledAt     *time.Time `json:"settled_at"`

	CreatedAt time.Time `json:"created_at"`
}

// Error is projected minus actual. Positive means the engine was too
// optimistic. Only meaningful once settled.
func (p ProjectionLog) Error() float64 {
	if p.Actual == nil {
		return 0
	}
	return p.Projected - float64(*p.Actual)
}
