// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

type materialCoverV442 struct {
	ID                int64 `xorm:"pk autoincr"`
	CoverAttachmentID int64 `xorm:"NOT NULL DEFAULT 0"`
}

func (materialCoverV442) TableName() string { return "odm_material" }

type materialAttachmentCaptionV442 struct {
	ID      int64  `xorm:"pk autoincr"`
	Caption string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
}

func (materialAttachmentCaptionV442) TableName() string { return "odm_material_attachment" }

// AddODMMaterialAlbum adds the chosen cover of a material and the caption of
// its album media (T21). New columns only; existing rows keep 0 / empty,
// which means "first available image" and "no caption".
func AddODMMaterialAlbum(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(materialCoverV442)); err != nil {
		return fmt.Errorf("同步物料封面列失败: %w", err)
	}
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(materialAttachmentCaptionV442)); err != nil {
		return fmt.Errorf("同步物料媒体说明列失败: %w", err)
	}
	return nil
}
