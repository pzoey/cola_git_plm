package odm

import (
	"time"

	"gitea.dev/models/db"
)

// ProjectTeam represents the team of one ODM project.
type ProjectTeam struct {
	ID int64 `xorm:"pk autoincr"`

	ProjectID    int64 `xorm:"NOT NULL UNIQUE"`
	TeamLeaderID int64 `xorm:"NOT NULL INDEX"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (ProjectTeam) TableName() string {
	return "odm_project_team"
}

// ProjectTeamMember represents a member of a project team.
type ProjectTeamMember struct {
	ID int64 `xorm:"pk autoincr"`

	ProjectTeamID int64  `xorm:"NOT NULL INDEX UNIQUE(project_team_user)"`
	UserID        int64  `xorm:"NOT NULL INDEX UNIQUE(project_team_user)"`
	TeamRole      string `xorm:"VARCHAR(30) NOT NULL"`

	JoinedAt  time.Time `xorm:"DATETIME"`
	CreatedAt time.Time `xorm:"created"`
}

func (ProjectTeamMember) TableName() string {
	return "odm_project_team_member"
}

func init() {
	db.RegisterModel(new(ProjectTeam))
	db.RegisterModel(new(ProjectTeamMember))
}
