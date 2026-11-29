// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"fmt"

	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	"xorm.io/xorm"
)

type productCurrentReleaseV437 struct {
	ID               int64 `xorm:"pk autoincr"`
	CurrentReleaseID int64 `xorm:"INDEX NOT NULL DEFAULT 0"`
}

func (productCurrentReleaseV437) TableName() string {
	return "odm_product"
}

func AddODMProductCurrentRelease(x *xorm.Engine) error {
	if !setting.ODM.Enabled {
		return nil
	}

	log.Info("Migration[v437]: Add current_release_id on odm_product")

	if err := x.Sync(new(productCurrentReleaseV437)); err != nil {
		return fmt.Errorf("v437: sync odm_product current_release_id: %w", err)
	}

	return nil
}
