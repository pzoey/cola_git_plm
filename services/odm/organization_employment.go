// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"strings"

	odm_model "gitea.dev/models/odm"
)

// The employment status is not an editable field. A person leaves only through
// 「办理离职」 (ResignPerson): the business records are handed to a successor
// first and the status changes in the same transaction. The person edit
// dialog, the account edit page and the organization API therefore refuse a
// request that would change it. A request that repeats the current value (an
// older page still posts the whole form) is accepted and ignored.

type trustedResignationKey struct{}

// withTrustedResignation marks the one caller that may set the status
// resigned: ResignPerson, after the handover.
func withTrustedResignation(ctx context.Context) context.Context {
	return context.WithValue(ctx, trustedResignationKey{}, true)
}

// rejectDirectEmploymentChange drops an unchanged employment status from the
// input and refuses a changed one, unless the caller is the resignation.
func rejectDirectEmploymentChange(ctx context.Context, row *odm_model.UserOrg, input *OrganizationPersonInput) error {
	if input.EmploymentStatus == nil {
		return nil
	}
	if trusted, _ := ctx.Value(trustedResignationKey{}).(bool); trusted {
		return nil
	}
	requested := strings.TrimSpace(*input.EmploymentStatus)
	input.EmploymentStatus = nil
	current := row.EmploymentStatus
	if current == "" {
		current = orgActive
	}
	if requested == "" || requested == current {
		return nil
	}
	return invalidOrg("不能直接修改在职状态；人员离职请使用「办理离职」，先完成业务交接")
}
