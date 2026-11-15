package odm

import (
	"context"
	"fmt"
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

const (
	ProductTeamRoleLeader = "leader"
	ProductTeamRoleMember = "member"
)

// CreateProductTeam creates a team for a newly created product version.
// The caller must execute this function inside a database transaction.
func CreateProductTeam(
	ctx context.Context,
	productVersionID int64,
	leaderID int64,
) error {
	if productVersionID <= 0 || leaderID <= 0 {
		return fmt.Errorf("产品分支团队参数无效")
	}

	team := &ProductTeam{
		ProductVersionID: productVersionID,
		TeamLeaderID:     leaderID,
	}

	if _, err := db.GetEngine(ctx).Insert(team); err != nil {
		return fmt.Errorf("创建产品分支团队失败: %w", err)
	}

	member := &ProductTeamMember{
		ProductTeamID: team.ID,
		UserID:        leaderID,
		TeamRole:      ProductTeamRoleLeader,
		JoinedAt:      time.Now(),
	}

	if _, err := db.GetEngine(ctx).Insert(member); err != nil {
		return fmt.Errorf("添加产品分支负责人失败: %w", err)
	}

	return nil
}
