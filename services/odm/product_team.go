package odm

import (
	"context"
	"fmt"
	"strings"

	"time"

	"gitea.dev/models/organization"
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


type ProductTeamSyncCheck struct {
	ExpectedCount    int
	ActualCount      int
	MissingMemberIDs []int64
	ExtraMemberIDs   []int64
	CheckError       string
	InSync           bool
}

// GetProductTeamSyncCheck is read-only. It compares current business members
// with the mapped Gitea Team and never repairs or changes ProductTeam.
func GetProductTeamSyncCheck(ctx context.Context, team *odm_model.ProductTeam) *ProductTeamSyncCheck {
	check := &ProductTeamSyncCheck{MissingMemberIDs: []int64{}, ExtraMemberIDs: []int64{}}
	if team == nil { check.CheckError = "产品团队不存在"; return check }
	expected, err := odm_model.ListProductTeamMembers(ctx, team.ID)
	if err != nil { check.CheckError = err.Error(); return check }
	wanted := make(map[int64]struct{}, len(expected))
	for _, member := range expected { wanted[member.UserID] = struct{}{} }
	check.ExpectedCount = len(wanted)
	if team.GiteaTeamID <= 0 {
		for id := range wanted { check.MissingMemberIDs = append(check.MissingMemberIDs, id) }
		check.CheckError = "尚未建立 Gitea Team 映射"
		return check
	}
	mappedTeam, err := organization.GetTeamByID(ctx, team.GiteaTeamID)
	if err != nil {
		if organization.IsErrTeamNotExist(err) {
			for id := range wanted { check.MissingMemberIDs = append(check.MissingMemberIDs, id) }
			check.CheckError = "映射的 Gitea Team 不存在"
			return check
		}
		check.CheckError = fmt.Sprintf("读取映射的 Gitea Team 失败: %v", err)
		return check
	}
	systemOrg, err := GetSystemOrg(ctx)
	if err != nil {
		check.CheckError = fmt.Sprintf("读取系统组织失败: %v", err)
		return check
	}
	if mappedTeam.OrgID != systemOrg.ID {
		check.CheckError = "映射的 Gitea Team 不属于系统组织"
		return check
	}
	current, err := organization.GetTeamMembers(ctx, &organization.SearchMembersOptions{TeamID: team.GiteaTeamID})
	if err != nil { check.CheckError = fmt.Sprintf("读取 Gitea Team 成员失败: %v", err); return check }
	actual := make(map[int64]struct{}, len(current))
	for _, user := range current {
		actual[user.ID] = struct{}{}
		if _, ok := wanted[user.ID]; !ok { check.ExtraMemberIDs = append(check.ExtraMemberIDs, user.ID) }
	}
	for id := range wanted {
		if _, ok := actual[id]; !ok { check.MissingMemberIDs = append(check.MissingMemberIDs, id) }
	}
	check.ActualCount = len(actual)
	check.InSync = len(check.MissingMemberIDs) == 0 && len(check.ExtraMemberIDs) == 0 && check.CheckError == ""
	return check
}

type ProductTeamDisplay struct {
	Team      *odm_model.ProductTeam
	Members   []ProductTeamMemberDisplay
	SyncCheck *ProductTeamSyncCheck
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
		display := ProductTeamMemberDisplay{UserID: member.UserID, TeamRole: member.TeamRole, JoinedAt: member.JoinedAt}
		user, err := user_model.GetUserByID(ctx, member.UserID)
		switch {
		case user_model.IsErrUserNotExist(err):
			display.UserName = fmt.Sprintf("用户 #%d（已删除）", member.UserID)
		case err != nil:
			return nil, fmt.Errorf("读取团队成员信息失败: %w", err)
		default:
			display.UserName, display.FullName, display.Email = user.Name, user.FullName, user.Email
		}
		result.Members = append(result.Members, display)
	}

	result.SyncCheck = GetProductTeamSyncCheck(ctx, team)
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
