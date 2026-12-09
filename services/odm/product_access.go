// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"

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

// CanUserReadProduct applies the configured scope and the product's project boundary.
func CanUserReadProduct(ctx context.Context, doer *user_model.User, productID int64) (bool, error) {
	if doer == nil || doer.ID <= 0 || productID <= 0 {
		return false, nil
	}
	return CanReadProductData(ctx, doer, productID)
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

// EnsureUserCanWriteProduct applies the product data boundary. The entry point
// must also enforce the permission for the actual action.
func EnsureUserCanWriteProduct(ctx context.Context, doer *user_model.User, productID int64) error {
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

// CanUserReadProductVersion applies the scheme scope and the product's project boundary.
func CanUserReadProductVersion(ctx context.Context, doer *user_model.User, versionID int64) (bool, error) {
	if doer == nil || doer.ID <= 0 || versionID <= 0 {
		return false, nil
	}
	return CanReadProductVersionData(ctx, doer, versionID)
}

// EnsureUserCanReadProductVersion checks the scheme's access boundary.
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

// EnsureUserCanWriteProductVersion checks project membership and target ownership.
// Gitea Repository permission alone never grants this permission.
func EnsureUserCanWriteProductVersion(ctx context.Context, doer *user_model.User, productID, versionID int64) error {
	if err := EnsureUserCanReadProductVersion(ctx, doer, versionID); err != nil {
		return err
	}
	version, err := odm_model.GetProductVersionByID(ctx, versionID)
	if err != nil || version.ProductID != productID {
		return ErrProductNotExist
	}
	return nil
}

// canReadProductVersionAsUser serves existing BOM and publish entry points
// that pass an actor ID. Do not bypass the product data scope for those paths.
func canReadProductVersionAsUser(ctx context.Context, userID, versionID int64) (bool, error) {
	if userID <= 0 || versionID <= 0 {
		return false, nil
	}
	user, err := user_model.GetUserByID(ctx, userID)
	if err != nil {
		return false, err
	}
	if !user.IsActive || user.ProhibitLogin {
		return false, nil
	}
	return CanReadProductVersionData(ctx, user, versionID)
}
