// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"

	"xorm.io/builder"
)

// 本文件是第三阶段“统一数据权限查询及过滤机制”的唯一入口。
//
// 判断顺序固定为：
//  1. 系统管理员：全部数据可见。
//  2. 读取主业务对象的数据权限配置（子对象继承主对象）。
//  3. 没有配置、配置被禁用或配置值非法：视同全员可见，绝不因为缺少配置拒绝访问。
//  4. management：以数据库中的 is_management 当前值为准，非管理层一律不可见，
//     创建者与团队成员身份都不能绕过。
//  5. team：按业务对象自身的业务团队关系过滤。
//  6. department：按业务对象归属人的部门（含下级部门）过滤。
//  7. all：一般业务对象对已登录的组织用户可见；产品相关对象仍受所属机会点边界约束。
//
// T33 ORG-05：team 与 department 范围按「本人 ∪ 下属（部门负责人上下级，见
// org_scope.go）各自的原有范围 ∪ 组织共享规则直接授予的来源范围」计算。
// management、all、系统管理员与基础资料的判断不变，也不被继承；未审批记录
// 仍只对发起人本人可见（scopeWithApproval 只看当前用户）。写操作不放宽。
//
// 列表、详情、搜索、统计、附件与 API 入口都必须经过 CanReadData /
// EnsureCanReadData / DataScopeCond，不允许先全量查询再在 Go 里逐条过滤。

// ErrDataScopeDenied marks a denied data read. Callers translate it into a 404
// so an unauthorized identifier is never confirmed to exist.
var ErrDataScopeDenied = errors.New("无权访问该数据")

// DataScope is the resolved, filterable visibility of one business object for
// one user. It is produced once per request and then used to build the SQL
// condition or to check a single row.
type DataScope struct {
	SystemAdmin      bool // Site/ODM system administrator bypass for product relations.
	ObjectCode       string
	ConfigObjectCode string
	Inherited        bool
	Visibility       string

	// Unrestricted means no row filter is needed.
	Unrestricted bool
	// DenyAll means the object is invisible for this user without querying rows.
	DenyAll bool

	// TeamSupported / DepartmentSupported report whether the configured scope
	// has a real relation to filter on. When it does not, the scope degrades to
	// full visibility instead of locking every user out of the object.
	TeamSupported       bool
	DepartmentSupported bool

	// Source explains the decision for logs and the admin page.
	Source string

	env *dataScopeEnv
}

// dataScopeEnv caches per-request lookups shared by the rule functions.
type dataScopeEnv struct {
	userID int64
	// org is the viewer's organization context (subordinates, T33 ORG-05).
	org        *orgViewer
	deptIDs    []int64
	deptLoaded bool
}

func newDataScopeEnv(ctx context.Context, userID int64) (*dataScopeEnv, error) {
	org, err := loadOrgViewer(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &dataScopeEnv{userID: userID, org: org}, nil
}

// users is the viewer followed by every subordinate: the team rules apply to
// each of them (the viewer's scope is the union of their own scopes).
func (env *dataScopeEnv) users() []int64 {
	if env.org == nil {
		return []int64{env.userID}
	}
	return env.org.userIDs()
}

// dataScopeRule is the SQL-level translation of the team and department scopes
// of one main business object. A nil function means the object has no such
// business relation.
type dataScopeRule struct {
	Team       func(ctx context.Context, env *dataScopeEnv) (builder.Cond, error)
	Department func(ctx context.Context, env *dataScopeEnv) (builder.Cond, error)
}

var dataScopeRules = map[string]dataScopeRule{
	"customer": {
		Team: func(_ context.Context, env *dataScopeEnv) (builder.Cond, error) {
			return customerTeamCond(env.users()), nil
		},
		Department: ownerDepartmentRule("customer"),
	},
	"brand": {
		Team: func(_ context.Context, env *dataScopeEnv) (builder.Cond, error) {
			return builder.In("customer_id", customerTeamCustomerIDsCond(env.users())), nil
		},
		Department: func(ctx context.Context, env *dataScopeEnv) (builder.Cond, error) {
			ownerCond, err := unassignedOrDepartmentUsers(ctx, env, "owner_id")
			if err != nil {
				return nil, err
			}
			return builder.In("customer_id", builder.Select("id").From("odm_customer").Where(ownerCond)), nil
		},
	},
	"project": {
		Team: func(_ context.Context, env *dataScopeEnv) (builder.Cond, error) {
			return projectTeamCond(env.users(), env.userID), nil
		},
		Department: ownerDepartmentRule("project"),
	},
	"lead": {
		Team: func(_ context.Context, env *dataScopeEnv) (builder.Cond, error) {
			return leadTeamCond(env.users(), env.userID), nil
		},
		Department: ownerDepartmentRule("lead"),
	},
	"requirement": {
		Team: func(_ context.Context, env *dataScopeEnv) (builder.Cond, error) {
			return requirementTeamCond(env.users(), env.userID), nil
		},
		Department: ownerDepartmentRule("requirement"),
	},
	"project_task": {
		Team: func(_ context.Context, env *dataScopeEnv) (builder.Cond, error) {
			return projectTaskTeamCondFor(env.users(), env.userID), nil
		},
		Department: ownerDepartmentRule("project_task"),
	},
	"product":         productDataScopeRule("product"),
	"product_version": productDataScopeRule("product_version"),
	"bom":             productDataScopeRule("bom"),
	"product_release": productDataScopeRule("product_release"),
	"commit_workspace": {
		Team:       productDataScopeRule("commit_workspace").Team,
		Department: ownerDepartmentRule("commit_workspace"),
	},
	"material_inquiry": {
		// 询价没有独立团队关系，团队范围保持不支持；部门范围按发起人的部门归属判断。
		Department: ownerDepartmentRule("material_inquiry"),
	},
}

// subObjectParentFK maps a sub object code to the column that references its
// parent row. Sub objects inherit the parent's configuration and filter, so the
// parent condition is applied through this foreign key. Objects whose parent
// chain goes through another sub object are deliberately absent: their pages
// are always reached through an already checked parent.
var subObjectParentFK = map[string]string{
	"customer_team_member":      "customer_id",
	"customer_contact":          "customer_id",
	"lead_followup":             "lead_id",
	"project_team":              "project_id",
	"project_order":             "project_id",
	"project_product":           "project_id",
	"project_milestone":         "project_id",
	"project_log":               "project_id",
	"project_attachment":        "project_id",
	"project_lifecycle_log":     "project_id",
	"project_task_issue":        "task_id",
	"requirement_followup":      "work_item_id",
	"requirement_confirmation":  "work_item_id",
	"requirement_attachment":    "work_item_id",
	"requirement_lead":          "work_item_id",
	"material_inquiry_supplier": "inquiry_id",
	"material_attachment":       "material_id",
}

// lookupBusinessObjectDefinition returns the registered definition of a code.
func lookupBusinessObjectDefinition(objectCode string) (BusinessObjectDefinition, bool) {
	for _, def := range ListBusinessObjectDefinitions() {
		if def.Code == objectCode {
			return def, true
		}
	}
	return BusinessObjectDefinition{}, false
}

// currentManagementFlag reads is_management from the database so a revoked
// management identity takes effect on the very next request instead of waiting
// for the session to be refreshed.
func currentManagementFlag(ctx context.Context, userID int64) (bool, error) {
	if userID <= 0 {
		return false, nil
	}
	flag := struct {
		IsManagement bool `xorm:"is_management"`
	}{}
	exists, err := db.GetEngine(ctx).
		Table("user").
		Where("id = ?", userID).
		Cols("is_management").
		Get(&flag)
	if err != nil {
		return false, fmt.Errorf("读取用户管理层标识失败: %w", err)
	}
	if !exists {
		return false, nil
	}
	return flag.IsManagement, nil
}

// ResolveDataScope computes the visibility of one object for one user. It never
// fails because a configuration is missing: a missing configuration means full
// visibility.
func ResolveDataScope(ctx context.Context, doer *user_model.User, objectCode string) (*DataScope, error) {
	scope := &DataScope{ObjectCode: objectCode, Visibility: odm_model.DataVisibilityAll, Source: "配置缺失按全员可见"}
	if doer == nil || doer.ID <= 0 {
		scope.DenyAll = true
		scope.Source = "未登录"
		return scope, nil
	}
	if doer.IsAdmin {
		scope.SystemAdmin = true
		scope.Unrestricted = true
		scope.Source = "系统管理员"
		return scope, nil
	}

	// The built-in system administrator role also keeps complete data access, so
	// a user configured on the role page is treated like the site administrator.
	holdsSystemAdminRole, err := odm_model.UserHoldsRoleCode(ctx, doer.ID, odm_model.RoleCodeSystemAdmin)
	if err != nil {
		return nil, err
	}
	if holdsSystemAdminRole {
		scope.SystemAdmin = true
		scope.Unrestricted = true
		scope.Source = "系统管理员角色"
		return scope, nil
	}

	def, ok := lookupBusinessObjectDefinition(objectCode)
	if !ok {
		// 未注册的业务对象没有配置入口，视同全员可见，避免新增入口默认锁死。
		scope.Unrestricted = true
		scope.Source = "未注册业务对象按全员可见"
		log.Warn("ODM data scope: unregistered business object %q treated as visible for all users", objectCode)
		return scope, nil
	}

	configCode := def.Code
	if def.ObjectType == odm_model.BusinessObjectTypeSub {
		if def.ParentObjectCode == "" {
			scope.Unrestricted = true
			scope.Source = "子对象缺少所属主对象"
			return scope, nil
		}
		configCode = def.ParentObjectCode
		scope.Inherited = true
	}
	scope.ConfigObjectCode = configCode

	// T33 D4: owner-less master data (material, supplier, category) is always
	// visible to everyone; a stored configuration is ignored.
	if IsBaseDataObject(configCode) {
		scope.Unrestricted = true
		scope.Source = "基础资料全员可见"
		return scope, nil
	}

	config, err := odm_model.GetDataRightConfigByObjectCode(ctx, configCode)
	if err != nil {
		return nil, err
	}
	if config != nil && config.Enabled && odm_model.IsValidDataVisibility(config.Visibility) {
		scope.Visibility = config.Visibility
		scope.Source = "数据权限配置"
	}

	rule := dataScopeRules[configCode]
	scope.TeamSupported = rule.Team != nil
	scope.DepartmentSupported = rule.Department != nil

	switch scope.Visibility {
	case odm_model.DataVisibilityAll:
		scope.Unrestricted = true
	case odm_model.DataVisibilityManagement:
		management, err := currentManagementFlag(ctx, doer.ID)
		if err != nil {
			return nil, err
		}
		if management {
			scope.Unrestricted = true
			scope.Source = "管理层"
		} else {
			scope.DenyAll = true
			scope.Source = "当前非管理层"
		}
	case odm_model.DataVisibilityTeam:
		if !scope.TeamSupported {
			scope.Unrestricted = true
			scope.Source = "业务对象没有团队关系，按全员可见"
			log.Warn("ODM data scope: object %q is configured as team but has no team relation; falling back to all users", configCode)
		}
	case odm_model.DataVisibilityDepartment:
		if !scope.DepartmentSupported {
			scope.Unrestricted = true
			scope.Source = "业务对象没有部门归属字段，按全员可见"
			log.Warn("ODM data scope: object %q is configured as department but has no department anchor; falling back to all users", configCode)
		}
	default:
		scope.Unrestricted = true
	}
	return scope, nil
}

// Cond builds the SQL condition of the scope on the object's own table. A nil
// condition means the query must not be filtered.
func (scope *DataScope) Cond(ctx context.Context, doer *user_model.User) (builder.Cond, error) {
	if scope == nil {
		return nil, nil
	}
	if scope.DenyAll {
		return builder.Expr("1 = 0"), nil
	}
	if scope.Unrestricted {
		return nil, nil
	}
	if doer == nil || doer.ID <= 0 {
		return builder.Expr("1 = 0"), nil
	}
	rule := dataScopeRules[scope.ConfigObjectCode]
	env, err := scope.environment(ctx, doer)
	if err != nil {
		return nil, err
	}

	var cond builder.Cond
	switch scope.Visibility {
	case odm_model.DataVisibilityTeam:
		if rule.Team == nil {
			return nil, nil
		}
		cond, err = rule.Team(ctx, env)
	case odm_model.DataVisibilityDepartment:
		if rule.Department == nil {
			return nil, nil
		}
		cond, err = rule.Department(ctx, env)
	default:
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// T33 ORG-04/05: rows shared by an enabled organization share rule.
	shared, err := env.org.sharedCond(ctx, scope.ConfigObjectCode)
	if err != nil {
		return nil, err
	}
	if shared != nil {
		cond = builder.Or(cond, shared)
	}
	return cond, nil
}

// environment loads the viewer's organization context once per scope.
func (scope *DataScope) environment(ctx context.Context, doer *user_model.User) (*dataScopeEnv, error) {
	if scope.env != nil {
		return scope.env, nil
	}
	env, err := newDataScopeEnv(ctx, doer.ID)
	if err != nil {
		return nil, err
	}
	scope.env = env
	return env, nil
}

// productBoundary is the opportunity boundary of products for scopes other
// than team: the opportunity teams of the viewer and the subordinates, plus
// the products shared to the viewer (T33 ORG-05).
func (scope *DataScope) productBoundary(ctx context.Context, doer *user_model.User) (builder.Cond, error) {
	env, err := scope.environment(ctx, doer)
	if err != nil {
		return nil, err
	}
	boundary := odm_model.ProductProjectScopeForUsers(env.users())
	shared, err := env.org.sharedCond(ctx, "product")
	if err != nil {
		return nil, err
	}
	if shared != nil {
		boundary = builder.Or(boundary, shared)
	}
	return boundary, nil
}

// DataScopeCond is the entry point used by every list, search, statistic and
// export query. The returned condition applies to the object's own table, so a
// sub object query gets a nested parent condition.
func DataScopeCond(ctx context.Context, doer *user_model.User, objectCode string) (builder.Cond, error) {
	scope, err := ResolveDataScope(ctx, doer, objectCode)
	if err != nil {
		return nil, err
	}
	cond, err := scope.Cond(ctx, doer)
	if err != nil {
		return nil, err
	}
	// Configured visibility may narrow product access, not grant access to
	// another opportunity. Schemes and dependent records also inherit any
	// stricter scope from their parent, including management-only visibility.
	if doer != nil && !scope.DenyAll && !scope.SystemAdmin {
		var boundary builder.Cond
		switch objectCode {
		case "product":
			if scope.Visibility != odm_model.DataVisibilityTeam {
				if boundary, err = scope.productBoundary(ctx, doer); err != nil {
					return nil, err
				}
			}
		case "product_version":
			parent, err := DataScopeCond(ctx, doer, "product")
			if err != nil {
				return nil, err
			}
			if parent != nil {
				boundary = builder.In("product_id", builder.Select("id").From("odm_product").Where(parent))
			}
		case "bom", "product_release", "commit_workspace":
			parent, err := DataScopeCond(ctx, doer, "product_version")
			if err != nil {
				return nil, err
			}
			if parent != nil {
				boundary = builder.In("product_version_id", builder.Select("id").From("odm_product_version").Where(parent))
			}
		}
		if boundary != nil {
			if cond == nil {
				cond = boundary
			} else {
				cond = builder.And(cond, boundary)
			}
		}
	}
	def, ok := lookupBusinessObjectDefinition(objectCode)
	if !ok || def.ObjectType != odm_model.BusinessObjectTypeSub {
		// The approval visibility belongs to the same SQL statement: unapproved
		// rows never reach the caller, not even for an unrestricted scope.
		return scopeWithApproval(objectCode, doer, cond), nil
	}
	if cond == nil {
		return nil, nil
	}
	fk, ok := subObjectParentFK[objectCode]
	if !ok {
		// 父对象在页面入口已校验，这里没有直接外键可用，只能沿用父对象配置本身。
		return nil, nil
	}
	parentDef, ok := lookupBusinessObjectDefinition(def.ParentObjectCode)
	if !ok {
		return nil, nil
	}
	return builder.In(fk, builder.Select("id").From(parentDef.TableName).Where(cond)), nil
}

// CanReadData checks one row through the database, so a caller can never widen
// access by trusting an identifier from the request.
func CanReadData(ctx context.Context, doer *user_model.User, objectCode string, objectID int64) (bool, error) {
	if objectID <= 0 {
		return false, nil
	}
	scope, err := ResolveDataScope(ctx, doer, objectCode)
	if err != nil {
		return false, err
	}
	if scope.DenyAll {
		return false, nil
	}
	def, ok := lookupBusinessObjectDefinition(objectCode)
	if !ok {
		return true, nil
	}
	if def.Model == nil {
		return scope.Unrestricted, nil
	}
	cond, err := DataScopeCond(ctx, doer, objectCode)
	if err != nil {
		return false, err
	}
	sess := db.GetEngine(ctx).Where(builder.Eq{"id": objectID})
	if cond != nil {
		sess = sess.Where(cond)
	}
	total, err := sess.Count(def.Model)
	if err != nil {
		return false, fmt.Errorf("校验数据可见性失败: %w", err)
	}
	return total > 0, nil
}

// EnsureCanReadData returns ErrDataScopeDenied for an invisible row. Detail
// pages, downloads, related-object lookups and ID based APIs all use it.
func EnsureCanReadData(ctx context.Context, doer *user_model.User, objectCode string, objectID int64) error {
	allowed, err := CanReadData(ctx, doer, objectCode, objectID)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrDataScopeDenied
	}
	return nil
}

// ---- SQL fragments shared by the rule functions ----

// departmentSubtree is the department scope of the viewer: the subtree of
// the viewer's main department united with the subtrees of the subordinates'
// main departments (T33 ORG-05). The walk is bounded and cycle safe.
func (env *dataScopeEnv) departmentSubtree(ctx context.Context) ([]int64, error) {
	if env.deptLoaded {
		return env.deptIDs, nil
	}
	env.deptLoaded = true
	org := env.org
	if org == nil {
		var err error
		if org, err = loadOrgViewer(ctx, env.userID); err != nil {
			return nil, err
		}
		env.org = org
	}
	roots := append([]int64{org.ownDepartment}, org.subordinateDepartments...)
	ids, err := departmentDescendants(ctx, roots)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	env.deptIDs = ids
	return ids, nil
}

// departmentUserIDsCond selects the users that belong to the viewer's
// department subtree. It is used as an IN sub-select.
func (env *dataScopeEnv) departmentUserIDsCond(ctx context.Context) (*builder.Builder, error) {
	ids, err := env.departmentSubtree(ctx)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		// 返回同样形状的空子查询，保持 *builder.Builder 类型，同时保证 IN () 不出现。
		return builder.Select("user_id").From("odm_user_org").Where(builder.Expr("1 = 0")), nil
	}
	return builder.Select("user_id").From("odm_user_org").Where(builder.In("department_id", ids)), nil
}

func (env *dataScopeEnv) inDepartments(ctx context.Context, column string) (builder.Cond, error) {
	users, err := env.departmentUserIDsCond(ctx)
	if err != nil {
		return nil, err
	}
	return builder.In(column, users), nil
}

// unassignedOrDepartmentUsers keeps unowned rows readable: master data that has
// no owner yet must not disappear from every department member's list.
func unassignedOrDepartmentUsers(ctx context.Context, env *dataScopeEnv, column string) (builder.Cond, error) {
	inDepartments, err := env.inDepartments(ctx, column)
	if err != nil {
		return nil, err
	}
	return builder.Or(builder.Eq{column: 0}, inDepartments), nil
}

// customerTeamCustomerIDsCond selects the customer IDs of the teams the user
// belongs to.
func customerTeamCustomerIDsCond(userIDs []int64) *builder.Builder {
	return builder.Select("customer_id").From("odm_customer_team_member").Where(builder.In("user_id", userIDs))
}

func customerTeamCond(userIDs []int64) builder.Cond {
	return builder.In("id", customerTeamCustomerIDsCond(userIDs))
}

// projectTeamProjectIDsCond selects the projects whose team has one of
// userIDs. An unapproved project is only reached through its owner when the
// owner is the viewer: the initiator visibility is not inherited (T33 D5).
func projectTeamProjectIDsCond(userIDs []int64, viewerID int64) *builder.Builder {
	return builder.Select("odm_project_team.project_id").
		From("odm_project_team").
		InnerJoin("odm_project_team_member", "odm_project_team_member.project_team_id = odm_project_team.id").
		InnerJoin("odm_project", "odm_project.id = odm_project_team.project_id").
		Where(builder.In("odm_project_team_member.user_id", userIDs)).
		And(builder.Or(builder.Eq{"odm_project.is_approved": true}, builder.Eq{"odm_project.owner_id": viewerID}))
}

func projectTeamCond(userIDs []int64, viewerID int64) builder.Cond {
	return builder.In("id", projectTeamProjectIDsCond(userIDs, viewerID))
}

func scopedProductVersions(products builder.Cond) *builder.Builder {
	return builder.Select("id").From("odm_product_version").
		Where(builder.In("product_id", builder.Select("id").From("odm_product").Where(products)))
}

func productScopeRelation(code string, products builder.Cond) builder.Cond {
	switch code {
	case "product":
		return products
	case "product_version":
		return builder.In("product_id", builder.Select("id").From("odm_product").Where(products))
	case "bom", "product_release", "commit_workspace":
		return builder.In("product_version_id", scopedProductVersions(products))
	default:
		return nil
	}
}

func productDataScopeRule(code string) dataScopeRule {
	return dataScopeRule{
		Team: func(_ context.Context, env *dataScopeEnv) (builder.Cond, error) {
			return productScopeRelation(code, odm_model.ProductProjectScopeForUsers(env.users())), nil
		},
		Department: func(ctx context.Context, env *dataScopeEnv) (builder.Cond, error) {
			users, err := env.departmentUserIDsCond(ctx)
			if err != nil {
				return nil, err
			}
			return productScopeRelation(code, odm_model.ProductsForProjectUsers(users)), nil
		},
	}
}

func leadTeamCond(userIDs []int64, viewerID int64) builder.Cond {
	return builder.Or(
		builder.In("owner_id", userIDs),
		builder.In("created_by", userIDs),
		builder.And(
			builder.Gt{"project_id": 0},
			builder.In("project_id", projectTeamProjectIDsCond(userIDs, viewerID)),
		),
	)
}

func requirementTeamCond(userIDs []int64, viewerID int64) builder.Cond {
	return builder.Or(
		builder.And(
			builder.Eq{"project_id": 0},
			builder.Or(builder.In("owner_id", userIDs), builder.In("created_by", userIDs)),
		),
		builder.And(
			builder.Gt{"project_id": 0},
			builder.In("project_id", projectTeamProjectIDsCond(userIDs, viewerID)),
		),
	)
}

// projectTaskTeamCond is the team rule of one user without subordinates,
// kept for callers that have no resolved scope.
func projectTaskTeamCond(userID int64) builder.Cond {
	return projectTaskTeamCondFor([]int64{userID}, userID)
}

func projectTaskTeamCondFor(userIDs []int64, viewerID int64) builder.Cond {
	return builder.Or(
		builder.And(builder.Gt{"project_id": 0}, builder.In("project_id", projectTeamProjectIDsCond(userIDs, viewerID))),
		builder.And(
			builder.Gt{"lead_id": 0},
			builder.In("lead_id", builder.Select("id").From("odm_lead").Where(leadTeamCond(userIDs, viewerID))),
		),
		builder.And(
			builder.Eq{"project_id": 0, "lead_id": 0, "work_item_id": 0},
			builder.Gt{"product_version_id": 0},
			builder.In("product_version_id", scopedProductVersions(odm_model.ProductProjectScopeForUsers(userIDs))),
		),
		// T04: a task belongs to a requirement; whoever may read the
		// requirement in team scope sees its tasks (action items).
		builder.And(
			builder.Gt{"work_item_id": 0},
			builder.In("work_item_id", builder.Select("id").From("odm_work_item").Where(requirementTeamCond(userIDs, viewerID))),
		),
		builder.And(
			builder.Eq{"project_id": 0},
			builder.Eq{"lead_id": 0},
			builder.Eq{"product_version_id": 0},
			builder.Or(builder.In("assignee_id", userIDs), builder.In("initiator_id", userIDs)),
		),
	)
}
