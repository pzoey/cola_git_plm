// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"sort"
	"time"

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
	readable, err := odm_model.FilterIDsByScope(ctx, "odm_project_requirement", requirementIDs, scope)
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

// LeadProductPlan is the「产品方案」tab of a lead: the bound product
// repository and the branches / configuration versions the doer may see.
type LeadProductPlan struct {
	ProductID       int64
	ProductName     string
	ProductCode     string
	StatusLabel     string
	Bound           bool
	CanRead         bool
	CanCreateConfig bool
	Versions        []*odm_model.ProductVersion
	Releases        []*LeadProductRelease
	Total           int64
	LegacyVersion   string
}

// LeadProductRelease is a formal release shown on the lead「产品方案」tab,
// including the frozen price tiers captured at release time (T11).
type LeadProductRelease struct {
	ReleaseID      int64
	VersionID      int64
	VersionCode    string
	VersionName    string
	ReleaseVersion string
	GitTag         string
	CommitSHA      string
	ReleasedAt     time.Time
	UnitCost       string
	PriceTiers     []*odm_model.ProductReleasePriceTier
}

// GetLeadProductPlan loads one page of the readable versions of the lead's
// product. A lead without a repository returns an unbound plan.
func GetLeadProductPlan(ctx context.Context, doer *user_model.User, lead *odm_model.Lead, page, pageSize int) (*LeadProductPlan, error) {
	if lead == nil {
		return nil, fmt.Errorf("线索不存在")
	}
	plan := &LeadProductPlan{ProductID: lead.ProductID, Bound: lead.ProductID > 0, Versions: []*odm_model.ProductVersion{}, Releases: []*LeadProductRelease{}}
	if lead.ProductVersionID > 0 {
		if ok, err := CanUserReadProductVersion(ctx, doer, lead.ProductVersionID); err == nil && ok {
			if version, err := odm_model.GetProductVersionByID(ctx, lead.ProductVersionID); err == nil {
				plan.LegacyVersion = productVersionLabel(version)
			}
		} else {
			plan.LegacyVersion = "暂无权限查看该产品版本"
		}
	}
	if !plan.Bound {
		return plan, nil
	}
	canRead, err := CanReadProductData(ctx, doer, lead.ProductID)
	if err != nil {
		return nil, err
	}
	if !canRead {
		plan.ProductName = "暂无权限查看该产品仓库"
		return plan, nil
	}
	product, err := odm_model.GetProductByID(ctx, lead.ProductID)
	if err != nil {
		plan.ProductName = "产品仓库不存在或已删除"
		return plan, nil
	}
	plan.CanRead = true
	plan.ProductName = product.ProductName
	plan.ProductCode = product.ProductCode
	plan.StatusLabel = productStatusLabel(product.ProductStatus)
	canCreate, err := CanUserCreateProductConfig(ctx, doer, lead.ProductID)
	if err != nil {
		return nil, err
	}
	plan.CanCreateConfig = canCreate
	versions, err := ListReadableProductVersions(ctx, doer, lead.ProductID)
	if err != nil {
		return nil, err
	}
	releases, err := listLeadFormalReleases(ctx, versions)
	if err != nil {
		return nil, err
	}
	plan.Releases = releases
	plan.Total = int64(len(versions))
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	start := min((page-1)*pageSize, len(versions))
	end := min(start+pageSize, len(versions))
	plan.Versions = versions[start:end]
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
	if version.BranchName != "" {
		label += "（" + version.BranchName + "）"
	}
	return label
}

func listLeadFormalReleases(ctx context.Context, versions []*odm_model.ProductVersion) ([]*LeadProductRelease, error) {
	items := make([]*LeadProductRelease, 0)
	if len(versions) == 0 {
		return items, nil
	}
	byVersion := make(map[int64]*odm_model.ProductVersion, len(versions))
	releases := make([]*odm_model.ProductRelease, 0)
	for _, version := range versions {
		if version == nil || version.ID <= 0 {
			continue
		}
		byVersion[version.ID] = version
		records, err := ListProductReleases(ctx, version.ID)
		if err != nil {
			return nil, err
		}
		for _, release := range records {
			if release != nil && release.ReleaseStatus == odm_model.ProductReleaseReleased {
				releases = append(releases, release)
			}
		}
	}
	if err := FillReleaseCostSnapshots(ctx, releases); err != nil {
		return nil, err
	}
	for _, release := range releases {
		version := byVersion[release.ProductVersionID]
		item := &LeadProductRelease{
			ReleaseID:      release.ID,
			VersionID:      release.ProductVersionID,
			ReleaseVersion: release.ReleaseVersion,
			GitTag:         release.GitTag,
			CommitSHA:      release.CommitSHA,
			ReleasedAt:     release.ReleasedAt,
			UnitCost:       release.UnitCost,
			PriceTiers:     release.PriceTiers,
		}
		if version != nil {
			item.VersionCode = version.VersionCode
			item.VersionName = version.VersionName
		}
		items = append(items, item)
	}
	sort.SliceStable(items, func(i, j int) bool {
		if !items[i].ReleasedAt.Equal(items[j].ReleasedAt) {
			return items[i].ReleasedAt.After(items[j].ReleasedAt)
		}
		return items[i].ReleaseID > items[j].ReleaseID
	})
	return items, nil
}
