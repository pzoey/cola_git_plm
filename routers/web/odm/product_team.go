package odm

import (
	"fmt"
	"net/http"

	odm_model "gitea.dev/models/odm"
	access_model "gitea.dev/models/perm/access"
	repo_model "gitea.dev/models/repo"
	unit_model "gitea.dev/models/unit"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

func getWritableProductTeam(
	ctx *context.Context,
) (*odm_model.ProductTeam, int64, error) {
	productID := ctx.PathParamInt64("id")
	if productID <= 0 {
		return nil, 0, fmt.Errorf("产品ID无效")
	}

	product, err := odm_service.GetProduct(ctx, ctx.Doer, productID)
	if err != nil {
		return nil, 0, err
	}

	repo, err := repo_model.GetRepositoryByID(ctx, product.RepoID)
	if err != nil {
		return nil, 0, err
	}

	permission, err := access_model.GetIndividualUserRepoPermission(
		ctx, repo, ctx.Doer,
	)
	if err != nil {
		return nil, 0, err
	}
	if !permission.CanWrite(unit_model.TypeCode) {
		return nil, 0, fmt.Errorf("没有管理产品团队的权限")
	}

	versionID := ctx.FormInt64("version_id")
	if versionID <= 0 {
		return nil, 0, fmt.Errorf("产品版本ID无效")
	}

	versions, err := odm_model.ListProductVersions(ctx, productID)
	if err != nil {
		return nil, 0, err
	}

	found := false
	for _, version := range versions {
		if version.ID == versionID {
			found = true
			break
		}
	}
	if !found {
		return nil, 0, fmt.Errorf("产品版本不属于当前产品")
	}

	team, err := odm_model.GetProductTeamByVersionID(ctx, versionID)
	if err != nil {
		return nil, 0, err
	}

	return team, versionID, nil
}

func ProductTeamMemberAdd(ctx *context.Context) {
	team, versionID, err := getWritableProductTeam(ctx)
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(setting.AppSubURL + fmt.Sprintf(
			"/odm/products/%d?tab=members&version_id=%d",
			ctx.PathParamInt64("id"), ctx.FormInt64("version_id"),
		))
		return
	}

	err = odm_service.AddProductTeamMember(
		ctx,
		team.ID,
		ctx.FormString("username"),
	)
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("团队成员添加成功。")
	}

	ctx.Redirect(setting.AppSubURL + fmt.Sprintf(
		"/odm/products/%d?tab=members&version_id=%d",
		ctx.PathParamInt64("id"), versionID,
	))
}

func ProductTeamMemberRemove(ctx *context.Context) {
	team, versionID, err := getWritableProductTeam(ctx)
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(setting.AppSubURL + fmt.Sprintf(
			"/odm/products/%d?tab=members&version_id=%d",
			ctx.PathParamInt64("id"), ctx.FormInt64("version_id"),
		))
		return
	}

	err = odm_service.RemoveProductTeamMember(
		ctx,
		team.ID,
		ctx.PathParamInt64("user_id"),
	)
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("团队成员已移除。")
	}

	ctx.Redirect(setting.AppSubURL + fmt.Sprintf(
		"/odm/products/%d?tab=members&version_id=%d",
		ctx.PathParamInt64("id"), versionID,
	))
}

func ProductTeamLeaderChange(ctx *context.Context) {
	team, versionID, err := getWritableProductTeam(ctx)
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(setting.AppSubURL + fmt.Sprintf(
			"/odm/products/%d?tab=members&version_id=%d",
			ctx.PathParamInt64("id"), ctx.FormInt64("version_id"),
		))
		return
	}

	err = odm_service.SetProductTeamLeader(
		ctx,
		team.ID,
		ctx.FormInt64("user_id"),
	)
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("团队负责人已调整。")
	}

	ctx.Redirect(setting.AppSubURL + fmt.Sprintf(
		"/odm/products/%d?tab=members&version_id=%d",
		ctx.PathParamInt64("id"), versionID,
	))
}

func ProductTeamMemberList(ctx *context.Context) {
	// 当前采用产品详情页内嵌展示，不单独提供列表接口。
	ctx.Status(http.StatusNotImplemented)
}
