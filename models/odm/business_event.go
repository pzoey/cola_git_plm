// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"
	"gitea.dev/modules/timeutil"

	"xorm.io/builder"
	"xorm.io/xorm"
)

// Business event types dispatched by the requirement/task executor (T05).
const (
	BusinessEventProjectEffective     = "project.effective"
	BusinessEventRequirementEffective = "requirement.effective"
	BusinessEventRequirementUpdated   = "requirement.updated"
	BusinessEventTaskCompleted        = "task.completed"
	BusinessEventTaskCancelled        = "task.cancelled"
)

// BusinessEventTypes lists the event types in display order.
var BusinessEventTypes = []string{
	BusinessEventProjectEffective,
	BusinessEventRequirementEffective,
	BusinessEventRequirementUpdated,
	BusinessEventTaskCompleted,
	BusinessEventTaskCancelled,
}

// BusinessEventTypeLabel returns the Chinese label of an event type.
func BusinessEventTypeLabel(eventType string) string {
	switch eventType {
	case BusinessEventProjectEffective:
		return "机会点生效"
	case BusinessEventRequirementEffective:
		return "需求生效"
	case BusinessEventRequirementUpdated:
		return "需求更新"
	case BusinessEventTaskCompleted:
		return "任务完成"
	case BusinessEventTaskCancelled:
		return "任务取消"
	default:
		return eventType
	}
}

// Delivery states of one event for one executor.
const (
	BusinessEventDeliveryPending    = "pending"
	BusinessEventDeliveryProcessing = "processing"
	BusinessEventDeliverySucceeded  = "succeeded"
	BusinessEventDeliveryFailed     = "failed"
)

// BusinessEventDeliveryStatusLabel returns the Chinese label of a delivery state.
func BusinessEventDeliveryStatusLabel(status string) string {
	switch status {
	case BusinessEventDeliveryPending:
		return "待处理"
	case BusinessEventDeliveryProcessing:
		return "处理中"
	case BusinessEventDeliverySucceeded:
		return "已成功"
	case BusinessEventDeliveryFailed:
		return "失败"
	default:
		return status
	}
}

// BusinessEvent is one outbox row. It is written in the same transaction as
// the business change it describes, so an event exists if and only if the
// business commit succeeded. EventKey is the stable identifier: writing the
// same key twice keeps the first row only.
type BusinessEvent struct {
	ID            int64     `xorm:"pk autoincr"`
	EventKey      string    `xorm:"VARCHAR(191) NOT NULL UNIQUE"`
	EventType     string    `xorm:"VARCHAR(64) NOT NULL INDEX"`
	RequirementID int64     `xorm:"'work_item_id' NOT NULL DEFAULT 0 INDEX"`
	TaskID        int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	Status        string    `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`
	ResultText    string    `xorm:"TEXT"`
	PayloadJSON   string    `xorm:"TEXT"`
	OperatorID    int64     `xorm:"NOT NULL DEFAULT 0"`
	TraceID       string    `xorm:"VARCHAR(64)"`
	CreatedAt     time.Time `xorm:"created INDEX"`
}

func (BusinessEvent) TableName() string { return "odm_business_event" }

// BusinessEventDelivery records the processing of one event by one executor.
// IdempotencyKey (event key + executor key) is unique, so an event is
// delivered to an executor at most once and a succeeded delivery is never run
// again.
type BusinessEventDelivery struct {
	ID             int64  `xorm:"pk autoincr"`
	EventID        int64  `xorm:"NOT NULL INDEX"`
	ExecutorKey    string `xorm:"VARCHAR(64) NOT NULL INDEX"`
	IdempotencyKey string `xorm:"VARCHAR(255) NOT NULL UNIQUE"`
	Status         string `xorm:"VARCHAR(20) NOT NULL INDEX"`
	// ClaimToken identifies the current claim. A write-back is accepted only
	// when this value still matches, so a late return from an expired
	// worker cannot overwrite a newer claim.
	ClaimToken string `xorm:"VARCHAR(64) NOT NULL DEFAULT ''"`
	Attempts   int    `xorm:"NOT NULL DEFAULT 0"`
	ResultText string `xorm:"TEXT"`
	LastError  string `xorm:"TEXT"`
	// NextRetryAt is when the delivery may run (again); 0 means it waits for
	// a manual retry. LockedUntil is the lease of the worker processing it.
	// Unix timestamps keep the comparison independent of database time zones.
	NextRetryAt timeutil.TimeStamp `xorm:"NOT NULL DEFAULT 0 INDEX"`
	LockedUntil timeutil.TimeStamp `xorm:"NOT NULL DEFAULT 0"`
	ProcessedAt timeutil.TimeStamp `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt   time.Time          `xorm:"created"`
	UpdatedAt   time.Time          `xorm:"updated"`
}

func (BusinessEventDelivery) TableName() string { return "odm_business_event_delivery" }

func init() {
	db.RegisterModel(new(BusinessEvent))
	db.RegisterModel(new(BusinessEventDelivery))
}

// GetBusinessEventByKey returns nil, nil when no event has the key.
func GetBusinessEventByKey(ctx context.Context, key string) (*BusinessEvent, error) {
	item := new(BusinessEvent)
	has, err := db.GetEngine(ctx).Where("event_key = ?", key).Get(item)
	if err != nil {
		return nil, fmt.Errorf("查询业务事件失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return item, nil
}

func GetBusinessEventByID(ctx context.Context, id int64) (*BusinessEvent, error) {
	item := new(BusinessEvent)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, fmt.Errorf("查询业务事件失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("业务事件不存在")
	}
	return item, nil
}

func GetBusinessEventDeliveryByID(ctx context.Context, id int64) (*BusinessEventDelivery, error) {
	item := new(BusinessEventDelivery)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, fmt.Errorf("查询事件执行记录失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("事件执行记录不存在")
	}
	return item, nil
}

// DueBusinessEventDeliveryCond selects deliveries that may run now: pending
// or failed ones whose retry time has come, and processing ones whose worker
// lock expired (the worker stopped before recording the result).
func DueBusinessEventDeliveryCond(now timeutil.TimeStamp) builder.Cond {
	return builder.Or(
		builder.And(
			builder.In("status", BusinessEventDeliveryPending, BusinessEventDeliveryFailed),
			builder.Gt{"next_retry_at": 0},
			builder.Lte{"next_retry_at": now},
		),
		builder.And(
			builder.Eq{"status": BusinessEventDeliveryProcessing},
			builder.Lt{"locked_until": now},
		),
	)
}

// ListDueBusinessEventDeliveryIDs returns the IDs of deliveries due now,
// oldest first.
func ListDueBusinessEventDeliveryIDs(ctx context.Context, now timeutil.TimeStamp, limit int) ([]int64, error) {
	if limit <= 0 {
		limit = 50
	}
	ids := make([]int64, 0, limit)
	err := db.GetEngine(ctx).Table("odm_business_event_delivery").
		Where(DueBusinessEventDeliveryCond(now)).
		Asc("id").Limit(limit).Cols("id").Find(&ids)
	if err != nil {
		return nil, fmt.Errorf("查询待处理事件失败: %w", err)
	}
	return ids, nil
}

// BusinessEventDeliveryListOptions filters the admin list.
type BusinessEventDeliveryListOptions struct {
	Status        string
	EventType     string
	ExecutorKey   string
	RequirementID int64
	TaskID        int64
	Page          int
	PageSize      int
}

// BusinessEventDeliveryRow is one row of the admin list.
type BusinessEventDeliveryRow struct {
	Delivery *BusinessEventDelivery
	Event    *BusinessEvent
}

// ListBusinessEventDeliveries returns deliveries with their events, newest
// first.
func ListBusinessEventDeliveries(ctx context.Context, opts BusinessEventDeliveryListOptions) ([]*BusinessEventDeliveryRow, int64, error) {
	if opts.Page <= 0 {
		opts.Page = 1
	}
	if opts.PageSize <= 0 {
		opts.PageSize = 30
	}
	cond := builder.NewCond()
	if opts.Status != "" {
		cond = cond.And(builder.Eq{"odm_business_event_delivery.status": opts.Status})
	}
	if opts.ExecutorKey != "" {
		cond = cond.And(builder.Eq{"odm_business_event_delivery.executor_key": opts.ExecutorKey})
	}
	if opts.EventType != "" {
		cond = cond.And(builder.Eq{"odm_business_event.event_type": opts.EventType})
	}
	if opts.RequirementID > 0 {
		cond = cond.And(builder.Eq{"odm_business_event.work_item_id": opts.RequirementID})
	}
	if opts.TaskID > 0 {
		cond = cond.And(builder.Eq{"odm_business_event.task_id": opts.TaskID})
	}
	sess := func() *xorm.Session {
		return db.GetEngine(ctx).Table("odm_business_event_delivery").
			Join("INNER", "odm_business_event", "odm_business_event.id = odm_business_event_delivery.event_id").
			Where(cond)
	}
	total, err := sess().Count(new(BusinessEventDelivery))
	if err != nil {
		return nil, 0, fmt.Errorf("统计事件执行记录失败: %w", err)
	}
	deliveries := make([]*BusinessEventDelivery, 0, opts.PageSize)
	if err := sess().Select("odm_business_event_delivery.*").Desc("odm_business_event_delivery.id").
		Limit(opts.PageSize, (opts.Page-1)*opts.PageSize).Find(&deliveries); err != nil {
		return nil, 0, fmt.Errorf("查询事件执行记录失败: %w", err)
	}
	eventIDs := make([]int64, 0, len(deliveries))
	for _, delivery := range deliveries {
		eventIDs = append(eventIDs, delivery.EventID)
	}
	events := make(map[int64]*BusinessEvent, len(eventIDs))
	if len(eventIDs) > 0 {
		rows := make([]*BusinessEvent, 0, len(eventIDs))
		if err := db.GetEngine(ctx).In("id", eventIDs).Find(&rows); err != nil {
			return nil, 0, fmt.Errorf("查询业务事件失败: %w", err)
		}
		for _, row := range rows {
			events[row.ID] = row
		}
	}
	result := make([]*BusinessEventDeliveryRow, 0, len(deliveries))
	for _, delivery := range deliveries {
		event := events[delivery.EventID]
		if event == nil {
			event = &BusinessEvent{ID: delivery.EventID}
		}
		result = append(result, &BusinessEventDeliveryRow{Delivery: delivery, Event: event})
	}
	return result, total, nil
}

// ListBusinessEventDeliveriesByEvent returns the deliveries of one event.
func ListBusinessEventDeliveriesByEvent(ctx context.Context, eventID int64) ([]*BusinessEventDelivery, error) {
	items := make([]*BusinessEventDelivery, 0)
	if err := db.GetEngine(ctx).Where("event_id = ?", eventID).Asc("id").Find(&items); err != nil {
		return nil, fmt.Errorf("查询事件执行记录失败: %w", err)
	}
	return items, nil
}
