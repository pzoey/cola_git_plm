// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type dictionaryV458 struct {
	ID          int64     `xorm:"pk autoincr"`
	Code        string    `xorm:"VARCHAR(64) NOT NULL UNIQUE"`
	Name        string    `xorm:"VARCHAR(100) NOT NULL"`
	Description string    `xorm:"VARCHAR(500) NOT NULL DEFAULT ''"`
	Enabled     bool      `xorm:"NOT NULL DEFAULT true"`
	CreatedAt   time.Time `xorm:"created"`
	UpdatedAt   time.Time `xorm:"updated"`
}

func (dictionaryV458) TableName() string { return "odm_dictionary" }

type dictionaryItemV458 struct {
	ID           int64     `xorm:"pk autoincr"`
	DictionaryID int64     `xorm:"NOT NULL INDEX UNIQUE(dictionary_code)"`
	Code         string    `xorm:"VARCHAR(64) NOT NULL UNIQUE(dictionary_code)"`
	Label        string    `xorm:"VARCHAR(100) NOT NULL"`
	SortOrder    int       `xorm:"NOT NULL DEFAULT 0"`
	Enabled      bool      `xorm:"NOT NULL DEFAULT true"`
	CreatedAt    time.Time `xorm:"created"`
	UpdatedAt    time.Time `xorm:"updated"`
}

func (dictionaryItemV458) TableName() string { return "odm_dictionary_item" }

type customerDictionaryFieldsV458 struct {
	CustomerGroup  string `xorm:"VARCHAR(64) NOT NULL DEFAULT ''"`
	CustomerGrade  string `xorm:"VARCHAR(64) NOT NULL DEFAULT ''"`
	CustomerSource string `xorm:"VARCHAR(64) NOT NULL DEFAULT ''"`
	CustomerNature string `xorm:"VARCHAR(64) NOT NULL DEFAULT ''"`
	Industry       string `xorm:"VARCHAR(64) NOT NULL DEFAULT ''"`
	Website        string `xorm:"VARCHAR(500) NOT NULL DEFAULT ''"`
}

func (customerDictionaryFieldsV458) TableName() string { return "odm_customer" }

func AddODMDictionaries(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(dictionaryV458), new(dictionaryItemV458), new(customerDictionaryFieldsV458))
	return err
}
