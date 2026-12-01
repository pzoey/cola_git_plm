// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// 本文件把统一数据权限条件接到各业务列表/统计/导出查询上。
// 所有对外入口都应调用这里的 ForUser/Scoped 版本，而不是直接调用
// models/odm 里不带条件的列表函数。

// ListLeadsForUser lists leads inside the caller's data scope.
func ListLeadsForUser(ctx context.Context, doer *user_model.User, opts odm_model.LeadListOptions) ([]*odm_model.Lead, int64, error) {
	scope, err := DataScopeCond(ctx, doer, "lead")
	if err != nil {
		return nil, 0, err
	}
	opts.Scope = scope
	opts.UserID = 0
	return odm_model.ListLeads(ctx, opts)
}

// ListProjectRequirementsForUser lists requirements inside the caller's scope.
func ListProjectRequirementsForUser(ctx context.Context, doer *user_model.User, opts odm_model.RequirementListOptions) ([]*odm_model.ProjectRequirement, int64, error) {
	scope, err := DataScopeCond(ctx, doer, "requirement")
	if err != nil {
		return nil, 0, err
	}
	opts.Scope = scope
	opts.UserID = 0
	return odm_model.ListProjectRequirements(ctx, opts)
}

// ListVisibleProjects lists projects inside the caller's data scope.
func ListVisibleProjects(ctx context.Context, doer *user_model.User, keyword, status, stage string, page, pageSize int, customerIDs ...int64) ([]*odm_model.Project, int64, error) {
	scope, err := DataScopeCond(ctx, doer, "project")
	if err != nil {
		return nil, 0, err
	}
	return odm_model.ListProjectsScoped(ctx, scope, keyword, status, stage, page, pageSize, customerIDs...)
}

// ListVisibleOrders lists orders of projects inside the caller's data scope.
func ListVisibleOrders(ctx context.Context, doer *user_model.User, keyword, status string, page, pageSize int) ([]*odm_model.ProjectOrder, int64, error) {
	scope, err := DataScopeCond(ctx, doer, "project")
	if err != nil {
		return nil, 0, err
	}
	return odm_model.ListProjectOrdersScoped(ctx, scope, keyword, status, page, pageSize)
}

// CountVisibleProjects counts projects inside the caller's data scope.
func CountVisibleProjects(ctx context.Context, doer *user_model.User, status string) (int64, error) {
	scope, err := DataScopeCond(ctx, doer, "project")
	if err != nil {
		return 0, err
	}
	return odm_model.CountProjectsScoped(ctx, scope, status)
}

// SumVisibleOrders sums orders of projects inside the caller's data scope.
func SumVisibleOrders(ctx context.Context, doer *user_model.User) (int64, int64, error) {
	scope, err := DataScopeCond(ctx, doer, "project")
	if err != nil {
		return 0, 0, err
	}
	return odm_model.SumOrdersScoped(ctx, scope)
}

// ListRecentVisibleProjectLogs lists recent logs of visible projects.
func ListRecentVisibleProjectLogs(ctx context.Context, doer *user_model.User, limit int) ([]*odm_model.ProjectLog, error) {
	scope, err := DataScopeCond(ctx, doer, "project")
	if err != nil {
		return nil, err
	}
	return odm_model.ListRecentProjectLogsScoped(ctx, scope, limit)
}

// ListProjectTasksForUser lists work items inside the caller's data scope.
func ListProjectTasksForUser(ctx context.Context, doer *user_model.User, opts ProjectTaskListOptions) ([]*ProjectTaskItem, int64, error) {
	scope, err := DataScopeCond(ctx, doer, "project_task")
	if err != nil {
		return nil, 0, err
	}
	opts.DataScope = scope
	if opts.UserID <= 0 && doer != nil {
		opts.UserID = doer.ID
	}
	return ListProjectTasks(ctx, opts)
}

// EnsureCustomerDataVisible / EnsureBrandDataVisible / ... are the detail and
// ID-based access guards of the main business objects. They all return
// ErrDataScopeDenied when the row is outside the caller's visible scope.
func EnsureCustomerDataVisible(ctx context.Context, doer *user_model.User, id int64) error {
	return EnsureCanReadData(ctx, doer, "customer", id)
}

func EnsureBrandDataVisible(ctx context.Context, doer *user_model.User, id int64) error {
	return EnsureCanReadData(ctx, doer, "brand", id)
}

func EnsureLeadDataVisible(ctx context.Context, doer *user_model.User, id int64) error {
	return EnsureCanReadData(ctx, doer, "lead", id)
}

func EnsureRequirementDataVisible(ctx context.Context, doer *user_model.User, id int64) error {
	return EnsureCanReadData(ctx, doer, "requirement", id)
}

func EnsureProductDataVisible(ctx context.Context, doer *user_model.User, id int64) error {
	return EnsureCanReadData(ctx, doer, "product", id)
}

func EnsureMaterialDataVisible(ctx context.Context, doer *user_model.User, id int64) error {
	return EnsureCanReadData(ctx, doer, "material", id)
}

func EnsureSupplierDataVisible(ctx context.Context, doer *user_model.User, id int64) error {
	return EnsureCanReadData(ctx, doer, "supplier", id)
}

func EnsureProjectTaskDataVisible(ctx context.Context, doer *user_model.User, id int64) error {
	return EnsureCanReadData(ctx, doer, "project_task", id)
}

func EnsureBOMDataVisible(ctx context.Context, doer *user_model.User, id int64) error {
	return EnsureCanReadData(ctx, doer, "bom", id)
}
