// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// Material inquiry as tasks (T09, PRD §24.6, SDD §26.8 item 5).
//
// A requirement registered from its lead may choose the BOM lines to quote.
// The lines come from the configuration versions of the product (Git
// repository) bound to the lead; a lead that only has the legacy single
// version offers that version. The chosen lines are saved with the
// requirement in odm_work_item_bom. When a task category schema has an
// auto-fill path under requirement.bom, template generation creates one
// planned task per chosen BOM line (source_object = "bom").
//
// The inquiry itself (suppliers, quote revisions, comparison, effective unit
// price) is the engineering-side material inquiry (odm_material_inquiry);
// a material has at most one processing inquiry. An inquiry task only refers
// to it (odm_project_task.material_inquiry_id). The assignee starts it from
// a released task. Tasks of several requirements may use the same processing
// inquiry. A task completes only after its inquiry is completed with an
// effective unit price.

// requirementBOMMaxLines limits the lines one requirement may choose.
const requirementBOMMaxLines = 500

// InquiryBOMRow is one BOM line offered on the requirement create page.
type InquiryBOMRow struct {
	StockSummary string
	BOMID              int64
	VersionID          int64
	VersionLabel       string
	MaterialID         int64
	MaterialCode       string
	MaterialName       string
	Quantity           string
	Unit               string
	InquiryStatus      string
	InquiryStatusLabel string
	Checked            bool
	// CoverID is the material's resolved cover image (T21); 0 for none.
	CoverID int64
	// InquiryID/InquiryCode: the processing inquiry that can be reused when
	// the assignee starts the released task.
	InquiryID   int64
	InquiryCode string
}

// InquiryBOMOptions is the「待询价 BOM 明细」card of a new requirement.
type InquiryBOMOptions struct {
	Rows      []*InquiryBOMRow
	EmptyText string
}

// leadInquiryVersions returns the readable configuration versions whose BOM
// lines may be quoted under the lead.
func leadInquiryVersions(ctx context.Context, doer *user_model.User, lead *odm_model.Lead) ([]*odm_model.ProductVersion, error) {
	if lead == nil {
		return nil, fmt.Errorf("线索不存在")
	}
	if lead.ProductID > 0 {
		return ListReadableProductVersions(ctx, doer, lead.ProductID)
	}
	return []*odm_model.ProductVersion{}, nil
}

// ListLeadInquiryBOM lists the formal BOM lines of the lead's readable
// versions. checked keeps the posted choice; preselectPending checks lines
// whose material is still「未询价」when the page is opened from the
// 「发起物料询价」entry.
func ListLeadInquiryBOM(ctx context.Context, doer *user_model.User, lead *odm_model.Lead, checked map[int64]bool, preselectPending bool) (*InquiryBOMOptions, error) {
	versions, err := leadInquiryVersions(ctx, doer, lead)
	if err != nil {
		return nil, err
	}
	options := &InquiryBOMOptions{Rows: []*InquiryBOMRow{}}
	if len(versions) == 0 {
		if lead.ProductID <= 0 {
			options.EmptyText = "该线索尚未绑定产品仓库，暂无可询价的 BOM 明细。"
		} else {
			options.EmptyText = "产品仓库中暂无你有权查看的产品方案。"
		}
		return options, nil
	}
	type versionLines struct {
		version *odm_model.ProductVersion
		lines   []*odm_model.BOM
	}
	groups := make([]versionLines, 0, len(versions))
	materialIDs := make([]int64, 0)
	for _, version := range versions {
		lines, err := odm_model.ListBOM(ctx, version.ID)
		if err != nil {
			return nil, err
		}
		for _, line := range lines {
			materialIDs = append(materialIDs, line.MaterialID)
		}
		groups = append(groups, versionLines{version: version, lines: lines})
	}
	materials, err := odm_model.GetMaterialsByIDs(ctx, materialIDs)
	if err != nil {
		return nil, err
	}
	// T21: the BOM choices show the shared cover thumbnail.
	coverMaterials := make([]*odm_model.Material, 0, len(materials))
	for _, material := range materials {
		coverMaterials = append(coverMaterials, material)
	}
	if err := ResolveMaterialCovers(ctx, coverMaterials); err != nil {
		return nil, err
	}
	stockSummaries, err := ListMaterialStockSummaries(ctx, doer, materialIDs)
	if err != nil {
		return nil, err
	}
	openInquiries, err := odm_model.FindProcessingMaterialInquiries(ctx, materialIDs)
	if err != nil {
		return nil, err
	}
	for _, group := range groups {
		for _, line := range group.lines {
			row := &InquiryBOMRow{
				BOMID: line.ID, VersionID: group.version.ID, VersionLabel: productVersionLabel(group.version),
				StockSummary: stockSummaries[line.MaterialID],
				MaterialID: line.MaterialID, Quantity: line.Quantity, Unit: line.Unit,
			}
			if material := materials[line.MaterialID]; material != nil {
				row.MaterialCode, row.MaterialName = material.MaterialCode, material.MaterialName
				row.InquiryStatus, row.InquiryStatusLabel = material.InquiryStatus, material.InquiryStatusLabel()
				row.CoverID = material.CoverID
			}
			if inquiry := openInquiries[line.MaterialID]; inquiry != nil {
				row.InquiryID, row.InquiryCode = inquiry.ID, inquiry.InquiryCode
			}
			row.Checked = checked[line.ID] || (preselectPending && row.InquiryStatus == odm_model.MaterialInquiryPending)
			options.Rows = append(options.Rows, row)
		}
	}
	if len(options.Rows) == 0 {
		options.EmptyText = "可查看的配置版本中暂无正式 BOM 明细。"
	}
	return options, nil
}

// resolveRequirementInquiryBOMs checks the chosen BOM lines of a new
// requirement: each line must exist, belong to a configuration version of
// the product bound to the lead (or to the lead's legacy version when no
// product is bound), and the version must be readable by the creator.
func resolveRequirementInquiryBOMs(ctx context.Context, doer *user_model.User, lead *odm_model.Lead, ids []int64) ([]*odm_model.BOM, error) {
	clean := make([]int64, 0, len(ids))
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		clean = append(clean, id)
	}
	if len(clean) == 0 {
		return nil, nil
	}
	if len(clean) > requirementBOMMaxLines {
		return nil, fmt.Errorf("每条需求最多选择 %d 条 BOM 明细", requirementBOMMaxLines)
	}
	if lead == nil {
		return nil, fmt.Errorf("选择 BOM 明细前必须确定所属线索")
	}
	if lead.ProductID <= 0 {
		return nil, fmt.Errorf("所属线索尚未绑定产品仓库，不能选择 BOM 明细")
	}
	sort.Slice(clean, func(i, j int) bool { return clean[i] < clean[j] })
	versions := map[int64]*odm_model.ProductVersion{}
	lines := make([]*odm_model.BOM, 0, len(clean))
	for _, id := range clean {
		line, err := odm_model.GetBOMByID(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("BOM 明细 %d 不存在或已被工程变更移除，请刷新页面后重新选择", id)
		}
		version := versions[line.ProductVersionID]
		if version == nil {
			version, err = odm_model.GetProductVersionByID(ctx, line.ProductVersionID)
			if err != nil {
				return nil, fmt.Errorf("BOM 明细 %d 所在的配置版本无效：%w", id, err)
			}
			if version.ProductID != lead.ProductID {
				return nil, fmt.Errorf("BOM 明细 %d 不属于所属线索绑定的产品仓库", id)
			}
			if err := EnsureCanReadProductVersionData(ctx, doer, version.ID); err != nil {
				if IsErrProductNotExist(err) {
					return nil, fmt.Errorf("无权读取 BOM 明细 %d 所在的配置版本", id)
				}
				return nil, err
			}
			versions[version.ID] = version
		}
		lines = append(lines, line)
	}
	return lines, nil
}

// attachRequirementBOMsOnCreate saves the chosen lines inside the requirement
// create transaction, after the lead link and before action items are
// generated, so generation reads them as the requirement.bom source set.
func attachRequirementBOMsOnCreate(ctx context.Context, doer *user_model.User, requirement *odm_model.ProjectRequirement, lines []*odm_model.BOM) error {
	if len(lines) == 0 {
		return nil
	}
	if requirement == nil || requirement.ID <= 0 || doer == nil {
		return fmt.Errorf("工作事项参数无效")
	}
	for _, line := range lines {
		item := &odm_model.RequirementBOM{
			RequirementID: requirement.ID, BomID: line.ID, ProductVersionID: line.ProductVersionID,
			MaterialID: line.MaterialID, Quantity: line.Quantity, Unit: line.Unit, CreatedBy: doer.ID,
		}
		if err := odm_model.InsertRequirementBOM(ctx, item); err != nil {
			return err
		}
	}
	return nil
}

// requirementBOMLineMaterialID returns the material of a chosen BOM line:
// the requirement's snapshot, or the formal BOM line when no snapshot is
// saved.
func requirementBOMLineMaterialID(ctx context.Context, requirementID, bomID int64) (int64, error) {
	row, err := odm_model.GetRequirementBOM(ctx, requirementID, bomID)
	if err != nil {
		return 0, err
	}
	if row != nil && row.MaterialID > 0 {
		return row.MaterialID, nil
	}
	line, err := odm_model.GetBOMByID(ctx, bomID)
	if err != nil {
		return 0, fmt.Errorf("来源 BOM 明细无效：%w", err)
	}
	if line.MaterialID <= 0 {
		return 0, fmt.Errorf("来源 BOM 明细 %d 没有物料", bomID)
	}
	return line.MaterialID, nil
}

// StartTaskMaterialInquiry links an existing processing inquiry or starts one
// for the material fixed by a released inquiry task.
func StartTaskMaterialInquiry(ctx context.Context, doer *user_model.User, taskID int64) (int64, error) {
	if doer == nil || doer.ID <= 0 || taskID <= 0 {
		return 0, fmt.Errorf("询价任务参数无效")
	}
	var inquiryID int64
	err := db.WithTx(ctx, func(tx context.Context) error {
		task := new(odm_model.ProjectTask)
		ok, err := db.GetEngine(tx).ID(taskID).ForUpdate().Get(task)
		if err != nil {
			return err
		}
		if !ok || !task.RequiresMaterialInquiry() || task.RequirementID <= 0 {
			return fmt.Errorf("当前任务没有工作事项确认的询价来源")
		}
		if err := EnsureCanReadProjectTask(tx, doer, task); err != nil {
			return err
		}
		if doer.ID != task.AssigneeID {
			return fmt.Errorf("只有任务处理人可以发起询价")
		}
		if !task.IsApproved || (task.TaskStatus != odm_model.ProjectTaskStatusPending && task.TaskStatus != odm_model.ProjectTaskStatusInProgress) {
			return fmt.Errorf("只有已正式下达且未结束的任务可以发起询价")
		}
		requirement, err := odm_model.GetProjectRequirementByID(tx, task.RequirementID)
		if err != nil {
			return err
		}
		if err := EnsureCanReadRequirement(tx, doer, requirement); err != nil {
			return err
		}
		if requirement.Status == odm_model.RequirementStatusClosed {
			return fmt.Errorf("所属工作事项已关闭，不能发起询价")
		}
		if approved, err := IsRequirementApprovedForRelease(tx, requirement); err != nil {
			return err
		} else if !approved {
			return fmt.Errorf("所属工作事项尚未生效，不能发起询价")
		}
		if err := EnsureBusinessWritable(tx, "project_task", task.ID); err != nil {
			return err
		}
		if task.MaterialInquiryID > 0 {
			inquiryID = task.MaterialInquiryID
			return nil
		}
		materialID := task.SourceID
		if task.SourceObject == FillObjectBOM {
			materialID, err = requirementBOMLineMaterialID(tx, task.RequirementID, task.SourceID)
			if err != nil {
				return err
			}
		}
		inquiryID, err = linkTaskMaterialInquiry(tx, doer, materialID, task.TaskTitle)
		if err != nil {
			return err
		}
		before := *task
		task.MaterialInquiryID = inquiryID
		task.TaskStatus = odm_model.ProjectTaskStatusInProgress
		task.UpdatedAt = time.Now()
		if task.StartedAt.IsZero() {
			task.StartedAt = task.UpdatedAt
		}
		count, err := db.GetEngine(tx).Where("id = ? AND assignee_id = ? AND task_status = ? AND material_inquiry_id = 0",
			task.ID, doer.ID, before.TaskStatus).
			Cols("material_inquiry_id", "task_status", "started_at", "updated_at").Update(task)
		if err != nil {
			return err
		}
		if count == 0 {
			return fmt.Errorf("任务状态已变化，请刷新后再办理")
		}
		return RecordBusinessChange(tx, BusinessChangeRequest{
			BusinessType: "project_task",
			BusinessID:   task.ID,
			Operation:    odm_model.BusinessChangeUpdate,
			Operator:     doer,
			Before:       &before,
			After:        task,
		})
	})
	if err != nil {
		return 0, err
	}
	return inquiryID, nil
}

// linkTaskMaterialInquiry runs under the task transaction and the material
// lock that guards the single processing inquiry for a material.
func linkTaskMaterialInquiry(ctx context.Context, doer *user_model.User, materialID int64, subject string) (int64, error) {
	if doer == nil || doer.ID <= 0 || materialID <= 0 {
		return 0, fmt.Errorf("询价物料参数无效")
	}
	if err := lockInquiryMaterial(ctx, materialID); err != nil {
		return 0, err
	}
	material, err := EnsureMaterialAccess(ctx, doer, materialID)
	if err != nil {
		return 0, err
	}
	if material.Status != "enabled" {
		return 0, fmt.Errorf("物料已停用，不能发起询价")
	}
	open, err := odm_model.FindProcessingMaterialInquiries(ctx, []int64{materialID})
	if err != nil {
		return 0, err
	}
	if inquiry := open[materialID]; inquiry != nil {
		return inquiry.ID, nil
	}
	subject = strings.TrimSpace(subject)
	if subject == "" {
		subject = inquiryMaterialLabel(ctx, materialID) + " 询价"
	}
	if runes := []rune(subject); len(runes) > 255 {
		subject = string(runes[:255])
	}
	inquiry := &odm_model.MaterialInquiry{
		InquiryCode: newInquiryCode(), MaterialID: materialID, Subject: subject,
		Status: odm_model.MaterialInquiryProcessing, CreatedBy: doer.ID,
	}
	if _, err := db.GetEngine(ctx).Insert(inquiry); err != nil {
		return 0, fmt.Errorf("创建物料询价单失败: %w", err)
	}
	if err := setMaterialInquiryStatusFromInquiry(ctx, materialID, odm_model.MaterialInquiryProcessing); err != nil {
		return 0, err
	}
	return inquiry.ID, nil
}

// ensureTaskInquiryCompleted is the completion check of an inquiry task:
// the referenced inquiry must be completed with an effective unit price.
// Both completion paths (with or without completion fields) call it.
func ensureTaskInquiryCompleted(ctx context.Context, task *odm_model.ProjectTask) error {
	if task == nil || !task.RequiresMaterialInquiry() {
		return nil
	}
	if task.MaterialInquiryID <= 0 {
		return fmt.Errorf("请先从本任务发起询价并完成报价")
	}
	inquiry := new(odm_model.MaterialInquiry)
	has, err := db.GetEngine(ctx).ID(task.MaterialInquiryID).Get(inquiry)
	if err != nil {
		return fmt.Errorf("读取关联询价单失败: %w", err)
	}
	if !has {
		return fmt.Errorf("关联的询价单不存在，不能完成任务")
	}
	if inquiry.Status != odm_model.MaterialInquiryCompleted || inquiry.EffectiveQuoteID <= 0 {
		return fmt.Errorf("关联的询价单 %s 尚未完成或未选定有效单价，请在询价单中完成询价后再完成任务", inquiry.InquiryCode)
	}
	return nil
}

func inquiryMaterialLabel(ctx context.Context, id int64) string {
	name, code, err := fillMaterialSourceName(ctx, id)
	if err != nil {
		return fillSourceFallback("", "", id)
	}
	return fillSourceFallback(name, code, id)
}

// TaskSourceBOMLine is one chosen BOM line of a material inquiry task.
type TaskSourceBOMLine struct {
	BOMID           int64
	VersionID       int64
	VersionLabel    string
	VersionReadable bool
	ProductID       int64
	Quantity        string
	Unit            string
	// Removed reports that the formal BOM line no longer exists; version
	// and quantity come from the snapshot saved with the requirement.
	Removed bool
}

// TaskSourceMaterialView is the source of a material inquiry task: the
// material and the task's own BOM line (source bom), or every chosen line of
// the material in the task's requirement (older source material).
type TaskSourceMaterialView struct {
	MaterialID   int64
	MaterialCode string
	MaterialName string
	Lines        []*TaskSourceBOMLine
	// Inquiry is the referenced material inquiry with its effective quote;
	// nil when the task has none or it cannot be read.
	Inquiry *odm_model.MaterialInquiry
}

// GetTaskSourceMaterial returns the source material and BOM lines of a task
// generated from requirement.bom, or nil for other tasks. A task split by
// BOM line (source bom) shows its own line from the requirement's snapshot.
// Version data (label, quantity, unit) is only shown when the doer may read
// the version.
func GetTaskSourceMaterial(ctx context.Context, doer *user_model.User, task *odm_model.ProjectTask) *TaskSourceMaterialView {
	if task == nil || task.SourceID <= 0 {
		return nil
	}
	var rows []*odm_model.RequirementBOM
	materialID := int64(0)
	switch task.SourceObject {
	case FillObjectBOM:
		row, err := odm_model.GetRequirementBOM(ctx, task.RequirementID, task.SourceID)
		if err != nil {
			row = nil
		}
		if row == nil {
			if line, err := odm_model.GetBOMByID(ctx, task.SourceID); err == nil {
				row = &odm_model.RequirementBOM{
					BomID: line.ID, ProductVersionID: line.ProductVersionID, MaterialID: line.MaterialID,
					Quantity: line.Quantity, Unit: line.Unit,
				}
			}
		}
		if row != nil {
			rows = []*odm_model.RequirementBOM{row}
			materialID = row.MaterialID
		}
	case FillObjectMaterial:
		materialID = task.SourceID
		rows, _ = odm_model.ListRequirementBOMsByMaterial(ctx, task.RequirementID, task.SourceID)
	default:
		return nil
	}
	if materialID <= 0 {
		return nil
	}
	view := &TaskSourceMaterialView{MaterialID: materialID, Lines: []*TaskSourceBOMLine{}}
	if material, err := odm_model.GetMaterialByID(ctx, materialID); err == nil {
		view.MaterialCode, view.MaterialName = material.MaterialCode, material.MaterialName
	}
	if task.MaterialInquiryID > 0 {
		if inquiry, err := GetMaterialInquiry(ctx, doer, task.MaterialInquiryID); err == nil {
			view.Inquiry = inquiry
		}
	}
	for _, row := range rows {
		line := &TaskSourceBOMLine{BOMID: row.BomID, VersionID: row.ProductVersionID, Quantity: row.Quantity, Unit: row.Unit}
		if _, err := odm_model.GetBOMByID(ctx, row.BomID); err != nil {
			line.Removed = true
		}
		if line.VersionID > 0 {
			if ok, err := CanReadProductVersionData(ctx, doer, line.VersionID); err == nil && ok {
				if version, err := odm_model.GetProductVersionByID(ctx, line.VersionID); err == nil {
					line.VersionReadable, line.VersionLabel, line.ProductID = true, productVersionLabel(version), version.ProductID
				}
			}
		}
		if !line.VersionReadable {
			line.Quantity, line.Unit = "", ""
		}
		view.Lines = append(view.Lines, line)
	}
	return view
}
