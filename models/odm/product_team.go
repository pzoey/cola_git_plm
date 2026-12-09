package odm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"gitea.dev/models/db"
)

// ProductTeam stores a technical Gitea mapping for one engineering branch.
// The name and leader column are retained for compatibility with historical rows.
type ProductTeam struct {
	ID int64 `xorm:"pk autoincr"`

	ProductVersionID int64 `xorm:"NOT NULL UNIQUE"`
	TeamLeaderID     int64 `xorm:"NOT NULL INDEX"`

	GiteaTeamID        int64     `xorm:"INDEX NOT NULL DEFAULT 0"`
	SyncStatus         string    `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`
	LastSyncAt         time.Time `xorm:"DATETIME"`
	LastSyncError      string    `xorm:"TEXT"`
	SyncRevision       int64     `xorm:"NOT NULL DEFAULT 0"`
	SyncedRevision     int64     `xorm:"NOT NULL DEFAULT 0"`
	SyncTargetMembers  string    `xorm:"TEXT"`
	SyncTargetHash     string    `xorm:"VARCHAR(64)"`
	SyncTargetLeaderID int64     `xorm:"NOT NULL DEFAULT 0"`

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

	ProductTeamSyncStatusPending = "pending"
	ProductTeamSyncStatusSynced  = "synced"
	ProductTeamSyncStatusError   = "error"
)

// CreateProductGitAccessMapping reserves a technical sync record. New products
// and schemes do not create a business team or any legacy member records.
func CreateProductGitAccessMapping(ctx context.Context, versionID int64) error {
	if versionID <= 0 {
		return fmt.Errorf("方案 ID 无效")
	}
	_, err := db.GetEngine(ctx).Insert(&ProductTeam{ProductVersionID: versionID})
	return err
}

// SaveProductGitAccessTarget stores a revision of the live opportunity team
// calculation. The legacy leader value is preserved as audit data only.
func SaveProductGitAccessTarget(ctx context.Context, team *ProductTeam, ids []int64) (int64, error) {
	encoded, hash, err := buildProductTeamSyncTarget(ids, team.TeamLeaderID)
	if err != nil {
		return 0, err
	}
	revision := team.SyncRevision + 1
	_, err = db.GetEngine(ctx).ID(team.ID).
		Cols("sync_revision", "sync_target_members", "sync_target_hash", "sync_target_leader_id", "sync_status", "last_sync_error").
		Update(&ProductTeam{SyncRevision: revision, SyncTargetMembers: encoded, SyncTargetHash: hash,
			SyncTargetLeaderID: team.TeamLeaderID, SyncStatus: ProductTeamSyncStatusPending})
	return revision, err
}

// GetProductTeamByVersionID returns the team of a product version.
func GetProductTeamByVersionID(
	ctx context.Context,
	versionID int64,
) (*ProductTeam, error) {
	if versionID <= 0 {
		return nil, fmt.Errorf("产品版本ID无效")
	}

	team := new(ProductTeam)
	has, err := db.GetEngine(ctx).
		Where("product_version_id = ?", versionID).
		Get(team)
	if err != nil {
		return nil, fmt.Errorf("查询产品团队失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("产品分支团队不存在")
	}

	return team, nil
}

func buildProductTeamSyncTarget(userIDs []int64, leaderID int64) (string, string, error) {
	ids := append([]int64(nil), userIDs...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	encoded, err := json.Marshal(ids)
	if err != nil {
		return "", "", fmt.Errorf("编码产品团队同步目标失败: %w", err)
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", leaderID, encoded)))
	return string(encoded), hex.EncodeToString(sum[:]), nil
}

func MarkProductTeamSyncSucceeded(ctx context.Context, teamID, revision, giteaTeamID int64) error {
	affected, err := db.GetEngine(ctx).Where("id = ? AND sync_revision = ?", teamID, revision).
		Cols("gitea_team_id", "sync_status", "synced_revision", "last_sync_at", "last_sync_error").
		Update(&ProductTeam{GiteaTeamID: giteaTeamID, SyncStatus: ProductTeamSyncStatusSynced,
			SyncedRevision: revision, LastSyncAt: time.Now(), LastSyncError: ""})
	if err != nil {
		return fmt.Errorf("保存产品团队同步成功状态失败: %w", err)
	}
	if affected != 1 {
		return fmt.Errorf("产品团队同步目标已变化，拒绝确认旧修订号 %d", revision)
	}
	return nil
}

func MarkProductTeamSyncFailed(ctx context.Context, teamID, revision int64, cause string) error {
	_, err := db.GetEngine(ctx).Where("id = ? AND sync_revision = ?", teamID, revision).
		Cols("sync_status", "last_sync_at", "last_sync_error").
		Update(&ProductTeam{SyncStatus: ProductTeamSyncStatusError, LastSyncAt: time.Now(), LastSyncError: cause})
	if err != nil {
		return fmt.Errorf("保存产品团队同步失败状态失败: %w", err)
	}
	return nil
}

// GetProductTeamByID returns a product team by ID.
func GetProductTeamByID(ctx context.Context, teamID int64) (*ProductTeam, error) {
	if teamID <= 0 {
		return nil, fmt.Errorf("产品团队ID无效")
	}

	team := new(ProductTeam)
	has, err := db.GetEngine(ctx).ID(teamID).Get(team)
	if err != nil {
		return nil, fmt.Errorf("查询产品团队失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("产品团队不存在")
	}
	return team, nil
}

// ListProductTeams returns all product teams.
func ListProductTeams(ctx context.Context) ([]*ProductTeam, error) {
	teams := make([]*ProductTeam, 0)
	if err := db.GetEngine(ctx).Asc("id").Find(&teams); err != nil {
		return nil, fmt.Errorf("查询产品团队列表失败: %w", err)
	}
	return teams, nil
}

// ListProductGiteaTeamIDsByProductID returns the mapped Gitea Team IDs of every
// version team under the product.
func ListProductGiteaTeamIDsByProductID(ctx context.Context, productID int64) ([]int64, error) {
	ids := make([]int64, 0)
	if productID <= 0 {
		return ids, nil
	}
	versionIDs := make([]int64, 0)
	if err := db.GetEngine(ctx).Table("odm_product_version").
		Where("product_id = ?", productID).
		Cols("id").
		Find(&versionIDs); err != nil {
		return nil, fmt.Errorf("查询产品版本失败: %w", err)
	}
	if len(versionIDs) == 0 {
		return ids, nil
	}
	if err := db.GetEngine(ctx).Table("product_team").
		In("product_version_id", versionIDs).
		Where("gitea_team_id > 0").
		Cols("gitea_team_id").
		Find(&ids); err != nil {
		return nil, fmt.Errorf("查询产品仓库映射团队失败: %w", err)
	}
	return ids, nil
}

// UpdateProductTeamSyncState stores the latest Gitea Team sync result.
