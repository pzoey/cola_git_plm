// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"

	"xorm.io/builder"
)

// Unified ownership transfer (T33 ORG-06). One person's records are moved to
// one receiver per ownership category, inside the caller's transaction. The
// categories follow the ORG-03 ownership declarations:
//
//   - moved: customer owner and team, lead owner, opportunity owner and team,
//     work item owner, open task assignee, material inquiry creator
//     (created_by), open personal engineering workspace (owner_user_id),
//     department leader, direct reports and material category owner;
//   - not moved: products, product versions, BOM and releases (owned through
//     the opportunity owner), brands (through the customer), mail (the
//     mailbox belongs to the account owner), base data (material, supplier).
//
// Concurrency: every move is a conditional update that still names the old
// owner (WHERE id IN (...) AND column = old). When the number of rows changed
// differs from the number of rows listed in the same transaction, or from the
// number the administrator saw in the preview, the whole transaction is
// rolled back, so nothing is half moved and no record is left without an
// owner. The caller records the failure and the administrator retries.

const (
	// HandoverModeFollow keeps the records with the person (调动: 随人走).
	HandoverModeFollow = "follow"
	// HandoverModeStay hands the records to the receiver (调动: 留原组织).
	HandoverModeStay = "stay"

	// handoverPreviewRows caps the rows listed per category in the preview.
	handoverPreviewRows = 20
)

// HandoverRow is one record listed in the preview.
type HandoverRow struct {
	ID    int64  `xorm:"id" json:"id"`
	Code  string `xorm:"code" json:"code"`
	Title string `xorm:"title" json:"title"`
}

// HandoverCategory is one ownership category of the preview.
type HandoverCategory struct {
	Code  string
	Label string
	Hint  string
	Count int64
	// Rows lists the first handoverPreviewRows records.
	Rows []*HandoverRow
	// ForceStay: in a transfer the category always goes to the receiver.
	ForceStay bool
}

// More reports whether the preview shows only part of the records.
func (c *HandoverCategory) More() int64 {
	if extra := c.Count - int64(len(c.Rows)); extra > 0 {
		return extra
	}
	return 0
}

// ownershipTransfer is one execution inside the caller's transaction.
type ownershipTransfer struct {
	FromID   int64
	To       *user_model.User
	Leaving  *odm_model.UserOrg
	Moved    map[string]int64
	Tasks    []*offboardingTaskChange
	Projects map[int64]bool
}

type ownershipCategory struct {
	Code      string
	Label     string
	Hint      string
	ForceStay bool
	ids       func(ctx context.Context, userID int64) ([]int64, error)
	rows      func(ctx context.Context, userID int64, limit int) ([]*HandoverRow, error)
	move      func(ctx context.Context, op *ownershipTransfer, ids []int64) error
}

// errOwnershipChanged rolls the handover back when a record changed owner
// between listing and moving it.
func errOwnershipChanged(label string) error {
	return invalidOrg(fmt.Sprintf("「%s」在办理过程中被其他操作修改，本次交接已整体回滚，请刷新预览后重试", label))
}

func ownedCond(column string, userID int64, extra []builder.Cond) builder.Cond {
	cond := builder.Cond(builder.Eq{column: userID})
	for _, c := range extra {
		cond = cond.And(c)
	}
	return cond
}

// ownedIDs lists the ids of table whose column names the user.
func ownedIDs(table, column string, extra ...builder.Cond) func(context.Context, int64) ([]int64, error) {
	return func(ctx context.Context, userID int64) ([]int64, error) {
		ids := make([]int64, 0, 8)
		err := db.GetEngine(ctx).Table(table).Where(ownedCond(column, userID, extra)).Asc("id").Cols("id").Find(&ids)
		return ids, err
	}
}

// ownedRows lists the first rows of table whose column names the user.
func ownedRows(table, column, codeColumn, titleColumn string, extra ...builder.Cond) func(context.Context, int64, int) ([]*HandoverRow, error) {
	return func(ctx context.Context, userID int64, limit int) ([]*HandoverRow, error) {
		rows := make([]*HandoverRow, 0, limit)
		err := db.GetEngine(ctx).Table(table).Select(fmt.Sprintf("id, %s AS code, %s AS title", codeColumn, titleColumn)).
			Where(ownedCond(column, userID, extra)).Asc("id").Limit(limit).Find(&rows)
		return rows, err
	}
}

// moveColumn is the conditional update of a plain owner column.
func moveColumn(table, column, label string) func(context.Context, *ownershipTransfer, []int64) error {
	return func(ctx context.Context, op *ownershipTransfer, ids []int64) error {
		affected, err := db.GetEngine(ctx).Table(table).In("id", ids).And(builder.Eq{column: op.FromID}).
			Update(map[string]any{column: op.To.ID})
		if err != nil {
			return err
		}
		if affected != int64(len(ids)) {
			return errOwnershipChanged(label)
		}
		return nil
	}
}

func ownershipCategories() []ownershipCategory {
	openWorkspace := builder.In("status", ODMWorkspaceStatusOpen, ODMWorkspaceStatusRecoveryRequired)
	openTask := builder.In("task_status", openTaskStatuses)
	// Memberships of the person's own opportunities are moved with the owner.
	notOwnProject := func(userID int64) builder.Cond {
		return builder.NotIn("project_team_id", builder.Select("odm_project_team.id").From("odm_project_team").
			Join("INNER", "odm_project", "odm_project.id = odm_project_team.project_id").
			Where(builder.Eq{"odm_project.owner_id": userID}))
	}
	return []ownershipCategory{
		{
			Code: "customer_owner", Label: "客户负责人",
			ids:  ownedIDs("odm_customer", "owner_id"),
			rows: ownedRows("odm_customer", "owner_id", "customer_code", "customer_name"),
			move: moveColumn("odm_customer", "owner_id", "客户负责人"),
		},
		{
			Code: "customer_team", Label: "客户团队成员", Hint: "接收人已在团队中的只保留一条",
			ids:  ownedIDs("odm_customer_team_member", "user_id"),
			rows: customerTeamRows,
			move: moveCustomerTeam,
		},
		{
			Code: "lead_owner", Label: "线索负责人",
			ids:  ownedIDs("odm_lead", "owner_id"),
			rows: ownedRows("odm_lead", "owner_id", "lead_code", "name"),
			move: moveColumn("odm_lead", "owner_id", "线索负责人"),
		},
		{
			Code: "project_owner", Label: "机会点负责人", Hint: "接收人成为团队负责人，原负责人退出团队；关联产品随机会点负责人归属，不单独转移",
			ids:  ownedIDs("odm_project", "owner_id"),
			rows: ownedRows("odm_project", "owner_id", "project_code", "project_name"),
			move: moveProjectOwner,
		},
		{
			Code: "project_team", Label: "机会点团队成员", Hint: "不含本人负责的机会点；接收人已在团队中的只保留一条，负责人角色随之转移",
			ids: func(ctx context.Context, userID int64) ([]int64, error) {
				return ownedIDs("odm_project_team_member", "user_id", notOwnProject(userID))(ctx, userID)
			},
			rows: func(ctx context.Context, userID int64, limit int) ([]*HandoverRow, error) {
				return projectTeamRows(ctx, userID, limit, notOwnProject(userID))
			},
			move: moveProjectTeam,
		},
		{
			Code: "work_item_owner", Label: "工作事项负责人",
			ids:  ownedIDs("odm_work_item", "owner_id"),
			rows: ownedRows("odm_work_item", "owner_id", "requirement_code", "title"),
			move: moveColumn("odm_work_item", "owner_id", "工作事项负责人"),
		},
		{
			Code: "task_assignee", Label: "未完成工作任务处理人", Hint: "已下达的任务通知接收人",
			ids:  ownedIDs("odm_project_task", "assignee_id", openTask),
			rows: ownedRows("odm_project_task", "assignee_id", "task_code", "task_title", openTask),
			move: moveProjectTasks,
		},
		{
			Code: "inquiry_creator", Label: "物料询价（创建人）",
			ids:  ownedIDs("odm_material_inquiry", "created_by"),
			rows: ownedRows("odm_material_inquiry", "created_by", "inquiry_code", "subject"),
			move: moveColumn("odm_material_inquiry", "created_by", "物料询价（创建人）"),
		},
		{
			Code: "workspace_owner", Label: "未提交的工程工作区", Hint: "进行中或待恢复的工作区，提交中的不转移",
			ids:  ownedIDs("odm_commit_workspace", "owner_user_id", openWorkspace),
			rows: ownedRows("odm_commit_workspace", "owner_user_id", "branch_name", "task_title", openWorkspace),
			move: moveColumn("odm_commit_workspace", "owner_user_id", "未提交的工程工作区"),
		},
		{
			Code: "department_leader", Label: "部门负责人", Hint: "调动时负责人身份留在原部门，固定交给接收人", ForceStay: true,
			ids:  ownedIDs("odm_department", "leader_user_id"),
			rows: ownedRows("odm_department", "leader_user_id", "code", "name"),
			move: moveColumn("odm_department", "leader_user_id", "部门负责人"),
		},
		{
			Code: "direct_report", Label: "直属下属", Hint: "直属上级改为接收人；接收人本人改为汇报给原上级",
			ids:  ownedIDs("odm_user_org", "supervisor_user_id"),
			rows: directReportRows,
			move: moveDirectReports,
		},
		{
			Code: "category_material_owner", Label: "物料分类负责人",
			ids:  ownedIDs("odm_category", "material_owner_id"),
			rows: ownedRows("odm_category", "material_owner_id", "code", "name"),
			move: moveColumn("odm_category", "material_owner_id", "物料分类负责人"),
		},
	}
}

func customerTeamRows(ctx context.Context, userID int64, limit int) ([]*HandoverRow, error) {
	rows := make([]*HandoverRow, 0, limit)
	err := db.GetEngine(ctx).Table("odm_customer_team_member").
		Join("INNER", "odm_customer", "odm_customer.id = odm_customer_team_member.customer_id").
		Select("odm_customer_team_member.id AS id, odm_customer.customer_code AS code, odm_customer.customer_name AS title").
		Where("odm_customer_team_member.user_id = ?", userID).Asc("odm_customer_team_member.id").Limit(limit).Find(&rows)
	return rows, err
}

func projectTeamRows(ctx context.Context, userID int64, limit int, extra builder.Cond) ([]*HandoverRow, error) {
	rows := make([]*HandoverRow, 0, limit)
	err := db.GetEngine(ctx).Table("odm_project_team_member").
		Join("INNER", "odm_project_team", "odm_project_team.id = odm_project_team_member.project_team_id").
		Join("INNER", "odm_project", "odm_project.id = odm_project_team.project_id").
		Select("odm_project_team_member.id AS id, odm_project.project_code AS code, odm_project.project_name AS title").
		Where(builder.Eq{"odm_project_team_member.user_id": userID}.And(extra)).
		Asc("odm_project_team_member.id").Limit(limit).Find(&rows)
	return rows, err
}

func directReportRows(ctx context.Context, userID int64, limit int) ([]*HandoverRow, error) {
	rows := make([]*HandoverRow, 0, limit)
	err := db.GetEngine(ctx).Table("odm_user_org").
		Join("INNER", "`user`", "`user`.id = odm_user_org.user_id").
		Select("odm_user_org.id AS id, `user`.name AS code, `user`.full_name AS title").
		Where("odm_user_org.supervisor_user_id = ?", userID).Asc("odm_user_org.id").Limit(limit).Find(&rows)
	return rows, err
}

func moveCustomerTeam(ctx context.Context, op *ownershipTransfer, ids []int64) error {
	e := db.GetEngine(ctx)
	rows := make([]*odm_model.CustomerTeamMember, 0, len(ids))
	if err := e.In("id", ids).Find(&rows); err != nil {
		return err
	}
	if len(rows) != len(ids) {
		return errOwnershipChanged("客户团队成员")
	}
	for _, row := range rows {
		exists, err := odm_model.HasCustomerTeamMember(ctx, row.CustomerID, op.To.ID)
		if err != nil {
			return err
		}
		var affected int64
		if exists {
			affected, err = e.Where("id = ? AND user_id = ?", row.ID, op.FromID).Delete(new(odm_model.CustomerTeamMember))
		} else {
			affected, err = e.Table(new(odm_model.CustomerTeamMember)).Where("id = ? AND user_id = ?", row.ID, op.FromID).
				Update(map[string]any{"user_id": op.To.ID})
		}
		if err != nil {
			return err
		}
		if affected != 1 {
			return errOwnershipChanged("客户团队成员")
		}
	}
	return nil
}

// moveProjectOwner hands each opportunity over and makes the receiver the
// team leader; the old owner leaves the team (syncProjectTeamOwner).
func moveProjectOwner(ctx context.Context, op *ownershipTransfer, ids []int64) error {
	e := db.GetEngine(ctx)
	for _, id := range ids {
		affected, err := e.Table(new(odm_model.Project)).Where("id = ? AND owner_id = ?", id, op.FromID).
			Update(map[string]any{"owner_id": op.To.ID})
		if err != nil {
			return err
		}
		if affected != 1 {
			return errOwnershipChanged("机会点负责人")
		}
		if _, err := e.Table(new(odm_model.ProjectTeam)).Where("project_id = ? AND team_leader_id = ?", id, op.FromID).
			Update(map[string]any{"team_leader_id": op.To.ID}); err != nil {
			return err
		}
		if err := syncProjectTeamOwner(ctx, id, op.FromID, op.To.ID, false); err != nil {
			return err
		}
		op.Projects[id] = true
	}
	return nil
}

// moveProjectTeam replaces the person in the other opportunity teams; the
// receiver already in the team keeps one row and takes the leader role.
func moveProjectTeam(ctx context.Context, op *ownershipTransfer, ids []int64) error {
	e := db.GetEngine(ctx)
	rows := make([]*odm_model.ProjectTeamMember, 0, len(ids))
	if err := e.In("id", ids).Find(&rows); err != nil {
		return err
	}
	if len(rows) != len(ids) {
		return errOwnershipChanged("机会点团队成员")
	}
	for _, row := range rows {
		team := new(odm_model.ProjectTeam)
		if found, err := e.ID(row.ProjectTeamID).Get(team); err != nil {
			return err
		} else if found {
			op.Projects[team.ProjectID] = true
		}
		existing := new(odm_model.ProjectTeamMember)
		has, err := e.Where("project_team_id = ? AND user_id = ?", row.ProjectTeamID, op.To.ID).Get(existing)
		if err != nil {
			return err
		}
		var affected int64
		if has {
			if row.TeamRole == projectTeamRoleLeader && existing.TeamRole != projectTeamRoleLeader {
				if _, err := e.ID(existing.ID).Cols("team_role").Update(&odm_model.ProjectTeamMember{TeamRole: projectTeamRoleLeader}); err != nil {
					return err
				}
			}
			affected, err = e.Where("id = ? AND user_id = ?", row.ID, op.FromID).Delete(new(odm_model.ProjectTeamMember))
		} else {
			affected, err = e.Table(new(odm_model.ProjectTeamMember)).Where("id = ? AND user_id = ?", row.ID, op.FromID).
				Update(map[string]any{"user_id": op.To.ID})
		}
		if err != nil {
			return err
		}
		if affected != 1 {
			return errOwnershipChanged("机会点团队成员")
		}
	}
	return nil
}

// moveProjectTasks reassigns the open tasks; notices are sent after commit.
func moveProjectTasks(ctx context.Context, op *ownershipTransfer, ids []int64) error {
	e := db.GetEngine(ctx)
	tasks := make([]*odm_model.ProjectTask, 0, len(ids))
	if err := e.In("id", ids).Find(&tasks); err != nil {
		return err
	}
	if len(tasks) != len(ids) {
		return errOwnershipChanged("未完成工作任务处理人")
	}
	for _, task := range tasks {
		if err := requireHandoverTaskReceiver(ctx, task, op.To); err != nil {
			return err
		}
		change := &offboardingTaskChange{Task: task, PreviousID: task.AssigneeID, PreviousStatus: task.TaskStatus}
		affected, err := updateProjectTaskAssignee(ctx, task, op.To.ID, op.FromID)
		if err != nil {
			return err
		}
		if affected != 1 {
			return errOwnershipChanged("未完成工作任务处理人")
		}
		op.Tasks = append(op.Tasks, change)
	}
	return nil
}

// requireHandoverTaskReceiver is the unified receiver check of a handed over
// task (T33 ORG-07): the receiver is already checked as employed and able to
// sign in (RequireActiveStaff); a task of an opportunity also keeps the T25
// rule that its assignee is a member of the effective opportunity team. The
// team categories run before the tasks, so memberships handed over in the
// same handover count.
func requireHandoverTaskReceiver(ctx context.Context, task *odm_model.ProjectTask, receiver *user_model.User) error {
	if task.ProjectID <= 0 {
		return nil
	}
	member, err := isProjectTeamMember(ctx, receiver, task.ProjectID)
	if err != nil {
		return err
	}
	if !member {
		return invalidOrg(fmt.Sprintf("任务「%s」属于机会点，接收人不是该机会点已生效团队的成员（T25），请把机会点团队一并转交或先将接收人加入团队", task.TaskTitle))
	}
	return nil
}

// moveDirectReports points the direct reports at the receiver; the receiver,
// if one of them, reports to the person's own supervisor instead.
func moveDirectReports(ctx context.Context, op *ownershipTransfer, ids []int64) error {
	reports := make([]*odm_model.UserOrg, 0, len(ids))
	if err := db.GetEngine(ctx).In("id", ids).Find(&reports); err != nil {
		return err
	}
	if len(reports) != len(ids) {
		return errOwnershipChanged("直属下属")
	}
	for _, report := range reports {
		if report.SupervisorUserID != op.FromID {
			return errOwnershipChanged("直属下属")
		}
		next := op.To.ID
		if report.UserID == op.To.ID {
			next = op.Leaving.SupervisorUserID
			if next == op.To.ID || next > 0 && requireOrgCandidate(ctx, next) != nil {
				next = 0
			}
		}
		if err := savePersonOrganization(ctx, report.UserID, OrganizationPersonInput{SupervisorUserID: &next}); err != nil {
			return err
		}
	}
	return nil
}

// previewOwnership lists every category with its count and first rows.
func previewOwnership(ctx context.Context, userID int64) ([]*HandoverCategory, error) {
	defs := ownershipCategories()
	categories := make([]*HandoverCategory, 0, len(defs))
	for _, def := range defs {
		ids, err := def.ids(ctx, userID)
		if err != nil {
			return nil, err
		}
		category := &HandoverCategory{Code: def.Code, Label: def.Label, Hint: def.Hint, Count: int64(len(ids)), ForceStay: def.ForceStay}
		if len(ids) > 0 {
			if category.Rows, err = def.rows(ctx, userID, handoverPreviewRows); err != nil {
				return nil, err
			}
		}
		categories = append(categories, category)
	}
	return categories, nil
}

// runOwnershipTransfer moves every category whose mode is stay. expected,
// when given, holds the counts of the preview: a different count rejects the
// handover before anything is written.
func runOwnershipTransfer(ctx context.Context, op *ownershipTransfer, modes map[string]string, expected map[string]int64) error {
	for _, def := range ownershipCategories() {
		if modes[def.Code] != HandoverModeStay {
			continue
		}
		ids, err := def.ids(ctx, op.FromID)
		if err != nil {
			return err
		}
		if want, ok := expected[def.Code]; ok && want != int64(len(ids)) {
			return invalidOrg(fmt.Sprintf("「%s」在预览后有变化（预览 %d 条，当前 %d 条），请刷新预览后重试", def.Label, want, len(ids)))
		}
		if len(ids) == 0 {
			continue
		}
		if op.To == nil {
			return invalidOrg(fmt.Sprintf("「%s」需要转交，请选择接收人", def.Label))
		}
		if err := def.move(ctx, op, ids); err != nil {
			return err
		}
		op.Moved[def.Code] = int64(len(ids))
	}
	return nil
}
