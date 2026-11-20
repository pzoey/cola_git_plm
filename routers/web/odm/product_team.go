package odm

import (
	"fmt"
	"net/http"

	odm_model "gitea.dev/models/odm"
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

	versionID := ctx.FormInt64("version_id")
	if versionID <= 0 {
		return nil, 0, fmt.Errorf("产品版本ID无效")
	}
	version, err := odm_model.GetProductVersionByID(ctx, versionID)
	if err != nil || version.ProductID != productID {
		return nil, 0, fmt.Errorf("产品版本不属于当前产品")
	}
	if err := odm_service.EnsureUserCanManageProductTeam(ctx, ctx.Doer, versionID); err != nil {
		return nil, 0, err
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
		ctx.Doer.ID,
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
		ctx.Doer.ID,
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
		ctx.Doer.ID,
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

func ProductTeamSyncRetry(ctx *context.Context) {
	versionID := ctx.FormInt64("version_id")
	team, resolvedVersionID, err := getWritableProductTeam(ctx)
	if err == nil {
		versionID = resolvedVersionID
		err = odm_service.SyncProductTeam(ctx, team.ID)
	}
	if err != nil {
		ctx.Flash.Error("产品团队同步未完成：" + err.Error())
	} else {
		ctx.Flash.Success("产品团队权限已与最新业务成员集合核对并同步。")
	}
	ctx.Redirect(setting.AppSubURL + fmt.Sprintf("/odm/products/%d?tab=members&version_id=%d", ctx.PathParamInt64("id"), versionID))
}

func ProductTeamMemberList(ctx *context.Context) {
	// 当前采用产品详情页内嵌展示，不单独提供列表接口。
	ctx.Status(http.StatusNotImplemented)
}
