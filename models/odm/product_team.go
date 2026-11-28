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

// ProductTeam represents the team of one product branch.
type ProductTeam struct {
	ID int64 `xorm:"pk autoincr"`

	ProductVersionID int64 `xorm:"NOT NULL UNIQUE"`
	TeamLeaderID     int64 `xorm:"NOT NULL INDEX"`

	GiteaTeamID   int64     `xorm:"INDEX NOT NULL DEFAULT 0"`
	SyncStatus    string    `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`
	LastSyncAt    time.Time `xorm:"DATETIME"`
	LastSyncError string    `xorm:"TEXT"`
	SyncRevision       int64  `xorm:"NOT NULL DEFAULT 0"`
	SyncedRevision     int64  `xorm:"NOT NULL DEFAULT 0"`
	SyncTargetMembers  string `xorm:"TEXT"`
	SyncTargetHash     string `xorm:"VARCHAR(64)"`
	SyncTargetLeaderID int64  `xorm:"NOT NULL DEFAULT 0"`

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

	if err := refreshProductTeamSyncTarget(ctx, team.ID); err != nil {
		return fmt.Errorf("初始化产品团队同步目标失败: %w", err)
	}
	return nil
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

// ListProductTeamMembers returns all members of a product team.
func ListProductTeamMembers(
	ctx context.Context,
	teamID int64,
) ([]*ProductTeamMember, error) {
	if teamID <= 0 {
		return nil, fmt.Errorf("产品团队ID无效")
	}

	members := make([]*ProductTeamMember, 0)
	err := db.GetEngine(ctx).
		Where("product_team_id = ?", teamID).
		Asc("joined_at").
		Asc("id").
		Find(&members)
	if err != nil {
		return nil, fmt.Errorf("查询团队成员失败: %w", err)
	}

	return members, nil
}


func buildProductTeamSyncTarget(userIDs []int64, leaderID int64) (string, string, error) {
	ids := append([]int64(nil), userIDs...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	encoded, err := json.Marshal(ids)
	if err != nil { return "", "", fmt.Errorf("编码产品团队同步目标失败: %w", err) }
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", leaderID, encoded)))
	return string(encoded), hex.EncodeToString(sum[:]), nil
}

func refreshProductTeamSyncTarget(ctx context.Context, teamID int64) error {
	team := new(ProductTeam)
	has, err := db.GetEngine(ctx).ID(teamID).Get(team)
	if err != nil { return err }
	if !has { return fmt.Errorf("产品团队不存在") }
	members, err := ListProductTeamMembers(ctx, teamID)
	if err != nil { return err }
	ids := make([]int64, 0, len(members))
	for _, member := range members { ids = append(ids, member.UserID) }
	encoded, hash, err := buildProductTeamSyncTarget(ids, team.TeamLeaderID)
	if err != nil { return err }
	_, err = db.GetEngine(ctx).ID(teamID).
		Cols("sync_revision", "sync_target_members", "sync_target_hash", "sync_target_leader_id", "sync_status", "last_sync_error").
		Update(&ProductTeam{SyncRevision: team.SyncRevision + 1, SyncTargetMembers: encoded,
			SyncTargetHash: hash, SyncTargetLeaderID: team.TeamLeaderID,
			SyncStatus: ProductTeamSyncStatusPending, LastSyncError: ""})
	if err != nil { return fmt.Errorf("保存产品团队同步目标失败: %w", err) }
	return nil
}

func RefreshProductTeamSyncTarget(ctx context.Context, teamID int64) error {
	return refreshProductTeamSyncTarget(ctx, teamID)
}

func GetProductTeamSyncTargetMembers(ctx context.Context, teamID int64) ([]int64, error) {
	team, err := GetProductTeamByID(ctx, teamID)
	if err != nil { return nil, err }
	if team.SyncTargetMembers == "" { return nil, fmt.Errorf("产品团队同步目标尚未初始化") }
	var ids []int64
	if err := json.Unmarshal([]byte(team.SyncTargetMembers), &ids); err != nil {
		return nil, fmt.Errorf("产品团队同步目标数据损坏: %w", err)
	}
	if team.TeamLeaderID != team.SyncTargetLeaderID {
		return nil, fmt.Errorf("产品团队当前负责人与同步目标不一致")
	}
	_, hash, err := buildProductTeamSyncTarget(ids, team.SyncTargetLeaderID)
	if err != nil { return nil, err }
	if hash != team.SyncTargetHash {
		return nil, fmt.Errorf("产品团队同步目标哈希校验失败")
	}
	return ids, nil
}

func MarkProductTeamSyncSucceeded(ctx context.Context, teamID, revision, giteaTeamID int64) error {
	affected, err := db.GetEngine(ctx).Where("id = ? AND sync_revision = ?", teamID, revision).
		Cols("gitea_team_id", "sync_status", "synced_revision", "last_sync_at", "last_sync_error").
		Update(&ProductTeam{GiteaTeamID: giteaTeamID, SyncStatus: ProductTeamSyncStatusSynced,
			SyncedRevision: revision, LastSyncAt: time.Now(), LastSyncError: ""})
	if err != nil { return fmt.Errorf("保存产品团队同步成功状态失败: %w", err) }
	if affected != 1 { return fmt.Errorf("产品团队同步目标已变化，拒绝确认旧修订号 %d", revision) }
	return nil
}

func MarkProductTeamSyncFailed(ctx context.Context, teamID, revision int64, cause string) error {
	_, err := db.GetEngine(ctx).Where("id = ? AND sync_revision = ?", teamID, revision).
		Cols("sync_status", "last_sync_at", "last_sync_error").
		Update(&ProductTeam{SyncStatus: ProductTeamSyncStatusError, LastSyncAt: time.Now(), LastSyncError: cause})
	if err != nil { return fmt.Errorf("保存产品团队同步失败状态失败: %w", err) }
	return nil
}

// AddProductTeamMember adds one member to a product team.
func AddProductTeamMember(ctx context.Context, teamID, userID int64) error {
	if teamID <= 0 || userID <= 0 { return fmt.Errorf("团队成员参数无效") }
	return db.WithTx(ctx, func(txCtx context.Context) error {
		team := new(ProductTeam)
		has, err := db.GetEngine(txCtx).ID(teamID).ForUpdate().Get(team)
		if err != nil { return err }
		if !has { return fmt.Errorf("产品团队不存在") }
		exists, err := db.GetEngine(txCtx).Where("product_team_id = ? AND user_id = ?", teamID, userID).Exist(new(ProductTeamMember))
		if err != nil { return err }
		if exists { return fmt.Errorf("该用户已经是团队成员") }
		member := &ProductTeamMember{ProductTeamID: teamID, UserID: userID, TeamRole: ProductTeamRoleMember, JoinedAt: time.Now()}
		if _, err := db.GetEngine(txCtx).Insert(member); err != nil { return fmt.Errorf("添加团队成员失败: %w", err) }
		return refreshProductTeamSyncTarget(txCtx, teamID)
	})
}

// RemoveProductTeamMember removes a non-leader member.
func RemoveProductTeamMember(
	ctx context.Context,
	teamID int64,
	userID int64,
) error {
	if teamID <= 0 || userID <= 0 {
		return fmt.Errorf("团队成员参数无效")
	}

	return db.WithTx(ctx, func(txCtx context.Context) error {
		team := new(ProductTeam)
		has, err := db.GetEngine(txCtx).ID(teamID).ForUpdate().Get(team)
		if err != nil {
			return err
		}
		if !has {
			return fmt.Errorf("产品团队不存在")
		}

		if team.TeamLeaderID == userID {
			return fmt.Errorf("不能直接移除团队负责人，请先更换负责人")
		}

		affected, err := db.GetEngine(txCtx).
			Where("product_team_id = ? AND user_id = ?", teamID, userID).
			Delete(new(ProductTeamMember))
		if err != nil {
			return fmt.Errorf("移除团队成员失败: %w", err)
		}
		if affected == 0 {
			return fmt.Errorf("团队成员不存在")
		}

		return refreshProductTeamSyncTarget(txCtx, teamID)
	})
}

// SetProductTeamLeader changes the team leader.
// The new leader must already be a team member.
func SetProductTeamLeader(
	ctx context.Context,
	teamID int64,
	userID int64,
) error {
	if teamID <= 0 || userID <= 0 {
		return fmt.Errorf("团队负责人参数无效")
	}

	return db.WithTx(ctx, func(txCtx context.Context) error {
		team := new(ProductTeam)
		has, err := db.GetEngine(txCtx).ID(teamID).ForUpdate().Get(team)
		if err != nil {
			return err
		}
		if !has {
			return fmt.Errorf("产品团队不存在")
		}

		member := new(ProductTeamMember)
		has, err = db.GetEngine(txCtx).
			Where("product_team_id = ? AND user_id = ?", teamID, userID).
			Get(member)
		if err != nil {
			return err
		}
		if !has {
			return fmt.Errorf("新负责人必须先加入团队")
		}

		if team.TeamLeaderID == userID {
			return nil
		}

		// 原负责人降为普通成员。
		if _, err := db.GetEngine(txCtx).
			Where("product_team_id = ?", teamID).
			Cols("team_role").
			Update(&ProductTeamMember{
				TeamRole: ProductTeamRoleMember,
			}); err != nil {
			return err
		}

		// 新负责人升级。
		if _, err := db.GetEngine(txCtx).
			ID(member.ID).
			Cols("team_role").
			Update(&ProductTeamMember{
				TeamRole: ProductTeamRoleLeader,
			}); err != nil {
			return err
		}

		// 更新团队负责人。
		if _, err := db.GetEngine(txCtx).
			ID(teamID).
			Cols("team_leader_id").
			Update(&ProductTeam{
				TeamLeaderID: userID,
			}); err != nil {
			return err
		}

		return refreshProductTeamSyncTarget(txCtx, teamID)
	})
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
func UpdateProductTeamSyncState(ctx context.Context, teamID, giteaTeamID int64, status, errMsg string) error {
	if teamID <= 0 {
		return fmt.Errorf("产品团队ID无效")
	}

	team := &ProductTeam{
		GiteaTeamID:   giteaTeamID,
		SyncStatus:    status,
		LastSyncAt:    time.Now(),
		LastSyncError: errMsg,
	}
	cols := []string{"sync_status", "last_sync_at", "last_sync_error"}
	if giteaTeamID > 0 {
		cols = append(cols, "gitea_team_id")
	}
	if _, err := db.GetEngine(ctx).ID(teamID).Cols(cols...).Update(team); err != nil {
		return fmt.Errorf("更新产品团队同步状态失败: %w", err)
	}
	return nil
}

// UserIsProductTeamLeader reports whether the user is the explicitly assigned leader of this version team.
func UserIsProductTeamLeader(ctx context.Context, userID, versionID int64) (bool, error) {
	if userID <= 0 || versionID <= 0 {
		return false, nil
	}
	return db.GetEngine(ctx).
		Table("product_team").
		Join("INNER", "product_team_member", "product_team_member.product_team_id = product_team.id").
		Where("product_team.product_version_id = ? AND product_team.team_leader_id = ? AND product_team_member.user_id = ? AND product_team_member.team_role = ?", versionID, userID, userID, ProductTeamRoleLeader).
		Exist()
}
