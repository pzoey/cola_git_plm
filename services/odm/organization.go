// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	audit_model "gitea.dev/models/audit"
	"gitea.dev/models/auth"
	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/auth/password"
	"gitea.dev/modules/optional"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/util"
	"gitea.dev/services/audit"
	user_service "gitea.dev/services/user"

	"xorm.io/builder"
)

const (
	orgActive = "active"
	orgDisabled = "disabled"
	orgResigned = "resigned"
)

func invalidOrg(message string) error {
	return fmt.Errorf("%s: %w", message, util.ErrInvalidArgument)
}

// Serialize graph modifications on the existing system organization row.
// The no-op update takes a database write lock before any tree or reporting reads.
func withOrganizationWrite(ctx context.Context, change func(context.Context) error) error {
	org, err := GetSystemOrg(ctx)
	if err != nil {
		return err
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		_, err := db.GetEngine(ctx).Table("user").Where("id = ? AND type = ?", org.ID, user_model.UserTypeOrganization).
			NoAutoTime().Update(map[string]any{"type": user_model.UserTypeOrganization})
		if err != nil {
			return err
		}
		return change(ctx)
	})
}

type DepartmentInfo struct {
	*odm_model.Department
	LeaderName string `json:"leader_name"`
	MemberCount int64 `json:"member_count"`
	Children []*DepartmentInfo `json:"children"`
}

func departmentRows(ctx context.Context) ([]*odm_model.Department, error) {
	var rows []*odm_model.Department
	err := db.GetEngine(ctx).Where("archived = ?", false).Asc("sort_order", "id").Find(&rows)
	return rows, err
}

func DepartmentTree(ctx context.Context) ([]*DepartmentInfo, error) {
	rows, err := departmentRows(ctx)
	if err != nil {
		return nil, err
	}
	var counts []struct {
		DepartmentID int64
		MemberCount int64
	}
	err = db.GetEngine(ctx).Table("odm_user_org").Alias("o").
		Join("INNER", []string{"user", "u"}, "u.id = o.user_id").
		Where("u.type = ? AND o.department_id > 0", user_model.UserTypeIndividual).
		Select("o.department_id, COUNT(*) AS member_count").GroupBy("o.department_id").Find(&counts)
	if err != nil {
		return nil, err
	}
	countByDepartment := make(map[int64]int64, len(counts))
	for _, count := range counts {
		countByDepartment[count.DepartmentID] = count.MemberCount
	}
	var secondaryCounts []struct {
		DepartmentID int64
		MemberCount int64
	}
	if err := db.GetEngine(ctx).Table("odm_department_member").Alias("m").
		Join("INNER", []string{"odm_org_employee", "e"}, "e.id = m.employee_id").
		Join("INNER", []string{"user", "u"}, "u.id = e.plm_user_id").
		Join("LEFT", []string{"odm_user_org", "o"}, "o.user_id = u.id").
		Where("u.type = ? AND (o.department_id IS NULL OR o.department_id <> m.department_id) AND (o.user_id IS NULL OR o.department_override = ?)", user_model.UserTypeIndividual, false).
		Select("m.department_id, COUNT(*) AS member_count").
		GroupBy("m.department_id").Find(&secondaryCounts); err != nil {
		return nil, err
	}
	for _, count := range secondaryCounts {
		countByDepartment[count.DepartmentID] += count.MemberCount
	}
	nodes := make(map[int64]*DepartmentInfo, len(rows))
	leaderIDs := make([]int64, 0)
	for _, row := range rows {
		nodes[row.ID] = &DepartmentInfo{Department: row, MemberCount: countByDepartment[row.ID], Children: []*DepartmentInfo{}}
		if row.LeaderUserID > 0 {
			leaderIDs = append(leaderIDs, row.LeaderUserID)
		}
	}
	leaders := make(map[int64]string)
	if len(leaderIDs) > 0 {
		users, err := user_model.GetUserByIDs(ctx, leaderIDs)
		if err != nil {
			return nil, err
		}
		for _, user := range users {
			leaders[user.ID] = user.GetDisplayName()
		}
	}
	roots := make([]*DepartmentInfo, 0)
	for _, row := range rows {
		node := nodes[row.ID]
		node.LeaderName = leaders[row.LeaderUserID]
		if parent := nodes[row.ParentID]; parent != nil {
			parent.Children = append(parent.Children, node)
		} else {
			roots = append(roots, node)
		}
	}
	return roots, nil
}

func GetDepartmentInfo(ctx context.Context, id int64) (*DepartmentInfo, error) {
	department, err := GetDepartment(ctx, id)
	if err != nil {
		return nil, err
	}
	count, err := organizationPeopleQuery(ctx, builder.Eq{
		"u.type": user_model.UserTypeIndividual,
	}.And(organizationDepartmentCondition([]int64{id}))).Count()
	if err != nil {
		return nil, err
	}
	info := &DepartmentInfo{Department: department, MemberCount: count, Children: []*DepartmentInfo{}}
	if department.LeaderUserID > 0 {
		user, err := user_model.GetUserByID(ctx, department.LeaderUserID)
		if err != nil && !user_model.IsErrUserNotExist(err) {
			return nil, err
		}
		if user != nil {
			info.LeaderName = user.GetDisplayName()
		}
	}
	return info, nil
}

func GetDepartment(ctx context.Context, id int64) (*odm_model.Department, error) {
	row, exists, err := db.GetByID[odm_model.Department](ctx, id)
	if err != nil {
		return nil, err
	}
	if !exists || row.Archived {
		return nil, fmt.Errorf("部门不存在: %w", util.ErrNotExist)
	}
	return row, nil
}

func DepartmentIDs(ctx context.Context, id int64, descendants bool) ([]int64, error) {
	if _, err := GetDepartment(ctx, id); err != nil {
		return nil, err
	}
	ids := []int64{id}
	if !descendants {
		return ids, nil
	}
	rows, err := departmentRows(ctx)
	if err != nil {
		return nil, err
	}
	children := make(map[int64][]int64)
	for _, row := range rows {
		children[row.ParentID] = append(children[row.ParentID], row.ID)
	}
	seen := map[int64]bool{id: true}
	for i := 0; i < len(ids); i++ {
		for _, child := range children[ids[i]] {
			if !seen[child] {
				seen[child] = true
				ids = append(ids, child)
			}
		}
	}
	return ids, nil
}

type DepartmentInput struct {
	Code *string `json:"code"`
	Name *string `json:"name"`
	ParentID *int64 `json:"parent_id"`
	LeaderUserID *int64 `json:"leader_user_id"`
	SortOrder *int `json:"sort_order"`
	Status *string `json:"status"`
	Description *string `json:"description"`
}

func assignOrgField[T any](target *T, source *T) {
	if source != nil {
		*target = *source
	}
}

func SaveDepartment(ctx context.Context, id int64, input DepartmentInput) (*odm_model.Department, error) {
	var row *odm_model.Department
	err := withOrganizationWrite(ctx, func(ctx context.Context) error {
		if err := requireLocalOrganization(ctx); err != nil {
			return err
		}
		row = &odm_model.Department{Status: orgActive, SourceType: "local"}
		if id != 0 {
			existing, err := GetDepartment(ctx, id)
			if err != nil {
				return err
			}
			row = existing
		}
		if row.SourceType == "dingtalk" {
			return invalidOrg("钉钉部门请在钉钉维护")
		}
		before := *row
		oldLeader := row.LeaderUserID
		assignOrgField(&row.Code, input.Code)
		assignOrgField(&row.Name, input.Name)
		assignOrgField(&row.ParentID, input.ParentID)
		assignOrgField(&row.LeaderUserID, input.LeaderUserID)
		assignOrgField(&row.SortOrder, input.SortOrder)
		assignOrgField(&row.Status, input.Status)
		assignOrgField(&row.Description, input.Description)
		row.Code = strings.ToUpper(strings.TrimSpace(row.Code))
		row.Name = strings.TrimSpace(row.Name)
		if row.Code == "" || row.Name == "" || utf8.RuneCountInString(row.Code) > 100 || utf8.RuneCountInString(row.Name) > 255 {
			return invalidOrg("请填写有效的部门编码和名称")
		}
		if utf8.RuneCountInString(row.Description) > 4000 {
			return invalidOrg("部门说明不能超过 4000 字")
		}
		if row.SortOrder < -2147483648 || row.SortOrder > 2147483647 {
			return invalidOrg("排序超出整数范围")
		}
		if row.Status != orgActive && row.Status != orgDisabled {
			return invalidOrg("部门状态必须为 active 或 disabled")
		}
		if row.ParentID < 0 || row.LeaderUserID < 0 {
			return invalidOrg("部门和负责人 ID 不能为负数")
		}
		exists, err := db.GetEngine(ctx).Where("code = ? AND id <> ?", row.Code, id).Exist(new(odm_model.Department))
		if err != nil {
			return err
		}
		if exists {
			return fmt.Errorf("部门编码已使用: %w", util.ErrAlreadyExist)
		}
		seen := map[int64]bool{id: true}
		for parentID := row.ParentID; parentID > 0; {
			if seen[parentID] {
				return invalidOrg("上级部门不能是自身或下级部门")
			}
			seen[parentID] = true
			parent, err := GetDepartment(ctx, parentID)
			if err != nil {
				return err
			}
			parentID = parent.ParentID
		}
		if row.LeaderUserID > 0 && row.LeaderUserID != oldLeader {
			if err := requireOrgCandidate(ctx, row.LeaderUserID); err != nil {
				return err
			}
		}
		operation := "update"
		if id == 0 {
			operation = "create"
			err = db.Insert(ctx, row)
		} else {
			_, err = db.GetEngine(ctx).ID(id).
				Cols("code", "name", "parent_id", "leader_user_id", "sort_order", "status", "description").Update(row)
		}
		if err == nil {
			audit.Record(ctx, audit_model.ODMDepartmentChange, nil, "department_id", row.ID,
				"operation", operation, "source", row.SourceType, "before", before, "after", row)
		}
		return err
	})
	return row, err
}

func DeleteDepartment(ctx context.Context, id int64) error {
	return withOrganizationWrite(ctx, func(ctx context.Context) error {
		if err := requireLocalOrganization(ctx); err != nil {
			return err
		}
		department, err := GetDepartment(ctx, id)
		if err != nil {
			return err
		}
		child, err := db.GetEngine(ctx).Where("parent_id = ? AND archived = ?", id, false).Exist(new(odm_model.Department))
		if err != nil {
			return err
		}
		assigned, err := db.GetEngine(ctx).Where("department_id = ?", id).Exist(new(odm_model.UserOrg))
		if err != nil {
			return err
		}
		if child || assigned || department.ExternalDepartmentID != nil {
			return invalidOrg("部门仍有下级、人员归属或外部映射，无法删除")
		}
		before := *department
		department.Archived = true
		department.Status = orgDisabled
		_, err = db.GetEngine(ctx).ID(id).Cols("archived", "status").Update(department)
		if err == nil {
			audit.Record(ctx, audit_model.ODMDepartmentChange, nil, "department_id", id,
				"operation", "delete", "source", department.SourceType, "before", before, "after", department)
		}
		return err
	})
}

type OrganizationPerson struct {
	UserType int `json:"user_type"`
	ID int64 `json:"id"`
	Name string `json:"name"`
	FullName string `json:"full_name"`
	Email string `json:"email"`
	AvatarURL string `json:"avatar_url,omitempty"`
	AccountActive bool `json:"account_active"`
	ProhibitLogin bool `json:"prohibit_login"`
	IsManagement bool `json:"is_management"`
	DepartmentID int64 `json:"department_id"`
	DepartmentName string `json:"department_name"`
	SupervisorUserID int64 `json:"supervisor_user_id"`
	SupervisorName string `json:"supervisor_name"`
	EmploymentStatus string `json:"employment_status"`
	JobNumber string `json:"job_number" xorm:"'job_number'"`
	Title string `json:"title" xorm:"'title'"`
	Mobile string `json:"mobile" xorm:"'mobile'"`
	SourceType string `json:"source_type"`
	DingTalkEmployeeID int64 `json:"dingtalk_employee_id" xorm:"'dingtalk_employee_id'"`
	DingTalkName string `json:"dingtalk_name" xorm:"'dingtalk_name'"`
	// DingTalk directory values are reference only and are never written back.
	DingTalkJobNumber string `json:"dingtalk_job_number" xorm:"'dingtalk_job_number'"`
	DingTalkTitle string `json:"dingtalk_title" xorm:"'dingtalk_title'"`
	DingTalkMobile string `json:"dingtalk_mobile" xorm:"'dingtalk_mobile'"`
	DingTalkEmail string `json:"dingtalk_email" xorm:"'dingtalk_email'"`
	LeadingDepartments []*odm_model.Department `json:"leading_departments,omitempty"`
}

type OrganizationPeopleOptions struct {
	UserIDs []int64
	PersonnelOnly bool
	DepartmentID int64
	Descendants bool
	Unassigned bool
	Keyword string
	EmploymentStatus string
	CandidatesOnly bool
	Page int
	Limit int
}

type OrganizationPeoplePage struct {
	Items []*OrganizationPerson `json:"items"`
	Total int64 `json:"total"`
	Page int `json:"page"`
	Limit int `json:"limit"`
}

// Accounts can belong to every synchronized department of their explicitly bound identity.
func organizationDepartmentCondition(ids []int64) builder.Cond {
	members := builder.Select("employee_id").From("odm_department_member").Where(builder.In("department_id", ids))
	users := builder.Select("plm_user_id").From("odm_org_employee").
		Where(builder.In("id", members))
	return builder.Or(builder.In("o.department_id", ids), builder.In("u.id", users).
		And(builder.Or(builder.IsNull{"o.user_id"}, builder.Eq{"o.department_override": false})))
}

func organizationPeopleQuery(ctx context.Context, cond builder.Cond) db.Session {
	return db.GetEngine(ctx).Table("user").Alias("u").
		Join("LEFT", []string{"odm_user_org", "o"}, "o.user_id = u.id").
		Join("LEFT", []string{"odm_org_employee", "e"}, "e.plm_user_id = u.id AND e.source_type = 'dingtalk'").
		Where(cond)
}

const organizationPeopleColumns = "u.id, u.type AS user_type, u.name, u.full_name, u.email, u.is_active AS account_active, u.prohibit_login, u.is_management, " +
	"COALESCE(o.department_id, 0) AS department_id, COALESCE(o.supervisor_user_id, 0) AS supervisor_user_id, " +
	"COALESCE(o.employment_status, 'active') AS employment_status, COALESCE(o.source_type, 'local') AS source_type, COALESCE(d.name, '') AS department_name, " +
	"COALESCE(NULLIF(s.full_name, ''), s.name, '') AS supervisor_name, " +
	"COALESCE(o.job_number, '') AS job_number, COALESCE(o.title, '') AS title, COALESCE(o.mobile, '') AS mobile, " +
	"COALESCE(e.id, 0) AS dingtalk_employee_id, COALESCE(e.name, '') AS dingtalk_name, " +
	"COALESCE(e.job_number, '') AS dingtalk_job_number, COALESCE(e.title, '') AS dingtalk_title, " +
	"COALESCE(e.mobile, '') AS dingtalk_mobile, COALESCE(e.email, '') AS dingtalk_email"

func organizationPeopleDetails(ctx context.Context, cond builder.Cond) db.Session {
	return organizationPeopleQuery(ctx, cond).
		Join("LEFT", []string{"odm_department", "d"}, "d.id = o.department_id").
		Join("LEFT", []string{"user", "s"}, "s.id = o.supervisor_user_id").
		Select(organizationPeopleColumns)
}

func ListOrganizationPeople(ctx context.Context, opts OrganizationPeopleOptions) (*OrganizationPeoplePage, error) {
	if opts.DepartmentID < 0 || opts.Unassigned && opts.DepartmentID != 0 {
		return nil, invalidOrg("部门筛选参数无效")
	}
	if opts.EmploymentStatus != "" && opts.EmploymentStatus != orgActive && opts.EmploymentStatus != orgResigned {
		return nil, invalidOrg("在职状态必须为 active 或 resigned")
	}
	if opts.Page < 1 {
		opts.Page = 1
	}
	if opts.Limit < 1 {
		opts.Limit = 25
	}
	if opts.Limit > 100 {
		opts.Limit = 100
	}
	var cond builder.Cond = builder.In("u.type", user_model.AdminListedUserTypes)
	if opts.CandidatesOnly || opts.PersonnelOnly {
		cond = builder.Eq{"u.type": user_model.UserTypeIndividual}
	}
	if len(opts.UserIDs) > 0 {
		cond = cond.And(builder.In("u.id", opts.UserIDs))
	}
	if opts.DepartmentID > 0 {
		ids, err := DepartmentIDs(ctx, opts.DepartmentID, opts.Descendants)
		if err != nil {
			return nil, err
		}
		cond = cond.And(organizationDepartmentCondition(ids))
	}
	if opts.Unassigned {
		cond = cond.And(builder.Or(builder.IsNull{"o.user_id"}, builder.Eq{"o.department_id": 0}))
	}
	if q := strings.ToLower(strings.TrimSpace(opts.Keyword)); q != "" {
		cond = cond.And(builder.Or(builder.Like{"u.lower_name", q}, builder.Like{"LOWER(u.full_name)", q}, builder.Like{"LOWER(u.email)", q}))
	}
	status := opts.EmploymentStatus
	if opts.CandidatesOnly {
		cond = cond.And(builder.Eq{"u.is_active": true, "u.prohibit_login": false})
		status = orgActive
	}
	if status != "" {
		byStatus := builder.Eq{"o.employment_status": status}
		if status == orgActive {
			cond = cond.And(builder.Or(byStatus, builder.IsNull{"o.user_id"}))
		} else {
			cond = cond.And(byStatus)
		}
	}
	total, err := organizationPeopleQuery(ctx, cond).Count()
	if err != nil {
		return nil, err
	}
	result := &OrganizationPeoplePage{Items: []*OrganizationPerson{}, Total: total, Page: opts.Page, Limit: opts.Limit}
	if int64(opts.Page-1) > total/int64(opts.Limit) {
		return result, nil
	}
	err = organizationPeopleDetails(ctx, cond).Asc("u.lower_name", "u.id").
		Limit(opts.Limit, (opts.Page-1)*opts.Limit).Find(&result.Items)
	return result, err
}

func organizationUser(ctx context.Context, id int64) (*user_model.User, error) {
	if id <= 0 {
		return nil, invalidOrg("用户 ID 无效")
	}
	user, err := user_model.GetUserByID(ctx, id)
	if user_model.IsErrUserNotExist(err) || err == nil && user.Type != user_model.UserTypeIndividual {
		return nil, fmt.Errorf("人员账号不存在: %w", util.ErrNotExist)
	}
	return user, err
}

func GetOrganizationPerson(ctx context.Context, id int64) (*OrganizationPerson, error) {
	user, err := organizationUser(ctx, id)
	if err != nil {
		return nil, err
	}
	person := &OrganizationPerson{}
	found, err := organizationPeopleDetails(ctx, builder.Eq{"u.id": id, "u.type": user_model.UserTypeIndividual}).Get(person)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("人员账号不存在: %w", util.ErrNotExist)
	}
	person.AvatarURL = user.AvatarLink(ctx)
	err = db.GetEngine(ctx).Where("leader_user_id = ? AND archived = ?", id, false).
		Asc("sort_order", "id").Find(&person.LeadingDepartments)
	return person, err
}

func getUserOrg(ctx context.Context, id int64) (*odm_model.UserOrg, error) {
	row, exists, err := db.Get[odm_model.UserOrg](ctx, builder.Eq{"user_id": id})
	if err != nil {
		return nil, err
	}
	if !exists {
		row = &odm_model.UserOrg{UserID: id, EmploymentStatus: orgActive, SourceType: "local"}
	}
	return row, nil
}

func requireOrgCandidate(ctx context.Context, id int64) error {
	user, err := organizationUser(ctx, id)
	if err != nil {
		return err
	}
	row, err := getUserOrg(ctx, id)
	if err != nil {
		return err
	}
	if !user.IsActive || user.ProhibitLogin || row.EmploymentStatus != orgActive {
		return invalidOrg("请选择在职且账号可用的人员")
	}
	return nil
}

type OrganizationPersonInput struct {
	DepartmentID *int64 `json:"department_id"`
	SupervisorUserID *int64 `json:"supervisor_user_id"`
	EmploymentStatus *string `json:"employment_status"`
	JobNumber *string `json:"job_number"`
	Title *string `json:"title"`
	Mobile *string `json:"mobile"`
}

func trimOrgField(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	return &trimmed
}

func savePersonOrganization(ctx context.Context, id int64, input OrganizationPersonInput) error {
	row, err := getUserOrg(ctx, id)
	if err != nil {
		return err
	}
	input.JobNumber, input.Title, input.Mobile = trimOrgField(input.JobNumber), trimOrgField(input.Title), trimOrgField(input.Mobile)
	if input.DepartmentID == nil && input.SupervisorUserID == nil && input.EmploymentStatus == nil &&
		input.JobNumber == nil && input.Title == nil && input.Mobile == nil {
		return nil
	}
	// Account organization data is maintained in PLM. DingTalk is only a reference
	// source: a local change sets the override flag so later synchronization keeps it,
	// and nothing here calls DingTalk or writes the directory mirror.
	before := *row
	oldDepartment, oldSupervisor := row.DepartmentID, row.SupervisorUserID
	if input.DepartmentID != nil && (row.ID == 0 || *input.DepartmentID != row.DepartmentID) {
		row.DepartmentOverride = true
	}
	if input.SupervisorUserID != nil && (row.ID == 0 || *input.SupervisorUserID != row.SupervisorUserID) {
		row.SupervisorOverride = true
	}
	if input.EmploymentStatus != nil && (row.ID == 0 || *input.EmploymentStatus != row.EmploymentStatus) {
		row.EmploymentOverride = true
	}
	assignOrgField(&row.DepartmentID, input.DepartmentID)
	assignOrgField(&row.SupervisorUserID, input.SupervisorUserID)
	assignOrgField(&row.EmploymentStatus, input.EmploymentStatus)
	assignOrgField(&row.JobNumber, input.JobNumber)
	assignOrgField(&row.Title, input.Title)
	assignOrgField(&row.Mobile, input.Mobile)
	if utf8.RuneCountInString(row.JobNumber) > 128 || utf8.RuneCountInString(row.Title) > 255 || utf8.RuneCountInString(row.Mobile) > 100 {
		return invalidOrg("工号不超过 128 字，职位不超过 255 字，手机不超过 100 字")
	}
	if row.DepartmentID < 0 || row.SupervisorUserID < 0 {
		return invalidOrg("部门及直属上级 ID 不能为负数")
	}
	if row.EmploymentStatus != orgActive && row.EmploymentStatus != orgResigned {
		return invalidOrg("在职状态必须为 active 或 resigned")
	}
	if row.DepartmentID != 0 && row.DepartmentID != oldDepartment {
		department, err := GetDepartment(ctx, row.DepartmentID)
		if err != nil {
			return err
		}
		if department.Status != orgActive {
			return invalidOrg("停用部门不能接收新的人员")
		}
	}
	if row.SupervisorUserID == id {
		return invalidOrg("不能将自己设为直属上级")
	}
	if row.SupervisorUserID != 0 && row.SupervisorUserID != oldSupervisor {
		if err := requireOrgCandidate(ctx, row.SupervisorUserID); err != nil {
			return err
		}
		seen := map[int64]bool{id: true}
		for manager := row.SupervisorUserID; manager > 0; {
			if seen[manager] {
				return invalidOrg("直属上级不能为自己，也不能形成循环汇报")
			}
			seen[manager] = true
			relation, err := getUserOrg(ctx, manager)
			if err != nil {
				return err
			}
			manager = relation.SupervisorUserID
		}
	}
	if row.ID == 0 {
		err = db.Insert(ctx, row)
	} else {
		_, err = db.GetEngine(ctx).ID(row.ID).
			Cols("department_id", "department_override", "supervisor_user_id", "supervisor_override",
				"employment_status", "employment_override", "job_number", "title", "mobile").Update(row)
	}
	if err == nil {
		audit.Record(ctx, audit_model.ODMUserOrganizationChange, nil, "user_id", id,
			"source", row.SourceType, "before", organizationAssignment(&before), "after", organizationAssignment(row))
	}
	return err
}

func organizationAssignment(row *odm_model.UserOrg) map[string]any {
	return map[string]any{
		"department_id": row.DepartmentID, "department_override": row.DepartmentOverride, "supervisor_user_id": row.SupervisorUserID,
		"supervisor_override": row.SupervisorOverride, "employment_status": row.EmploymentStatus, "employment_override": row.EmploymentOverride,
		"job_number": row.JobNumber, "title": row.Title, "mobile": row.Mobile,
	}
}

func UpdateOrganizationPerson(ctx context.Context, id int64, input OrganizationPersonInput) error {
	return withOrganizationWrite(ctx, func(ctx context.Context) error {
		if _, err := organizationUser(ctx, id); err != nil {
			return err
		}
		return savePersonOrganization(ctx, id, input)
	})
}

func MoveOrganizationPeople(ctx context.Context, ids []int64, departmentID int64) error {
	if len(ids) == 0 || len(ids) > 100 {
		return invalidOrg("每次请选择 1 至 100 名人员")
	}
	return withOrganizationWrite(ctx, func(ctx context.Context) error {
		seen := make(map[int64]bool, len(ids))
		for _, id := range ids {
			if seen[id] {
				continue
			}
			seen[id] = true
			if _, err := organizationUser(ctx, id); err != nil {
				return err
			}
			if err := savePersonOrganization(ctx, id, OrganizationPersonInput{DepartmentID: &departmentID}); err != nil {
				return err
			}
		}
		return nil
	})
}

type OrganizationAccountInput struct {
	OrganizationPersonInput
	Username string `json:"username"`
	Password string `json:"password"`
	FullName *string `json:"full_name"`
	Email *string `json:"email"`
	AccountActive *bool `json:"account_active"`
	ProhibitLogin *bool `json:"prohibit_login"`
	// IsManagement is only accepted through the administrator-only account
	// routes; it is not part of the ordinary person organization update.
	IsManagement *bool `json:"is_management"`
}

func CreateOrganizationAccount(ctx context.Context, input OrganizationAccountInput) (int64, error) {
	if input.Email == nil || strings.TrimSpace(*input.Email) == "" || strings.TrimSpace(input.Username) == "" {
		return 0, invalidOrg("请填写用户名和邮箱")
	}
	if len(input.Password) < setting.MinPasswordLength || !password.IsComplexEnough(input.Password) {
		return 0, invalidOrg("初始密码不符合系统长度或复杂度要求")
	}
	if err := password.IsPwned(ctx, input.Password); err != nil {
		if password.IsErrIsPwnedRequest(err) {
			return 0, fmt.Errorf("password check: %w", err)
		}
		return 0, invalidOrg("初始密码已出现在已泄露密码列表中")
	}
	user := &user_model.User{
		Name: strings.TrimSpace(input.Username), Email: strings.TrimSpace(*input.Email),
		Passwd: input.Password, LoginType: auth.Plain, MustChangePassword: true,
		IsManagement: input.IsManagement != nil && *input.IsManagement,
	}
	assignOrgField(&user.FullName, input.FullName)
	err := withOrganizationWrite(ctx, func(ctx context.Context) error {
		err := user_model.AdminCreateUser(ctx, user, &user_model.Meta{}, &user_model.CreateUserOverwriteOptions{IsActive: optional.Some(true)})
		if err != nil {
			return organizationAccountError(err)
		}
		return savePersonOrganization(ctx, user.ID, input.OrganizationPersonInput)
	})
	if err == nil {
		audit.Record(ctx, audit_model.UserCreate, user)
	}
	return user.ID, err
}

func EditOrganizationAccount(ctx context.Context, id int64, input OrganizationAccountInput) error {
	return withOrganizationWrite(ctx, func(ctx context.Context) error {
		user, err := organizationUser(ctx, id)
		if err != nil {
			return err
		}
		if user.IsAdmin && (input.AccountActive != nil && !*input.AccountActive || input.ProhibitLogin != nil && *input.ProhibitLogin) {
			available, err := db.GetEngine(ctx).Where("id <> ? AND type = ? AND is_admin = ? AND is_active = ? AND prohibit_login = ?",
				id, user_model.UserTypeIndividual, true, true, false).Exist(new(user_model.User))
			if err != nil {
				return err
			}
			if !available && user.IsActive && !user.ProhibitLogin {
				return invalidOrg("不能停用最后一名可登录的系统管理员")
			}
		}
		if err := savePersonOrganization(ctx, id, input.OrganizationPersonInput); err != nil {
			return err
		}
		if input.Email != nil && strings.TrimSpace(*input.Email) != user.Email {
			if err := user_service.ReplacePrimaryEmailAddress(ctx, user, strings.TrimSpace(*input.Email)); err != nil {
				return organizationAccountError(err)
			}
		}
		if input.FullName != nil || input.AccountActive != nil {
			if err := user_service.UpdateUser(ctx, user, &user_service.UpdateOptions{
				FullName: optional.FromPtr(input.FullName), IsActive: optional.FromPtr(input.AccountActive),
			}); err != nil {
				return organizationAccountError(err)
			}
		}
		if input.ProhibitLogin != nil && *input.ProhibitLogin != user.ProhibitLogin {
			if err := user_service.UpdateAuth(ctx, user, &user_service.UpdateAuthOptions{
				ProhibitLogin: optional.FromPtr(input.ProhibitLogin),
			}); err != nil {
				return organizationAccountError(err)
			}
		}
		if input.IsManagement != nil && *input.IsManagement != user.IsManagement {
			if _, err := db.GetEngine(ctx).ID(id).Cols("is_management").
				Update(&user_model.User{IsManagement: *input.IsManagement}); err != nil {
				return err
			}
			audit.Record(ctx, audit_model.ODMUserManagementChange, nil, "user_id", id,
				"before", user.IsManagement, "after", *input.IsManagement)
		}
		return nil
	})
}

func organizationAccountError(err error) error {
	var reserved db.ErrNameReserved
	var pattern db.ErrNamePatternNotAllowed
	var chars db.ErrNameCharsNotAllowed
	var invalidEmail user_model.ErrEmailInvalid
	switch {
	case user_model.IsErrUserAlreadyExist(err):
		return fmt.Errorf("用户名已使用: %w", util.ErrAlreadyExist)
	case user_model.IsErrEmailAlreadyUsed(err):
		return fmt.Errorf("邮箱已使用: %w", util.ErrAlreadyExist)
	case errors.As(err, &reserved), errors.As(err, &pattern), errors.As(err, &chars):
		return invalidOrg("用户名不符合系统规则")
	case errors.As(err, &invalidEmail):
		return invalidOrg("邮箱格式无效")
	case user_model.IsErrDeleteLastAdminUser(err):
		return invalidOrg("不能停用最后一名系统管理员")
	default:
		return err
	}
}

