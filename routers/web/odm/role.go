// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const (
	tplAdminRoleList           templates.TplName = "admin/odm/role_list"
	tplAdminRoleEdit           templates.TplName = "admin/odm/role_edit"
	tplAdminRoleMenus          templates.TplName = "admin/odm/role_menu"
	tplAdminRoleMembers        templates.TplName = "admin/odm/role_members"
	tplAdminUserRoleList       templates.TplName = "admin/odm/user_role_list"
	tplAdminUserRoles          templates.TplName = "admin/odm/user_roles"
	tplAdminMenuResourceList   templates.TplName = "admin/odm/menu_resource_list"
	tplAdminRoleDefaultMenus   templates.TplName = "admin/odm/role_default_menus"
	tplAdminRoleDefaultButtons templates.TplName = "admin/odm/role_default_buttons"
)

// roleListURL is the single place that builds the role management entry URL.
func roleListURL() string {
	return setting.AppSubURL + "/-/admin/odm/roles"
}

// AdminRoleList renders the role list with member and menu counts.
func AdminRoleList(ctx *context.Context) {
	page := ctx.FormInt("page")
	if page <= 0 {
		page = 1
	}
	pageSize := setting.UI.Admin.UserPagingNum
	if pageSize <= 0 {
		pageSize = 20
	}

	keyword := ctx.FormTrim("q")
	status := ctx.FormTrim("status")

	items, total, err := odm_service.ListRoles(ctx, odm_model.RoleListOptions{
		Keyword:  keyword,
		Enabled:  status,
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "角色管理"
	ctx.Data["Roles"] = items
	ctx.Data["Total"] = total
	ctx.Data["Keyword"] = keyword
	ctx.Data["Status"] = status
	ctx.Data["PageIsAdminODMRoles"] = true
	ctx.Data["Page"] = context.NewPagerBuilder(ctx).
		TotalCount(total).
		PerPageLimit(pageSize).
		CurPage(page).
		Build()

	ctx.HTML(http.StatusOK, tplAdminRoleList)
}

// AdminRoleDefaultMenus previews which built-in roles without any menu grant
// would receive their default menus. It writes nothing.
func AdminRoleDefaultMenus(ctx *context.Context) {
	plan, err := odm_service.PlanRoleDefaultMenus(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "补齐角色默认菜单"
	ctx.Data["Plan"] = plan
	ctx.Data["PageIsAdminODMRoles"] = true
	ctx.HTML(http.StatusOK, tplAdminRoleDefaultMenus)
}

// AdminRoleDefaultMenusApply fills the default menus of the built-in roles that
// still have no menu grant, then returns to the preview with the result.
func AdminRoleDefaultMenusApply(ctx *context.Context) {
	result, err := odm_service.ApplyRoleDefaultMenus(ctx, ctx.Doer)
	switch {
	case err != nil:
		ctx.Flash.Error("补齐默认菜单失败：" + err.Error())
	case len(result.Filled) == 0:
		msg := "没有需要补齐默认菜单的角色"
		if len(result.Skipped) > 0 {
			msg += "。" + strings.Join(result.Skipped, "；")
		}
		ctx.Flash.Warning(msg)
	default:
		msg := "已补齐默认菜单：" + strings.Join(result.Filled, "、")
		if len(result.Skipped) > 0 {
			msg += "。跳过：" + strings.Join(result.Skipped, "；")
		}
		ctx.Flash.Success(msg)
	}
	ctx.Redirect(roleListURL()+"/default-menus", http.StatusSeeOther)
}

// AdminRoleDefaultButtons previews which built-in roles without any button
// grant would receive the default buttons of the pages they hold.
func AdminRoleDefaultButtons(ctx *context.Context) {
	plan, err := odm_service.PlanRoleDefaultButtons(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "补齐角色默认按钮"
	ctx.Data["Plan"] = plan
	ctx.Data["PageIsAdminODMRoles"] = true
	ctx.HTML(http.StatusOK, tplAdminRoleDefaultButtons)
}

// AdminRoleDefaultButtonsApply fills the default buttons of the built-in roles
// that still have no button grant, then returns to the preview with the result.
func AdminRoleDefaultButtonsApply(ctx *context.Context) {
	result, err := odm_service.ApplyRoleDefaultButtons(ctx, ctx.Doer)
	switch {
	case err != nil:
		ctx.Flash.Error("补齐默认按钮失败：" + err.Error())
	case len(result.Filled) == 0:
		msg := "没有需要补齐默认按钮的角色"
		if len(result.Skipped) > 0 {
			msg += "。" + strings.Join(result.Skipped, "；")
		}
		ctx.Flash.Warning(msg)
	default:
		msg := "已补齐默认按钮：" + strings.Join(result.Filled, "、")
		if len(result.Skipped) > 0 {
			msg += "。跳过：" + strings.Join(result.Skipped, "；")
		}
		ctx.Flash.Success(msg)
	}
	ctx.Redirect(roleListURL()+"/default-buttons", http.StatusSeeOther)
}

// AdminRoleNew renders an empty role form.
func AdminRoleNew(ctx *context.Context) {
	ctx.Data["Title"] = "新增角色"
	ctx.Data["IsNew"] = true
	ctx.Data["PageIsAdminODMRoles"] = true
	ctx.Data["RoleForm"] = roleFormValues{Enabled: true}
	ctx.Data["IsSystemAdminRole"] = false
	ctx.HTML(http.StatusOK, tplAdminRoleEdit)
}

// roleFormValues is the value set of the role form, filled either from the form
// or from the stored role, so a validation error keeps what the user typed.
type roleFormValues struct {
	Code        string
	Name        string
	Description string
	Enabled     bool
	SortOrder   int
}

func roleFormFromContext(ctx *context.Context, isNew bool) roleFormValues {
	values := roleFormValues{
		Code:        ctx.FormTrim("code"),
		Name:        ctx.FormTrim("name"),
		Description: ctx.FormTrim("description"),
		Enabled:     ctx.FormBool("enabled"),
		SortOrder:   ctx.FormInt("sort_order"),
	}
	if !isNew {
		// The code is immutable after creation; never take it from the request.
		values.Code = ""
	}
	return values
}

func renderRoleFormError(ctx *context.Context, isNew bool, roleID int64, values roleFormValues, err error) {
	ctx.Data["Title"] = "新增角色"
	if !isNew {
		ctx.Data["Title"] = "编辑角色"
	}
	ctx.Data["IsNew"] = isNew
	ctx.Data["RoleID"] = roleID
	ctx.Data["RoleForm"] = values
	ctx.Data["IsSystemAdminRole"] = false
	ctx.Data["ErrorMsg"] = err.Error()
	ctx.Data["PageIsAdminODMRoles"] = true
	ctx.HTML(http.StatusOK, tplAdminRoleEdit)
}

// AdminRoleCreate creates a custom role.
func AdminRoleCreate(ctx *context.Context) {
	values := roleFormFromContext(ctx, true)
	role, err := odm_service.CreateRole(ctx, ctx.Doer, odm_service.RoleInput{
		Code:        values.Code,
		Name:        values.Name,
		Description: values.Description,
		Enabled:     values.Enabled,
		SortOrder:   values.SortOrder,
	})
	if err != nil {
		renderRoleFormError(ctx, true, 0, values, err)
		return
	}

	ctx.Flash.Success("角色已创建，接下来可以配置菜单权限和成员")
	ctx.Redirect(roleListURL() + "/" + strconv.FormatInt(role.ID, 10) + "/menus")
}

// AdminRoleEdit renders the role edit form.
func AdminRoleEdit(ctx *context.Context) {
	roleID := ctx.PathParamInt64("id")
	role, err := odm_service.GetRole(ctx, roleID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if role == nil {
		ctx.NotFound()
		return
	}

	ctx.Data["Title"] = "编辑角色"
	ctx.Data["IsNew"] = false
	ctx.Data["Role"] = role
	ctx.Data["RoleID"] = role.ID
	ctx.Data["RoleForm"] = roleFormValues{
		Code:        role.Code,
		Name:        role.Name,
		Description: role.Description,
		Enabled:     role.Enabled,
		SortOrder:   role.SortOrder,
	}
	ctx.Data["IsSystemAdminRole"] = role.IsBuiltinSystemAdmin()
	ctx.Data["PageIsAdminODMRoles"] = true
	ctx.HTML(http.StatusOK, tplAdminRoleEdit)
}

// AdminRoleUpdate saves the editable fields of a role.
func AdminRoleUpdate(ctx *context.Context) {
	roleID := ctx.PathParamInt64("id")
	if roleID <= 0 {
		ctx.NotFound()
		return
	}
	values := roleFormFromContext(ctx, false)
	role, err := odm_service.GetRole(ctx, roleID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if role == nil {
		ctx.NotFound()
		return
	}
	values.Code = role.Code

	if _, err := odm_service.UpdateRole(ctx, ctx.Doer, roleID, odm_service.UpdateRoleInput{
		Name:        values.Name,
		Description: values.Description,
		Enabled:     values.Enabled,
		SortOrder:   values.SortOrder,
	}); err != nil {
		renderRoleFormError(ctx, false, roleID, values, err)
		return
	}

	ctx.Flash.Success("角色已保存")
	ctx.Redirect(roleListURL())
}

// AdminRoleStatus enables or disables one role.
func AdminRoleStatus(ctx *context.Context) {
	roleID := ctx.PathParamInt64("id")
	if roleID <= 0 {
		ctx.NotFound()
		return
	}
	enabled := ctx.FormBool("enabled")
	if err := odm_service.SetRoleEnabled(ctx, ctx.Doer, roleID, enabled); err != nil {
		ctx.Flash.Error(err.Error(), true)
	} else if enabled {
		ctx.Flash.Success("角色已启用")
	} else {
		ctx.Flash.Success("角色已停用")
	}
	ctx.Redirect(roleListURL())
}

// AdminRoleDelete removes a custom role. Built-in roles are rejected by the
// service with an explanation.
func AdminRoleDelete(ctx *context.Context) {
	roleID := ctx.PathParamInt64("id")
	if roleID <= 0 {
		ctx.NotFound()
		return
	}
	if err := odm_service.DeleteRole(ctx, ctx.Doer, roleID); err != nil {
		ctx.Flash.Error(err.Error(), true)
	} else {
		ctx.Flash.Success("角色已删除")
	}
	ctx.Redirect(roleListURL())
}

// AdminRoleMenus renders the menu grant tree of one role.
func AdminRoleMenus(ctx *context.Context) {
	roleID := ctx.PathParamInt64("id")
	if roleID <= 0 {
		ctx.NotFound()
		return
	}
	role, err := odm_service.GetRole(ctx, roleID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if role == nil {
		ctx.NotFound()
		return
	}

	tree, locked, err := odm_service.RoleMenuTree(ctx, roleID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "角色菜单权限"
	ctx.Data["Role"] = role
	ctx.Data["MenuTree"] = tree
	ctx.Data["Locked"] = locked
	ctx.Data["PageIsAdminODMRoles"] = true
	ctx.HTML(http.StatusOK, tplAdminRoleMenus)
}

// AdminRoleMenuSave replaces the menu grants of one role.
func AdminRoleMenuSave(ctx *context.Context) {
	roleID := ctx.PathParamInt64("id")
	if roleID <= 0 {
		ctx.NotFound()
		return
	}

	menuIDs := make([]int64, 0, 32)
	for _, raw := range ctx.FormStrings("menu_ids") {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			continue
		}
		menuIDs = append(menuIDs, id)
	}

	if err := odm_service.UpdateRoleMenus(ctx, ctx.Doer, roleID, menuIDs); err != nil {
		ctx.Flash.Error(err.Error(), true)
	} else {
		ctx.Flash.Success("菜单权限已保存")
	}
	ctx.Redirect(roleListURL() + "/" + strconv.FormatInt(roleID, 10) + "/menus")
}

// AdminRoleMembers renders the members of one role and the add form.
func AdminRoleMembers(ctx *context.Context) {
	roleID := ctx.PathParamInt64("id")
	if roleID <= 0 {
		ctx.NotFound()
		return
	}
	role, err := odm_service.GetRole(ctx, roleID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if role == nil {
		ctx.NotFound()
		return
	}
	members, err := odm_service.ListRoleMembers(ctx, roleID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "角色成员"
	ctx.Data["Role"] = role
	ctx.Data["Members"] = members
	ctx.Data["PageIsAdminODMRoles"] = true
	ctx.HTML(http.StatusOK, tplAdminRoleMembers)
}

// AdminRoleMemberAdd assigns the role to the account typed into the form. A
// repeated submit keeps one relation, so pressing twice is harmless.
func AdminRoleMemberAdd(ctx *context.Context) {
	roleID := ctx.PathParamInt64("id")
	if roleID <= 0 {
		ctx.NotFound()
		return
	}
	identifier := ctx.FormTrim("user")
	if identifier == "" {
		ctx.Flash.Error("请填写用户名或用户 ID", true)
		ctx.Redirect(roleMembersURL(roleID))
		return
	}

	target, err := findUserByIdentifier(ctx, identifier)
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(roleMembersURL(roleID))
		return
	}

	if err := odm_service.AddRoleMember(ctx, ctx.Doer, roleID, target.ID); err != nil {
		ctx.Flash.Error(err.Error(), true)
	} else {
		ctx.Flash.Success("已添加成员 " + target.Name)
	}
	ctx.Redirect(roleMembersURL(roleID))
}

// AdminRoleMemberRemove removes the role from one account.
func AdminRoleMemberRemove(ctx *context.Context) {
	roleID := ctx.PathParamInt64("id")
	userID := ctx.PathParamInt64("user_id")
	if roleID <= 0 || userID <= 0 {
		ctx.NotFound()
		return
	}
	if err := odm_service.RemoveRoleMember(ctx, ctx.Doer, roleID, userID); err != nil {
		ctx.Flash.Error(err.Error(), true)
	} else {
		ctx.Flash.Success("已移除成员")
	}
	ctx.Redirect(roleMembersURL(roleID))
}

func roleMembersURL(roleID int64) string {
	return roleListURL() + "/" + strconv.FormatInt(roleID, 10) + "/members"
}

func userRolesURL(userID int64) string {
	return setting.AppSubURL + "/-/admin/odm/users/" + strconv.FormatInt(userID, 10) + "/roles"
}

// findUserByIdentifier resolves the account typed on the member form. Only the
// login name and the numeric ID are accepted, so a display name collision can
// never assign a role to the wrong account.
func findUserByIdentifier(ctx *context.Context, identifier string) (*user_model.User, error) {
	if id, err := strconv.ParseInt(identifier, 10, 64); err == nil && id > 0 {
		target, err := user_model.GetUserByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if target != nil {
			return target, nil
		}
	}
	target, err := user_model.GetUserByName(ctx, identifier)
	if err != nil {
		if user_model.IsErrUserNotExist(err) {
			return nil, errors.New("用户不存在，请填写用户名或用户 ID")
		}
		return nil, err
	}
	return target, nil
}

// AdminUserRoleList lists accounts with their roles and links to the assignment
// page. It is the entry point opened from the organization user management page.
func AdminUserRoleList(ctx *context.Context) {
	page := ctx.FormInt("page")
	if page <= 0 {
		page = 1
	}
	pageSize := setting.UI.Admin.UserPagingNum
	if pageSize <= 0 {
		pageSize = 20
	}
	keyword := ctx.FormTrim("q")

	users, total, err := odm_service.ListUsersWithRoles(ctx, keyword, page, pageSize)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "用户角色分配"
	ctx.Data["Rows"] = users
	ctx.Data["Total"] = total
	ctx.Data["Keyword"] = keyword
	ctx.Data["PageIsAdminODMRoles"] = true
	ctx.Data["Page"] = context.NewPagerBuilder(ctx).
		TotalCount(total).
		PerPageLimit(pageSize).
		CurPage(page).
		Build()

	ctx.HTML(http.StatusOK, tplAdminUserRoleList)
}

// AdminUserRoles renders the role assignment of one account.
func AdminUserRoles(ctx *context.Context) {
	userID := ctx.PathParamInt64("user_id")
	if userID <= 0 {
		ctx.NotFound()
		return
	}
	assignment, err := odm_service.GetUserRoleAssignment(ctx, userID)
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/-/admin/odm/user-roles")
		return
	}

	ctx.Data["Title"] = "分配角色"
	ctx.Data["Assignment"] = assignment
	ctx.Data["User"] = assignment.User
	ctx.Data["Roles"] = assignment.Roles
	ctx.Data["AssignedIDs"] = assignment.AssignedIDs
	ctx.Data["PageIsAdminODMRoles"] = true
	ctx.HTML(http.StatusOK, tplAdminUserRoles)
}

// AdminUserRolesSave replaces the complete role set of one account. Department
// and business team membership stay untouched.
func AdminUserRolesSave(ctx *context.Context) {
	userID := ctx.PathParamInt64("user_id")
	if userID <= 0 {
		ctx.NotFound()
		return
	}
	roleIDs := make([]int64, 0, 8)
	for _, raw := range ctx.FormStrings("role_ids") {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			continue
		}
		roleIDs = append(roleIDs, id)
	}

	if err := odm_service.SetUserRoles(ctx, ctx.Doer, userID, roleIDs); err != nil {
		ctx.Flash.Error(err.Error(), true)
	} else if len(roleIDs) == 0 {
		ctx.Flash.Success("已清空该账号的全部角色")
	} else {
		ctx.Flash.Success("角色分配已保存")
	}
	ctx.Redirect(userRolesURL(userID))
}

// AdminMenuResourceList renders the read-only menu registry with its enable
// switch. Menus can only come from the source, so nothing can be created here.
func AdminMenuResourceList(ctx *context.Context) {
	menus, err := odm_service.ListMenuResources(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "菜单资源"
	ctx.Data["Menus"] = menus
	ctx.Data["PageIsAdminODMMenus"] = true
	ctx.HTML(http.StatusOK, tplAdminMenuResourceList)
}

// AdminMenuResourceStatus enables or disables one registered menu.
func AdminMenuResourceStatus(ctx *context.Context) {
	menuID := ctx.PathParamInt64("id")
	if menuID <= 0 {
		ctx.NotFound()
		return
	}
	enabled := ctx.FormBool("enabled")
	if err := odm_service.SetMenuResourceEnabled(ctx, ctx.Doer, menuID, enabled); err != nil {
		ctx.Flash.Error(err.Error(), true)
	} else if enabled {
		ctx.Flash.Success("菜单已启用")
	} else {
		ctx.Flash.Success("菜单已停用，所有用户不再看到该菜单")
	}
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/menus")
}
