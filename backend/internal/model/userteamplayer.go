package model

type UserTeamPlayer struct {
	ID         uint `gorm:"primaryKey"`
	UserTeamID uint `gorm:"index;not null"` // FK to UserTeam
	PlayerID   uint `gorm:"index;not null"` // FK to Player
	IsCaptain  bool
	IsVice     bool
	IsStarting bool

	// Position is FPL's pick order, 1-15. 1-11 are the starting XI and 12-15
	// are the bench in the order they would be auto-substituted.
	Position int `json:"position"`

	// Multiplier as reported by FPL: 0 = benched, 1 = playing,
	// 2 = captain, 3 = triple captain.
	Multiplier int `json:"multiplier"`

	// SellingPrice and PurchasePrice are in £m and only available from the
	// authenticated my-team endpoint.
	SellingPrice  float64 `json:"selling_price"`
	PurchasePrice float64 `json:"purchase_price"`
}
