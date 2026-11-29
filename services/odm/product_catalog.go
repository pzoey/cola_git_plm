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

	"xorm.io/xorm"
)

const (
	MaterialLibraryTabMaterials = "materials"
	MaterialLibraryTabProducts  = "products"
	MaterialLibraryTabAll       = "all"
)

// MaterialLibraryItem is one row in the material library list.
type MaterialLibraryItem struct {
	ObjectType   string
	ObjectLabel  string
	Material     *odm_model.Material
	Product      *odm_model.Product
	Release      *odm_model.ProductRelease
	CategoryName string
}

// FormalCatalogProduct is a formal product in the material library.
type FormalCatalogProduct struct {
	Product      *odm_model.Product
	Release      *odm_model.ProductRelease
	CategoryName string
}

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

func ListFormalCatalogProducts(ctx context.Context, keyword string, page, pageSize int) ([]*FormalCatalogProduct, int64, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	keyword = strings.TrimSpace(keyword)
	build := func() *xorm.Session {
		query := db.GetEngine(ctx).Table("odm_product").
			Join("INNER", "odm_product_release", "odm_product_release.id = odm_product.current_release_id").
			Where("odm_product.current_release_id > 0").
			And("odm_product.product_status <> ?", "discontinued").
			And("odm_product_release.release_status = ?", odm_model.ProductReleaseReleased)
		if keyword != "" {
			like := "%" + strings.ToLower(keyword) + "%"
			query = query.And("(LOWER(odm_product.product_code) LIKE ? OR LOWER(odm_product.product_name) LIKE ? OR LOWER(odm_product_release.release_version) LIKE ? OR LOWER(odm_product_release.git_tag) LIKE ?)", like, like, like, like)
		}
		return query
	}
	total, err := build().Count(new(odm_model.Product))
	if err != nil {
		return nil, 0, fmt.Errorf("统计正式产品目录失败：%w", err)
	}
	products := make([]*odm_model.Product, 0)
	err = build().Desc("odm_product_release.released_at").Desc("odm_product.id").
		Limit(pageSize, (page-1)*pageSize).
		Find(&products)
	if err != nil {
		return nil, 0, fmt.Errorf("查询正式产品目录失败：%w", err)
	}
	items := make([]*FormalCatalogProduct, 0, len(products))
	for _, product := range products {
		if product.CategoryID > 0 {
			if category, err := odm_model.GetCategoryByID(ctx, product.CategoryID); err == nil && category != nil {
				product.CategoryName = category.Name
			}
		}
		release, err := GetProductReleaseByID(ctx, product.CurrentReleaseID)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, &FormalCatalogProduct{Product: product, Release: release, CategoryName: product.CategoryName})
	}
	return items, total, nil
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

func ListMaterialLibrary(ctx context.Context, doer *user_model.User, tab, keyword, inquiryStatus string, page, pageSize int) ([]*MaterialLibraryItem, int64, error) {
	tab = strings.TrimSpace(tab)
	if tab == "" {
		tab = MaterialLibraryTabMaterials
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	switch tab {
	case MaterialLibraryTabMaterials:
		materials, total, err := ListMaterialsForUser(ctx, doer, odm_model.MaterialListOptions{
			Keyword: keyword, InquiryStatus: inquiryStatus, Status: "enabled", Page: page, PageSize: pageSize,
		})
		if err != nil {
			return nil, 0, err
		}
		items := make([]*MaterialLibraryItem, 0, len(materials))
		for _, material := range materials {
			items = append(items, &MaterialLibraryItem{ObjectType: "material", ObjectLabel: "基础物料", Material: material, CategoryName: material.CategoryName})
		}
		return items, total, nil
	case MaterialLibraryTabProducts:
		products, total, err := ListFormalCatalogProducts(ctx, keyword, page, pageSize)
		if err != nil {
			return nil, 0, err
		}
		items := make([]*MaterialLibraryItem, 0, len(products))
		for _, product := range products {
			items = append(items, &MaterialLibraryItem{ObjectType: "product", ObjectLabel: "正式产品", Product: product.Product, Release: product.Release, CategoryName: product.CategoryName})
		}
		return items, total, nil
	case MaterialLibraryTabAll:
		materials, _, err := ListMaterialsForUser(ctx, doer, odm_model.MaterialListOptions{
			Keyword: keyword, Status: "enabled", Page: 1, PageSize: 1000,
		})
		if err != nil {
			return nil, 0, err
		}
		products, _, err := ListFormalCatalogProducts(ctx, keyword, 1, 1000)
		if err != nil {
			return nil, 0, err
		}
		items := make([]*MaterialLibraryItem, 0, len(materials)+len(products))
		for _, material := range materials {
			items = append(items, &MaterialLibraryItem{ObjectType: "material", ObjectLabel: "基础物料", Material: material, CategoryName: material.CategoryName})
		}
		for _, product := range products {
			items = append(items, &MaterialLibraryItem{ObjectType: "product", ObjectLabel: "正式产品", Product: product.Product, Release: product.Release, CategoryName: product.CategoryName})
		}
		total := int64(len(items))
		start := (page - 1) * pageSize
		if start > len(items) {
			start = len(items)
		}
		end := start + pageSize
		if end > len(items) {
			end = len(items)
		}
		return items[start:end], total, nil
	default:
		return nil, 0, fmt.Errorf("不支持的物料库页签")
	}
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
