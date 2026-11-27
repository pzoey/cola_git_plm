// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

type businessEventV423 struct {
	ID            int64     `xorm:"pk autoincr"`
	EventKey      string    `xorm:"VARCHAR(191) NOT NULL UNIQUE"`
	EventType     string    `xorm:"VARCHAR(64) NOT NULL INDEX"`
	RequirementID int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	TaskID        int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	Status        string    `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`
	ResultText    string    `xorm:"TEXT"`
	PayloadJSON   string    `xorm:"TEXT"`
	OperatorID    int64     `xorm:"NOT NULL DEFAULT 0"`
	TraceID       string    `xorm:"VARCHAR(64)"`
	CreatedAt     time.Time `xorm:"created INDEX"`
}

func (businessEventV423) TableName() string { return "odm_business_event" }

type businessEventDeliveryV423 struct {
	ID             int64     `xorm:"pk autoincr"`
	EventID        int64     `xorm:"NOT NULL INDEX"`
	ExecutorKey    string    `xorm:"VARCHAR(64) NOT NULL INDEX"`
	IdempotencyKey string    `xorm:"VARCHAR(255) NOT NULL UNIQUE"`
	Status         string    `xorm:"VARCHAR(20) NOT NULL INDEX"`
	Attempts       int       `xorm:"NOT NULL DEFAULT 0"`
	ResultText     string    `xorm:"TEXT"`
	LastError      string    `xorm:"TEXT"`
	NextRetryAt    int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	LockedUntil    int64     `xorm:"NOT NULL DEFAULT 0"`
	ProcessedAt    int64     `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt      time.Time `xorm:"created"`
	UpdatedAt      time.Time `xorm:"updated"`
}

func (businessEventDeliveryV423) TableName() string { return "odm_business_event_delivery" }

// AddODMBusinessEventTables creates the T05 outbox: odm_business_event holds
// requirement/task business events written in the business transaction, and
// odm_business_event_delivery holds one processing record per executor with
// its idempotency key, result, failure reason, attempts and next retry time.
// No historical events are generated.
func AddODMBusinessEventTables(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(businessEventV423),
		new(businessEventDeliveryV423),
	); err != nil {
		return fmt.Errorf("同步业务事件表失败: %w", err)
	}
	return nil
}
