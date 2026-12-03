// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"time"

	"gitea.dev/models/db"
)

type Dictionary struct {
	ID          int64     `xorm:"pk autoincr"`
	Code        string    `xorm:"VARCHAR(64) NOT NULL UNIQUE"`
	Name        string    `xorm:"VARCHAR(100) NOT NULL"`
	Description string    `xorm:"VARCHAR(500) NOT NULL DEFAULT ''"`
	Enabled     bool      `xorm:"NOT NULL DEFAULT true"`
	CreatedAt   time.Time `xorm:"created"`
	UpdatedAt   time.Time `xorm:"updated"`
}

func (Dictionary) TableName() string { return "odm_dictionary" }

type DictionaryItem struct {
	ID           int64     `xorm:"pk autoincr"`
	DictionaryID int64     `xorm:"NOT NULL INDEX UNIQUE(dictionary_code)"`
	Code         string    `xorm:"VARCHAR(64) NOT NULL UNIQUE(dictionary_code)"`
	Label        string    `xorm:"VARCHAR(100) NOT NULL"`
	SortOrder    int       `xorm:"NOT NULL DEFAULT 0"`
	Enabled      bool      `xorm:"NOT NULL DEFAULT true"`
	CreatedAt    time.Time `xorm:"created"`
	UpdatedAt    time.Time `xorm:"updated"`
}

func (DictionaryItem) TableName() string { return "odm_dictionary_item" }

func init() {
	db.RegisterModel(new(Dictionary))
	db.RegisterModel(new(DictionaryItem))
}

func ListDictionaries(ctx context.Context) ([]Dictionary, error) {
	return ListDictionariesByCode(ctx, nil)
}

func ListDictionariesByCode(ctx context.Context, codes []string) ([]Dictionary, error) {
	engine := db.GetEngine(ctx)
	query := engine.Asc("code")
	if len(codes) > 0 {
		query = query.In("code", codes)
	}
	var rows []Dictionary
	err := query.Find(&rows)
	return rows, err
}

func ListDictionaryItems(ctx context.Context, dictionaryIDs []int64) ([]DictionaryItem, error) {
	if len(dictionaryIDs) == 0 {
		return nil, nil
	}
	var rows []DictionaryItem
	err := db.GetEngine(ctx).In("dictionary_id", dictionaryIDs).Asc("sort_order", "id").Find(&rows)
	return rows, err
}

func GetDictionaryByID(ctx context.Context, id int64) (*Dictionary, error) {
	row := new(Dictionary)
	has, err := db.GetEngine(ctx).ID(id).Get(row)
	if !has || err != nil {
		return nil, err
	}
	return row, nil
}
