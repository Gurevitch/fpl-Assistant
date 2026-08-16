package model

import "time"

// UserTeam is a manager's FPL entry. EntryID is the number in the FPL URL
// (fantasy.premierleague.com/entry/<EntryID>/event/1) and is what the importer
// syncs against.
type UserTeam struct {
	ID       uint   `gorm:"primaryKey"`
	UserName string `gorm:"not null"`
	Points   int

	// EntryID is 0 for squads built by hand in the pitch UI and non-zero for
	// squads synced from FPL.
	EntryID int `gorm:"uniqueIndex" json:"entry_id"`

	TeamName    string `gorm:"size:100" json:"team_name"`
	ManagerName string `gorm:"size:100" json:"manager_name"`

	// SyncedEvent is the gameweek the stored picks belong to. Nil means the
	// squad has never been synced (hand-built, or the season hasn't started).
	SyncedEvent *int `json:"synced_event"`

	OverallPoints int `json:"overall_points"`
	OverallRank   int `json:"overall_rank"`

	// Bank and SquadValue are in £m.
	Bank       float64 `json:"bank"`
	SquadValue float64 `json:"squad_value"`

	// FreeTransfers is only known from the authenticated my-team endpoint.
	FreeTransfers *int `json:"free_transfers"`

	LastSyncedAt *time.Time `json:"last_synced_at"`
	CreatedAt    time.Time  `gorm:"autoCreateTime" json:"-"`
	UpdatedAt    time.Time  `gorm:"autoUpdateTime" json:"-"`
}
