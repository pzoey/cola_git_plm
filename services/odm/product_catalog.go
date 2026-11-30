// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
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

func enrichProduct(ctx context.Context, product *odm_model.Product) error {
	if product == nil || product.CategoryID <= 0 {
		return nil
	}
	category, err := odm_model.GetCategoryByID(ctx, product.CategoryID)
	if err != nil {
		return err
	}
	product.CategoryName = category.Name
	return nil
}

// CatalogProductDetail is the read-only formal-product page in the material library.
type CatalogProductDetail struct {
	Product        *odm_model.Product
	Release        *odm_model.ProductRelease
	Version        *odm_model.ProductVersion
	BOM            []*odm_model.BOM
	CanReadVersion bool
	ProductExt     *CatalogExtView
}

func GetCatalogProductDetail(ctx context.Context, doer *user_model.User, productID, releaseID int64) (*CatalogProductDetail, error) {
	if productID <= 0 {
		return nil, fmt.Errorf("产品无效")
	}
	product, err := odm_model.GetProductByID(ctx, productID)
	if err != nil {
		return nil, err
	}
	if err := enrichProduct(ctx, product); err != nil {
		return nil, err
	}
	if releaseID <= 0 {
		releaseID = product.CurrentReleaseID
	}
	if releaseID <= 0 {
		return nil, fmt.Errorf("该产品还没有正式发布")
	}
	release, err := GetProductReleaseByID(ctx, releaseID)
	if err != nil {
		return nil, err
	}
	if release.ReleaseStatus != odm_model.ProductReleaseReleased {
		return nil, fmt.Errorf("只能查看已成功的正式发布")
	}
	version, err := odm_model.GetProductVersionByID(ctx, release.ProductVersionID)
	if err != nil {
		return nil, err
	}
	if version.ProductID != product.ID {
		return nil, fmt.Errorf("正式发布不属于该产品")
	}
	if err := FillReleaseCostSnapshots(ctx, []*odm_model.ProductRelease{release}); err != nil {
		return nil, err
	}
	detail := &CatalogProductDetail{
		Product:    product,
		Release:    release,
		Version:    version,
		ProductExt: ProductExtForDisplay(ctx, product),
	}
	ok, err := CanUserReadProductVersion(ctx, doer, version.ID)
	if err != nil {
		return nil, err
	}
	detail.CanReadVersion = ok
	if ok && strings.TrimSpace(release.BOMSnapshot) != "" {
		if err := json.Unmarshal([]byte(release.BOMSnapshot), &detail.BOM); err != nil {
			return nil, fmt.Errorf("解析正式发布 BOM 快照失败：%w", err)
		}
	}
	return detail, nil
}
