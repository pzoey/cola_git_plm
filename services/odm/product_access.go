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

// CanUserReadProduct reports whether the user belongs to any product team of the product.
func CanUserReadProduct(ctx context.Context, doer *user_model.User, productID int64) (bool, error) {
	if doer == nil || doer.ID <= 0 || productID <= 0 {
		return false, nil
	}
	return odm_model.UserCanReadProduct(ctx, doer.ID, productID)
}

// EnsureUserCanReadProduct returns ErrProductNotExist when the user cannot read the product.
func EnsureUserCanReadProduct(ctx context.Context, doer *user_model.User, productID int64) error {
	ok, err := CanUserReadProduct(ctx, doer, productID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrProductNotExist
	}
	return nil
}
