// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
)

// SyncProductCurrentRelease sets the product's current formal-release pointer
// idempotently. It never changes ProductStatus. A retry of an already-released
// record only updates the pointer when it is empty or older than this release.
func SyncProductCurrentRelease(ctx context.Context, productID, releaseID int64) error {
	if productID <= 0 || releaseID <= 0 {
		return fmt.Errorf("产品或正式发布记录无效")
	}
	release, err := GetProductReleaseByID(ctx, releaseID)
	if err != nil {
		return err
	}
	if release.ReleaseStatus != odm_model.ProductReleaseReleased {
		return fmt.Errorf("只能将已成功的正式发布同步为当前目录指针")
	}
	product, err := odm_model.GetProductByID(ctx, productID)
	if err != nil {
		return err
	}
	version, err := odm_model.GetProductVersionByID(ctx, release.ProductVersionID)
	if err != nil {
		return err
	}
	if version.ProductID != product.ID {
		return fmt.Errorf("正式发布不属于该产品")
	}
	if product.CurrentReleaseID == release.ID {
		return nil
	}
	if product.CurrentReleaseID > 0 {
		current, err := GetProductReleaseByID(ctx, product.CurrentReleaseID)
		if err == nil && current.ReleaseStatus == odm_model.ProductReleaseReleased && current.ReleasedAt.After(release.ReleasedAt) {
			return nil
		}
	}
	affected, err := db.GetEngine(ctx).ID(product.ID).Cols("current_release_id").Update(&odm_model.Product{
		CurrentReleaseID: release.ID,
	})
	if err != nil {
		return fmt.Errorf("同步产品当前正式发布失败：%w", err)
	}
	if affected == 0 {
		return fmt.Errorf("同步产品当前正式发布失败：产品不存在")
	}
	return nil
}
