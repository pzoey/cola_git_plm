// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"

	"xorm.io/builder"
)

// T33 ORG-02: DingTalk organization changes that synchronization records
// instead of applying. Transfers and resignations are handled in ORG-06; this
// file only records, lists and confirms main departments.

func orgCandidateKey(ids []int64) string {
	sorted := slices.Clone(ids)
	slices.Sort(sorted)
	sorted = slices.Compact(sorted)
	parts := make([]string, len(sorted))
	for i, id := range sorted {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, ",")
}

func orgCandidateJSON(ids []int64) string {
	sorted := slices.Clone(ids)
	slices.Sort(sorted)
	data, _ := json.Marshal(slices.Compact(sorted))
	return string(data)
}

func orgCandidateIDs(raw string) []int64 {
	var ids []int64
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &ids)
	}
	return ids
}

func employeeUserID(employee *odm_model.OrganizationEmployee) int64 {
	if employee.PLMUserID == nil {
		return 0
	}
	return *employee.PLMUserID
}

// confirmedMainDepartment returns the department an administrator confirmed
// for the same candidate set, or 0. A changed candidate set needs a new
// confirmation.
func confirmedMainDepartment(ctx context.Context, employeeID int64, candidateKey string) (int64, error) {
	row, found, err := db.Get[odm_model.OrgPendingChange](ctx, builder.Eq{
		"employee_id": employeeID, "kind": odm_model.OrgPendingMainDepartment,
		"status": odm_model.OrgPendingConfirmed, "change_key": candidateKey,
	})
	if err != nil || !found {
		return 0, err
	}
	return row.ToDepartmentID, nil
}

// recordOrgPending keeps one row per employee and kind. The same change
// (ChangeKey) is left as it is, so repeated synchronization neither creates
// nor reopens records; a different change replaces the row and reopens it.
func recordOrgPending(ctx context.Context, change *odm_model.OrgPendingChange) error {
	row, found, err := db.Get[odm_model.OrgPendingChange](ctx, builder.Eq{"employee_id": change.EmployeeID, "kind": change.Kind})
	if err != nil {
		return err
	}
	change.Status = odm_model.OrgPendingOpen
	if !found {
		return db.Insert(ctx, change)
	}
	if row.ChangeKey == change.ChangeKey && row.Status != odm_model.OrgPendingObsolete {
		if row.UserID != change.UserID {
			_, err = db.GetEngine(ctx).ID(row.ID).Cols("user_id").Update(&odm_model.OrgPendingChange{UserID: change.UserID})
		}
		return err
	}
	change.ID = row.ID
	_, err = db.GetEngine(ctx).ID(row.ID).Cols("user_id", "from_department_id", "to_department_id", "from_status", "to_status",
		"candidate_department_ids", "change_key", "reason", "status", "sync_batch_id", "resolved_by", "resolved_at").Update(change)
	return err
}

// closeOrgPending marks an open record obsolete when the change no longer exists.
func closeOrgPending(ctx context.Context, employeeID int64, kind string) error {
	_, err := db.GetEngine(ctx).Table(new(odm_model.OrgPendingChange)).
		Where("employee_id = ? AND kind = ? AND status = ?", employeeID, kind, odm_model.OrgPendingOpen).
		Update(map[string]any{"status": odm_model.OrgPendingObsolete})
	return err
}

// OrgPendingView is one row of the 「待处理」 view.
type OrgPendingView struct {
	*odm_model.OrgPendingChange
	PersonName     string
	UserName       string
	KindLabel      string
	FromDepartment string
	ToDepartment   string
	Candidates     []*odm_model.Department
}

func orgPendingKindLabel(kind string) string {
	switch kind {
	case odm_model.OrgPendingMainDepartment:
		return "主部门待确认"
	case odm_model.OrgPendingDepartmentChange:
		return "调动待处理"
	case odm_model.OrgPendingEmploymentChange:
		return "人员状态待处理"
	}
	return kind
}

// CountOrgPendingChanges counts the open records.
func CountOrgPendingChanges(ctx context.Context) (int64, error) {
	return db.GetEngine(ctx).Where("status = ?", odm_model.OrgPendingOpen).Count(new(odm_model.OrgPendingChange))
}

// ListOrgPendingChanges lists the open records, newest first.
func ListOrgPendingChanges(ctx context.Context) ([]*OrgPendingView, error) {
	rows := make([]*odm_model.OrgPendingChange, 0)
	if err := db.GetEngine(ctx).Where("status = ?", odm_model.OrgPendingOpen).Desc("updated_at", "id").Find(&rows); err != nil {
		return nil, err
	}
	employeeIDs, userIDs, departmentIDs := []int64{}, []int64{}, []int64{}
	for _, row := range rows {
		employeeIDs = append(employeeIDs, row.EmployeeID)
		if row.UserID > 0 {
			userIDs = append(userIDs, row.UserID)
		}
		departmentIDs = append(departmentIDs, row.FromDepartmentID, row.ToDepartmentID)
		departmentIDs = append(departmentIDs, orgCandidateIDs(row.CandidateDepartmentIDs)...)
	}
	employees := map[int64]*odm_model.OrganizationEmployee{}
	if len(employeeIDs) > 0 {
		if err := db.GetEngine(ctx).In("id", employeeIDs).Find(&employees); err != nil {
			return nil, err
		}
	}
	users := map[int64]*user_model.User{}
	if len(userIDs) > 0 {
		if err := db.GetEngine(ctx).In("id", userIDs).Find(&users); err != nil {
			return nil, err
		}
	}
	departments := map[int64]*odm_model.Department{}
	if len(departmentIDs) > 0 {
		if err := db.GetEngine(ctx).In("id", departmentIDs).Find(&departments); err != nil {
			return nil, err
		}
	}
	departmentName := func(id int64) string {
		if department := departments[id]; department != nil {
			return department.Name
		}
		return ""
	}
	views := make([]*OrgPendingView, 0, len(rows))
	for _, row := range rows {
		view := &OrgPendingView{OrgPendingChange: row, KindLabel: orgPendingKindLabel(row.Kind),
			FromDepartment: departmentName(row.FromDepartmentID), ToDepartment: departmentName(row.ToDepartmentID)}
		if employee := employees[row.EmployeeID]; employee != nil {
			view.PersonName = employee.Name
		}
		if user := users[row.UserID]; user != nil {
			view.UserName = user.Name
			if view.PersonName == "" {
				view.PersonName = user.DisplayName()
			}
		}
		for _, id := range orgCandidateIDs(row.CandidateDepartmentIDs) {
			if department := departments[id]; department != nil && department.Status == orgActive && !department.Archived {
				view.Candidates = append(view.Candidates, department)
			}
		}
		views = append(views, view)
	}
	return views, nil
}

// ConfirmOrgMainDepartment records the administrator's choice among the
// DingTalk departments of the person. The directory entry takes the
// department; the account follows the ORG-02 rule: it is assigned only when
// it has no department yet, otherwise a transfer record is listed.
func ConfirmOrgMainDepartment(ctx context.Context, doer *user_model.User, pendingID, departmentID int64) error {
	return withOrganizationWrite(ctx, func(ctx context.Context) error {
		row, found, err := db.GetByID[odm_model.OrgPendingChange](ctx, pendingID)
		if err != nil {
			return err
		}
		if !found || row.Kind != odm_model.OrgPendingMainDepartment || row.Status != odm_model.OrgPendingOpen {
			return invalidOrg("待确认记录不存在或已处理")
		}
		if !slices.Contains(orgCandidateIDs(row.CandidateDepartmentIDs), departmentID) {
			return invalidOrg("只能从该人员所在的钉钉部门中选择主部门")
		}
		department, err := GetDepartment(ctx, departmentID)
		if err != nil {
			return err
		}
		if department.Status != orgActive {
			return invalidOrg("停用部门不能作为主部门")
		}
		employee, found, err := db.GetByID[odm_model.OrganizationEmployee](ctx, row.EmployeeID)
		if err != nil {
			return err
		}
		if !found {
			return invalidOrg("钉钉人员不存在")
		}
		now := time.Now()
		row.ToDepartmentID, row.Status, row.ResolvedBy, row.ResolvedAt = departmentID, odm_model.OrgPendingConfirmed, doer.ID, &now
		if _, err := db.GetEngine(ctx).ID(row.ID).Cols("to_department_id", "status", "resolved_by", "resolved_at").Update(row); err != nil {
			return err
		}
		employee.DepartmentID = departmentID
		if _, err := db.GetEngine(ctx).ID(employee.ID).Cols("department_id").Update(employee); err != nil {
			return err
		}
		return projectDingTalkIdentity(ctx, employee)
	})
}

// OrgException is one account of the 「异常清单」 view.
type OrgException struct {
	UserID         int64
	UserName       string
	FullName       string
	DepartmentID   int64
	DepartmentName string
	Reasons        []string
}

// ListOrganizationExceptions lists active accounts whose organization data
// needs attention: no main department, a disabled or missing department, a
// main department waiting for confirmation, or a department without leader.
func ListOrganizationExceptions(ctx context.Context) ([]*OrgException, error) {
	var rows []struct {
		UserID         int64  `xorm:"'user_id'"`
		UserName       string `xorm:"'user_name'"`
		FullName       string `xorm:"'full_name'"`
		DepartmentID   int64  `xorm:"'department_id'"`
		FoundID        int64  `xorm:"'found_id'"`
		DepartmentName string `xorm:"'department_name'"`
		Status         string `xorm:"'department_status'"`
		LeaderUserID   int64  `xorm:"'leader_user_id'"`
	}
	err := db.GetEngine(ctx).Table("user").Alias("u").
		Join("LEFT", []string{"odm_user_org", "o"}, "o.user_id = u.id").
		Join("LEFT", []string{"odm_department", "d"}, "d.id = o.department_id AND d.archived = ?", false).
		Where(builder.Eq{"u.type": user_model.UserTypeIndividual, "u.is_active": true}).
		And(builder.Or(builder.IsNull{"o.employment_status"}, builder.Neq{"o.employment_status": orgResigned})).
		Select("u.id AS user_id, u.name AS user_name, u.full_name, COALESCE(o.department_id, 0) AS department_id, " +
			"COALESCE(d.id, 0) AS found_id, COALESCE(d.name, '') AS department_name, COALESCE(d.status, '') AS department_status, " +
			"COALESCE(d.leader_user_id, 0) AS leader_user_id").
		Asc("u.name").Find(&rows)
	if err != nil {
		return nil, err
	}
	var pendingUsers []int64
	if err := db.GetEngine(ctx).Table(new(odm_model.OrgPendingChange)).
		Where("kind = ? AND status = ? AND user_id > 0", odm_model.OrgPendingMainDepartment, odm_model.OrgPendingOpen).
		Cols("user_id").Find(&pendingUsers); err != nil {
		return nil, err
	}
	items := make([]*OrgException, 0)
	for _, row := range rows {
		item := &OrgException{UserID: row.UserID, UserName: row.UserName, FullName: row.FullName,
			DepartmentID: row.DepartmentID, DepartmentName: row.DepartmentName}
		switch {
		case row.DepartmentID == 0:
			item.Reasons = append(item.Reasons, "没有主部门")
		case row.FoundID == 0:
			item.Reasons = append(item.Reasons, "主部门不存在或已删除")
		case row.Status != orgActive:
			item.Reasons = append(item.Reasons, "主部门已停用")
		case row.LeaderUserID == 0:
			item.Reasons = append(item.Reasons, "主部门没有负责人")
		}
		if slices.Contains(pendingUsers, row.UserID) {
			item.Reasons = append(item.Reasons, "主部门待确认")
		}
		if len(item.Reasons) > 0 {
			items = append(items, item)
		}
	}
	return items, nil
}

// OrgLeaderChange is a DingTalk department leader change that synchronization
// did not apply because the current leader is still employed in PLM. It is
// computed on every request, so it disappears once the two sides agree.
type OrgLeaderChange struct {
	DepartmentID     int64
	DepartmentName   string
	CurrentLeaderID  int64
	CurrentLeader    string
	DingTalkLeaderID int64
	DingTalkLeader   string
	Reason           string
	// Confirmable: DingTalk named another leader while the current one stays
	// employed. A DingTalk resignation is not confirmable here; the
	// resignation handover moves the role.
	Confirmable bool
}

// ListOrgLeaderChanges lists DingTalk departments whose PLM leader differs
// from DingTalk because the PLM leader is kept (T33 D8).
func ListOrgLeaderChanges(ctx context.Context) ([]*OrgLeaderChange, error) {
	var departments []*odm_model.Department
	if err := db.GetEngine(ctx).Where("source_type = ? AND archived = ? AND leader_user_id > 0", "dingtalk", false).
		Asc("sort_order", "id").Find(&departments); err != nil {
		return nil, err
	}
	items := make([]*OrgLeaderChange, 0)
	for _, department := range departments {
		candidate, err := dingTalkLeaderCandidate(ctx, department)
		if err != nil {
			return nil, err
		}
		if candidate == department.LeaderUserID {
			continue
		}
		employee, found, err := db.Get[odm_model.OrganizationEmployee](ctx, builder.Eq{"source_type": "dingtalk", "plm_user_id": department.LeaderUserID})
		if err != nil {
			return nil, err
		}
		item := &OrgLeaderChange{DepartmentID: department.ID, DepartmentName: department.Name,
			CurrentLeaderID: department.LeaderUserID, DingTalkLeaderID: candidate}
		switch {
		case found && employee.EmploymentStatus == orgResigned:
			item.Reason = "钉钉标记原负责人离职，办理离职交接后转交"
		case candidate > 0:
			item.Reason, item.Confirmable = "钉钉更换了部门负责人", true
		default:
			// No DingTalk leader and the current one is not leaving: nothing to do.
			continue
		}
		items = append(items, item)
	}
	ids := make([]int64, 0, len(items)*2)
	for _, item := range items {
		ids = append(ids, item.CurrentLeaderID, item.DingTalkLeaderID)
	}
	users := map[int64]*user_model.User{}
	if len(ids) > 0 {
		if err := db.GetEngine(ctx).In("id", ids).Find(&users); err != nil {
			return nil, err
		}
	}
	for _, item := range items {
		if user := users[item.CurrentLeaderID]; user != nil {
			item.CurrentLeader = user.DisplayName()
		}
		if user := users[item.DingTalkLeaderID]; user != nil {
			item.DingTalkLeader = user.DisplayName()
		}
	}
	return items, nil
}

// ConfirmOrgLeaderChange applies the DingTalk leader of one department after
// an administrator confirmed it. Only a confirmable change (another DingTalk
// leader, current leader still employed) is accepted.
func ConfirmOrgLeaderChange(ctx context.Context, departmentID int64) error {
	return withOrganizationWrite(ctx, func(ctx context.Context) error {
		items, err := ListOrgLeaderChanges(ctx)
		if err != nil {
			return err
		}
		for _, item := range items {
			if item.DepartmentID != departmentID {
				continue
			}
			if !item.Confirmable {
				return invalidOrg("原负责人在钉钉已离职，请办理离职交接转交负责人")
			}
			_, err := db.GetEngine(ctx).Table(new(odm_model.Department)).ID(departmentID).Update(map[string]any{"leader_user_id": item.DingTalkLeaderID})
			return err
		}
		return invalidOrg("该部门没有待确认的负责人变动")
	})
}
