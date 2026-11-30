// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
)

var (
	// ErrRoleNotFound marks an unknown role identifier.
	ErrRoleNotFound = errors.New("角色不存在")
	// ErrRoleCodeExists marks a duplicate role code.
	ErrRoleCodeExists = errors.New("角色编码已存在")
	// ErrRoleProtected marks an operation refused for a built-in role.
	ErrRoleProtected = errors.New("系统内置角色不能删除或停用")
	// ErrRoleMenuReadOnly marks a refused menu change on the system administrator.
	ErrRoleMenuReadOnly = errors.New("系统管理员角色始终拥有全部菜单，不能单独配置")
	// ErrRoleValidation marks an invalid role payload.
	ErrRoleValidation = errors.New("角色信息不完整")
)

// roleCodePattern keeps role codes stable and readable in URLs and audit logs.
var roleCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,63}$`)

// builtinRoleSeed is the idempotent initial role set. Only the system
// administrator gets menu access by definition; the other built-in roles start
// without grants, and an administrator can fill their default menus from the
// role page (see builtinRoleDefaultMenus). No user is seeded here: role
// assignment always stays a manual, explicit action.
type builtinRoleSeed struct {
	Code        string
	Name        string
	Description string
	SortOrder   int
}

var builtinRoleSeeds = []builtinRoleSeed{
	{
		Code:        odm_model.RoleCodeSystemAdmin,
		Name:        "系统管理员",
		Description: "拥有全部菜单与全部业务数据访问权限，不能删除或停用。",
		SortOrder:   10,
	},
	{
		Code:        odm_model.RoleCodeEnterpriseAdmin,
		Name:        "企业管理员",
		Description: "企业管理角色，可在角色管理中补齐默认菜单，业务数据范围仍按数据权限配置决定。",
		SortOrder:   20,
	},
	{
		Code:        odm_model.RoleCodeSales,
		Name:        "销售人员",
		Description: "销售岗位角色，可在角色管理中补齐默认菜单，也可由管理员调整。",
		SortOrder:   30,
	},
	{
		Code:        odm_model.RoleCodeSalesManager,
		Name:        "销售负责人",
		Description: "销售管理岗位角色，可在角色管理中补齐默认菜单，也可由管理员调整。",
		SortOrder:   40,
	},
	{
		Code:        odm_model.RoleCodeRND,
		Name:        "研发人员",
		Description: "研发岗位角色，可在角色管理中补齐默认菜单，也可由管理员调整。",
		SortOrder:   50,
	},
	{
		Code:        odm_model.RoleCodeProductOwner,
		Name:        "产品负责人",
		Description: "产品负责人角色，可在角色管理中补齐默认菜单，也可由管理员调整。",
		SortOrder:   60,
	},
	{
		Code:        odm_model.RoleCodePurchaser,
		Name:        "采购人员",
		Description: "采购岗位角色，可在角色管理中补齐默认菜单，也可由管理员调整。",
		SortOrder:   70,
	},
	{
		Code:        odm_model.RoleCodeStaff,
		Name:        "普通员工",
		Description: "普通员工角色，可在角色管理中补齐默认菜单，也可由管理员调整。",
		SortOrder:   80,
	},
}

// InitializeRoles creates the built-in roles once. Existing rows are left
// untouched so an administrator's rename, enable switch or menu configuration is
// never overwritten by a restart, and no user or business data is removed.
func InitializeRoles(ctx context.Context) error {
	if !setting.InstallLock {
		return nil
	}

	created, existing := 0, 0
	if err := func() error {
		for _, seed := range builtinRoleSeeds {
			current, err := odm_model.GetRoleByCode(ctx, seed.Code)
			if err != nil {
				return err
			}
			if current != nil {
				existing++
				continue
			}
			role := &odm_model.Role{
				Code:        seed.Code,
				Name:        seed.Name,
				Description: seed.Description,
				Enabled:     true,
				IsSystem:    true,
				SortOrder:   seed.SortOrder,
			}
			if err := odm_model.CreateRole(ctx, role); err != nil {
				return fmt.Errorf("初始化角色 %s 失败: %w", seed.Code, err)
			}
			created++
		}
		return nil
	}(); err != nil {
		return err
	}

	log.Info("ODM roles initialized: total=%d created=%d existing=%d", len(builtinRoleSeeds), created, existing)
	return nil
}

// RoleListItem is one row of the role list page.
type RoleListItem struct {
	Role        *odm_model.Role
	MemberCount int64
	MenuCount   int64
}

// ListRoles returns the page of roles with their member and menu counts.
func ListRoles(ctx context.Context, opts odm_model.RoleListOptions) ([]*RoleListItem, int64, error) {
	roles, total, err := odm_model.ListRoles(ctx, opts)
	if err != nil {
		return nil, 0, err
	}
	if len(roles) == 0 {
		return nil, total, nil
	}

	roleIDs := make([]int64, 0, len(roles))
	for _, role := range roles {
		roleIDs = append(roleIDs, role.ID)
	}
	memberCounts, err := odm_model.CountRoleMembersByRoleIDs(ctx, roleIDs)
	if err != nil {
		return nil, 0, err
	}

	items := make([]*RoleListItem, 0, len(roles))
	for _, role := range roles {
		menuCount := int64(0)
		if !role.IsBuiltinSystemAdmin() {
			menuCount, err = odm_model.CountRoleMenus(ctx, role.ID)
			if err != nil {
				return nil, 0, err
			}
		}
		items = append(items, &RoleListItem{Role: role, MemberCount: memberCounts[role.ID], MenuCount: menuCount})
	}
	return items, total, nil
}

// RoleInput is the payload of the create / edit role form.
type RoleInput struct {
	Code        string
	Name        string
	Description string
	Enabled     bool
	SortOrder   int
}

func (input *RoleInput) normalize() {
	input.Code = strings.TrimSpace(input.Code)
	input.Name = strings.TrimSpace(input.Name)
	input.Description = strings.TrimSpace(input.Description)
}

// Validate checks the fields shared by create and edit.
func (input *RoleInput) Validate() error {
	if input.Name == "" {
		return fmt.Errorf("%w: 请填写角色名称", ErrRoleValidation)
	}
	if utf8.RuneCountInString(input.Name) > 255 {
		return fmt.Errorf("%w: 角色名称不能超过 255 个字符", ErrRoleValidation)
	}
	if utf8.RuneCountInString(input.Description) > 1000 {
		return fmt.Errorf("%w: 角色描述不能超过 1000 个字符", ErrRoleValidation)
	}
	if input.Code != "" && !roleCodePattern.MatchString(input.Code) {
		return fmt.Errorf("%w: 角色编码只能包含小写字母、数字和下划线，并以字母开头", ErrRoleValidation)
	}
	return nil
}

// CreateRole adds a custom role. The code is unique and can not be changed later.
func CreateRole(ctx context.Context, doer *user_model.User, input RoleInput) (*odm_model.Role, error) {
	input.normalize()
	if err := input.Validate(); err != nil {
		return nil, err
	}
	if input.Code == "" {
		return nil, fmt.Errorf("%w: 请填写角色编码", ErrRoleValidation)
	}
	if isReservedRoleCode(input.Code) {
		return nil, fmt.Errorf("%w: 角色编码 %s 为系统保留编码", ErrRoleValidation, input.Code)
	}
	exists, err := odm_model.RoleCodeExists(ctx, input.Code, 0)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, ErrRoleCodeExists
	}

	role := &odm_model.Role{
		Code:        input.Code,
		Name:        input.Name,
		Description: input.Description,
		Enabled:     input.Enabled,
		IsSystem:    false,
		SortOrder:   input.SortOrder,
	}
	if err := odm_model.CreateRole(ctx, role); err != nil {
		return nil, err
	}
	RecordRoleChange(ctx, doer, role, "create")
	return role, nil
}

// UpdateRoleInput is the payload of the role edit form; the code is read-only.
type UpdateRoleInput struct {
	Name        string
	Description string
	Enabled     bool
	SortOrder   int
}

// UpdateRole saves the editable fields of a role.
func UpdateRole(ctx context.Context, doer *user_model.User, roleID int64, input UpdateRoleInput) (*odm_model.Role, error) {
	role, err := odm_model.GetRoleByID(ctx, roleID)
	if err != nil {
		return nil, err
	}
	if role == nil {
		return nil, ErrRoleNotFound
	}

	payload := RoleInput{
		Code:        role.Code,
		Name:        input.Name,
		Description: input.Description,
		Enabled:     input.Enabled,
		SortOrder:   input.SortOrder,
	}
	payload.normalize()
	if err := payload.Validate(); err != nil {
		return nil, err
	}
	if role.IsBuiltinSystemAdmin() && !input.Enabled {
		return nil, fmt.Errorf("%w: 系统管理员角色必须保持启用", ErrRoleProtected)
	}

	before := *role
	role.Name = payload.Name
	role.Description = payload.Description
	role.SortOrder = input.SortOrder
	if !role.IsBuiltinSystemAdmin() {
		role.Enabled = input.Enabled
	}
	if err := odm_model.UpdateRole(ctx, role); err != nil {
		return nil, err
	}
	RecordRoleChange(ctx, doer, role, "update", "before_name", before.Name, "before_enabled", before.Enabled)
	return role, nil
}

// SetRoleEnabled switches a role on or off. The built-in system administrator
// role can not be switched off.
func SetRoleEnabled(ctx context.Context, doer *user_model.User, roleID int64, enabled bool) error {
	role, err := odm_model.GetRoleByID(ctx, roleID)
	if err != nil {
		return err
	}
	if role == nil {
		return ErrRoleNotFound
	}
	if role.IsBuiltinSystemAdmin() && !enabled {
		return fmt.Errorf("%w: 系统管理员角色必须保持启用", ErrRoleProtected)
	}
	if err := odm_model.SetRoleEnabled(ctx, roleID, enabled); err != nil {
		return err
	}
	RecordRoleChange(ctx, doer, role, "status", "enabled", enabled)
	return nil
}

// DeleteRole removes a custom role. Built-in roles are protected.
func DeleteRole(ctx context.Context, doer *user_model.User, roleID int64) error {
	role, err := odm_model.GetRoleByID(ctx, roleID)
	if err != nil {
		return err
	}
	if role == nil {
		return ErrRoleNotFound
	}
	if role.IsSystem {
		return fmt.Errorf("%w: 角色 %s 由系统内置", ErrRoleProtected, role.Name)
	}
	if err := odm_model.DeleteRole(ctx, roleID); err != nil {
		return err
	}
	RecordRoleChange(ctx, doer, role, "delete")
	return nil
}

// ListRoleMembers returns the users assigned to one role.
func ListRoleMembers(ctx context.Context, roleID int64) ([]*user_model.User, error) {
	userIDs, err := odm_model.ListRoleMemberIDs(ctx, roleID)
	if err != nil {
		return nil, err
	}
	if len(userIDs) == 0 {
		return nil, nil
	}
	users, err := user_model.GetUsersByIDs(ctx, userIDs)
	if err != nil {
		return nil, fmt.Errorf("查询角色成员失败: %w", err)
	}
	return users, nil
}

// AddRoleMember assigns one role to one user. Repeating the request keeps a
// single relation, so a double submit can not duplicate members.
func AddRoleMember(ctx context.Context, doer *user_model.User, roleID, userID int64) error {
	role, err := odm_model.GetRoleByID(ctx, roleID)
	if err != nil {
		return err
	}
	if role == nil {
		return ErrRoleNotFound
	}
	if !role.Enabled {
		return fmt.Errorf("角色 %s 已停用，请先启用再分配成员", role.Name)
	}
	target, err := user_model.GetUserByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("查询用户失败: %w", err)
	}
	if target == nil {
		return fmt.Errorf("用户不存在")
	}
	createdBy := int64(0)
	if doer != nil {
		createdBy = doer.ID
	}
	created, err := odm_model.AddUserRole(ctx, userID, roleID, createdBy)
	if err != nil {
		return err
	}
	if created {
		RecordRoleChange(ctx, doer, role, "member_add", "user_id", userID)
	}
	return nil
}

// RemoveRoleMember removes one role from one user.
func RemoveRoleMember(ctx context.Context, doer *user_model.User, roleID, userID int64) error {
	role, err := odm_model.GetRoleByID(ctx, roleID)
	if err != nil {
		return err
	}
	if role == nil {
		return ErrRoleNotFound
	}
	if err := odm_model.RemoveUserRole(ctx, userID, roleID); err != nil {
		return err
	}
	RecordRoleChange(ctx, doer, role, "member_remove", "user_id", userID)
	return nil
}

// UserRoleAssignment bundles the data of the user role page.
type UserRoleAssignment struct {
	User        *user_model.User
	Roles       []*odm_model.Role
	AssignedIDs map[int64]bool
}

// GetUserRoleAssignment loads every role together with the current assignment of
// one user.
func GetUserRoleAssignment(ctx context.Context, userID int64) (*UserRoleAssignment, error) {
	user, err := user_model.GetUserByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("查询用户失败: %w", err)
	}
	if user == nil {
		return nil, fmt.Errorf("用户不存在")
	}
	roles, err := odm_model.ListAllRoles(ctx)
	if err != nil {
		return nil, err
	}
	roleIDs, err := odm_model.ListUserRoleIDs(ctx, userID)
	if err != nil {
		return nil, err
	}
	assigned := make(map[int64]bool, len(roleIDs))
	for _, id := range roleIDs {
		assigned[id] = true
	}
	return &UserRoleAssignment{User: user, Roles: roles, AssignedIDs: assigned}, nil
}

// SetUserRoles replaces the complete role set of one user. Department and
// business team membership are not touched.
func SetUserRoles(ctx context.Context, doer *user_model.User, userID int64, roleIDs []int64) error {
	user, err := user_model.GetUserByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("查询用户失败: %w", err)
	}
	if user == nil {
		return fmt.Errorf("用户不存在")
	}

	validRoles, err := odm_model.ListAllRoles(ctx)
	if err != nil {
		return err
	}
	known := make(map[int64]*odm_model.Role, len(validRoles))
	for _, role := range validRoles {
		known[role.ID] = role
	}
	for _, id := range roleIDs {
		if id <= 0 {
			continue
		}
		role, ok := known[id]
		if !ok {
			return fmt.Errorf("角色 %d 不存在", id)
		}
		if !role.Enabled && !role.IsBuiltinSystemAdmin() {
			return fmt.Errorf("角色 %s 已停用，不能分配", role.Name)
		}
	}

	createdBy := int64(0)
	if doer != nil {
		createdBy = doer.ID
	}
	if err := odm_model.ReplaceUserRoles(ctx, userID, roleIDs, createdBy); err != nil {
		return err
	}
	RecordUserRoleChange(ctx, doer, user, roleIDs)
	return nil
}

// GetRole returns one role by ID, or nil when it does not exist.
func GetRole(ctx context.Context, roleID int64) (*odm_model.Role, error) {
	return odm_model.GetRoleByID(ctx, roleID)
}

// UserRoleRow is one row of the user role list page.
type UserRoleRow struct {
	User  *user_model.User
	Roles []*odm_model.Role
}

// ListUsersWithRoles returns one page of accounts together with their roles, so
// the assignment list stays consistent with the admin account list.
func ListUsersWithRoles(ctx context.Context, keyword string, page, pageSize int) ([]*UserRoleRow, int64, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	users, total, err := user_model.SearchUsers(ctx, user_model.SearchUserOptions{
		Keyword:       strings.TrimSpace(keyword),
		Types:         []user_model.UserType{user_model.UserTypeIndividual},
		ListOptions:   db.ListOptions{Page: page, PageSize: pageSize},
		SearchByEmail: true,
		OrderBy:       db.SearchOrderByAlphabetically,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("查询用户失败: %w", err)
	}
	if len(users) == 0 {
		return nil, total, nil
	}

	userIDs := make([]int64, 0, len(users))
	for _, u := range users {
		userIDs = append(userIDs, u.ID)
	}
	roleMap, err := odm_model.ListRolesByUserIDs(ctx, userIDs)
	if err != nil {
		return nil, 0, err
	}

	rows := make([]*UserRoleRow, 0, len(users))
	for _, u := range users {
		rows = append(rows, &UserRoleRow{User: u, Roles: roleMap[u.ID]})
	}
	return rows, total, nil
}

// RolesOfUser returns the enabled roles of one user for display.
func RolesOfUser(ctx context.Context, userID int64) ([]*odm_model.Role, error) {
	return odm_model.ListRolesByUserID(ctx, userID)
}

// isReservedRoleCode keeps the built-in codes out of the custom role form.
func isReservedRoleCode(code string) bool {
	for _, seed := range builtinRoleSeeds {
		if seed.Code == code {
			return true
		}
	}
	return false
}
