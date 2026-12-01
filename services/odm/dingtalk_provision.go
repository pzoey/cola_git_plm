// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"gitea.dev/models/auth"
	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/auth/password"
	"gitea.dev/modules/optional"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/validation"

	"xorm.io/builder"
)

// Preview and execute categories for department account provisioning.
const (
	DingTalkProvisionCreateAndBind = "create_and_bind"
	DingTalkProvisionBindExisting  = "bind_existing"
	DingTalkProvisionAlreadyBound  = "already_bound"
	DingTalkProvisionConflict      = "conflict"
	DingTalkProvisionPendingManual = "pending_manual"
)

// DingTalkProvisionRuleInput is the department rule submitted from the admin page.
type DingTalkProvisionRuleInput struct {
	DepartmentID       int64
	IncludeDescendants bool
	AutoEnabled        bool
	RoleIDs            []int64
	// SkipPlaceholderEmail is only used by auto-provision preview. It is not
	// saved with the department rule. When set, people without a valid work
	// mailbox are left for an administrator to provision manually.
	SkipPlaceholderEmail bool
}

// DingTalkProvisionPreviewRow is one in-service directory person in the preview.
type DingTalkProvisionPreviewRow struct {
	EmployeeID        int64
	Name              string
	ExternalUserID    string
	Email             string
	JobNumber         string
	DepartmentNames   []string
	Category          string
	Reason            string
	ProposedUsername  string
	SuggestedUserID   int64
	SuggestedUsername string
	SuggestedFullName string
	BoundUserID       int64
	BoundUsername     string
	MissingRoleIDs    []int64
	// EmailGenerated is set when Email is a system placeholder because
	// DingTalk did not provide a usable work mailbox.
	EmailGenerated bool
}

// DingTalkProvisionPreview is the classified list for one department.
type DingTalkProvisionPreview struct {
	Department *odm_model.Department
	RoleIDs    []int64
	Rows       []*DingTalkProvisionPreviewRow
}

// DingTalkProvisionExecuteItem is one confirmed row to execute.
type DingTalkProvisionExecuteItem struct {
	EmployeeID     int64
	Category       string
	SelectedUserID int64
}

// DingTalkProvisionExecuteResult is the per-person outcome. InitialPassword is
// only set for a successful create and must not be logged or persisted.
type DingTalkProvisionExecuteResult struct {
	EmployeeID      int64
	Name            string
	Category        string
	OK              bool
	Reason          string
	UserID          int64
	Username        string
	InitialPassword string
	Email           string
	EmailGenerated  bool
}

type dingTalkProvisionContext struct {
	department           *odm_model.Department
	include              bool
	roleIDs              []int64
	deptIDs              []int64
	departments          map[int64]*odm_model.Department
	children             map[int64][]int64
	rules                []*odm_model.DingTalkDeptProvision
	ruleRoles            map[int64][]int64
	skipPlaceholderEmail bool
}

func requireDingTalkProvisionIdle(ctx context.Context) error {
	settings, err := dingTalkSettings(ctx)
	if err != nil {
		return err
	}
	if settings.LeaseUntil > nowUnix() {
		return dingTalkBusy()
	}
	return nil
}

// SaveDingTalkDeptProvision writes one department rule. AutoEnabled stays
// off unless the administrator turns it on. system_admin and disabled roles
// are rejected.
func SaveDingTalkDeptProvision(ctx context.Context, doer *user_model.User, input DingTalkProvisionRuleInput) (*odm_model.DingTalkDeptProvision, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, invalidOrg("当前用户无效")
	}
	department, err := requireActiveDepartment(ctx, input.DepartmentID)
	if err != nil {
		return nil, err
	}
	roleIDs, err := validateProvisionRoleIDs(ctx, input.RoleIDs)
	if err != nil {
		return nil, err
	}
	var saved *odm_model.DingTalkDeptProvision
	err = withOrganizationWrite(ctx, func(ctx context.Context) error {
		rule, err := odm_model.GetDingTalkDeptProvisionByDepartment(ctx, department.ID)
		if err != nil {
			return err
		}
		if rule == nil {
			rule = &odm_model.DingTalkDeptProvision{DepartmentID: department.ID}
		}
		rule.IncludeDescendants = input.IncludeDescendants
		rule.AutoEnabled = input.AutoEnabled
		rule.UpdatedBy = doer.ID
		if err := odm_model.UpsertDingTalkDeptProvision(ctx, rule, roleIDs); err != nil {
			return err
		}
		saved = rule
		return nil
	})
	if err != nil {
		return nil, err
	}
	return saved, nil
}

// PreviewDingTalkDeptProvision classifies in-service people of the department.
func PreviewDingTalkDeptProvision(ctx context.Context, input DingTalkProvisionRuleInput) (*DingTalkProvisionPreview, error) {
	if err := requireDingTalkProvisionIdle(ctx); err != nil {
		return nil, err
	}
	pc, err := buildDingTalkProvisionContext(ctx, input)
	if err != nil {
		return nil, err
	}
	employees, err := listActiveDingTalkEmployeesInDepartments(ctx, pc.deptIDs)
	if err != nil {
		return nil, err
	}
	rows := make([]*DingTalkProvisionPreviewRow, 0, len(employees))
	for _, employee := range employees {
		row, err := classifyDingTalkProvisionEmployee(ctx, pc, employee)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return &DingTalkProvisionPreview{Department: pc.department, RoleIDs: pc.roleIDs, Rows: rows}, nil
}

// ExecuteDingTalkDeptProvision applies confirmed rows one person at a time.
// A failure on one person does not roll back earlier successes.
func ExecuteDingTalkDeptProvision(ctx context.Context, doer *user_model.User, input DingTalkProvisionRuleInput, items []DingTalkProvisionExecuteItem) ([]*DingTalkProvisionExecuteResult, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, invalidOrg("当前用户无效")
	}
	if err := requireDingTalkProvisionIdle(ctx); err != nil {
		return nil, err
	}
	preview, err := PreviewDingTalkDeptProvision(ctx, input)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]*DingTalkProvisionPreviewRow, len(preview.Rows))
	for _, row := range preview.Rows {
		byID[row.EmployeeID] = row
	}
	results := make([]*DingTalkProvisionExecuteResult, 0, len(items))
	for _, item := range items {
		row := byID[item.EmployeeID]
		result := executeDingTalkProvisionItem(ctx, doer, preview.RoleIDs, item, row)
		results = append(results, result)
	}
	return results, nil
}

// SearchDingTalkProvisionCandidates lists usable individual accounts for
// "bind existing". Accounts already bound to another DingTalk person are excluded.
func SearchDingTalkProvisionCandidates(ctx context.Context, keyword string, page, pageSize int) ([]*user_model.User, int64, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, 0, invalidOrg("请输入用户名、姓名或邮箱")
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	users, total, err := user_model.SearchUsers(ctx, user_model.SearchUserOptions{
		ListOptions:   db.ListOptions{Page: page, PageSize: pageSize},
		Keyword:       keyword,
		Types:         []user_model.UserType{user_model.UserTypeIndividual},
		SearchByEmail: true,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("搜索账号失败：%w", err)
	}
	filtered := make([]*user_model.User, 0, len(users))
	for _, user := range users {
		if user == nil || !user.IsActive || user.ProhibitLogin || user.IsOrganization() {
			continue
		}
		bound, err := dingTalkEmployeeBoundToUser(ctx, user.ID)
		if err != nil {
			return nil, 0, err
		}
		if bound != nil {
			continue
		}
		filtered = append(filtered, user)
	}
	return filtered, total, nil
}

func executeDingTalkProvisionItem(ctx context.Context, doer *user_model.User, roleIDs []int64, item DingTalkProvisionExecuteItem, row *DingTalkProvisionPreviewRow) *DingTalkProvisionExecuteResult {
	result := &DingTalkProvisionExecuteResult{EmployeeID: item.EmployeeID, Category: item.Category}
	if row == nil {
		result.Reason = "该人员不在本次预览范围内"
		return result
	}
	result.Name = row.Name
	if row.Category == DingTalkProvisionConflict {
		result.Reason = row.Reason
		return result
	}
	if item.Category != row.Category {
		result.Reason = "预览分类已变化，请重新预览后再执行"
		return result
	}
	switch item.Category {
	case DingTalkProvisionAlreadyBound:
		err := withOrganizationWrite(ctx, func(ctx context.Context) error {
			return grantMissingProvisionRoles(ctx, doer, row.BoundUserID, roleIDs)
		})
		if err != nil {
			result.Reason = err.Error()
			return result
		}
		result.OK = true
		result.UserID = row.BoundUserID
		result.Username = row.BoundUsername
		if len(row.MissingRoleIDs) == 0 {
			result.Reason = "已绑定，默认角色已齐全"
		} else {
			result.Reason = "已绑定，已补齐缺失的默认角色"
		}
		return result
	case DingTalkProvisionBindExisting:
		// The administrator must pick the account; a suggestion is only preselected in the page.
		userID := item.SelectedUserID
		if userID <= 0 {
			result.Reason = "请选定要绑定的已有账号"
			return result
		}
		user, err := usableProvisionUser(ctx, userID)
		if err != nil {
			result.Reason = err.Error()
			return result
		}
		err = withOrganizationWrite(ctx, func(ctx context.Context) error {
			if err := requireDingTalkProvisionIdle(ctx); err != nil {
				return err
			}
			if err := bindDingTalkPerson(ctx, row.EmployeeID, user.ID); err != nil {
				return err
			}
			return grantMissingProvisionRoles(ctx, doer, user.ID, roleIDs)
		})
		if err != nil {
			result.Reason = err.Error()
			return result
		}
		result.OK = true
		result.UserID = user.ID
		result.Username = user.Name
		result.Reason = "已绑定到选定的已有账号"
		return result
	case DingTalkProvisionCreateAndBind:
		generated, err := generateDingTalkProvisionPassword()
		if err != nil {
			result.Reason = "生成初始密码失败"
			return result
		}
		var userID int64
		username := row.ProposedUsername
		var createdEmail string
		var emailGenerated bool
		err = withOrganizationWrite(ctx, func(ctx context.Context) error {
			if err := requireDingTalkProvisionIdle(ctx); err != nil {
				return err
			}
			employee, err := GetDingTalkPerson(ctx, row.EmployeeID)
			if err != nil {
				return err
			}
			if employee.PLMUserID != nil && *employee.PLMUserID > 0 {
				return invalidOrg("该钉钉人员已绑定账号，请重新预览")
			}
			email, generatedMail, err := resolveDingTalkProvisionEmail(employee.OrganizationEmployee)
			if err != nil {
				return err
			}
			emailGenerated = generatedMail
			createdEmail = email
			user := &user_model.User{
				Name:               username,
				Email:              email,
				Passwd:             generated,
				LoginType:          auth.Plain,
				MustChangePassword: true,
				FullName:           strings.TrimSpace(employee.Name),
			}
			if err := user_model.AdminCreateUser(ctx, user, &user_model.Meta{}, &user_model.CreateUserOverwriteOptions{IsActive: optional.Some(true)}); err != nil {
				return organizationAccountError(err)
			}
			if err := bindDingTalkPerson(ctx, row.EmployeeID, user.ID); err != nil {
				return err
			}
			if err := grantMissingProvisionRoles(ctx, doer, user.ID, roleIDs); err != nil {
				return err
			}
			userID = user.ID
			username = user.Name
			return nil
		})
		if err != nil {
			result.Reason = err.Error()
			return result
		}
		result.OK = true
		result.UserID = userID
		result.Username = username
		result.InitialPassword = generated
		result.Email = createdEmail
		result.EmailGenerated = emailGenerated
		if emailGenerated {
			result.Reason = "已创建账号并绑定。邮箱为系统生成的占位邮箱 " + createdEmail + "，仅用于开户，请用钉钉登录。首次登录须修改密码"
		} else {
			result.Reason = "已创建账号并绑定，首次登录须修改密码"
		}
		return result
	default:
		result.Reason = "不支持的执行分类"
		return result
	}
}

func buildDingTalkProvisionContext(ctx context.Context, input DingTalkProvisionRuleInput) (*dingTalkProvisionContext, error) {
	department, err := requireActiveDepartment(ctx, input.DepartmentID)
	if err != nil {
		return nil, err
	}
	roleIDs, err := validateProvisionRoleIDs(ctx, input.RoleIDs)
	if err != nil {
		return nil, err
	}
	rows, err := departmentRows(ctx)
	if err != nil {
		return nil, err
	}
	departments := make(map[int64]*odm_model.Department, len(rows))
	children := make(map[int64][]int64, len(rows))
	for _, row := range rows {
		departments[row.ID] = row
		if row.ParentID > 0 {
			children[row.ParentID] = append(children[row.ParentID], row.ID)
		}
	}
	deptIDs := activeDepartmentScope(departments, children, department.ID, input.IncludeDescendants)
	if len(deptIDs) == 0 {
		return nil, invalidOrg("部门已停用，不能开通账号")
	}
	rules, err := listAllDingTalkDeptProvisions(ctx)
	if err != nil {
		return nil, err
	}
	ruleRoles := make(map[int64][]int64, len(rules))
	for _, rule := range rules {
		ids, err := odm_model.ListDingTalkDeptProvisionRoleIDs(ctx, rule.ID)
		if err != nil {
			return nil, err
		}
		ruleRoles[rule.ID] = normalizeRoleIDs(ids)
	}
	return &dingTalkProvisionContext{
		department:           department,
		include:              input.IncludeDescendants,
		roleIDs:              roleIDs,
		deptIDs:              deptIDs,
		departments:          departments,
		children:             children,
		rules:                rules,
		ruleRoles:            ruleRoles,
		skipPlaceholderEmail: input.SkipPlaceholderEmail,
	}, nil
}

func classifyDingTalkProvisionEmployee(ctx context.Context, pc *dingTalkProvisionContext, employee *odm_model.OrganizationEmployee) (*DingTalkProvisionPreviewRow, error) {
	row := &DingTalkProvisionPreviewRow{
		EmployeeID:     employee.ID,
		Name:           strings.TrimSpace(employee.Name),
		ExternalUserID: strings.TrimSpace(employee.ExternalUserID),
		Email:          strings.TrimSpace(employee.Email),
		JobNumber:      strings.TrimSpace(employee.JobNumber),
	}
	if err := fillProvisionDepartmentNames(ctx, row); err != nil {
		return nil, err
	}
	if reason, conflict, err := multiDeptProvisionRoleConflict(ctx, pc, employee); err != nil {
		return nil, err
	} else if conflict {
		row.Category = DingTalkProvisionConflict
		row.Reason = reason
		return row, nil
	}
	if employee.PLMUserID != nil && *employee.PLMUserID > 0 {
		user, err := usableProvisionUser(ctx, *employee.PLMUserID)
		if err != nil {
			row.Category = DingTalkProvisionConflict
			row.Reason = err.Error()
			return row, nil
		}
		other, err := dingTalkEmployeeBoundToUser(ctx, user.ID)
		if err != nil {
			return nil, err
		}
		if other != nil && other.ID != employee.ID {
			row.Category = DingTalkProvisionConflict
			row.Reason = "该 PLM 账号已绑定其他钉钉人员"
			return row, nil
		}
		missing, err := missingProvisionRoleIDs(ctx, user.ID, pc.roleIDs)
		if err != nil {
			return nil, err
		}
		row.Category = DingTalkProvisionAlreadyBound
		row.BoundUserID = user.ID
		row.BoundUsername = user.Name
		row.MissingRoleIDs = missing
		if len(missing) == 0 {
			row.Reason = "已绑定，将复用现有绑定和授权"
		} else {
			row.Reason = "已绑定，执行时将补齐缺失的默认角色"
		}
		return row, nil
	}
	if pc != nil && pc.skipPlaceholderEmail && !dingTalkHasValidWorkEmail(employee) {
		row.Category = DingTalkProvisionPendingManual
		row.Reason = "钉钉未提供有效工作邮箱，已跳过自动开通，请由管理员在部门开通页手动执行"
		return row, nil
	}
	email, emailGenerated, err := resolveDingTalkProvisionEmail(employee)
	if err != nil {
		row.Category = DingTalkProvisionConflict
		row.Reason = err.Error()
		return row, nil
	}
	row.Email = email
	row.EmailGenerated = emailGenerated
	existing, err := findProvisionUserByEmail(ctx, email)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		if err := ensureUsableProvisionUser(existing); err != nil {
			row.Category = DingTalkProvisionConflict
			row.Reason = err.Error()
			return row, nil
		}
		other, err := dingTalkEmployeeBoundToUser(ctx, existing.ID)
		if err != nil {
			return nil, err
		}
		if other != nil {
			row.Category = DingTalkProvisionConflict
			if emailGenerated {
				row.Reason = "系统生成的占位邮箱 " + email + " 已被账号 " + existing.Name + " 占用，且该账号已绑定其他钉钉人员"
			} else {
				row.Reason = "该邮箱对应的 PLM 账号已绑定其他钉钉人员"
			}
			return row, nil
		}
		row.Category = DingTalkProvisionBindExisting
		row.SuggestedUserID = existing.ID
		row.SuggestedUsername = existing.Name
		row.SuggestedFullName = existing.FullName
		if emailGenerated {
			row.Reason = "系统生成的占位邮箱与已有账号完全一致，须由管理员确认后绑定"
		} else {
			row.Reason = "邮箱与已有账号完全一致，须由管理员确认后绑定"
		}
		return row, nil
	}
	username, reason := proposeDingTalkProvisionUsername(employee)
	if username == "" {
		row.Category = DingTalkProvisionConflict
		row.Reason = reason
		return row, nil
	}
	exists, err := user_model.IsUserExist(ctx, 0, username)
	if err != nil {
		return nil, fmt.Errorf("检查用户名是否可用失败：%w", err)
	}
	if exists {
		row.Category = DingTalkProvisionConflict
		row.Reason = "建议用户名已被使用"
		return row, nil
	}
	row.Category = DingTalkProvisionCreateAndBind
	row.ProposedUsername = username
	if emailGenerated {
		row.Reason = "钉钉未提供有效工作邮箱，自动开通不会处理此人。将使用系统生成的占位邮箱 " + email + "，仅用于开户，请用钉钉登录"
	} else {
		row.Reason = "将创建新账号并绑定"
	}
	return row, nil
}

const dingTalkPlaceholderEmailDomain = "dingtalk.invalid"

func dingTalkHasValidWorkEmail(employee *odm_model.OrganizationEmployee) bool {
	if employee == nil {
		return false
	}
	email := strings.TrimSpace(employee.Email)
	return email != "" && validation.IsEmailAddressValid(email)
}

// resolveDingTalkProvisionEmail returns a usable mailbox for account creation.
// A valid DingTalk address is kept; otherwise a stable placeholder at
// dingtalk.invalid is derived from the DingTalk userid or job number, always
// ending with the employee id, so the same person gets the same unique
// address on every preview and execute. The placeholder is only an account
// identifier; the person should sign in with DingTalk.
func resolveDingTalkProvisionEmail(employee *odm_model.OrganizationEmployee) (string, bool, error) {
	if employee == nil {
		return "", false, fmt.Errorf("人员无效")
	}
	if dingTalkHasValidWorkEmail(employee) {
		return strings.TrimSpace(employee.Email), false, nil
	}
	placeholder, err := dingTalkProvisionPlaceholderEmail(employee)
	if err != nil {
		return "", true, err
	}
	return placeholder, true, nil
}

func dingTalkProvisionPlaceholderEmail(employee *odm_model.OrganizationEmployee) (string, error) {
	if employee == nil {
		return "", fmt.Errorf("人员无效")
	}
	if employee.ID <= 0 {
		return "", fmt.Errorf("钉钉未提供有效工作邮箱，且缺少可用于生成占位邮箱的人员编号")
	}
	body := dingTalkPlaceholderEmailLocal(employee.ExternalUserID)
	if body == "" {
		body = dingTalkPlaceholderEmailLocal(employee.JobNumber)
	}
	suffix := fmt.Sprintf("e%d", employee.ID)
	const maxLocal = 64
	prefix := "dt."
	reserved := len(prefix) + len(suffix)
	if body != "" {
		reserved++
	}
	if reserved > maxLocal {
		return "", fmt.Errorf("无法生成有效的占位邮箱")
	}
	if body != "" {
		limit := maxLocal - reserved
		if len(body) > limit {
			body = strings.Trim(body[:limit], "-")
		}
	}
	var local string
	if body == "" {
		local = prefix + suffix
	} else {
		local = prefix + body + "." + suffix
	}
	email := local + "@" + dingTalkPlaceholderEmailDomain
	if !validation.IsEmailAddressValid(email) {
		return "", fmt.Errorf("无法生成有效的占位邮箱")
	}
	return email, nil
}

func dingTalkPlaceholderEmailLocal(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	lastSep := false
	for _, r := range raw {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if ok {
			b.WriteRune(r)
			lastSep = false
			continue
		}
		if b.Len() == 0 || lastSep {
			continue
		}
		if r == '-' || r == '_' || r == '.' {
			b.WriteByte('-')
			lastSep = true
		}
	}
	local := strings.Trim(b.String(), "-")
	if len(local) > 48 {
		local = local[:48]
		local = strings.Trim(local, "-")
	}
	return local
}

func proposeDingTalkProvisionUsername(employee *odm_model.OrganizationEmployee) (string, string) {
	candidates := []string{strings.TrimSpace(employee.ExternalUserID), strings.TrimSpace(employee.JobNumber)}
	tried := false
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		tried = true
		if err := user_model.IsUsableUsername(candidate); err == nil {
			return candidate, ""
		}
	}
	if !tried {
		return "", "钉钉 userid 和工号均为空，无法生成用户名"
	}
	return "", "钉钉 userid 和工号都不是可用的用户名"
}

func findProvisionUserByEmail(ctx context.Context, email string) (*user_model.User, error) {
	user, err := user_model.GetIndividualUserByPrimaryEmail(ctx, email)
	if err == nil {
		return user, nil
	}
	if !user_model.IsErrUserNotExist(err) {
		return nil, err
	}
	user, err = user_model.GetUserByEmail(ctx, email)
	if err == nil {
		return user, nil
	}
	if user_model.IsErrUserNotExist(err) {
		return nil, nil
	}
	return nil, err
}

func usableProvisionUser(ctx context.Context, userID int64) (*user_model.User, error) {
	user, err := user_model.GetUserByID(ctx, userID)
	if err != nil {
		if user_model.IsErrUserNotExist(err) {
			return nil, invalidOrg("绑定的 PLM 账号不存在或不可用")
		}
		return nil, err
	}
	if err := ensureUsableProvisionUser(user); err != nil {
		return nil, err
	}
	return user, nil
}

func ensureUsableProvisionUser(user *user_model.User) error {
	if user == nil || !user.IsActive || user.ProhibitLogin || user.IsOrganization() {
		return invalidOrg("绑定的 PLM 账号不可用")
	}
	if user.Type != user_model.UserTypeIndividual {
		return invalidOrg("只能关联人员账号")
	}
	return nil
}

func dingTalkEmployeeBoundToUser(ctx context.Context, userID int64) (*odm_model.OrganizationEmployee, error) {
	if userID <= 0 {
		return nil, nil
	}
	row := new(odm_model.OrganizationEmployee)
	has, err := db.GetEngine(ctx).Where("source_type = ? AND plm_user_id = ?", "dingtalk", userID).Get(row)
	if err != nil {
		return nil, fmt.Errorf("查询钉钉绑定失败：%w", err)
	}
	if !has {
		return nil, nil
	}
	return row, nil
}

func grantMissingProvisionRoles(ctx context.Context, doer *user_model.User, userID int64, roleIDs []int64) error {
	for _, roleID := range roleIDs {
		if err := AddRoleMember(ctx, doer, roleID, userID); err != nil {
			return err
		}
	}
	return nil
}

func missingProvisionRoleIDs(ctx context.Context, userID int64, roleIDs []int64) ([]int64, error) {
	current, err := odm_model.ListUserRoleIDs(ctx, userID)
	if err != nil {
		return nil, err
	}
	have := make(map[int64]bool, len(current))
	for _, id := range current {
		have[id] = true
	}
	missing := make([]int64, 0)
	for _, id := range roleIDs {
		if !have[id] {
			missing = append(missing, id)
		}
	}
	return missing, nil
}

func multiDeptProvisionRoleConflict(ctx context.Context, pc *dingTalkProvisionContext, employee *odm_model.OrganizationEmployee) (string, bool, error) {
	memberships, err := listEmployeeDepartmentIDs(ctx, employee.ID)
	if err != nil {
		return "", false, err
	}
	var applied [][]int64
	for _, rule := range pc.rules {
		if !ruleAppliesToMemberships(pc, rule, memberships) {
			continue
		}
		roles := pc.ruleRoles[rule.ID]
		if rule.DepartmentID == pc.department.ID {
			roles = pc.roleIDs
		}
		applied = append(applied, roles)
	}
	if !ruleListContainsDepartment(pc.rules, pc.department.ID) {
		applied = append(applied, pc.roleIDs)
	}
	if len(applied) <= 1 {
		return "", false, nil
	}
	for i := 1; i < len(applied); i++ {
		if !sameRoleIDSet(applied[0], applied[i]) {
			return "该人员属于多个已配置规则的部门，且默认角色不一致", true, nil
		}
	}
	return "", false, nil
}

func ruleAppliesToMemberships(pc *dingTalkProvisionContext, rule *odm_model.DingTalkDeptProvision, memberships []int64) bool {
	if rule == nil {
		return false
	}
	scope := activeDepartmentScope(pc.departments, pc.children, rule.DepartmentID, rule.IncludeDescendants)
	inScope := make(map[int64]bool, len(scope))
	for _, id := range scope {
		inScope[id] = true
	}
	for _, id := range memberships {
		if inScope[id] {
			return true
		}
	}
	return false
}

func ruleListContainsDepartment(rules []*odm_model.DingTalkDeptProvision, departmentID int64) bool {
	for _, rule := range rules {
		if rule.DepartmentID == departmentID {
			return true
		}
	}
	return false
}

func activeDepartmentScope(departments map[int64]*odm_model.Department, children map[int64][]int64, id int64, descendants bool) []int64 {
	root := departments[id]
	if root == nil || root.Status != orgActive {
		return nil
	}
	ids := []int64{id}
	if !descendants {
		return ids
	}
	seen := map[int64]bool{id: true}
	for i := 0; i < len(ids); i++ {
		for _, childID := range children[ids[i]] {
			if seen[childID] {
				continue
			}
			child := departments[childID]
			if child == nil || child.Status != orgActive {
				continue
			}
			seen[childID] = true
			ids = append(ids, childID)
		}
	}
	return ids
}

func listActiveDingTalkEmployeesInDepartments(ctx context.Context, deptIDs []int64) ([]*odm_model.OrganizationEmployee, error) {
	if len(deptIDs) == 0 {
		return nil, nil
	}
	items := make([]*odm_model.OrganizationEmployee, 0)
	err := db.GetEngine(ctx).Table(new(odm_model.OrganizationEmployee)).Alias("e").
		Where("e.source_type = ? AND e.employment_status = ?", "dingtalk", orgActive).
		And(builder.In("e.id", builder.Select("employee_id").From("odm_department_member").Where(builder.In("department_id", deptIDs)))).
		Asc("e.name", "e.id").
		Select("e.*").
		Find(&items)
	if err != nil {
		return nil, fmt.Errorf("查询部门在职钉钉人员失败：%w", err)
	}
	return items, nil
}

func listEmployeeDepartmentIDs(ctx context.Context, employeeID int64) ([]int64, error) {
	ids := make([]int64, 0)
	err := db.GetEngine(ctx).Table("odm_department_member").
		Where("employee_id = ?", employeeID).
		Cols("department_id").
		Find(&ids)
	if err != nil {
		return nil, fmt.Errorf("查询人员所属部门失败：%w", err)
	}
	return ids, nil
}

func fillProvisionDepartmentNames(ctx context.Context, row *DingTalkProvisionPreviewRow) error {
	var departments []*odm_model.Department
	err := db.GetEngine(ctx).Table("odm_department").Alias("d").
		Join("INNER", []string{"odm_department_member", "m"}, "m.department_id = d.id").
		Where("m.employee_id = ?", row.EmployeeID).
		Select("d.*").
		Asc("d.sort_order", "d.id").
		Find(&departments)
	if err != nil {
		return fmt.Errorf("查询人员部门失败：%w", err)
	}
	names := make([]string, 0, len(departments))
	for _, department := range departments {
		names = append(names, department.Name)
	}
	row.DepartmentNames = names
	return nil
}

func listAllDingTalkDeptProvisions(ctx context.Context) ([]*odm_model.DingTalkDeptProvision, error) {
	items := make([]*odm_model.DingTalkDeptProvision, 0)
	if err := db.GetEngine(ctx).Asc("id").Find(&items); err != nil {
		return nil, fmt.Errorf("查询部门开通规则失败：%w", err)
	}
	return items, nil
}

func requireActiveDepartment(ctx context.Context, departmentID int64) (*odm_model.Department, error) {
	department, err := GetDepartment(ctx, departmentID)
	if err != nil {
		return nil, err
	}
	if department.Status != orgActive {
		return nil, invalidOrg("部门已停用，不能开通账号")
	}
	return department, nil
}

func validateProvisionRoleIDs(ctx context.Context, roleIDs []int64) ([]int64, error) {
	ids := normalizeRoleIDs(roleIDs)
	if len(ids) == 0 {
		return nil, invalidOrg("请选择至少一个默认角色")
	}
	for _, id := range ids {
		role, err := odm_model.GetRoleByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if role == nil {
			return nil, invalidOrg("默认角色不存在")
		}
		if role.IsBuiltinSystemAdmin() {
			return nil, invalidOrg("部门默认角色不能包含系统管理员")
		}
		if !role.Enabled {
			return nil, invalidOrg("默认角色已停用，不能用于开通账号")
		}
	}
	return ids, nil
}

func normalizeRoleIDs(roleIDs []int64) []int64 {
	seen := make(map[int64]bool, len(roleIDs))
	ids := make([]int64, 0, len(roleIDs))
	for _, id := range roleIDs {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func sameRoleIDSet(a, b []int64) bool {
	left, right := normalizeRoleIDs(a), normalizeRoleIDs(b)
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func generateDingTalkProvisionPassword() (string, error) {
	n := setting.MinPasswordLength
	if n < 12 {
		n = 12
	}
	return password.Generate(n)
}

// ListDingTalkProvisionRoles returns enabled roles that may be used as
// department defaults. The built-in system administrator is excluded.
func ListDingTalkProvisionRoles(ctx context.Context) ([]*odm_model.Role, error) {
	roles, err := odm_model.ListAllRoles(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]*odm_model.Role, 0, len(roles))
	for _, role := range roles {
		if role == nil || !role.Enabled || role.IsBuiltinSystemAdmin() {
			continue
		}
		items = append(items, role)
	}
	return items, nil
}

// GetDingTalkDeptProvisionSettings loads the saved rule and default roles of a department.
func GetDingTalkDeptProvisionSettings(ctx context.Context, departmentID int64) (*odm_model.DingTalkDeptProvision, []int64, error) {
	rule, err := odm_model.GetDingTalkDeptProvisionByDepartment(ctx, departmentID)
	if err != nil {
		return nil, nil, err
	}
	if rule == nil {
		return nil, nil, nil
	}
	roleIDs, err := odm_model.ListDingTalkDeptProvisionRoleIDs(ctx, rule.ID)
	if err != nil {
		return nil, nil, err
	}
	return rule, roleIDs, nil
}

// DingTalkProvisionCategoryLabel is the Chinese name of a preview or execute category.
func DingTalkProvisionCategoryLabel(category string) string {
	switch category {
	case DingTalkProvisionCreateAndBind:
		return "创建并绑定"
	case DingTalkProvisionBindExisting:
		return "绑定已有账号"
	case DingTalkProvisionAlreadyBound:
		return "已绑定"
	case DingTalkProvisionConflict:
		return "冲突待处理"
	case DingTalkProvisionPendingManual:
		return "待手动开通"
	default:
		return category
	}
}

func (r *DingTalkProvisionPreviewRow) CategoryLabel() string {
	if r == nil {
		return ""
	}
	return DingTalkProvisionCategoryLabel(r.Category)
}

func (r *DingTalkProvisionPreviewRow) CanExecute() bool {
	return r != nil && r.Category != DingTalkProvisionConflict && r.Category != DingTalkProvisionPendingManual
}

func (r *DingTalkProvisionExecuteResult) CategoryLabel() string {
	if r == nil {
		return ""
	}
	return DingTalkProvisionCategoryLabel(r.Category)
}

// AutoProvisionDingTalkNewMembers runs after a successful directory sync.
// It only creates and binds new in-service members of departments whose
// auto-provision switch is on. Conflicts and "bind existing" rows are left
// for an administrator. Failures are returned after all rules are attempted
// and must not roll back the directory sync. Generated passwords are not
// returned or logged.
func AutoProvisionDingTalkNewMembers(ctx context.Context, doer *user_model.User) (int, int, error) {
	if err := requireDingTalkProvisionIdle(ctx); err != nil {
		return 0, 0, err
	}
	rules, err := odm_model.ListAutoEnabledDingTalkDeptProvisions(ctx)
	if err != nil {
		return 0, 0, err
	}
	created, failed := 0, 0
	var first error
	for _, rule := range rules {
		if rule == nil {
			continue
		}
		ruleDoer := doer
		if ruleDoer == nil && rule.UpdatedBy > 0 {
			if user, userErr := user_model.GetUserByID(ctx, rule.UpdatedBy); userErr == nil {
				ruleDoer = user
			}
		}
		roleIDs, err := odm_model.ListDingTalkDeptProvisionRoleIDs(ctx, rule.ID)
		if err != nil {
			failed++
			if first == nil {
				first = err
			}
			continue
		}
		preview, err := PreviewDingTalkDeptProvision(ctx, DingTalkProvisionRuleInput{
			DepartmentID:         rule.DepartmentID,
			IncludeDescendants:   rule.IncludeDescendants,
			AutoEnabled:          true,
			RoleIDs:              roleIDs,
			SkipPlaceholderEmail: true,
		})
		if err != nil {
			failed++
			if first == nil {
				first = err
			}
			continue
		}
		for _, row := range preview.Rows {
			if row == nil || row.Category != DingTalkProvisionCreateAndBind {
				continue
			}
			if row.EmailGenerated || strings.HasSuffix(strings.ToLower(strings.TrimSpace(row.Email)), "@"+dingTalkPlaceholderEmailDomain) {
				continue
			}
			result := executeDingTalkProvisionItem(ctx, ruleDoer, preview.RoleIDs, DingTalkProvisionExecuteItem{
				EmployeeID: row.EmployeeID,
				Category:   DingTalkProvisionCreateAndBind,
			}, row)
			result.InitialPassword = ""
			if result.OK {
				created++
			} else {
				failed++
				if first == nil && result.Reason != "" {
					first = fmt.Errorf("部门 %d 人员 %d：%s", rule.DepartmentID, row.EmployeeID, result.Reason)
				}
			}
		}
	}
	return created, failed, first
}
