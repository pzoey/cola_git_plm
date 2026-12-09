package odm

import (
	"context"
	"fmt"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/models/organization"
	"gitea.dev/models/perm"
)

type ProductTeamSyncCheck struct {
	ExpectedCount    int
	ActualCount      int
	MissingMemberIDs []int64
	ExtraMemberIDs   []int64
	CheckError       string
	InSync           bool
}

// GetProductTeamSyncCheck compares live project access with the technical
// Gitea mapping. Reconciliation is a separate operation.
func GetProductTeamSyncCheck(ctx context.Context, team *odm_model.ProductTeam) *ProductTeamSyncCheck {
	check := &ProductTeamSyncCheck{MissingMemberIDs: []int64{}, ExtraMemberIDs: []int64{}}
	if team == nil {
		check.CheckError = "Git 工程权限映射不存在"
		return check
	}
	version, product, err := productGitAccessBinding(ctx, team)
	if err != nil {
		check.CheckError = err.Error()
		return check
	}
	if !product.HasRepository() || !version.HasBranch() {
		check.InSync = true
		return check
	}
	expected, err := productGitAccessUsers(ctx, product, version.ID)
	if err != nil {
		check.CheckError = err.Error()
		return check
	}
	wanted := make(map[int64]struct{}, len(expected))
	for _, id := range expected {
		wanted[id] = struct{}{}
	}
	check.ExpectedCount = len(wanted)
	if team.GiteaTeamID <= 0 {
		for id := range wanted {
			check.MissingMemberIDs = append(check.MissingMemberIDs, id)
		}
		check.CheckError = "尚未建立 Gitea Team 映射"
		return check
	}
	mappedTeam, err := organization.GetTeamByID(ctx, team.GiteaTeamID)
	if err != nil {
		if organization.IsErrTeamNotExist(err) {
			for id := range wanted {
				check.MissingMemberIDs = append(check.MissingMemberIDs, id)
			}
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
	if mappedTeam.OrgID != systemOrg.ID || mappedTeam.Name != fmt.Sprintf("odm-pt-%d", team.ID) ||
		mappedTeam.IncludesAllRepositories || mappedTeam.AccessMode != perm.AccessModeWrite ||
		mappedTeam.CanCreateOrgRepo || !organization.HasTeamRepo(ctx, mappedTeam.OrgID, mappedTeam.ID, product.RepoID) {
		check.CheckError = "Gitea Team 与产品仓库映射不一致"
		return check
	}
	current, err := organization.GetTeamMembers(ctx, &organization.SearchMembersOptions{TeamID: team.GiteaTeamID})
	if err != nil {
		check.CheckError = fmt.Sprintf("读取 Gitea Team 成员失败: %v", err)
		return check
	}
	actual := make(map[int64]struct{}, len(current))
	for _, user := range current {
		actual[user.ID] = struct{}{}
		if _, ok := wanted[user.ID]; !ok {
			check.ExtraMemberIDs = append(check.ExtraMemberIDs, user.ID)
		}
	}
	for id := range wanted {
		if _, ok := actual[id]; !ok {
			check.MissingMemberIDs = append(check.MissingMemberIDs, id)
		}
	}
	check.ActualCount = len(actual)
	check.InSync = len(check.MissingMemberIDs) == 0 && len(check.ExtraMemberIDs) == 0 && check.CheckError == ""
	return check
}
