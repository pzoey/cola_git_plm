// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"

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
		CanRead:     dataScopeResolver("project"),
	})
	RegisterDataPermissionResolver(DataPermissionResolver{
		Key:         "product_team",
		Name:        "产品所属机会点",
		Description: "按产品所在线索的机会点团队判断可见性",
		CanRead:     canReadProductByID,
	})
	RegisterDataPermissionResolver(DataPermissionResolver{
		Key:         "product_version_team",
		Name:        "方案所属机会点",
		Description: "方案继承所属产品的机会点团队权限",
		CanRead:     CanUserReadProductVersion,
	})
	RegisterDataPermissionResolver(DataPermissionResolver{
		Key:         "lead_scope",
		Name:        "线索负责人 / 机会点团队",
		Description: "线索负责人、创建人，或关联机会点的团队成员可见",
		CanRead:     dataScopeResolver("lead"),
	})
	RegisterDataPermissionResolver(DataPermissionResolver{
		Key:         "requirement_scope",
		Name:        "工作事项负责人 / 机会点团队",
		Description: "关联机会点时按机会点团队判断，否则负责人、创建人可见",
		CanRead:     dataScopeResolver("requirement"),
	})
}

// dataScopeResolver answers a resolver through the unified data scope
// (CanReadData), so the registered resolvers no longer carry their own team
// SQL (T33 ORG-03). CanReadData never calls a resolver, so there is no loop.
func dataScopeResolver(objectCode string) func(ctx context.Context, doer *user_model.User, objectID int64) (bool, error) {
	return func(ctx context.Context, doer *user_model.User, objectID int64) (bool, error) {
		if doer == nil || doer.ID <= 0 || objectID <= 0 {
			return false, nil
		}
		return CanReadData(ctx, doer, objectCode, objectID)
	}
}

func canReadProductByID(ctx context.Context, doer *user_model.User, productID int64) (bool, error) {
	if doer == nil || doer.ID <= 0 || productID <= 0 {
		return false, nil
	}
	return CanReadProductData(ctx, doer, productID)
}
