// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/graceful"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/timeutil"

	"xorm.io/builder"
)

// T05 requirement/task executor (PRD §26.6, SDD §24.6).
//
// Business services write a BusinessEvent row (outbox) in the same
// transaction as the business change, together with one delivery row per
// enabled executor that accepts the event type. Nothing is handled inside the
// business transaction: executors only see committed rows, so an event is
// processed if and only if its business commit succeeded.
//
// Delivery: after the business call returns, KickBusinessEventDispatch starts
// a background pass; the Gitea cron job "odm_business_event_dispatch" picks up
// anything the kick missed and retries failures. A delivery is claimed with a
// conditional update (one winner per delivery) and a new claim token; a
// write-back is accepted only when the token still matches and the row is
// still processing, so a late return from an expired worker cannot overwrite
// a newer claim. A duplicate delivery runs once, and a succeeded delivery is
// never run again. Failures keep the reason, the attempt count and the next
// retry time; after the automatic attempts (8, including the first
// execution) are used up the delivery waits for a manual retry on the admin
// page.
//
// Enterprise behaviour lives in executors registered from their own package
// (for example an MYExec package), never in this core:
//
//	func init() { odm.RegisterBusinessEventExecutor(&myExec{}) }
//
// The [odm] EVENT_EXECUTORS setting (comma separated keys) limits which
// executors receive new events; empty means all registered executors.

// BusinessEventMessage is what an executor receives.
type BusinessEventMessage struct {
	EventID       int64
	EventKey      string
	EventType     string
	RequirementID int64
	TaskID        int64
	Status        string
	Result        string
	Payload       map[string]any
	OperatorID    int64
	TraceID       string
	CreatedAt     time.Time
}

// BusinessEventExecutor handles requirement and task events for one
// executor key. Handle must be idempotent for the given idempotency key: a
// worker that stops after Handle but before the result is recorded leads to
// one more call with the same key. The returned text is stored as the result.
type BusinessEventExecutor interface {
	// Key is the stable executor identifier stored on each delivery.
	Key() string
	// Name is shown on the admin page.
	Name() string
	// Accepts reports whether the executor subscribes to an event type.
	Accepts(eventType string) bool
	Handle(ctx context.Context, event *BusinessEventMessage, idempotencyKey string) (string, error)
}

var (
	businessEventExecutorsMu sync.RWMutex
	businessEventExecutors   = map[string]BusinessEventExecutor{}
)

// RegisterBusinessEventExecutor registers an executor. It is meant to be
// called from init functions; an empty or duplicate key is a programming error.
func RegisterBusinessEventExecutor(executor BusinessEventExecutor) {
	if executor == nil || strings.TrimSpace(executor.Key()) == "" {
		panic("odm: business event executor must have a key")
	}
	businessEventExecutorsMu.Lock()
	defer businessEventExecutorsMu.Unlock()
	key := strings.TrimSpace(executor.Key())
	if _, exists := businessEventExecutors[key]; exists {
		panic("odm: duplicate business event executor " + key)
	}
	businessEventExecutors[key] = executor
}

// BusinessEventExecutorOf returns the registered executor of a key, or nil.
func BusinessEventExecutorOf(key string) BusinessEventExecutor {
	businessEventExecutorsMu.RLock()
	defer businessEventExecutorsMu.RUnlock()
	return businessEventExecutors[strings.TrimSpace(key)]
}

// ListBusinessEventExecutors returns the registered executors by key.
func ListBusinessEventExecutors() []BusinessEventExecutor {
	businessEventExecutorsMu.RLock()
	defer businessEventExecutorsMu.RUnlock()
	items := make([]BusinessEventExecutor, 0, len(businessEventExecutors))
	for _, executor := range businessEventExecutors {
		items = append(items, executor)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Key() < items[j].Key() })
	return items
}

// BusinessEventExecutorEnabled reports whether new events are routed to the
// executor according to [odm] EVENT_EXECUTORS.
func BusinessEventExecutorEnabled(key string) bool {
	if len(setting.ODM.EventExecutors) == 0 {
		return true
	}
	for _, enabled := range setting.ODM.EventExecutors {
		if strings.TrimSpace(enabled) == key {
			return true
		}
	}
	return false
}

// BusinessEventInput describes one event to record.
type BusinessEventInput struct {
	// EventKey is the stable identifier; recording the same key again is a
	// no-op, which makes repeated business calls deliver only once.
	EventKey      string
	EventType     string
	RequirementID int64
	TaskID        int64
	Status        string
	Result        string
	Payload       map[string]any
	OperatorID    int64
	TraceID       string
}

// EnqueueBusinessEvent writes the event and its deliveries. Callers run it
// inside the business transaction; outside one it opens its own. It returns
// false when the key was already recorded.
func EnqueueBusinessEvent(ctx context.Context, input BusinessEventInput) (bool, error) {
	input.EventKey = strings.TrimSpace(input.EventKey)
	input.EventType = strings.TrimSpace(input.EventType)
	if input.EventKey == "" || input.EventType == "" {
		return false, errors.New("业务事件缺少标识或类型")
	}
	payload := ""
	if len(input.Payload) > 0 {
		encoded, err := json.Marshal(input.Payload)
		if err != nil {
			return false, fmt.Errorf("序列化业务事件失败: %w", err)
		}
		payload = string(encoded)
	}
	created := false
	err := db.WithTx(ctx, func(ctx context.Context) error {
		existing, err := odm_model.GetBusinessEventByKey(ctx, input.EventKey)
		if err != nil {
			return err
		}
		if existing != nil {
			return nil
		}
		event := &odm_model.BusinessEvent{
			EventKey: input.EventKey, EventType: input.EventType,
			RequirementID: input.RequirementID, TaskID: input.TaskID,
			Status: input.Status, ResultText: input.Result, PayloadJSON: payload,
			OperatorID: input.OperatorID, TraceID: input.TraceID,
		}
		if _, err := db.GetEngine(ctx).Insert(event); err != nil {
			return fmt.Errorf("写入业务事件失败: %w", err)
		}
		now := timeutil.TimeStampNow()
		for _, executor := range ListBusinessEventExecutors() {
			if !executor.Accepts(input.EventType) || !BusinessEventExecutorEnabled(executor.Key()) {
				continue
			}
			delivery := &odm_model.BusinessEventDelivery{
				EventID:        event.ID,
				ExecutorKey:    executor.Key(),
				IdempotencyKey: BusinessEventIdempotencyKey(input.EventKey, executor.Key()),
				Status:         odm_model.BusinessEventDeliveryPending,
				NextRetryAt:    now,
			}
			if _, err := db.GetEngine(ctx).Insert(delivery); err != nil {
				return fmt.Errorf("写入事件执行记录失败: %w", err)
			}
		}
		created = true
		return nil
	})
	return created, err
}

// BusinessEventIdempotencyKey is the key an executor uses to deduplicate
// external side effects of one event.
func BusinessEventIdempotencyKey(eventKey, executorKey string) string {
	return eventKey + "#" + executorKey
}

const (
	// businessEventMaxAttempts is the maximum number of automatic attempts,
	// including the first execution. Later retries are manual.
	businessEventMaxAttempts = 8
	// businessEventLeaseSeconds is how long a worker owns a delivery.
	businessEventLeaseSeconds = 300
	businessEventErrorLimit   = 2000
)

// businessEventBackoff returns the wait before the next automatic attempt.
func businessEventBackoff(attempts int) time.Duration {
	steps := []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour}
	if attempts <= 0 {
		return steps[0]
	}
	if attempts > len(steps) {
		return steps[len(steps)-1]
	}
	return steps[attempts-1]
}

// DispatchDueBusinessEvents processes deliveries that are due now. It returns
// the number of deliveries this call processed (succeeded or failed).
func DispatchDueBusinessEvents(ctx context.Context, limit int) (int, error) {
	ids, err := odm_model.ListDueBusinessEventDeliveryIDs(ctx, timeutil.TimeStampNow(), limit)
	if err != nil {
		return 0, err
	}
	processed := 0
	for _, id := range ids {
		if ctx.Err() != nil {
			return processed, ctx.Err()
		}
		ran, err := DispatchBusinessEventDelivery(ctx, id)
		if err != nil {
			log.Warn("Business event delivery %d failed: %v", id, err)
		}
		if ran {
			processed++
		}
	}
	return processed, nil
}

// DispatchBusinessEventDelivery claims and processes one delivery. It returns
// false without error when the delivery is not due or another worker owns it.
// The returned error is the executor failure, already recorded on the row
// when the claim is still current.
func DispatchBusinessEventDelivery(ctx context.Context, deliveryID int64) (bool, error) {
	delivery, claimed, err := claimBusinessEventDelivery(ctx, deliveryID)
	if err != nil {
		return false, err
	}
	if !claimed {
		return false, nil
	}
	result, handleErr := runBusinessEventExecutor(ctx, delivery)
	if recordErr := recordBusinessEventResult(ctx, delivery, result, handleErr); recordErr != nil {
		return true, recordErr
	}
	return true, handleErr
}

// newBusinessEventClaimToken is the identifier of one processing pass.
func newBusinessEventClaimToken() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

// claimBusinessEventDelivery takes a due delivery and writes a new claim
// token. Manual retry and a re-claim after the lease expires both get a
// fresh token, so a later write-back from the previous claim is rejected.
func claimBusinessEventDelivery(ctx context.Context, deliveryID int64) (*odm_model.BusinessEventDelivery, bool, error) {
	now := timeutil.TimeStampNow()
	token := newBusinessEventClaimToken()
	affected, err := db.GetEngine(ctx).
		Where(builder.Eq{"id": deliveryID}.And(odm_model.DueBusinessEventDeliveryCond(now))).
		Incr("attempts").
		Cols("status", "locked_until", "claim_token").
		Update(&odm_model.BusinessEventDelivery{
			Status:      odm_model.BusinessEventDeliveryProcessing,
			LockedUntil: now + businessEventLeaseSeconds,
			ClaimToken:  token,
		})
	if err != nil {
		return nil, false, fmt.Errorf("领取事件执行记录失败: %w", err)
	}
	if affected == 0 {
		return nil, false, nil
	}
	delivery, err := odm_model.GetBusinessEventDeliveryByID(ctx, deliveryID)
	if err != nil {
		return nil, true, err
	}
	// Keep the token this call wrote; a concurrent Get is not expected, but
	// the write-back must use the token of this claim, not a later one.
	delivery.ClaimToken = token
	return delivery, true, nil
}

func runBusinessEventExecutor(ctx context.Context, delivery *odm_model.BusinessEventDelivery) (result string, err error) {
	executor := BusinessEventExecutorOf(delivery.ExecutorKey)
	if executor == nil {
		return "", fmt.Errorf("执行器 %s 未注册", delivery.ExecutorKey)
	}
	event, err := odm_model.GetBusinessEventByID(ctx, delivery.EventID)
	if err != nil {
		return "", err
	}
	message := &BusinessEventMessage{
		EventID: event.ID, EventKey: event.EventKey, EventType: event.EventType,
		RequirementID: event.RequirementID, TaskID: event.TaskID,
		Status: event.Status, Result: event.ResultText, Payload: map[string]any{},
		OperatorID: event.OperatorID, TraceID: event.TraceID, CreatedAt: event.CreatedAt,
	}
	if event.PayloadJSON != "" {
		if err := json.Unmarshal([]byte(event.PayloadJSON), &message.Payload); err != nil {
			return "", fmt.Errorf("解析事件内容失败: %w", err)
		}
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Error("Business event executor %s panicked: %v\n%s", delivery.ExecutorKey, recovered, debug.Stack())
			result, err = "", fmt.Errorf("执行器 %s 异常: %v", delivery.ExecutorKey, recovered)
		}
	}()
	return executor.Handle(ctx, message, delivery.IdempotencyKey)
}

func recordBusinessEventResult(ctx context.Context, delivery *odm_model.BusinessEventDelivery, result string, handleErr error) error {
	if delivery == nil || delivery.ClaimToken == "" {
		log.Warn("Business event delivery result discarded: missing claim token")
		return nil
	}
	now := timeutil.TimeStampNow()
	update := &odm_model.BusinessEventDelivery{ResultText: result}
	if handleErr == nil {
		update.Status = odm_model.BusinessEventDeliverySucceeded
		update.ProcessedAt = now
	} else {
		update.Status = odm_model.BusinessEventDeliveryFailed
		message := handleErr.Error()
		if runes := []rune(message); len(runes) > businessEventErrorLimit {
			message = string(runes[:businessEventErrorLimit])
		}
		update.LastError = message
		if delivery.Attempts < businessEventMaxAttempts {
			update.NextRetryAt = now.AddDuration(businessEventBackoff(delivery.Attempts))
		}
	}
	cols := []string{"status", "result_text", "last_error", "next_retry_at", "locked_until", "processed_at"}
	affected, err := db.GetEngine(ctx).
		Where("id = ? AND claim_token = ? AND status = ?", delivery.ID, delivery.ClaimToken, odm_model.BusinessEventDeliveryProcessing).
		Cols(cols...).
		Update(update)
	if err != nil {
		return fmt.Errorf("记录事件执行结果失败: %w", err)
	}
	if affected == 0 {
		log.Warn("Business event delivery %d claim %s is no longer current; discarded result", delivery.ID, delivery.ClaimToken)
		return nil
	}
	return nil
}

// RetryBusinessEventDelivery is the manual retry of the admin page: a failed
// delivery is made due now and processed at once. Succeeded deliveries are
// never run again.
func RetryBusinessEventDelivery(ctx context.Context, doer *user_model.User, deliveryID int64) error {
	if doer == nil || !doer.IsAdmin {
		return errors.New("只有管理员可以重试事件")
	}
	affected, err := db.GetEngine(ctx).
		Where("id = ? AND status = ?", deliveryID, odm_model.BusinessEventDeliveryFailed).
		Cols("next_retry_at").
		Update(&odm_model.BusinessEventDelivery{NextRetryAt: timeutil.TimeStampNow()})
	if err != nil {
		return fmt.Errorf("重置事件执行记录失败: %w", err)
	}
	if affected == 0 {
		return errors.New("只有失败的执行记录可以重试")
	}
	ran, err := DispatchBusinessEventDelivery(ctx, deliveryID)
	if err != nil {
		return err
	}
	if !ran {
		return errors.New("该执行记录正在被处理，请稍后刷新")
	}
	return nil
}

var (
	businessEventDispatchRunning atomic.Bool
	businessEventDispatchAgain   atomic.Bool
)

// KickBusinessEventDispatch starts a background pass over due deliveries.
// Business services call it after their transaction returns; when the call
// was nested in an outer transaction the event is not visible yet and the
// cron job delivers it instead.
func KickBusinessEventDispatch() {
	if setting.IsInTesting {
		return
	}
	businessEventDispatchAgain.Store(true)
	if !businessEventDispatchRunning.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer businessEventDispatchRunning.Store(false)
		ctx := graceful.GetManager().ShutdownContext()
		for businessEventDispatchAgain.Swap(false) {
			if _, err := DispatchDueBusinessEvents(ctx, 100); err != nil {
				log.Warn("Business event dispatch failed: %v", err)
				return
			}
		}
	}()
}

// defaultBusinessEventExecutor is the core example executor. It subscribes
// to every event type and only confirms receipt with the requirement, task,
// status and result it saw; it performs no business action. Enterprise
// executors (MYExec and others) are registered from their own packages.
type defaultBusinessEventExecutor struct{}

func (defaultBusinessEventExecutor) Key() string { return "core.default" }
func (defaultBusinessEventExecutor) Name() string {
	return "核心默认执行器（仅记录接收）"
}

func (defaultBusinessEventExecutor) Accepts(eventType string) bool {
	for _, known := range odm_model.BusinessEventTypes {
		if known == eventType {
			return true
		}
	}
	return false
}

func (defaultBusinessEventExecutor) Handle(_ context.Context, event *BusinessEventMessage, _ string) (string, error) {
	summary := fmt.Sprintf("已接收「%s」：工作事项 #%d", odm_model.BusinessEventTypeLabel(event.EventType), event.RequirementID)
	if event.TaskID > 0 {
		summary += fmt.Sprintf("，任务 #%d", event.TaskID)
	}
	if event.Status != "" {
		summary += "，状态 " + event.Status
	}
	if event.Result != "" {
		summary += "，结果：" + event.Result
	}
	return summary, nil
}

func init() {
	RegisterBusinessEventExecutor(defaultBusinessEventExecutor{})
}

// BusinessEventMaxAutoAttempts is the maximum number of automatic attempts,
// including the first execution, before a failed delivery waits for a
// manual retry.
func BusinessEventMaxAutoAttempts() int { return businessEventMaxAttempts }
