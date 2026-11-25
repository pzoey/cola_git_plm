// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"
)

const (
	// BusinessObjectTypeMain marks an aggregate that owns its own lifecycle.
	BusinessObjectTypeMain = "main"
	// BusinessObjectTypeSub marks an object that only exists inside a main object.
	BusinessObjectTypeSub = "sub"
)

func IsValidBusinessObjectType(objectType string) bool {
	return objectType == BusinessObjectTypeMain || objectType == BusinessObjectTypeSub
}

// BusinessObject is the persisted registration of one source-defined business
// object. The source registry is authoritative for code / model / table and
// relation fields; the database only carries the registration state and the
// administrator-maintained switch.
type BusinessObject struct {
	ID int64 `xorm:"pk autoincr"`

	Code        string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	Name        string `xorm:"VARCHAR(255) NOT NULL"`
	Description string `xorm:"VARCHAR(1000)"`

	ModelName   string `xorm:"VARCHAR(100) NOT NULL"`
	DBTableName string `xorm:"'table_name' VARCHAR(100) NOT NULL"`

	ObjectType string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'main' INDEX"`

	// ParentObjectCode is set for sub objects and always points at a main
	// object. Sub objects inherit the parent's data permission boundary.
	ParentObjectCode string `xorm:"VARCHAR(100) NOT NULL DEFAULT '' INDEX"`

	SupportsDataPermission bool   `xorm:"NOT NULL DEFAULT false"`
	ResolverKey            string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`

	// SupportsApproval / SupportsChangeHistory mirror the source registry so the
	// admin page can read the capability without loading the registry.
	SupportsApproval      bool `xorm:"NOT NULL DEFAULT false"`
	SupportsChangeHistory bool `xorm:"NOT NULL DEFAULT false"`

	// Enabled is administrator-maintained after the first sync; the sync never
	// overwrites it. Registered reflects whether the current source registers
	// the object at all.
	Enabled    bool `xorm:"NOT NULL DEFAULT true"`
	Registered bool `xorm:"NOT NULL DEFAULT true INDEX"`

	SortOrder int `xorm:"NOT NULL DEFAULT 0 INDEX"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (BusinessObject) TableName() string {
	return "odm_business_object"
}

func init() {
	db.RegisterModel(new(BusinessObject))
}

type BusinessObjectListOptions struct {
	Keyword string
	// ObjectType is "" (all), main or sub.
	ObjectType string
	// Registered is "" (all), "registered" or "unregistered".
	Registered string
	Page       int
	PageSize   int
}

func (opts BusinessObjectListOptions) normalize() BusinessObjectListOptions {
	if opts.Page <= 0 {
		opts.Page = 1
	}
	if opts.PageSize <= 0 {
		opts.PageSize = 20
	}
	if !IsValidBusinessObjectType(opts.ObjectType) {
		opts.ObjectType = ""
	}
	if opts.Registered != "registered" && opts.Registered != "unregistered" {
		opts.Registered = ""
	}
	opts.Keyword = strings.TrimSpace(opts.Keyword)
	return opts
}

// ListBusinessObjects returns registered business objects ordered by the source
// sort order, so the page and the registry share one stable ordering.
func ListBusinessObjects(ctx context.Context, opts BusinessObjectListOptions) ([]*BusinessObject, int64, error) {
	opts = opts.normalize()

	countQuery := db.GetEngine(ctx).Table("odm_business_object")
	listQuery := db.GetEngine(ctx).Table("odm_business_object")

	if opts.Keyword != "" {
		like := "%" + strings.ToLower(opts.Keyword) + "%"
		condition := "(LOWER(code) LIKE ? OR LOWER(name) LIKE ? OR LOWER(description) LIKE ? OR LOWER(model_name) LIKE ? OR LOWER(table_name) LIKE ?)"
		args := []any{like, like, like, like, like}
		countQuery = countQuery.Where(condition, args...)
		listQuery = listQuery.Where(condition, args...)
	}
	if opts.ObjectType != "" {
		countQuery = countQuery.And("object_type = ?", opts.ObjectType)
		listQuery = listQuery.And("object_type = ?", opts.ObjectType)
	}
	switch opts.Registered {
	case "registered":
		countQuery = countQuery.And("registered = ?", true)
		listQuery = listQuery.And("registered = ?", true)
	case "unregistered":
		countQuery = countQuery.And("registered = ?", false)
		listQuery = listQuery.And("registered = ?", false)
	}

	total, err := countQuery.Count(new(BusinessObject))
	if err != nil {
		return nil, 0, fmt.Errorf("统计业务对象失败: %w", err)
	}

	items := make([]*BusinessObject, 0, opts.PageSize)
	if err := listQuery.OrderBy("sort_order ASC, id ASC").
		Limit(opts.PageSize, (opts.Page-1)*opts.PageSize).
		Find(&items); err != nil {
		return nil, 0, fmt.Errorf("查询业务对象失败: %w", err)
	}
	return items, total, nil
}

// GetBusinessObjectByCode returns one registration row by its unique code.
func GetBusinessObjectByCode(ctx context.Context, code string) (*BusinessObject, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, fmt.Errorf("业务对象编码不能为空")
	}
	item := new(BusinessObject)
	has, err := db.GetEngine(ctx).Where("code = ?", code).Get(item)
	if err != nil {
		return nil, fmt.Errorf("GetBusinessObjectByCode: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("业务对象 %s 不存在", code)
	}
	return item, nil
}

// CountBusinessObjectsByRegistration counts rows for the page summary.
func CountBusinessObjectsByRegistration(ctx context.Context, registered bool) (int64, error) {
	return db.GetEngine(ctx).Where("registered = ?", registered).Count(new(BusinessObject))
}

// BusinessObjectNameMap returns code -> name for every registration row so the
// admin list can render parent names outside the current page slice.
func BusinessObjectNameMap(ctx context.Context) (map[string]string, error) {
	items := make([]*BusinessObject, 0, 64)
	if err := db.GetEngine(ctx).Cols("code", "name").OrderBy("sort_order ASC, id ASC").Find(&items); err != nil {
		return nil, fmt.Errorf("查询业务对象名称失败: %w", err)
	}
	names := make(map[string]string, len(items))
	for _, item := range items {
		names[item.Code] = item.Name
	}
	return names, nil
}
