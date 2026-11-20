package odm

import (
	"context"
	"fmt"
	"strings"

	"time"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

type ProductTeamMemberDisplay struct {
	UserID   int64
	UserName string
	FullName string
	Email    string
	TeamRole string
	JoinedAt time.Time
}

type ProductTeamDisplay struct {
	Team    *odm_model.ProductTeam
	Members []ProductTeamMemberDisplay
}

func GetProductTeamDisplay(
	ctx context.Context,
	versionID int64,
) (*ProductTeamDisplay, error) {
	team, err := odm_model.GetProductTeamByVersionID(ctx, versionID)
	if err != nil {
		return nil, err
	}

	members, err := odm_model.ListProductTeamMembers(ctx, team.ID)
	if err != nil {
		return nil, err
	}

	result := &ProductTeamDisplay{
		Team:    team,
		Members: make([]ProductTeamMemberDisplay, 0, len(members)),
	}

	for _, member := range members {
		user, err := user_model.GetUserByID(ctx, member.UserID)
		if err != nil {
			return nil, fmt.Errorf("读取团队成员信息失败: %w", err)
		}

		result.Members = append(result.Members, ProductTeamMemberDisplay{
			UserID:   user.ID,
			UserName: user.Name,
			FullName: user.FullName,
			Email:    user.Email,
			TeamRole: member.TeamRole,
			JoinedAt: member.JoinedAt,
		})
	}

	return result, nil
}

func AddProductTeamMember(
	ctx context.Context,
	teamID int64,
	actorID int64,
	username string,
) error {
	team, err := odm_model.GetProductTeamByID(ctx, teamID)
	if err != nil {
		return err
	}
	actor, err := user_model.GetUserByID(ctx, actorID)
	if err != nil {
		return fmt.Errorf("当前用户无效: %w", err)
	}
	if err := EnsureUserCanManageProductTeam(ctx, actor, team.ProductVersionID); err != nil {
		return err
	}
	username = strings.TrimSpace(username)
	if username == "" {
		return fmt.Errorf("请输入用户名称")
	}

	user, err := user_model.GetIndividualUserByName(ctx, username)
	if err != nil {
		return fmt.Errorf("找不到用户：%s", username)
	}

	if !user.IsActive || user.ProhibitLogin {
		return fmt.Errorf("该用户当前不可用")
	}

	if err := odm_model.AddProductTeamMember(ctx, teamID, user.ID); err != nil {
		return err
	}
	if err := SyncProductTeam(ctx, teamID); err != nil {
		return fmt.Errorf("成员已加入产品团队，但同步 Gitea Team 失败: %w", err)
	}
	return nil
}

func RemoveProductTeamMember(
	ctx context.Context,
	teamID int64,
	actorID int64,
	userID int64,
) error {
	team, err := odm_model.GetProductTeamByID(ctx, teamID)
	if err != nil { return err }
	actor, err := user_model.GetUserByID(ctx, actorID)
	if err != nil { return fmt.Errorf("当前用户无效: %w", err) }
	if err := EnsureUserCanManageProductTeam(ctx, actor, team.ProductVersionID); err != nil { return err }
	if err := odm_model.RemoveProductTeamMember(ctx, teamID, userID); err != nil {
		return err
	}
	if err := SyncProductTeam(ctx, teamID); err != nil {
		return fmt.Errorf("成员已从产品团队移除，但同步 Gitea Team 失败: %w", err)
	}
	return nil
}

func SetProductTeamLeader(
	ctx context.Context,
	teamID int64,
	actorID int64,
	userID int64,
) error {
	team, err := odm_model.GetProductTeamByID(ctx, teamID)
	if err != nil { return err }
	actor, err := user_model.GetUserByID(ctx, actorID)
	if err != nil { return fmt.Errorf("当前用户无效: %w", err) }
	if err := EnsureUserCanManageProductTeam(ctx, actor, team.ProductVersionID); err != nil { return err }
	if err := odm_model.SetProductTeamLeader(ctx, teamID, userID); err != nil {
		return err
	}
	if err := SyncProductTeam(ctx, teamID); err != nil {
		return fmt.Errorf("负责人已更新，但同步 Gitea Team 失败: %w", err)
	}
	return nil
}
