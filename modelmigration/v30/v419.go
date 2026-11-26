// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

// dictItemV419 stores the maintainable options of the fixed dictionary types of
// the customer and brand business objects.
type dictItemV419 struct {
	ID int64 `xorm:"pk autoincr"`

	DictType string `xorm:"VARCHAR(50) NOT NULL UNIQUE(dict_item_key) INDEX"`
	ItemKey  string `xorm:"VARCHAR(100) NOT NULL UNIQUE(dict_item_key)"`
	ItemName string `xorm:"VARCHAR(200) NOT NULL"`

	SortOrder int  `xorm:"NOT NULL DEFAULT 0"`
	Enabled   bool `xorm:"NOT NULL DEFAULT true"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (dictItemV419) TableName() string { return "odm_dict_item" }

type dictSeed struct {
	DictType  string
	ItemKey   string
	ItemName  string
	SortOrder int
}

// dictSeeds provides the initial options. They are only inserted when the key is
// missing, so an administrator's rename or disable survives a re-run and future
// upgrades.
var dictSeeds = []dictSeed{
	{"customer_type", "brand_owner", "品牌方", 10},
	{"customer_type", "trader", "贸易商", 20},
	{"customer_type", "oem", "代工厂", 30},
	{"customer_type", "retailer", "零售商", 40},
	{"customer_type", "end_user", "终端用户", 50},
	{"customer_type", "other", "其他", 90},

	{"customer_nature", "state_owned", "国企", 10},
	{"customer_nature", "private", "民营", 20},
	{"customer_nature", "foreign", "外资", 30},
	{"customer_nature", "joint_venture", "合资", 40},
	{"customer_nature", "individual", "个体", 50},

	{"industry", "cosmetics", "化妆品", 10},
	{"industry", "daily_chemical", "日化", 20},
	{"industry", "food_beverage", "食品饮料", 30},
	{"industry", "health_care", "医药健康", 40},
	{"industry", "other", "其他", 90},

	{"customer_level", "a", "A 级", 10},
	{"customer_level", "b", "B 级", 20},
	{"customer_level", "c", "C 级", 30},
	{"customer_level", "d", "D 级", 40},

	{"enterprise_scale", "micro", "微型", 10},
	{"enterprise_scale", "small", "小型", 20},
	{"enterprise_scale", "medium", "中型", 30},
	{"enterprise_scale", "large", "大型", 40},

	{"customer_source", "exhibition", "展会", 10},
	{"customer_source", "website", "官网", 20},
	{"customer_source", "referral", "客户转介绍", 30},
	{"customer_source", "outbound", "主动开发", 40},
	{"customer_source", "ecommerce", "电商平台", 50},
	{"customer_source", "other", "其他", 90},

	{"sales_region", "east_china", "华东", 10},
	{"sales_region", "south_china", "华南", 20},
	{"sales_region", "north_china", "华北", 30},
	{"sales_region", "central_china", "华中", 40},
	{"sales_region", "southwest", "西南", 50},
	{"sales_region", "northwest", "西北", 60},
	{"sales_region", "northeast", "东北", 70},
	{"sales_region", "overseas", "海外", 80},

	{"product_category", "skincare", "护肤", 10},
	{"product_category", "makeup", "彩妆", 20},
	{"product_category", "fragrance", "香水", 30},
	{"product_category", "personal_care", "个护", 40},
	{"product_category", "hair_care", "洗护", 50},
	{"product_category", "mother_baby", "母婴", 60},
	{"product_category", "health", "大健康", 70},

	{"brand_positioning", "luxury", "高端", 10},
	{"brand_positioning", "premium", "中高端", 20},
	{"brand_positioning", "mass", "大众", 30},
	{"brand_positioning", "professional", "专业线", 40},

	{"brand_level", "intl_first", "国际一线", 10},
	{"brand_level", "intl_second", "国际二线", 20},
	{"brand_level", "domestic_first", "国内一线", 30},
	{"brand_level", "domestic_second", "国内二线", 40},
	{"brand_level", "emerging", "新锐品牌", 50},

	{"brand_type", "own", "自有品牌", 10},
	{"brand_type", "licensed", "授权品牌", 20},
	{"brand_type", "agency", "代理品牌", 30},
	{"brand_type", "co_brand", "联合品牌", 40},

	{"target_consumer", "young_female", "年轻女性", 10},
	{"target_consumer", "family", "家庭用户", 20},
	{"target_consumer", "professional", "专业客户", 30},
	{"target_consumer", "male", "男性用户", 40},

	{"target_market", "domestic", "国内市场", 10},
	{"target_market", "europe_us", "欧美", 20},
	{"target_market", "southeast_asia", "东南亚", 30},
	{"target_market", "japan_korea", "日韩", 40},
	{"target_market", "middle_east", "中东", 50},

	{"sales_channel", "counter", "线下专柜", 10},
	{"sales_channel", "cs", "CS 渠道", 20},
	{"sales_channel", "supermarket", "商超", 30},
	{"sales_channel", "ecommerce", "电商", 40},
	{"sales_channel", "livestream", "直播", 50},
	{"sales_channel", "cross_border", "跨境", 60},
}

// AddODMDictionaryItems creates the dictionary table and seeds the initial
// options idempotently.
func AddODMDictionaryItems(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(dictItemV419),
	); err != nil {
		return fmt.Errorf("同步字典表失败: %w", err)
	}

	now := time.Now()
	for _, seed := range dictSeeds {
		count, err := x.Where("dict_type = ?", seed.DictType).
			And("item_key = ?", seed.ItemKey).
			Count(new(dictItemV419))
		if err != nil {
			return fmt.Errorf("检查字典项 %s/%s 失败: %w", seed.DictType, seed.ItemKey, err)
		}
		if count > 0 {
			continue
		}
		item := &dictItemV419{
			DictType:  seed.DictType,
			ItemKey:   seed.ItemKey,
			ItemName:  seed.ItemName,
			SortOrder: seed.SortOrder,
			Enabled:   true,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if _, err := x.Insert(item); err != nil {
			return fmt.Errorf("初始化字典项 %s/%s 失败: %w", seed.DictType, seed.ItemKey, err)
		}
	}
	return nil
}
