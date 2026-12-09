// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"

	"xorm.io/builder"
)

// Ownership views of PRD/SDD §24.7: an opportunity's direct children are its
// leads; requirements belong to one lead; tasks belong to requirements. The
// opportunity and lead detail pages aggregate along that chain and show the
// source lead of every row. Every list is filtered by the doer's data scope.

// LeadRef is the source lead of a requirement or task row. Name and code are
// only filled when the doer may read the lead.
type LeadRef struct {
	ID       int64
	LeadCode string
	Name     string
	Readable bool
}

// Ownership state of a requirement row.
const (
	RequirementOwnershipSingle = "single"
	RequirementOwnershipNone   = "none"
	RequirementOwnershipMulti  = "multi"
)

// buildLeadRefs loads the leads and marks the ones the doer may read.
func buildLeadRefs(ctx context.Context, doer *user_model.User, leadIDs []int64) (map[int64]*LeadRef, error) {
	refs := make(map[int64]*LeadRef, len(leadIDs))
	if len(leadIDs) == 0 {
		return refs, nil
	}
	leads, err := odm_model.GetLeadsByIDs(ctx, leadIDs)
	if err != nil {
		return nil, err
	}
	scope, err := DataScopeCond(ctx, doer, "lead")
	if err != nil {
		return nil, err
	}
	readable, err := odm_model.FilterIDsByScope(ctx, "odm_lead", leadIDs, scope)
	if err != nil {
		return nil, err
	}
	for _, id := range leadIDs {
		ref := &LeadRef{ID: id, Readable: readable[id]}
		if lead, ok := leads[id]; ok && ref.Readable {
			ref.LeadCode = lead.LeadCode
			ref.Name = lead.Name
		}
		refs[id] = ref
	}
	return refs, nil
}

func uniqueIDs(groups ...[]int64) []int64 {
	seen := make(map[int64]bool)
	ids := make([]int64, 0)
	for _, group := range groups {
		for _, id := range group {
			if id > 0 && !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// decorateOwnershipRequirements turns requirements into rows with their
// source leads and ownership state.
func decorateOwnershipRequirements(ctx context.Context, doer *user_model.User, items []*odm_model.ProjectRequirement) ([]*ProjectRequirementView, error) {
	views := make([]*ProjectRequirementView, 0, len(items))
	if len(items) == 0 {
		return views, nil
	}
	requirementIDs := make([]int64, 0, len(items))
	for _, item := range items {
		requirementIDs = append(requirementIDs, item.ID)
	}
	links, err := odm_model.ListLeadIDsByRequirements(ctx, requirementIDs)
	if err != nil {
		return nil, err
	}
	all := make([][]int64, 0, len(links))
	for _, ids := range links {
		all = append(all, ids)
	}
	refs, err := buildLeadRefs(ctx, doer, uniqueIDs(all...))
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		view := &ProjectRequirementView{
			ProjectRequirement: item,
			TypeLabel:          item.RequirementType,
			StatusLabel:        requirementStatusLabel(item.Status),
			OwnerName:          resolveUserDisplayName(ctx, item.OwnerID),
		}
		if view.TypeLabel == "" {
			view.TypeLabel = "—"
		}
		for _, leadID := range links[item.ID] {
			view.SourceLeads = append(view.SourceLeads, refs[leadID])
		}
		switch len(view.SourceLeads) {
		case 0:
			view.Ownership = RequirementOwnershipNone
		case 1:
			view.Ownership = RequirementOwnershipSingle
		default:
			view.Ownership = RequirementOwnershipMulti
		}
		views = append(views, view)
	}
	return views, nil
}

// attachTaskSources fills the owning requirement and source leads of task
// rows: the leads of the task's requirement, or for a historical task without
// a requirement link the lead recorded on the task itself.
func attachTaskSources(ctx context.Context, doer *user_model.User, items []*ProjectTaskItem) error {
	if len(items) == 0 {
		return nil
	}
	requirementIDs := make([]int64, 0, len(items))
	for _, item := range items {
		if item.RequirementID > 0 {
			requirementIDs = append(requirementIDs, item.RequirementID)
		}
	}
	requirementIDs = uniqueIDs(requirementIDs)
	requirements, err := odm_model.GetRequirementsByIDs(ctx, requirementIDs)
	if err != nil {
		return err
	}
	scope, err := DataScopeCond(ctx, doer, "requirement")
	if err != nil {
		return err
	}
	readable, err := odm_model.FilterIDsByScope(ctx, "odm_work_item", requirementIDs, scope)
	if err != nil {
		return err
	}
	links, err := odm_model.ListLeadIDsByRequirements(ctx, requirementIDs)
	if err != nil {
		return err
	}
	all := make([][]int64, 0, len(links)+1)
	for _, ids := range links {
		all = append(all, ids)
	}
	direct := make([]int64, 0)
	for _, item := range items {
		direct = append(direct, item.LeadID)
	}
	all = append(all, direct)
	refs, err := buildLeadRefs(ctx, doer, uniqueIDs(all...))
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.RequirementID > 0 {
			item.RequirementReadable = readable[item.RequirementID]
			if requirement, ok := requirements[item.RequirementID]; ok && item.RequirementReadable {
				item.RequirementCode = requirement.RequirementCode
				item.RequirementTitle = requirement.Title
			}
		}
		leadIDs := links[item.RequirementID]
		if len(leadIDs) == 0 && item.LeadID > 0 {
			leadIDs = []int64{item.LeadID}
		}
		for _, leadID := range leadIDs {
			item.SourceLeads = append(item.SourceLeads, refs[leadID])
		}
	}
	return nil
}

func requirementScope(ctx context.Context, doer *user_model.User) (builder.Cond, error) {
	return DataScopeCond(ctx, doer, "requirement")
}

func taskScope(ctx context.Context, doer *user_model.User) (builder.Cond, error) {
	return DataScopeCond(ctx, doer, "project_task")
}

// ListOpportunityRequirements lists the readable requirements of an
// opportunity: those of its leads plus historical ones recorded directly on it.
func ListOpportunityRequirements(ctx context.Context, doer *user_model.User, projectID int64, page, pageSize int) ([]*ProjectRequirementView, int64, error) {
	scope, err := requirementScope(ctx, doer)
	if err != nil {
		return nil, 0, err
	}
	items, total, err := odm_model.ListRequirementsByCond(ctx, odm_model.OpportunityRequirementCond(projectID), scope, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	views, err := decorateOwnershipRequirements(ctx, doer, items)
	return views, total, err
}

// CountOpportunityRequirements counts the rows of ListOpportunityRequirements.
func CountOpportunityRequirements(ctx context.Context, doer *user_model.User, projectID int64) (int64, error) {
	scope, err := requirementScope(ctx, doer)
	if err != nil {
		return 0, err
	}
	return odm_model.CountRequirementsByCond(ctx, odm_model.OpportunityRequirementCond(projectID), scope)
}

// ListOpportunityTasks lists the readable tasks of an opportunity's
// requirements plus historical tasks recorded on it or on its leads.
func ListOpportunityTasks(ctx context.Context, doer *user_model.User, projectID int64, page, pageSize int) ([]*ProjectTaskItem, int64, error) {
	return listOwnershipTasks(ctx, doer, odm_model.OpportunityTaskCond(projectID), page, pageSize)
}

// CountOpportunityTasks counts the rows of ListOpportunityTasks.
func CountOpportunityTasks(ctx context.Context, doer *user_model.User, projectID int64) (int64, error) {
	scope, err := taskScope(ctx, doer)
	if err != nil {
		return 0, err
	}
	return odm_model.CountTasksByCond(ctx, odm_model.OpportunityTaskCond(projectID), scope)
}

// ListLeadRequirements lists the readable requirements of one lead.
func ListLeadRequirements(ctx context.Context, doer *user_model.User, lead *odm_model.Lead, page, pageSize int) ([]*ProjectRequirementView, int64, error) {
	if lead == nil {
		return nil, 0, fmt.Errorf("线索不存在")
	}
	scope, err := requirementScope(ctx, doer)
	if err != nil {
		return nil, 0, err
	}
	items, total, err := odm_model.ListRequirementsByCond(ctx, odm_model.LeadRequirementCond(lead.ID), scope, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	views, err := decorateOwnershipRequirements(ctx, doer, items)
	return views, total, err
}

// CountLeadRequirements counts the rows of ListLeadRequirements.
func CountLeadRequirements(ctx context.Context, doer *user_model.User, leadID int64) (int64, error) {
	scope, err := requirementScope(ctx, doer)
	if err != nil {
		return 0, err
	}
	return odm_model.CountRequirementsByCond(ctx, odm_model.LeadRequirementCond(leadID), scope)
}

// ListLeadTasks lists the readable action items of the lead's requirements.
func ListLeadTasks(ctx context.Context, doer *user_model.User, lead *odm_model.Lead, page, pageSize int) ([]*ProjectTaskItem, int64, error) {
	if lead == nil {
		return nil, 0, fmt.Errorf("线索不存在")
	}
	return listOwnershipTasks(ctx, doer, odm_model.LeadTaskCond(lead.ID), page, pageSize)
}

// CountLeadTasks counts the rows of ListLeadTasks.
func CountLeadTasks(ctx context.Context, doer *user_model.User, leadID int64) (int64, error) {
	scope, err := taskScope(ctx, doer)
	if err != nil {
		return 0, err
	}
	return odm_model.CountTasksByCond(ctx, odm_model.LeadTaskCond(leadID), scope)
}

func listOwnershipTasks(ctx context.Context, doer *user_model.User, cond builder.Cond, page, pageSize int) ([]*ProjectTaskItem, int64, error) {
	scope, err := taskScope(ctx, doer)
	if err != nil {
		return nil, 0, err
	}
	tasks, total, err := odm_model.ListTasksByCond(ctx, cond, scope, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	items, err := decorateProjectTasks(ctx, tasks)
	if err != nil {
		return nil, 0, err
	}
	if err := attachTaskSources(ctx, doer, items); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// LeadProductPlan is the lead's scheme list: readable schemes of its bound product.
type LeadProductPlan struct {
	ProductID          int64
	ProductName        string
	ProductCode        string
	StatusLabel        string
	Bound              bool
	CanRead            bool
	CanCreateConfig    bool
	Versions           []*odm_model.ProductVersion
	SchemeStatusLabels map[int64]string
	Total              int64
}

// GetLeadProductPlan loads one page of readable schemes of the bound product.
// Formal release snapshots stay in product detail and do not populate this list.
func GetLeadProductPlan(ctx context.Context, doer *user_model.User, lead *odm_model.Lead, page, pageSize int) (*LeadProductPlan, error) {
	if lead == nil {
		return nil, fmt.Errorf("线索不存在")
	}
	plan := &LeadProductPlan{ProductID: lead.ProductID, Bound: lead.ProductID > 0, Versions: []*odm_model.ProductVersion{}}
	if !plan.Bound {
		return plan, nil
	}
	canRead, err := CanReadProductData(ctx, doer, lead.ProductID)
	if err != nil {
		return nil, err
	}
	if !canRead {
		plan.ProductName = "暂无权限查看该产品"
		return plan, nil
	}
	product, err := odm_model.GetProductByID(ctx, lead.ProductID)
	if err != nil {
		plan.ProductName = "产品不存在或已删除"
		return plan, nil
	}
	plan.CanRead = true
	plan.ProductName = product.ProductName
	plan.ProductCode = product.ProductCode
	plan.StatusLabel = ProductStatusLabel(product.ProductStatus)
	canCreate, err := CanUserCreateProductConfig(ctx, doer, lead.ProductID)
	if err != nil {
		return nil, err
	}
	schemes, err := ListReadableProductVersions(ctx, doer, lead.ProductID)
	if err != nil {
		return nil, err
	}
	// Creating another scheme from the lead requires at least one usable
	// source scheme; starting the product alone does not create one.
	if canCreate {
		for _, scheme := range schemes {
			if scheme.HasBranch() {
				plan.CanCreateConfig = true
				break
			}
		}
	}
	// Planning schemes also belong to this product, whether or not they have a Git branch.
	plan.Total = int64(len(schemes))
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if (page - 1) > len(schemes)/pageSize {
		return plan, nil
	}
	start := (page - 1) * pageSize
	end := start + min(pageSize, len(schemes)-start)
	plan.Versions = schemes[start:end]
	plan.SchemeStatusLabels = make(map[int64]string, len(plan.Versions))
	for _, scheme := range plan.Versions {
		plan.SchemeStatusLabels[scheme.ID] = ProductStatusLabel(scheme.VersionStatus)
	}
	return plan, nil
}

func productVersionLabel(version *odm_model.ProductVersion) string {
	if version == nil {
		return ""
	}
	label := version.VersionCode
	if version.VersionName != "" {
		label += " · " + version.VersionName
	}
	return label
}
