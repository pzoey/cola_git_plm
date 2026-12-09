// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"

	"xorm.io/builder"
)

const (
	ProductVersionStatusDraft       = "draft"
	ProductVersionStatusDiscussing  = "discussing"
	ProductVersionStatusConfirmed   = "confirmed"
	ProductVersionStatusDevelopment = "development"
)

type ProductVersion struct {
	ID int64 `xorm:"pk autoincr"`

	ProductID int64 `xorm:"NOT NULL INDEX"`

	// A scheme without a Git branch has both an empty name and a zero ID.
	BranchName string `xorm:"VARCHAR(255) NOT NULL"`
	BranchID   int64  `xorm:"NOT NULL"`

	// A later engineering scheme reserves its branch baseline before writing Git.
	PendingBranchBaseSHA  string `xorm:"VARCHAR(64) NOT NULL DEFAULT ''"`
	PendingBranchSourceID int64  `xorm:"NOT NULL DEFAULT 0"`

	VersionCode string `xorm:"VARCHAR(100) NOT NULL"`
	VersionName string `xorm:"VARCHAR(255)"`

	VersionStatus string `xorm:"VARCHAR(30) NOT NULL"`
	Description   string `xorm:"TEXT"`

	CreatedBy int64     `xorm:"NOT NULL"`
	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`

	SchemaCategoryID int64  `xorm:"INDEX NOT NULL DEFAULT 0"`
	SchemaVersion    int    `xorm:"NOT NULL DEFAULT 0"`
	ExtJSON          string `xorm:"TEXT"`

	ProductName string `xorm:"-"`

	// ActiveReleaseID identifies the release currently awaiting approval.
	// Zero means there is no active release task.
	ActiveReleaseID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`

	// A durable activity slot; release and workspace acquisition share this row.
	ActiveWorkspaceID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
	// Incremented inside a transaction to lock this version across processes.
	CoordinationRevision int64 `xorm:"NOT NULL DEFAULT 0"`

	// SourceReleaseID identifies the published release used to create this version.
	SourceReleaseID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
	// SourceVersionID is the configuration version this version was created from.
	// Zero means the source version was not recorded (historical rows).
	SourceVersionID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
	// SourceCommitSHA is the commit this version's branch was created from.
	SourceCommitSHA string `xorm:"VARCHAR(64) NOT NULL DEFAULT '' INDEX"`
}

// HasBranch reports whether a scheme has an engineering branch binding.
func (v *ProductVersion) HasBranch() bool {
	return v != nil && v.BranchID > 0 && strings.TrimSpace(v.BranchName) != ""
}

func (ProductVersion) TableName() string {
	return "odm_product_version"
}

func init() {
	db.RegisterModel(new(ProductVersion))
}

// CreateProductVersion creates a product version.
func CreateProductVersion(
	ctx context.Context,
	version *ProductVersion,
) error {
	if version == nil {
		return fmt.Errorf("CreateProductVersion: version cannot be nil")
	}

	if version.ProductID <= 0 {
		return fmt.Errorf("CreateProductVersion: invalid product ID")
	}
	if !version.HasBranch() && (version.BranchID != 0 || version.BranchName != "") {
		return fmt.Errorf("CreateProductVersion: invalid branch binding")
	}

	_, err := db.GetEngine(ctx).Insert(version)
	if err != nil {
		return fmt.Errorf("CreateProductVersion: %w", err)
	}

	return nil
}

// ListProductVersions returns all versions belonging to a product.
func ListProductVersions(
	ctx context.Context,
	productID int64,
) ([]*ProductVersion, error) {
	if productID <= 0 {
		return nil, fmt.Errorf("ListProductVersions: invalid product ID")
	}

	versions := make([]*ProductVersion, 0)

	err := db.GetEngine(ctx).
		Where("product_id = ?", productID).
		Asc("created_at").
		Asc("id").
		Find(&versions)
	if err != nil {
		return nil, fmt.Errorf("ListProductVersions: %w", err)
	}

	return versions, nil
}

// ListProductVersionsScoped lists the versions of one product inside the
// caller's data permission condition. A nil scope means unrestricted.
func ListProductVersionsScoped(
	ctx context.Context,
	scope builder.Cond,
	productID int64,
) ([]*ProductVersion, error) {
	if productID <= 0 {
		return nil, fmt.Errorf("ListProductVersionsScoped: invalid product ID")
	}

	versions := make([]*ProductVersion, 0)
	query := db.GetEngine(ctx).Where("product_id = ?", productID)
	if scope != nil {
		query = query.Where(scope)
	}
	if err := query.Asc("created_at").Asc("id").Find(&versions); err != nil {
		return nil, fmt.Errorf("ListProductVersionsScoped: %w", err)
	}
	return versions, nil
}

// ListProductVersionsByProductIDsScoped is the scoped variant of
// ListProductVersionsByProductIDs.
func ListProductVersionsByProductIDsScoped(
	ctx context.Context,
	scope builder.Cond,
	productIDs []int64,
) ([]*ProductVersion, error) {
	if len(productIDs) == 0 {
		return []*ProductVersion{}, nil
	}

	versions := make([]*ProductVersion, 0)
	query := db.GetEngine(ctx).In("product_id", productIDs)
	if scope != nil {
		query = query.Where(scope)
	}
	if err := query.Asc("product_id").Desc("updated_at").Desc("id").Find(&versions); err != nil {
		return nil, fmt.Errorf("list product versions by product IDs: %w", err)
	}
	return versions, nil
}

// ListProductVersionsByProductIDs returns versions for multiple products.
func ListProductVersionsByProductIDs(
	ctx context.Context,
	productIDs []int64,
) ([]*ProductVersion, error) {
	if len(productIDs) == 0 {
		return []*ProductVersion{}, nil
	}

	versions := make([]*ProductVersion, 0)

	err := db.GetEngine(ctx).
		In("product_id", productIDs).
		Asc("product_id").
		Desc("updated_at").
		Desc("id").
		Find(&versions)
	if err != nil {
		return nil, fmt.Errorf(
			"list product versions by product IDs: %w",
			err,
		)
	}

	return versions, nil
}

// GetProductVersionByID returns a product version by ID.
func GetProductVersionByID(ctx context.Context, versionID int64) (*ProductVersion, error) {
	if versionID <= 0 {
		return nil, fmt.Errorf("产品版本ID无效")
	}

	version := new(ProductVersion)
	has, err := db.GetEngine(ctx).ID(versionID).Get(version)
	if err != nil {
		return nil, fmt.Errorf("查询产品版本失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("产品版本不存在")
	}
	return version, nil
}
