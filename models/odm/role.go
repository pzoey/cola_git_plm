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
)

// Built-in role codes. Only the system administrator keeps full menu access; the
// other built-in roles start without menus and are configured by administrators.
const (
	RoleCodeSystemAdmin     = "system_admin"
	RoleCodeEnterpriseAdmin = "enterprise_admin"
	RoleCodeSales           = "sales"
	RoleCodeSalesManager    = "sales_manager"
	RoleCodeRND             = "rnd"
	RoleCodeProductOwner    = "product_owner"
	RoleCodePurchaser       = "purchaser"
	RoleCodeStaff           = "staff"
)

// Role is a configurable RBAC role. Roles control which menus a user can open;
// business data scope stays with the data permission resolvers, and department
// or business team membership is independent from role assignment.
type Role struct {
	ID int64 `xorm:"pk autoincr"`

	Code        string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	Name        string `xorm:"VARCHAR(255) NOT NULL"`
	Description string `xorm:"VARCHAR(1000)"`

	Enabled   bool `xorm:"NOT NULL DEFAULT true"`
	IsSystem  bool `xorm:"NOT NULL DEFAULT false"`
	SortOrder int  `xorm:"NOT NULL DEFAULT 0 INDEX"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (Role) TableName() string {
	return "odm_role"
}

// IsBuiltinSystemAdmin reports whether the role is the built-in system
// administrator role, which always keeps the complete menu and data access.
func (r *Role) IsBuiltinSystemAdmin() bool {
	return r.Code == RoleCodeSystemAdmin
}

// UserRole assigns one role to one Gitea user account. It is a pure relation
// table: no login identity is created here.
type UserRole struct {
	ID int64 `xorm:"pk autoincr"`

	UserID int64 `xorm:"NOT NULL UNIQUE(user_role)"`
	RoleID int64 `xorm:"NOT NULL UNIQUE(user_role) INDEX"`

	CreatedBy int64 `xorm:"NOT NULL DEFAULT 0"`

	CreatedAt time.Time `xorm:"created"`
}

func (UserRole) TableName() string {
	return "odm_user_role"
}

func init() {
	db.RegisterModel(new(Role))
	db.RegisterModel(new(UserRole))
}

// RoleListOptions filters the role list. Page and PageSize use the same
// semantics as the admin page: 1-based page index and a fixed page size.
type RoleListOptions struct {
	Keyword  string
	Enabled  string
	Page     int
	PageSize int
}

func (opts RoleListOptions) normalize() RoleListOptions {
	opts.Keyword = strings.TrimSpace(opts.Keyword)
	if opts.Page <= 0 {
		opts.Page = 1
	}
	if opts.PageSize <= 0 {
		opts.PageSize = 20
	}
	if opts.Enabled != "enabled" && opts.Enabled != "disabled" {
		opts.Enabled = ""
	}
	return opts
}

func ListRoles(ctx context.Context, opts RoleListOptions) ([]*Role, int64, error) {
	opts = opts.normalize()

	countQuery := db.GetEngine(ctx).Table("odm_role")
	listQuery := db.GetEngine(ctx).Table("odm_role")

	if opts.Keyword != "" {
		like := "%" + strings.ToLower(opts.Keyword) + "%"
		condition := "(LOWER(code) LIKE ? OR LOWER(name) LIKE ? OR LOWER(description) LIKE ?)"
		countQuery = countQuery.Where(condition, like, like, like)
		listQuery = listQuery.Where(condition, like, like, like)
	}
	switch opts.Enabled {
	case "enabled":
		countQuery = countQuery.And("enabled = ?", true)
		listQuery = listQuery.And("enabled = ?", true)
	case "disabled":
		countQuery = countQuery.And("enabled = ?", false)
		listQuery = listQuery.And("enabled = ?", false)
	}

	total, err := countQuery.Count(new(Role))
	if err != nil {
		return nil, 0, fmt.Errorf("统计角色失败: %w", err)
	}

	items := make([]*Role, 0, opts.PageSize)
	if err := listQuery.OrderBy("sort_order ASC, id ASC").
		Limit(opts.PageSize, (opts.Page-1)*opts.PageSize).
		Find(&items); err != nil {
		return nil, 0, fmt.Errorf("查询角色失败: %w", err)
	}
	return items, total, nil
}

// ListAllRoles returns every role ordered for pickers and member forms.
func ListAllRoles(ctx context.Context) ([]*Role, error) {
	items := make([]*Role, 0, 16)
	if err := db.GetEngine(ctx).OrderBy("sort_order ASC, id ASC").Find(&items); err != nil {
		return nil, fmt.Errorf("查询角色失败: %w", err)
	}
	return items, nil
}

func GetRoleByID(ctx context.Context, id int64) (*Role, error) {
	if id <= 0 {
		return nil, nil
	}
	role := new(Role)
	has, err := db.GetEngine(ctx).ID(id).Get(role)
	if err != nil {
		return nil, fmt.Errorf("查询角色失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return role, nil
}

func GetRoleByCode(ctx context.Context, code string) (*Role, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, nil
	}
	role := new(Role)
	has, err := db.GetEngine(ctx).Where("code = ?", code).Get(role)
	if err != nil {
		return nil, fmt.Errorf("查询角色失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return role, nil
}

// RoleCodeExists reports whether another role already uses the code.
func RoleCodeExists(ctx context.Context, code string, excludeID int64) (bool, error) {
	sess := db.GetEngine(ctx).Where("code = ?", strings.TrimSpace(code))
	if excludeID > 0 {
		sess = sess.And("id <> ?", excludeID)
	}
	count, err := sess.Count(new(Role))
	if err != nil {
		return false, fmt.Errorf("检查角色编码失败: %w", err)
	}
	return count > 0, nil
}

func CreateRole(ctx context.Context, role *Role) error {
	if _, err := db.GetEngine(ctx).Insert(role); err != nil {
		return fmt.Errorf("创建角色失败: %w", err)
	}
	return nil
}

// UpdateRole updates the editable fields of a role. The code is immutable once
// created, so relations and authorizations stay valid.
func UpdateRole(ctx context.Context, role *Role) error {
	if _, err := db.GetEngine(ctx).ID(role.ID).
		Cols("name", "description", "enabled", "sort_order").
		Update(role); err != nil {
		return fmt.Errorf("更新角色失败: %w", err)
	}
	return nil
}

// SetRoleEnabled switches a role on or off without touching its grants.
func SetRoleEnabled(ctx context.Context, roleID int64, enabled bool) error {
	if _, err := db.GetEngine(ctx).ID(roleID).Cols("enabled").Update(&Role{Enabled: enabled}); err != nil {
		return fmt.Errorf("更新角色状态失败: %w", err)
	}
	return nil
}

// DeleteRole removes a custom role together with its relations. Built-in roles
// must be rejected by the service before calling this function.
func DeleteRole(ctx context.Context, roleID int64) error {
	return db.WithTx(ctx, func(ctx context.Context) error {
		if _, err := db.GetEngine(ctx).Where("role_id = ?", roleID).Delete(new(UserRole)); err != nil {
			return fmt.Errorf("删除角色成员关系失败: %w", err)
		}
		if _, err := db.GetEngine(ctx).Where("role_id = ?", roleID).Delete(new(RoleMenu)); err != nil {
			return fmt.Errorf("删除角色菜单关系失败: %w", err)
		}
		if _, err := db.GetEngine(ctx).ID(roleID).Delete(new(Role)); err != nil {
			return fmt.Errorf("删除角色失败: %w", err)
		}
		return nil
	})
}

// CountRoleMembers returns the number of users assigned to the role.
func CountRoleMembers(ctx context.Context, roleID int64) (int64, error) {
	count, err := db.GetEngine(ctx).Where("role_id = ?", roleID).Count(new(UserRole))
	if err != nil {
		return 0, fmt.Errorf("统计角色成员失败: %w", err)
	}
	return count, nil
}

// CountRoleMembersByRoleIDs returns the member count of every requested role in
// one query, so the list page does not run a query per row.
func CountRoleMembersByRoleIDs(ctx context.Context, roleIDs []int64) (map[int64]int64, error) {
	counts := make(map[int64]int64, len(roleIDs))
	if len(roleIDs) == 0 {
		return counts, nil
	}
	type row struct {
		RoleID int64 `xorm:"role_id"`
		Total  int64 `xorm:"total"`
	}
	rows := make([]row, 0, len(roleIDs))
	if err := db.GetEngine(ctx).Table("odm_user_role").
		Select("role_id, COUNT(*) AS total").
		In("role_id", roleIDs).
		GroupBy("role_id").
		Find(&rows); err != nil {
		return nil, fmt.Errorf("统计角色成员失败: %w", err)
	}
	for _, r := range rows {
		counts[r.RoleID] = r.Total
	}
	return counts, nil
}

// ListRoleMemberIDs returns the user IDs assigned to one role.
func ListRoleMemberIDs(ctx context.Context, roleID int64) ([]int64, error) {
	userIDs := make([]int64, 0, 16)
	if err := db.GetEngine(ctx).Table("odm_user_role").
		Where("role_id = ?", roleID).
		OrderBy("user_id ASC").
		Cols("user_id").
		Find(&userIDs); err != nil {
		return nil, fmt.Errorf("查询角色成员失败: %w", err)
	}
	return userIDs, nil
}

// ListUserRoleIDs returns the role IDs assigned to one user.
func ListUserRoleIDs(ctx context.Context, userID int64) ([]int64, error) {
	roleIDs := make([]int64, 0, 4)
	if err := db.GetEngine(ctx).Table("odm_user_role").
		Where("user_id = ?", userID).
		Cols("role_id").
		Find(&roleIDs); err != nil {
		return nil, fmt.Errorf("查询用户角色失败: %w", err)
	}
	return roleIDs, nil
}

// ListRolesByUserID returns the enabled roles of one user.
// It loads relation IDs first, then reads odm_role by primary key, so a join
// cannot overwrite role fields with columns from odm_user_role.
func ListRolesByUserID(ctx context.Context, userID int64) ([]*Role, error) {
	if userID <= 0 {
		return nil, nil
	}
	roleIDs, err := ListUserRoleIDs(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(roleIDs) == 0 {
		return nil, nil
	}
	roles := make([]*Role, 0, len(roleIDs))
	if err := db.GetEngine(ctx).
		Where("enabled = ?", true).
		In("id", roleIDs).
		OrderBy("sort_order ASC, id ASC").
		Find(&roles); err != nil {
		return nil, fmt.Errorf("查询用户角色失败: %w", err)
	}
	return roles, nil
}

// UserHoldsRoleCode reports whether one user currently holds the enabled role
// with the given code. It is the single lookup used to recognize the built-in
// system administrator role outside the menu configuration pages.
func UserHoldsRoleCode(ctx context.Context, userID int64, code string) (bool, error) {
	if userID <= 0 || strings.TrimSpace(code) == "" {
		return false, nil
	}
	ok, err := db.GetEngine(ctx).Table("odm_user_role").
		Join("INNER", "odm_role", "odm_role.id = odm_user_role.role_id").
		Where("odm_user_role.user_id = ?", userID).
		And("odm_role.enabled = ?", true).
		And("odm_role.code = ?", code).
		Exist(new(UserRole))
	if err != nil {
		return false, fmt.Errorf("查询用户角色失败: %w", err)
	}
	return ok, nil
}

// ListRolesByUserIDs returns the assigned roles of several users in one round of
// queries, so the assignment list page does not run a query per row. Disabled
// roles are kept so the page can label them as stopped. Relations and role
// rows are loaded separately: a single join into a custom struct was leaving
// code, name and enabled empty on the list page.
func ListRolesByUserIDs(ctx context.Context, userIDs []int64) (map[int64][]*Role, error) {
	result := make(map[int64][]*Role, len(userIDs))
	if len(userIDs) == 0 {
		return result, nil
	}
	type userRoleRef struct {
		UserID int64
		RoleID int64
	}
	refs := make([]userRoleRef, 0, len(userIDs)*2)
	if err := db.GetEngine(ctx).Table("odm_user_role").
		In("user_id", userIDs).
		Cols("user_id", "role_id").
		Find(&refs); err != nil {
		return nil, fmt.Errorf("查询用户角色失败: %w", err)
	}
	if len(refs) == 0 {
		return result, nil
	}
	roleIDs := make([]int64, 0, len(refs))
	seen := make(map[int64]struct{}, len(refs))
	for _, ref := range refs {
		if _, ok := seen[ref.RoleID]; ok {
			continue
		}
		seen[ref.RoleID] = struct{}{}
		roleIDs = append(roleIDs, ref.RoleID)
	}
	roles := make([]*Role, 0, len(roleIDs))
	if err := db.GetEngine(ctx).In("id", roleIDs).Find(&roles); err != nil {
		return nil, fmt.Errorf("查询用户角色失败: %w", err)
	}
	byID := make(map[int64]*Role, len(roles))
	for _, role := range roles {
		byID[role.ID] = role
	}
	for _, ref := range refs {
		role, ok := byID[ref.RoleID]
		if !ok {
			continue
		}
		result[ref.UserID] = append(result[ref.UserID], role)
	}
	for userID, list := range result {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].SortOrder != list[j].SortOrder {
				return list[i].SortOrder < list[j].SortOrder
			}
			return list[i].ID < list[j].ID
		})
		result[userID] = list
	}
	return result, nil
}

// AddUserRole assigns one role to one user and reports whether a new relation
// was inserted. Repeated submissions stay idempotent.
func AddUserRole(ctx context.Context, userID, roleID, createdBy int64) (bool, error) {
	if userID <= 0 || roleID <= 0 {
		return false, fmt.Errorf("用户和角色都不能为空")
	}
	exists, err := db.GetEngine(ctx).Where("user_id = ? AND role_id = ?", userID, roleID).Exist(new(UserRole))
	if err != nil {
		return false, fmt.Errorf("查询用户角色失败: %w", err)
	}
	if exists {
		return false, nil
	}
	if _, err := db.GetEngine(ctx).Insert(&UserRole{UserID: userID, RoleID: roleID, CreatedBy: createdBy}); err != nil {
		return false, fmt.Errorf("分配角色失败: %w", err)
	}
	return true, nil
}

// RemoveUserRole removes one role from one user.
func RemoveUserRole(ctx context.Context, userID, roleID int64) error {
	if _, err := db.GetEngine(ctx).Where("user_id = ? AND role_id = ?", userID, roleID).Delete(new(UserRole)); err != nil {
		return fmt.Errorf("移除角色失败: %w", err)
	}
	return nil
}

// ReplaceUserRoles makes the given role IDs the complete role set of one user.
// It compares against the stored relations, so submitting the same set twice
// performs no writes and keeps concurrent administrators from duplicating rows.
func ReplaceUserRoles(ctx context.Context, userID int64, roleIDs []int64, createdBy int64) error {
	if userID <= 0 {
		return fmt.Errorf("用户不能为空")
	}
	wanted := make(map[int64]struct{}, len(roleIDs))
	for _, id := range roleIDs {
		if id > 0 {
			wanted[id] = struct{}{}
		}
	}

	return db.WithTx(ctx, func(ctx context.Context) error {
		current := make([]int64, 0, len(wanted))
		if err := db.GetEngine(ctx).Table("odm_user_role").Where("user_id = ?", userID).Cols("role_id").Find(&current); err != nil {
			return fmt.Errorf("查询用户角色失败: %w", err)
		}
		currentSet := make(map[int64]struct{}, len(current))
		for _, id := range current {
			currentSet[id] = struct{}{}
		}

		for id := range wanted {
			if _, ok := currentSet[id]; ok {
				continue
			}
			if _, err := db.GetEngine(ctx).Insert(&UserRole{UserID: userID, RoleID: id, CreatedBy: createdBy}); err != nil {
				return fmt.Errorf("分配角色失败: %w", err)
			}
		}
		removals := make([]int64, 0, len(current))
		for _, id := range current {
			if _, ok := wanted[id]; !ok {
				removals = append(removals, id)
			}
		}
		if len(removals) > 0 {
			if _, err := db.GetEngine(ctx).Where("user_id = ?", userID).In("role_id", removals).Delete(new(UserRole)); err != nil {
				return fmt.Errorf("移除角色失败: %w", err)
			}
		}
		return nil
	})
}
