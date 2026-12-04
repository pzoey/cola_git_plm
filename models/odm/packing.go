// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"time"

	"gitea.dev/models/db"
)

// PackingSettings retains the legacy settings row used to serialize packing writes.
type PackingSettings struct {
	ID             int64 `xorm:"pk"`
	InnerCapacity  int
	OuterCapacity  int
	PalletCapacity int
	Revision       int64
}

func (PackingSettings) TableName() string { return "odm_packing_settings" }

type PackingOrder struct {
	ID        int64  `xorm:"pk autoincr"`
	Number    string `xorm:"VARCHAR(128) NOT NULL UNIQUE"`
	ValidFrom string `xorm:"VARCHAR(10) NOT NULL"`
	ValidTo   string `xorm:"VARCHAR(10) NOT NULL"`
	Enabled   bool   `xorm:"NOT NULL"`
}

func (PackingOrder) TableName() string { return "odm_packing_order" }

type PackingTask struct {
	ID             int64  `xorm:"pk autoincr"`
	OrderNumber    string `xorm:"VARCHAR(128) NOT NULL unique(task_key)"`
	ProductName    string `xorm:"VARCHAR(128) NOT NULL unique(task_key)"`
	Batch          string `xorm:"VARCHAR(128) NOT NULL unique(task_key)"`
	Quantity       int64  `xorm:"NOT NULL"`
	ValidFrom      string `xorm:"VARCHAR(10) NOT NULL"`
	ValidTo        string `xorm:"VARCHAR(10) NOT NULL"`
	InnerCapacity  int    `xorm:"NOT NULL"`
	OuterCapacity  int    `xorm:"NOT NULL"`
	PalletCapacity int    `xorm:"NOT NULL"`
}

func (PackingTask) TableName() string { return "odm_packing_task" }

// PackingUnit represents a pallet, outer box, inner box, or scanned product.
// Returned products are kept in a separate audit table.
type PackingUnit struct {
	ID       int64  `xorm:"pk autoincr"`
	Code     string `xorm:"VARCHAR(512) NOT NULL"` // original scanner-decoded payload; never store a normalized key here
	CodeHash string `xorm:"CHAR(64) NOT NULL unique(code_return)"`

	// CanonicalHash is the normalized code identity across all kinds and tasks.
	CanonicalHash string `xorm:"CHAR(64) NOT NULL DEFAULT '' INDEX"`

	// ReturnKey is zero for current records and the row ID for returned records.
	ReturnKey   int64  `xorm:"NOT NULL DEFAULT 0 unique(code_return)"`
	Kind        string `xorm:"VARCHAR(16) NOT NULL"`
	ParentID    int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	Capacity    int    `xorm:"NOT NULL DEFAULT 0"`
	TaskID      int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	OrderID     int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	OrderNumber string `xorm:"VARCHAR(128)"`
	ValidFrom   string `xorm:"VARCHAR(10)"`
	ValidTo     string `xorm:"VARCHAR(10)"`
	CreatedAt   time.Time
	PackedAt    time.Time
	PackedBy    int64 `xorm:"NOT NULL DEFAULT 0"`
	Returned    bool  `xorm:"NOT NULL DEFAULT false"`
	ReturnedAt  time.Time
	ReturnedBy  int64 `xorm:"NOT NULL DEFAULT 0"`
}

func (PackingUnit) TableName() string { return "odm_packing_unit" }

// PackingReturn preserves the original unit ID and the product return trail.
type PackingReturn struct {
	ID            int64     `xorm:"pk"`
	Code          string    `xorm:"VARCHAR(512) NOT NULL"`
	CanonicalHash string    `xorm:"CHAR(64) NOT NULL INDEX"`
	TaskID        int64     `xorm:"NOT NULL INDEX"`
	ParentID      int64     `xorm:"NOT NULL INDEX"`
	CreatedAt     time.Time
	PackedAt      time.Time
	PackedBy      int64     `xorm:"NOT NULL DEFAULT 0"`
	ReturnedAt    time.Time
	ReturnedBy    int64     `xorm:"NOT NULL DEFAULT 0"`
}

func (PackingReturn) TableName() string { return "odm_packing_return" }

func init() {
	db.RegisterModel(new(PackingReturn))
	db.RegisterModel(new(PackingSettings))
	db.RegisterModel(new(PackingOrder))
	db.RegisterModel(new(PackingTask))
	db.RegisterModel(new(PackingUnit))
}
