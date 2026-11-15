package v29

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

func AddODMTeams(_ context.Context, x base.EngineMigration) error {
	type ProductTeam struct {
		ID int64 `xorm:"pk autoincr"`

		ProductVersionID int64 `xorm:"NOT NULL UNIQUE"`
		TeamLeaderID     int64 `xorm:"NOT NULL INDEX"`

		CreatedAt time.Time `xorm:"created"`
		UpdatedAt time.Time `xorm:"updated"`
	}

	type ProductTeamMember struct {
		ID int64 `xorm:"pk autoincr"`

		ProductTeamID int64  `xorm:"NOT NULL INDEX UNIQUE(product_team_user)"`
		UserID        int64  `xorm:"NOT NULL INDEX UNIQUE(product_team_user)"`
		TeamRole      string `xorm:"VARCHAR(30) NOT NULL"`

		JoinedAt  time.Time `xorm:"DATETIME"`
		CreatedAt time.Time `xorm:"created"`
	}

	type ProjectTeam struct {
		ID int64 `xorm:"pk autoincr"`

		ProjectID    int64 `xorm:"NOT NULL UNIQUE"`
		TeamLeaderID int64 `xorm:"NOT NULL INDEX"`

		CreatedAt time.Time `xorm:"created"`
		UpdatedAt time.Time `xorm:"updated"`
	}

	type ProjectTeamMember struct {
		ID int64 `xorm:"pk autoincr"`

		ProjectTeamID int64  `xorm:"NOT NULL INDEX UNIQUE(project_team_user)"`
		UserID        int64  `xorm:"NOT NULL INDEX UNIQUE(project_team_user)"`
		TeamRole      string `xorm:"VARCHAR(30) NOT NULL"`

		JoinedAt  time.Time `xorm:"DATETIME"`
		CreatedAt time.Time `xorm:"created"`
	}

	_, err := x.SyncWithOptions(
		xorm.SyncOptions{IgnoreDropIndices: true},
		new(ProductTeam),
		new(ProductTeamMember),
		new(ProjectTeam),
		new(ProjectTeamMember),
	)

	return err
}
