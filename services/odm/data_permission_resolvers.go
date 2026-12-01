// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// This file holds the implementation of the registered data permission
// resolvers. Definitions and object declarations stay in
// business_object_registry.go; adding a resolver here must not change any
// object definition or the filtering behaviour of existing pages.

func registerDataPermissionResolvers() {
	RegisterDataPermissionResolver(DataPermissionResolver{
		Key:         "project_team",
		Name:        "机会点团队",
		Description: "按机会点团队成员判断可见性",
		CanRead:     projectTeamCanRead,
	})
	RegisterDataPermissionResolver(DataPermissionResolver{
		Key:         "product_team",
		Name:        "产品团队",
		Description: "按所属产品团队成员判断可见性",
		CanRead:     canReadProductByID,
	})
	RegisterDataPermissionResolver(DataPermissionResolver{
		Key:         "product_version_team",
		Name:        "产品版本所属产品团队",
		Description: "按产品版本所属产品的团队成员判断可见性",
		CanRead:     CanUserReadProductVersion,
	})
	RegisterDataPermissionResolver(DataPermissionResolver{
		Key:         "lead_scope",
		Name:        "线索负责人 / 机会点团队",
		Description: "线索负责人、创建人，或关联机会点的团队成员可见",
		CanRead:     canReadLeadByID,
	})
	RegisterDataPermissionResolver(DataPermissionResolver{
		Key:         "requirement_scope",
		Name:        "工作事项负责人 / 机会点团队",
		Description: "关联机会点时按机会点团队判断，否则负责人、创建人可见",
		CanRead:     canReadRequirementByID,
	})
}

// canReadRequirementByID mirrors the requirement visibility rule: a bound
// opportunity limits access to its team, otherwise owner and creator can read.
func canReadRequirementByID(ctx context.Context, doer *user_model.User, requirementID int64) (bool, error) {
	if doer == nil || doer.ID <= 0 || requirementID <= 0 {
		return false, nil
	}
	requirement, err := odm_model.GetProjectRequirementByID(ctx, requirementID)
	if err != nil {
		return false, err
	}
	if requirement.ProjectID > 0 {
		return projectTeamCanRead(ctx, doer, requirement.ProjectID)
	}
	return requirement.OwnerID == doer.ID || requirement.CreatedBy == doer.ID, nil
}

func canReadLeadByID(ctx context.Context, doer *user_model.User, leadID int64) (bool, error) {
	if doer == nil || doer.ID <= 0 || leadID <= 0 {
		return false, nil
	}
	lead, err := odm_model.GetLeadByID(ctx, leadID)
	if err != nil {
		return false, err
	}
	if lead.OwnerID == doer.ID || lead.CreatedBy == doer.ID {
		return true, nil
	}
	if lead.ProjectID > 0 {
		return projectTeamCanRead(ctx, doer, lead.ProjectID)
	}
	return false, nil
}

func canReadProductByID(ctx context.Context, doer *user_model.User, productID int64) (bool, error) {
	if doer == nil || doer.ID <= 0 || productID <= 0 {
		return false, nil
	}
	return odm_model.UserCanReadProduct(ctx, doer.ID, productID)
}
