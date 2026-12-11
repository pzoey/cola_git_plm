// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"strings"

	odm_model "gitea.dev/models/odm"
)

// ValidateRegisteredRequirement applies the stricter rules of the work item
// registration page (/odm/work-items/new) before CreateRequirement runs. They
// follow the initial work item rules of a lead draft: the expected completion
// date is required, and the owner must be an available member of the
// opportunity team the lead belongs to. input.ProjectID must already be the
// lead's opportunity.
//
// Only the registration page calls this. CreateRequirement itself, the lead
// review submit (createLeadReviewRequirement), mail conversion and the API
// keep their own rules.
func ValidateRegisteredRequirement(ctx context.Context, input RequirementInput) error {
	if strings.TrimSpace(input.ExpectedCompletionDate) == "" {
		return errors.New("请填写期望完成日期")
	}
	if input.ProjectID <= 0 {
		return errors.New("所属线索没有关联机会点，无法确定负责人所在的机会点团队")
	}
	project, err := odm_model.GetProjectByID(ctx, input.ProjectID)
	if err != nil {
		return fmt.Errorf("机会点无效：%w", err)
	}
	if !leadDraftTeamHas(ctx, project, input.OwnerID) {
		return errors.New("负责人须是机会点团队中可办理的成员")
	}
	return nil
}
