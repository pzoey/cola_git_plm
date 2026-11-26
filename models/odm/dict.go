// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"gitea.dev/models/db"
)

// Dictionary types of the customer and brand business objects. The keys are
// stable: they are stored in the business tables, so renaming one needs a data
// migration. Labels belong to odm_dict_item and are maintained by the
// administrator.
const (
	DictCustomerType     = "customer_type"
	DictCustomerNature   = "customer_nature"
	DictIndustry         = "industry"
	DictCustomerLevel    = "customer_level"
	DictEnterpriseScale  = "enterprise_scale"
	DictCustomerSource   = "customer_source"
	DictSalesRegion      = "sales_region"
	DictProductCategory  = "product_category"
	DictBrandPositioning = "brand_positioning"
	DictBrandLevel       = "brand_level"
	DictBrandType        = "brand_type"
	DictTargetConsumer   = "target_consumer"
	DictTargetMarket     = "target_market"
	DictSalesChannel     = "sales_channel"
)

// DictTypeLabels is the ordered list of dictionary types shown in the admin
// dictionary page.
var DictTypeLabels = []struct {
	Type  string
	Label string
}{
	{DictCustomerType, "客户类型"},
	{DictCustomerNature, "客户性质"},
	{DictIndustry, "所属行业"},
	{DictCustomerLevel, "客户等级"},
	{DictEnterpriseScale, "企业规模"},
	{DictCustomerSource, "客户来源"},
	{DictSalesRegion, "销售区域"},
	{DictProductCategory, "产品类别"},
	{DictBrandPositioning, "品牌定位"},
	{DictBrandLevel, "品牌档次"},
	{DictBrandType, "品牌类型"},
	{DictTargetConsumer, "目标消费群体"},
	{DictTargetMarket, "目标市场"},
	{DictSalesChannel, "销售渠道"},
}

// IsValidDictType reports whether the type is a supported dictionary.
func IsValidDictType(dictType string) bool {
	for _, item := range DictTypeLabels {
		if item.Type == dictType {
			return true
		}
	}
	return false
}

// DictTypeLabel resolves the Chinese label of a dictionary type.
func DictTypeLabel(dictType string) string {
	for _, item := range DictTypeLabels {
		if item.Type == dictType {
			return item.Label
		}
	}
	return dictType
}

// DictItem is one selectable option. ItemKey is stored on the business record,
// so a label can be renamed without touching the business tables.
type DictItem struct {
	ID int64 `xorm:"pk autoincr"`

	DictType string `xorm:"VARCHAR(50) NOT NULL UNIQUE(dict_item_key) INDEX"`
	ItemKey  string `xorm:"VARCHAR(100) NOT NULL UNIQUE(dict_item_key)"`
	ItemName string `xorm:"VARCHAR(200) NOT NULL"`

	SortOrder int  `xorm:"NOT NULL DEFAULT 0"`
	Enabled   bool `xorm:"NOT NULL DEFAULT true"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (DictItem) TableName() string {
	return "odm_dict_item"
}

func init() {
	db.RegisterModel(new(DictItem))
}

func ListDictItems(ctx context.Context, dictType string) ([]*DictItem, error) {
	items := make([]*DictItem, 0)
	if err := db.GetEngine(ctx).
		Where("dict_type = ?", strings.TrimSpace(dictType)).
		Asc("sort_order").Asc("id").
		Find(&items); err != nil {
		return nil, fmt.Errorf("ListDictItems: %w", err)
	}
	return items, nil
}

// ListEnabledDictItems returns only the selectable options of a type.
func ListEnabledDictItems(ctx context.Context, dictType string) ([]*DictItem, error) {
	items, err := ListDictItems(ctx, dictType)
	if err != nil {
		return nil, err
	}
	enabled := make([]*DictItem, 0, len(items))
	for _, item := range items {
		if item.Enabled {
			enabled = append(enabled, item)
		}
	}
	return enabled, nil
}

// ListAllDictItems loads every option once so a form page renders all selects
// with a single query.
func ListAllDictItems(ctx context.Context) (map[string][]*DictItem, error) {
	items := make([]*DictItem, 0)
	if err := db.GetEngine(ctx).Asc("sort_order").Asc("id").Find(&items); err != nil {
		return nil, fmt.Errorf("ListAllDictItems: %w", err)
	}
	result := make(map[string][]*DictItem, len(DictTypeLabels))
	for _, item := range items {
		result[item.DictType] = append(result[item.DictType], item)
	}
	return result, nil
}

// DictItemNameMap maps an item key to its label. Unknown keys (for example
// historical import values) are returned as-is by the display helpers.
func DictItemNameMap(ctx context.Context, dictType string) (map[string]string, error) {
	items, err := ListDictItems(ctx, dictType)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(items))
	for _, item := range items {
		names[item.ItemKey] = item.ItemName
	}
	return names, nil
}

// DictItemDisplay returns the label of a stored key, falling back to the key so
// imported legacy values are never hidden.
func DictItemDisplay(names map[string]string, key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	if name, ok := names[key]; ok {
		return name
	}
	return key
}

// DictItemKeys returns the item keys in display order.
func DictItemKeys(items []*DictItem) []string {
	keys := make([]string, 0, len(items))
	for _, item := range items {
		keys = append(keys, item.ItemKey)
	}
	return keys
}

// SortedDictTypes keeps the admin page stable when options are added later.
func SortedDictTypes() []string {
	types := make([]string, 0, len(DictTypeLabels))
	for _, item := range DictTypeLabels {
		types = append(types, item.Type)
	}
	sort.Strings(types)
	return types
}

func CreateDictItem(ctx context.Context, item *DictItem) error {
	if item == nil {
		return fmt.Errorf("字典项不能为空")
	}
	item.DictType = strings.TrimSpace(item.DictType)
	item.ItemKey = strings.TrimSpace(item.ItemKey)
	item.ItemName = strings.TrimSpace(item.ItemName)
	if !IsValidDictType(item.DictType) {
		return fmt.Errorf("字典类型不正确")
	}
	if item.ItemKey == "" || item.ItemName == "" {
		return fmt.Errorf("字典项键值和名称不能为空")
	}
	if _, err := db.GetEngine(ctx).Insert(item); err != nil {
		if IsDuplicatedKeyError(err) {
			return fmt.Errorf("该字典类型下已存在相同键值")
		}
		return fmt.Errorf("创建字典项失败: %w", err)
	}
	return nil
}

func UpdateDictItem(ctx context.Context, item *DictItem) error {
	if item == nil || item.ID <= 0 {
		return fmt.Errorf("字典项不正确")
	}
	affected, err := db.GetEngine(ctx).
		ID(item.ID).
		Cols("item_name", "sort_order", "enabled").
		Update(item)
	if err != nil {
		return fmt.Errorf("更新字典项失败: %w", err)
	}
	if affected == 0 {
		if _, err := getDictItemByID(ctx, item.ID); err != nil {
			return err
		}
	}
	return nil
}

func DeleteDictItem(ctx context.Context, id int64) error {
	affected, err := db.GetEngine(ctx).ID(id).Delete(new(DictItem))
	if err != nil {
		return fmt.Errorf("删除字典项失败: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("字典项不存在")
	}
	return nil
}

func getDictItemByID(ctx context.Context, id int64) (*DictItem, error) {
	item := new(DictItem)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, fmt.Errorf("读取字典项失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("字典项不存在")
	}
	return item, nil
}

// GetDictItemByID exposes the read used by the admin edit form.
func GetDictItemByID(ctx context.Context, id int64) (*DictItem, error) {
	if id <= 0 {
		return nil, fmt.Errorf("字典项不正确")
	}
	return getDictItemByID(ctx, id)
}

// IsDuplicatedKeyError detects the unique constraint violation of the dialect.
func IsDuplicatedKeyError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "duplicate") || strings.Contains(msg, "unique constraint") || strings.Contains(msg, "unique failed")
}
