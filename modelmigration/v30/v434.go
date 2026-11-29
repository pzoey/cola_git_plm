// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"fmt"

	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	"xorm.io/xorm"
)

type categorySharedSchemaV434 struct {
	ID                                int64 `xorm:"pk autoincr"`
	MaterialOwnerID                   int64 `xorm:"INDEX NOT NULL DEFAULT 0"`
	MaterialActiveSchemaVersion       int   `xorm:"NOT NULL DEFAULT 0"`
	ProductActiveSchemaVersion        int   `xorm:"NOT NULL DEFAULT 0"`
	ProductVersionActiveSchemaVersion int   `xorm:"NOT NULL DEFAULT 0"`
}

func (categorySharedSchemaV434) TableName() string {
	return "odm_category"
}

func AddODMCategorySharedSchema(x *xorm.Engine) error {
	if !setting.ODM.Enabled {
		return nil
	}

	log.Info("Migration[v434]: Add shared schema columns and material owner on odm_category")

	if err := x.Sync(new(categorySharedSchemaV434)); err != nil {
		return fmt.Errorf("v434: sync odm_category shared schema columns: %w", err)
	}

	return nil
}
