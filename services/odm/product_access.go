// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/util"
)

type errProductNotExist struct{}

func (errProductNotExist) Error() string { return "产品不存在" }

func (errProductNotExist) Unwrap() error { return util.ErrNotExist }

// ErrProductNotExist is returned when a product does not exist or the user cannot read it.
// Callers should treat it as a not-found result and must not leak whether the product exists.
var ErrProductNotExist error = errProductNotExist{}

// IsErrProductNotExist reports whether err means the product is not visible.
func IsErrProductNotExist(err error) bool {
	return errors.As(err, new(errProductNotExist))
}

// CanUserReadProduct reports whether the user belongs to any product team of the product.
func CanUserReadProduct(ctx context.Context, doer *user_model.User, productID int64) (bool, error) {
	if doer == nil || doer.ID <= 0 || productID <= 0 {
		return false, nil
	}
	return odm_model.UserCanReadProduct(ctx, doer.ID, productID)
}

// CanReadProductData resolves the configured data scope of a product.
func CanReadProductData(ctx context.Context, doer *user_model.User, productID int64) (bool, error) {
	if doer == nil || doer.ID <= 0 || productID <= 0 {
		return false, nil
	}
	return CanReadData(ctx, doer, "product", productID)
}

// EnsureUserCanReadProduct returns ErrProductNotExist when the user cannot read the product.
func EnsureUserCanReadProduct(ctx context.Context, doer *user_model.User, productID int64) error {
	ok, err := CanReadProductData(ctx, doer, productID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrProductNotExist
	}
	return nil
}

// EnsureUserInProductTeam keeps the product-team write boundary unchanged:
// data visibility must not widen who may modify a product.
func EnsureUserInProductTeam(ctx context.Context, doer *user_model.User, productID int64) error {
	ok, err := CanUserReadProduct(ctx, doer, productID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrProductNotExist
	}
	return nil
}

// CanReadProductVersionData resolves the configured data scope of a version.
func CanReadProductVersionData(ctx context.Context, doer *user_model.User, versionID int64) (bool, error) {
	if doer == nil || doer.ID <= 0 || versionID <= 0 {
		return false, nil
	}
	return CanReadData(ctx, doer, "product_version", versionID)
}

// EnsureCanReadProductVersionData enforces the configured data scope of a
// version on read paths (history, workspace detail).
func EnsureCanReadProductVersionData(ctx context.Context, doer *user_model.User, versionID int64) error {
	ok, err := CanReadProductVersionData(ctx, doer, versionID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrProductNotExist
	}
	return nil
}

// CanUserReadProductVersion checks the exact ProductTeam membership for a version.
func CanUserReadProductVersion(ctx context.Context, doer *user_model.User, versionID int64) (bool, error) {
	if doer == nil || doer.ID <= 0 || versionID <= 0 {
		return false, nil
	}
	return odm_model.UserCanReadProductVersion(ctx, doer.ID, versionID)
}

// EnsureUserCanReadProductVersion denies access unless the user belongs to the exact version team.
func EnsureUserCanReadProductVersion(ctx context.Context, doer *user_model.User, versionID int64) error {
	ok, err := CanUserReadProductVersion(ctx, doer, versionID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrProductNotExist
	}
	return nil
}

// EnsureUserCanWriteProductVersion uses ProductTeam membership as the business write boundary.
// Gitea Repository permission alone never grants this permission.
func EnsureUserCanWriteProductVersion(ctx context.Context, doer *user_model.User, productID, versionID int64) error {
	if err := EnsureUserCanReadProductVersion(ctx, doer, versionID); err != nil { return err }
	version, err := odm_model.GetProductVersionByID(ctx, versionID)
	if err != nil || version.ProductID != productID {
		return ErrProductNotExist
	}
	return nil
}

// EnsureUserCanManageProductTeam restricts membership and leader changes to the current version leader.
func EnsureUserCanManageProductTeam(ctx context.Context, doer *user_model.User, versionID int64) error {
	if doer == nil || doer.ID <= 0 || versionID <= 0 {
		return fmt.Errorf("没有管理该产品版本团队的权限")
	}
	ok, err := odm_model.UserIsProductTeamLeader(ctx, doer.ID, versionID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("只有当前产品版本的团队负责人可以管理团队")
	}
	return nil
}
