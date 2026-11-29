// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"fmt"

	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	"xorm.io/xorm"
)

type materialSchemaV435 struct {
	ID            int64  `xorm:"pk autoincr"`
	SchemaVersion int    `xorm:"NOT NULL DEFAULT 0"`
	ExtJSON       string `xorm:"TEXT"`
}

func (materialSchemaV435) TableName() string {
	return "odm_material"
}

func AddODMMaterialSchemaFields(x *xorm.Engine) error {
	if !setting.ODM.Enabled {
		return nil
	}

	log.Info("Migration[v435]: Add schema_version and ext_json on odm_material")

	if err := x.Sync(new(materialSchemaV435)); err != nil {
		return fmt.Errorf("v435: sync odm_material schema fields: %w", err)
	}

	return nil
}
