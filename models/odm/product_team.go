package odm

import (
	"time"

	"gitea.dev/models/db"
)

// ProductTeam represents the team of one product branch.
type ProductTeam struct {
	ID int64 `xorm:"pk autoincr"`

	ProductVersionID int64 `xorm:"NOT NULL UNIQUE"`
	TeamLeaderID     int64 `xorm:"NOT NULL INDEX"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (ProductTeam) TableName() string {
	return "product_team"
}

// ProductTeamMember represents a member of a product team.
type ProductTeamMember struct {
	ID int64 `xorm:"pk autoincr"`

	ProductTeamID int64  `xorm:"NOT NULL INDEX UNIQUE(product_team_user)"`
	UserID        int64  `xorm:"NOT NULL INDEX UNIQUE(product_team_user)"`
	TeamRole      string `xorm:"VARCHAR(30) NOT NULL"`

	JoinedAt  time.Time `xorm:"DATETIME"`
	CreatedAt time.Time `xorm:"created"`
}

func (ProductTeamMember) TableName() string {
	return "product_team_member"
}

func init() {
	db.RegisterModel(new(ProductTeam))
	db.RegisterModel(new(ProductTeamMember))
}
