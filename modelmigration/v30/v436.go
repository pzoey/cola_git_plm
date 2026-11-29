// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"fmt"

	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	"xorm.io/xorm"
)

type productSchemaV436 struct {
	ID            int64  `xorm:"pk autoincr"`
	SchemaVersion int    `xorm:"NOT NULL DEFAULT 0"`
	ExtJSON       string `xorm:"TEXT"`
}

func (productSchemaV436) TableName() string {
	return "odm_product"
}

type productVersionSchemaV436 struct {
	ID               int64  `xorm:"pk autoincr"`
	SchemaCategoryID int64  `xorm:"INDEX NOT NULL DEFAULT 0"`
	SchemaVersion    int    `xorm:"NOT NULL DEFAULT 0"`
	ExtJSON          string `xorm:"TEXT"`
}

func (productVersionSchemaV436) TableName() string {
	return "odm_product_version"
}

func AddODMProductSchemaFields(x *xorm.Engine) error {
	if !setting.ODM.Enabled {
		return nil
	}

	log.Info("Migration[v436]: Add schema fields on odm_product and odm_product_version")

	if err := x.Sync(new(productSchemaV436), new(productVersionSchemaV436)); err != nil {
		return fmt.Errorf("v436: sync product schema fields: %w", err)
	}

	return nil
}
