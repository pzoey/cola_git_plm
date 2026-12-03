// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// listBatchMax caps one batch request. The bar only submits the rows ticked on
// the current page, so a larger request is not a normal page action.
const listBatchMax = 200

// listExportMax caps one Excel export.
const listExportMax = 5000

// listBatchAction is one button of the batch bar.
type listBatchAction struct {
	Label   string
	Action  string // POST URL
	Confirm string
	Name    string // optional submit value name, e.g. status
	Value   string
	// Picker opens the owner change dialog (odm/components/owner_picker)
	// instead of submitting at once; PickerLabel names the person, for
	// example「负责人」or「处理人」, and KeepTeam adds the「保留为团队人员」option.
	Picker      bool
	PickerLabel string
	KeepTeam    bool
	DialogID    string
	Danger      bool
	perm        string
}

// listBatch is published as ListBatch for odm/components/list_batch. A list
// without any permitted action gets no batch bar and no checkbox column.
type listBatch struct {
	Actions []*listBatchAction
	// Export links, filled when the caller holds the export button.
	ExportSelectedURL string
	ExportAllURL      string
	ExportMax         int
	// Edit is set when the toolbar edit button needs the row checkboxes.
	Edit bool
}

// Show reports whether the rows need checkboxes: a batch action, the export
// of ticked rows or the toolbar edit button.
func (b *listBatch) Show() bool {
	return b != nil && (len(b.Actions) > 0 || b.ExportSelectedURL != "" || b.Edit)
}

// publishListTools publishes the column set and the batch bar of a list page.
func publishListTools(ctx *context.Context, code, basePath string, actions ...*listBatchAction) *listBatch {
	ctx.Data["ListColumns"] = odm_service.ResolveListColumns(ctx, ctx.Doer, code, func(perm string) bool { return hasPerm(ctx, perm) }, listSchemaColumns(ctx, code)...)
	return publishListBatch(ctx, code, basePath, actions...)
}

// publishListBatch publishes only the batch bar, for a list page whose columns
// are not configurable (the opportunity list).
func publishListBatch(ctx *context.Context, code, basePath string, actions ...*listBatchAction) *listBatch {
	batch := &listBatch{ExportMax: listExportMax}
	for i, action := range actions {
		if action.perm != "" && !hasPerm(ctx, action.perm) {
			continue
		}
		if action.Picker && action.DialogID == "" {
			action.DialogID = fmt.Sprintf("odm-batch-picker-%d", i)
		}
		batch.Actions = append(batch.Actions, action)
	}
	if exportPerm := "odm:" + code + ":export"; odm_service.IsRegisteredPerms(exportPerm) && hasPerm(ctx, exportPerm) {
		// The ticked rows are exported from the same page with the same filters.
		batch.ExportSelectedURL = setting.AppSubURL + basePath + "/export"
		if raw := ctx.Req.URL.RawQuery; raw != "" {
			batch.ExportSelectedURL += "?" + raw
		}
		query := ctx.Req.URL.Query()
		query.Del("page")
		batch.ExportAllURL = setting.AppSubURL + basePath + "/export?" + query.Encode()
	}
	if batch.Show() {
		ctx.Data["ListBatch"] = batch
	}
	return batch
}

// ListColumnsSave stores the personal column preference of one list. It is a
// display preference of the signed-in user, not a button permission.
func ListColumnsSave(ctx *context.Context) {
	code := ctx.PathParam("code")
	redirectTo := ctx.FormString("redirect_to")
	if !odm_service.ListColumnsDefined(code) {
		ctx.NotFound()
		return
	}
	var keys []string
	if ctx.FormString("reset") == "" {
		if err := ctx.Req.ParseForm(); err != nil {
			ctx.Flash.Error("列设置保存失败，请刷新页面后重试")
			ctx.RedirectToCurrentSite(redirectTo, setting.AppSubURL+"/")
			return
		}
		type pick struct {
			key string
			pos int
		}
		picks := make([]pick, 0)
		for _, key := range ctx.Req.Form["col"] {
			pos, err := strconv.Atoi(strings.TrimSpace(ctx.Req.Form.Get("pos_" + key)))
			if err != nil {
				pos = 1 << 20
			}
			picks = append(picks, pick{key: key, pos: pos})
		}
		sort.SliceStable(picks, func(i, j int) bool { return picks[i].pos < picks[j].pos })
		for _, p := range picks {
			keys = append(keys, p.key)
		}
		if len(keys) == 0 {
			ctx.Flash.Error("至少保留一列")
			ctx.RedirectToCurrentSite(redirectTo, setting.AppSubURL+"/")
			return
		}
	}
	if code == "material" && !prepareMaterialListColumns(ctx) {
		return
	}
	if err := odm_service.SaveListColumnPreference(ctx, ctx.Doer, code, keys, listSchemaColumns(ctx, code)...); err != nil {
		ctx.Flash.Error("列设置保存失败，请稍后重试")
	} else {
		ctx.Flash.Success("列设置已保存")
	}
	ctx.RedirectToCurrentSite(redirectTo, setting.AppSubURL+"/")
}

// listBatchIDs reads the ticked row ids of a batch request.
func listBatchIDs(ctx *context.Context) ([]int64, error) {
	if err := ctx.Req.ParseForm(); err != nil {
		return nil, err
	}
	seen := map[int64]bool{}
	ids := make([]int64, 0)
	for _, raw := range ctx.Req.Form["ids"] {
		id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil || id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil, errors.New("请先勾选要处理的记录")
	}
	if len(ids) > listBatchMax {
		return nil, fmt.Errorf("一次最多处理 %d 条记录", listBatchMax)
	}
	return ids, nil
}

// runListBatch applies one action to every ticked row and reports a short
// summary. The flash cookie is small, so only the first failures are listed.
func runListBatch(ctx *context.Context, listPath, verb string, apply func(id int64) (string, error)) {
	back := ctx.FormString("redirect_to")
	fallback := setting.AppSubURL + listPath
	ids, err := listBatchIDs(ctx)
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.RedirectToCurrentSite(back, fallback)
		return
	}
	done := 0
	fails := make([]string, 0)
	for _, id := range ids {
		name, err := apply(id)
		if err == nil {
			done++
			continue
		}
		if name == "" {
			name = "#" + strconv.FormatInt(id, 10)
		}
		fails = append(fails, name+"："+err.Error())
	}
	switch {
	case len(fails) == 0:
		ctx.Flash.Success(fmt.Sprintf("已%s %d 条记录", verb, done))
	default:
		shown := fails
		more := ""
		if len(shown) > 5 {
			shown = shown[:5]
			more = fmt.Sprintf("；另有 %d 条未列出", len(fails)-5)
		}
		msg := fmt.Sprintf("已%s %d 条，%d 条未处理：%s%s", verb, done, len(fails), strings.Join(shown, "；"), more)
		if len([]rune(msg)) > 600 {
			msg = string([]rune(msg)[:600]) + "…"
		}
		if done == 0 {
			ctx.Flash.Error(msg)
		} else {
			ctx.Flash.Warning(msg)
		}
	}
	ctx.RedirectToCurrentSite(back, fallback)
}

// batchOwnerOrBack reads the person chosen in the owner change dialog of the
// batch bar. It only parses the id; every row is checked again by the service
// (active, allowed to sign in and still employed).
func batchOwnerOrBack(ctx *context.Context, listPath string) int64 {
	id, err := strconv.ParseInt(ctx.FormTrim("owner_id"), 10, 64)
	if err != nil || id <= 0 {
		ctx.Flash.Error("请在弹窗中选择人员")
		ctx.RedirectToCurrentSite(ctx.FormString("redirect_to"), setting.AppSubURL+listPath)
		return 0
	}
	return id
}

// ---- customer ----

func customerBatchActions() []*listBatchAction {
	base := setting.AppSubURL + "/odm/customers/batch/"
	return []*listBatchAction{
		{Label: "调整负责人", Action: base + "owner", Picker: true, PickerLabel: "负责人", KeepTeam: true, perm: "odm:customer:owner-change"},
		{Label: "停用", Action: base + "status", Name: "status", Value: "disabled", Confirm: "确定停用选中的客户？", perm: "odm:customer:status"},
		{Label: "删除", Action: base + "delete", Confirm: "确定删除选中的客户？被机会点或工作事项引用的客户不会删除。", Danger: true, perm: "odm:customer:delete"},
	}
}

func CustomerBatchDelete(ctx *context.Context) {
	runListBatch(ctx, "/odm/customers", "删除", func(id int64) (string, error) {
		c, err := odm_service.GetCustomerForUser(ctx, ctx.Doer, id)
		if err != nil {
			return "", errors.New("客户不存在或无权查看")
		}
		return c.CustomerName, odm_service.RemoveCustomer(ctx, ctx.Doer, id)
	})
}

func CustomerBatchStatus(ctx *context.Context) {
	status := ctx.FormTrim("status")
	verb := "启用"
	if status == "disabled" {
		verb = "停用"
	}
	runListBatch(ctx, "/odm/customers", verb, func(id int64) (string, error) {
		c, err := odm_service.GetCustomerForUser(ctx, ctx.Doer, id)
		if err != nil {
			return "", errors.New("客户不存在或无权查看")
		}
		return c.CustomerName, odm_service.SetCustomerStatus(ctx, id, status)
	})
}

func CustomerBatchOwner(ctx *context.Context) {
	ownerID := batchOwnerOrBack(ctx, "/odm/customers")
	if ownerID == 0 {
		return
	}
	keep := ctx.FormString("keep_in_team") != ""
	runListBatch(ctx, "/odm/customers", "调整负责人", func(id int64) (string, error) {
		c, err := odm_service.GetCustomerForUser(ctx, ctx.Doer, id)
		if err != nil {
			return "", errors.New("客户不存在或无权查看")
		}
		err = odm_service.ChangeCustomerOwner(ctx, ctx.Doer, id, ownerID, keep)
		if errors.Is(err, odm_service.ErrCustomerTeamPermission) {
			err = errors.New("无权调整该客户的负责人")
		}
		return c.CustomerName, err
	})
}

// ---- material ----

func materialBatchActions() []*listBatchAction {
	base := setting.AppSubURL + "/odm/materials/batch/"
	return []*listBatchAction{
		{Label: "停用", Action: base + "status", Name: "status", Value: "disabled", Confirm: "确定停用选中的物料？停用后不再出现在物料库中。", perm: "odm:material:status"},
		{Label: "删除", Action: base + "delete", Confirm: "确定删除选中的物料？被 BOM、询价单或产品引用的物料不会删除。", Danger: true, perm: "odm:material:delete"},
	}
}

func MaterialBatchStatus(ctx *context.Context) {
	status := ctx.FormTrim("status")
	verb := "启用"
	if status == "disabled" {
		verb = "停用"
	}
	runListBatch(ctx, "/odm/materials", verb, func(id int64) (string, error) {
		m, err := odm_service.GetMaterialForUser(ctx, ctx.Doer, id)
		if err != nil {
			return "", errors.New("物料不存在或无权查看")
		}
		return m.MaterialName, odm_service.SetMaterialStatus(ctx, id, status)
	})
}

func MaterialBatchDelete(ctx *context.Context) {
	runListBatch(ctx, "/odm/materials", "删除", func(id int64) (string, error) {
		m, err := odm_service.GetMaterialForUser(ctx, ctx.Doer, id)
		if err != nil {
			return "", errors.New("物料不存在或无权查看")
		}
		return m.MaterialName, odm_service.RemoveMaterial(ctx, id)
	})
}

// ---- lead ----

func leadBatchActions() []*listBatchAction {
	base := setting.AppSubURL + "/odm/leads/batch/"
	return []*listBatchAction{
		{Label: "调整负责人", Action: base + "owner", Picker: true, PickerLabel: "负责人", perm: "odm:lead:owner-change"},
		{Label: "删除", Action: base + "delete", Confirm: "确定删除选中的线索？仅负责人和创建人可删除，已关联工作任务的线索不会删除。", Danger: true, perm: "odm:lead:delete"},
	}
}

func leadName(ctx *context.Context, id int64) string {
	lead, err := odm_service.GetReadableLead(ctx, ctx.Doer, id)
	if err != nil || lead == nil {
		return ""
	}
	return lead.Name
}

func LeadBatchDelete(ctx *context.Context) {
	runListBatch(ctx, "/odm/leads", "删除", func(id int64) (string, error) {
		name := leadName(ctx, id)
		if name == "" {
			return "", errors.New("线索不存在或无权查看")
		}
		return name, odm_service.DeleteLead(ctx, ctx.Doer, id)
	})
}

func LeadBatchOwner(ctx *context.Context) {
	ownerID := batchOwnerOrBack(ctx, "/odm/leads")
	if ownerID == 0 {
		return
	}
	runListBatch(ctx, "/odm/leads", "调整负责人", func(id int64) (string, error) {
		name := leadName(ctx, id)
		if name == "" {
			return "", errors.New("线索不存在或无权查看")
		}
		return name, odm_service.SetLeadOwner(ctx, ctx.Doer, id, ownerID)
	})
}

// ---- task ----

func taskBatchActions() []*listBatchAction {
	return []*listBatchAction{
		{Label: "指派处理人", Action: setting.AppSubURL + "/odm/tasks/batch/assign", Picker: true, PickerLabel: "处理人", perm: "odm:task:assign"},
	}
}

func TaskBatchAssign(ctx *context.Context) {
	assigneeID := batchOwnerOrBack(ctx, "/odm/tasks")
	if assigneeID == 0 {
		return
	}
	runListBatch(ctx, "/odm/tasks", "指派", func(id int64) (string, error) {
		task, err := odm_service.GetProjectTaskByID(ctx, id)
		if err != nil {
			return "", errors.New("任务不存在")
		}
		err = odm_service.AssignProjectTaskForUser(ctx, ctx.Doer, id, assigneeID)
		if err != nil && err.Error() == "任务不存在" {
			return "", err
		}
		return task.TaskTitle, err
	})
}

// ---- project ----

func projectBatchActions() []*listBatchAction {
	return []*listBatchAction{
		{Label: "调整负责人", Action: setting.AppSubURL + "/odm/projects/batch/owner", Picker: true, PickerLabel: "负责人", KeepTeam: true, perm: "odm:project:owner-change"},
	}
}

func ProjectBatchOwner(ctx *context.Context) {
	ownerID := batchOwnerOrBack(ctx, "/odm/projects")
	if ownerID == 0 {
		return
	}
	keep := ctx.FormString("keep_in_team") != ""
	runListBatch(ctx, "/odm/projects", "调整负责人", func(id int64) (string, error) {
		if err := odm_service.EnsureCanReadProject(ctx, ctx.Doer, id); err != nil {
			return "", errors.New("机会点不存在或无权查看")
		}
		project, err := odm_model.GetProjectByID(ctx, id)
		if err != nil {
			return "", errors.New("机会点不存在或无权查看")
		}
		return project.ProjectName, odm_service.ChangeProjectOwner(ctx, ctx.Doer, id, ownerID, keep)
	})
}
