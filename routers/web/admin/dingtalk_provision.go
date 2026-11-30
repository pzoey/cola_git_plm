// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package admin

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const tplDingTalkProvision = "admin/odm/dingtalk_provision"

type dingTalkProvisionDeptOption struct {
	ID    int64
	Label string
}

// ODMDingTalkProvision shows the department account-provisioning page.
func ODMDingTalkProvision(ctx *context.Context) {
	renderDingTalkProvisionPage(ctx, false)
}

// ODMDingTalkProvisionSaveRule stores one department's default roles and switches.
func ODMDingTalkProvisionSaveRule(ctx *context.Context) {
	input := parseDingTalkProvisionInput(ctx)
	if _, err := odm_service.SaveDingTalkDeptProvision(ctx, ctx.Doer, input); err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("已保存该部门的开通规则。自动开通默认关闭，仅在本页打开开关后才会随通讯录同步生效。")
	}
	redirect := setting.AppSubURL + "/-/admin/users/dingtalk-provision"
	if input.DepartmentID > 0 {
		redirect += fmt.Sprintf("?department_id=%d", input.DepartmentID)
	}
	ctx.Redirect(redirect)
}

// ODMDingTalkProvisionPreview classifies in-service people of the selected department.
func ODMDingTalkProvisionPreview(ctx *context.Context) {
	renderDingTalkProvisionPage(ctx, true)
}

// ODMDingTalkProvisionExecute applies the confirmed preview rows, one person at a time.
func ODMDingTalkProvisionExecute(ctx *context.Context) {
	input := parseDingTalkProvisionInput(ctx)
	ids := formInt64Values(ctx, "execute_ids")
	items := make([]odm_service.DingTalkProvisionExecuteItem, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		items = append(items, odm_service.DingTalkProvisionExecuteItem{
			EmployeeID:     id,
			Category:       strings.TrimSpace(ctx.FormString(fmt.Sprintf("category_%d", id))),
			SelectedUserID: ctx.FormInt64(fmt.Sprintf("bind_user_%d", id)),
		})
	}
	if len(items) == 0 {
		ctx.Flash.Error("请勾选要执行的人员。")
		ctx.Redirect(dingTalkProvisionURL(input, true))
		return
	}
	results, err := odm_service.ExecuteDingTalkDeptProvision(ctx, ctx.Doer, input, items)
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(dingTalkProvisionURL(input, true))
		return
	}
	if !prepareDingTalkProvisionPage(ctx, input, false) {
		return
	}
	ctx.Data["ExecuteResults"] = results
	ok, failed := 0, 0
	for _, result := range results {
		if result != nil && result.OK {
			ok++
		} else {
			failed++
		}
	}
	ctx.Data["ExecuteOK"] = ok
	ctx.Data["ExecuteFailed"] = failed
	ctx.HTML(http.StatusOK, tplDingTalkProvision)
}

func renderDingTalkProvisionPage(ctx *context.Context, withPreview bool) {
	input := parseDingTalkProvisionInput(ctx)
	if !prepareDingTalkProvisionPage(ctx, input, withPreview) {
		return
	}
	ctx.HTML(http.StatusOK, tplDingTalkProvision)
}

func prepareDingTalkProvisionPage(ctx *context.Context, input odm_service.DingTalkProvisionRuleInput, withPreview bool) bool {
	ctx.Data["Title"] = "按钉钉部门开通账号"
	ctx.Data["PageIsAdminUsers"] = true
	ctx.Data["ProvisionInput"] = input
	ctx.Data["SelectedRoleIDs"] = selectedRoleIDSet(input.RoleIDs)

	roles, err := odm_service.ListDingTalkProvisionRoles(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	ctx.Data["ProvisionRoles"] = roles

	tree, err := odm_service.DepartmentTree(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	ctx.Data["ProvisionDepartments"] = flattenActiveDepartmentOptions(tree, 0)

	if input.DepartmentID > 0 && len(input.RoleIDs) == 0 && ctx.Req.Method != http.MethodPost {
		rule, roleIDs, err := odm_service.GetDingTalkDeptProvisionSettings(ctx, input.DepartmentID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return false
		}
		if rule != nil {
			input.IncludeDescendants = rule.IncludeDescendants
			input.AutoEnabled = rule.AutoEnabled
			input.RoleIDs = roleIDs
			ctx.Data["ProvisionInput"] = input
			ctx.Data["SelectedRoleIDs"] = selectedRoleIDSet(roleIDs)
			ctx.Data["HasSavedRule"] = true
		}
	} else if input.DepartmentID > 0 {
		rule, _, err := odm_service.GetDingTalkDeptProvisionSettings(ctx, input.DepartmentID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return false
		}
		ctx.Data["HasSavedRule"] = rule != nil
	}

	keyword := strings.TrimSpace(ctx.FormString("q"))
	ctx.Data["CandidateKeyword"] = keyword
	if keyword != "" {
		users, total, err := odm_service.SearchDingTalkProvisionCandidates(ctx, keyword, ctx.FormInt("page"), 20)
		if err != nil {
			ctx.Flash.Error(err.Error(), true)
		} else {
			ctx.Data["Candidates"] = users
			ctx.Data["CandidateTotal"] = total
		}
	}

	if withPreview {
		preview, err := odm_service.PreviewDingTalkDeptProvision(ctx, input)
		if err != nil {
			ctx.Flash.Error(err.Error(), true)
			return true
		}
		ctx.Data["Preview"] = preview
		counts := map[string]int{
			odm_service.DingTalkProvisionCreateAndBind: 0,
			odm_service.DingTalkProvisionBindExisting:  0,
			odm_service.DingTalkProvisionAlreadyBound:  0,
			odm_service.DingTalkProvisionConflict:      0,
		}
		for _, row := range preview.Rows {
			counts[row.Category]++
		}
		ctx.Data["PreviewCounts"] = counts
	}
	return true
}

func parseDingTalkProvisionInput(ctx *context.Context) odm_service.DingTalkProvisionRuleInput {
	return odm_service.DingTalkProvisionRuleInput{
		DepartmentID:       ctx.FormInt64("department_id"),
		IncludeDescendants: ctx.FormBool("include_descendants"),
		AutoEnabled:        ctx.FormBool("auto_enabled"),
		RoleIDs:            formInt64Values(ctx, "role_ids"),
	}
}

func dingTalkProvisionURL(input odm_service.DingTalkProvisionRuleInput, preview bool) string {
	values := url.Values{}
	if input.DepartmentID > 0 {
		values.Set("department_id", fmt.Sprintf("%d", input.DepartmentID))
	}
	if input.IncludeDescendants {
		values.Set("include_descendants", "1")
	}
	if input.AutoEnabled {
		values.Set("auto_enabled", "1")
	}
	for _, id := range input.RoleIDs {
		if id > 0 {
			values.Add("role_ids", fmt.Sprintf("%d", id))
		}
	}
	path := setting.AppSubURL + "/-/admin/users/dingtalk-provision"
	encoded := values.Encode()
	if encoded == "" {
		return path
	}
	return path + "?" + encoded
}

func flattenActiveDepartmentOptions(nodes []*odm_service.DepartmentInfo, depth int) []dingTalkProvisionDeptOption {
	items := make([]dingTalkProvisionDeptOption, 0)
	var walk func([]*odm_service.DepartmentInfo, int)
	walk = func(list []*odm_service.DepartmentInfo, level int) {
		for _, node := range list {
			if node == nil || node.Department == nil || node.Status != "active" {
				continue
			}
			prefix := strings.Repeat("— ", level)
			items = append(items, dingTalkProvisionDeptOption{ID: node.ID, Label: prefix + node.Name})
			walk(node.Children, level+1)
		}
	}
	walk(nodes, depth)
	return items
}

func formInt64Values(ctx *context.Context, key string) []int64 {
	ids := make([]int64, 0)
	for _, value := range ctx.FormStrings(key) {
		id, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil || id <= 0 {
			continue
		}
		ids = append(ids, id)
	}
	return ids
}

func selectedRoleIDSet(roleIDs []int64) map[int64]bool {
	selected := make(map[int64]bool, len(roleIDs))
	for _, id := range roleIDs {
		if id > 0 {
			selected[id] = true
		}
	}
	return selected
}
