// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
)

// Snapshot builders of the remaining approval objects (APR-01). Each builder
// starts from the registered columns and adds what the approver must read
// besides the row: long text columns outside the registry, extension fields,
// sub tables and the attachment list.

func buildLeadApprovalSnapshot(ctx context.Context, businessID int64) (*ApprovalSnapshot, error) {
	snapshot, row, err := snapshotGenericDocument(ctx, "lead", businessID, "name", "lead_code")
	if err != nil {
		return nil, err
	}
	snapshot.addSection(&ApprovalSnapshotSection{Title: "需求要点", Fields: snapshotExtraTextFields("lead", row, [][2]string{
		{"sales_expectation", "销售预期说明"}, {"delivery_requirement", "交期要求"}, {"brand_position_note", "品牌定位说明"},
		{"efficacy", "功效"}, {"ingredient_preference", "成分偏好"}, {"packaging", "包材要求"},
	})})
	attachments, _, err := odm_model.ListLeadAttachments(ctx, businessID, 1, approvalSnapshotTableLimit)
	if err != nil {
		return nil, err
	}
	for _, file := range attachments {
		snapshot.Attachments = append(snapshot.Attachments, &ApprovalSnapshotAttachment{ID: file.ID, UUID: file.UUID, Name: file.Name, Size: file.Size, Source: "lead"})
	}
	return snapshot, nil
}

func buildProjectApprovalSnapshot(ctx context.Context, businessID int64) (*ApprovalSnapshot, error) {
	snapshot, row, err := snapshotGenericDocument(ctx, "project", businessID, "project_name", "project_code")
	if err != nil {
		return nil, err
	}
	snapshot.addSection(&ApprovalSnapshotSection{Title: "机会点说明", Fields: snapshotExtraTextFields("project", row, [][2]string{
		{"description", "机会点描述"}, {"customer_pain_points", "客户痛点"}, {"cooperation_background", "合作背景"},
	})})
	project, err := odm_model.GetProjectByID(ctx, businessID)
	if err != nil {
		return nil, err
	}
	// The team under review is frozen here; the detail page no longer reads
	// today's team for a historical approval.
	people, err := ListProjectTeamPeople(ctx, project, false)
	if err != nil {
		return nil, err
	}
	rows := make([][]string, 0, len(people))
	for _, person := range people {
		role := "成员"
		if person.IsOwner {
			role = "负责人"
		}
		state := "可用"
		if !person.Available {
			state = "不可用"
		}
		rows = append(rows, []string{person.Name, person.Login, role, state})
	}
	if len(rows) > 0 {
		snapshot.addSection(snapshotTable("机会点团队", []string{"姓名", "账号", "角色", "状态"}, rows))
	}
	attachments, err := odm_model.ListProjectAttachments(ctx, businessID)
	if err != nil {
		return nil, err
	}
	for _, file := range attachments {
		snapshot.Attachments = append(snapshot.Attachments, &ApprovalSnapshotAttachment{ID: file.ID, UUID: file.UUID, Name: file.Name, Size: file.Size, Source: "project"})
	}
	return snapshot, nil
}

func buildSupplierApprovalSnapshot(ctx context.Context, businessID int64) (*ApprovalSnapshot, error) {
	snapshot, _, err := snapshotGenericDocument(ctx, "supplier", businessID, "supplier_name", "supplier_code")
	return snapshot, err
}

func buildBrandApprovalSnapshot(ctx context.Context, businessID int64) (*ApprovalSnapshot, error) {
	snapshot, _, err := snapshotGenericDocument(ctx, "brand", businessID, "brand_name", "")
	return snapshot, err
}

func buildMaterialApprovalSnapshot(ctx context.Context, businessID int64) (*ApprovalSnapshot, error) {
	snapshot, _, err := snapshotGenericDocument(ctx, "material", businessID, "material_name", "material_code")
	if err != nil {
		return nil, err
	}
	material, err := odm_model.GetMaterialByID(ctx, businessID)
	if err != nil {
		return nil, err
	}
	snapshot.addSection(snapshotCatalogExt(MaterialExtForDisplay(ctx, material)))
	files := make([]*odm_model.MaterialAttachment, 0, 8)
	if err := db.GetEngine(ctx).
		Where("material_id = ? AND inquiry_id = 0 AND quote_id = 0", businessID).
		OrderBy("id ASC").
		Limit(approvalSnapshotTableLimit).
		Find(&files); err != nil {
		return nil, fmt.Errorf("读取物料附件失败: %w", err)
	}
	for _, file := range files {
		snapshot.Attachments = append(snapshot.Attachments, &ApprovalSnapshotAttachment{ID: file.ID, UUID: file.UUID, Name: file.Name, Size: file.Size, Source: "material"})
	}
	return snapshot, nil
}

func buildProjectTaskApprovalSnapshot(ctx context.Context, businessID int64) (*ApprovalSnapshot, error) {
	snapshot, row, err := snapshotGenericDocument(ctx, "project_task", businessID, "task_title", "task_code")
	if err != nil {
		return nil, err
	}
	snapshot.addSection(&ApprovalSnapshotSection{Title: "任务说明", Fields: snapshotExtraTextFields("project_task", row, [][2]string{
		{"description", "任务描述"}, {"work_goal", "工作目标"}, {"acceptance_criteria", "完成标准"},
	})})
	task := new(odm_model.ProjectTask)
	has, err := db.GetEngine(ctx).ID(businessID).Get(task)
	if err != nil {
		return nil, fmt.Errorf("读取任务失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("任务不存在")
	}
	snapshot.addSection(snapshotRequirementExt(TaskExtForDisplay(ctx, task)))
	return snapshot, nil
}
