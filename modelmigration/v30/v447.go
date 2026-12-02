// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

// printTemplateV447 is a print template of one business object, for example
// the order confirmation. Content is an html/template source rendered into a
// printable page; the browser prints or saves it as PDF.
type printTemplateV447 struct {
	ID          int64  `xorm:"pk autoincr"`
	ObjectType  string `xorm:"VARCHAR(50) NOT NULL INDEX"`
	Code        string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	Name        string `xorm:"VARCHAR(255) NOT NULL"`
	Content     string `xorm:"LONGTEXT"`
	Paper       string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'A4'"`
	IsDefault   bool   `xorm:"NOT NULL DEFAULT false"`
	Status      string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'enabled'"`
	CreatedBy   int64  `xorm:"NOT NULL DEFAULT 0"`
	UpdatedBy   int64  `xorm:"NOT NULL DEFAULT 0"`
	CreatedUnix int64  `xorm:"created"`
	UpdatedUnix int64  `xorm:"updated"`
}

func (printTemplateV447) TableName() string { return "odm_print_template" }

// AddODMPrintTemplate creates the print template table.
func AddODMPrintTemplate(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(printTemplateV447),
	); err != nil {
		return fmt.Errorf("同步打印模板表失败: %w", err)
	}
	return nil
}
