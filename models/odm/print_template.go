// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"

	"gitea.dev/models/db"
)

// PrintTemplate is a print template of one business object (object_type),
// for example the order confirmation of an order. Content is an
// html/template source; at most one enabled template per object is default.
type PrintTemplate struct {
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

func (PrintTemplate) TableName() string { return "odm_print_template" }

func init() {
	db.RegisterModel(new(PrintTemplate))
}

// ListPrintTemplates lists the templates of one object type, or all when
// objectType is empty.
func ListPrintTemplates(ctx context.Context, objectType string) ([]*PrintTemplate, error) {
	sess := db.GetEngine(ctx).OrderBy("object_type, is_default DESC, id")
	if objectType != "" {
		sess = sess.Where("object_type = ?", objectType)
	}
	items := make([]*PrintTemplate, 0)
	return items, sess.Find(&items)
}

// GetPrintTemplateByID returns one template.
func GetPrintTemplateByID(ctx context.Context, id int64) (*PrintTemplate, error) {
	item := new(PrintTemplate)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, fmt.Errorf("打印模板不存在")
	}
	return item, nil
}

// GetPrintTemplateByCode returns one template or nil.
func GetPrintTemplateByCode(ctx context.Context, code string) (*PrintTemplate, error) {
	item := new(PrintTemplate)
	has, err := db.GetEngine(ctx).Where("code = ?", code).Get(item)
	if err != nil || !has {
		return nil, err
	}
	return item, nil
}

// ListEnabledPrintTemplates lists the enabled templates of one object, the
// default first.
func ListEnabledPrintTemplates(ctx context.Context, objectType string) ([]*PrintTemplate, error) {
	items := make([]*PrintTemplate, 0)
	return items, db.GetEngine(ctx).Where("object_type = ? AND status = ?", objectType, "enabled").
		OrderBy("is_default DESC, id").Find(&items)
}
