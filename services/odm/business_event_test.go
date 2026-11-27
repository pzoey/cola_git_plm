// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/timeutil"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testBusinessEventExecutor records calls and fails while fail is set.
type testBusinessEventExecutor struct {
	calls atomic.Int32
	fail  atomic.Bool
	keys  sync.Map
}

func (*testBusinessEventExecutor) Key() string  { return "test.recorder" }
func (*testBusinessEventExecutor) Name() string { return "测试执行器" }
func (*testBusinessEventExecutor) Accepts(eventType string) bool {
	return eventType == odm_model.BusinessEventTaskCompleted || eventType == odm_model.BusinessEventTaskCancelled
}

func (e *testBusinessEventExecutor) Handle(_ context.Context, event *BusinessEventMessage, idempotencyKey string) (string, error) {
	e.calls.Add(1)
	if e.fail.Load() {
		return "", errors.New("模拟企业系统不可用")
	}
	e.keys.Store(idempotencyKey, event.EventKey)
	return fmt.Sprintf("test ok %d/%d", event.RequirementID, event.TaskID), nil
}

var (
	testExecutorOnce sync.Once
	testExecutor     = &testBusinessEventExecutor{}
)

func registerTestBusinessEventExecutor() *testBusinessEventExecutor {
	testExecutorOnce.Do(func() { RegisterBusinessEventExecutor(testExecutor) })
	testExecutor.fail.Store(false)
	return testExecutor
}

func loadBusinessEvents(t *testing.T, cond string, args ...any) []*odm_model.BusinessEvent {
	t.Helper()
	events := make([]*odm_model.BusinessEvent, 0)
	require.NoError(t, db.GetEngine(t.Context()).Where(cond, args...).OrderBy("id").Find(&events))
	return events
}

func deliveryOf(t *testing.T, eventID int64, executorKey string) *odm_model.BusinessEventDelivery {
	t.Helper()
	deliveries, err := odm_model.ListBusinessEventDeliveriesByEvent(t.Context(), eventID)
	require.NoError(t, err)
	for _, delivery := range deliveries {
		if delivery.ExecutorKey == executorKey {
			return delivery
		}
	}
	require.FailNow(t, "delivery not found", "event %d executor %s", eventID, executorKey)
	return nil
}

func TestBusinessEventRegistry(t *testing.T) {
	registerTestBusinessEventExecutor()
	assert.NotNil(t, BusinessEventExecutorOf("core.default"))
	assert.NotNil(t, BusinessEventExecutorOf("test.recorder"))
	assert.Nil(t, BusinessEventExecutorOf("missing"))
	assert.Panics(t, func() { RegisterBusinessEventExecutor(&testBusinessEventExecutor{}) }, "duplicate keys must be rejected")
	keys := make([]string, 0)
	for _, executor := range ListBusinessEventExecutors() {
		keys = append(keys, executor.Key())
	}
	assert.Contains(t, keys, "core.default")
	assert.Contains(t, keys, "test.recorder")
}

func TestBusinessEventEnqueueOnceAndDispatchOnce(t *testing.T) {
	env := setupTaskTestEnv(t)
	executor := registerTestBusinessEventExecutor()
	ctx := t.Context()

	input := BusinessEventInput{
		EventKey: "task.completed:unit-1", EventType: odm_model.BusinessEventTaskCompleted,
		RequirementID: env.Requirement.ID, TaskID: 999, Status: odm_model.ProjectTaskStatusCompleted, Result: "完成说明",
	}
	created, err := EnqueueBusinessEvent(ctx, input)
	require.NoError(t, err)
	require.True(t, created)
	created, err = EnqueueBusinessEvent(ctx, input)
	require.NoError(t, err)
	assert.False(t, created, "the same event key is recorded once")

	events := loadBusinessEvents(t, "event_key = ?", input.EventKey)
	require.Len(t, events, 1)
	deliveries, err := odm_model.ListBusinessEventDeliveriesByEvent(ctx, events[0].ID)
	require.NoError(t, err)
	require.Len(t, deliveries, 2, "core.default and test.recorder accept task events")

	delivery := deliveryOf(t, events[0].ID, "test.recorder")
	assert.Equal(t, "task.completed:unit-1#test.recorder", delivery.IdempotencyKey)
	before := executor.calls.Load()
	ran, err := DispatchBusinessEventDelivery(ctx, delivery.ID)
	require.NoError(t, err)
	require.True(t, ran)
	ran, err = DispatchBusinessEventDelivery(ctx, delivery.ID)
	require.NoError(t, err)
	assert.False(t, ran, "a succeeded delivery never runs again")
	assert.Equal(t, before+1, executor.calls.Load())

	saved, err := odm_model.GetBusinessEventDeliveryByID(ctx, delivery.ID)
	require.NoError(t, err)
	assert.Equal(t, odm_model.BusinessEventDeliverySucceeded, saved.Status)
	assert.Equal(t, 1, saved.Attempts)
	assert.NotZero(t, saved.ProcessedAt)
	assert.Contains(t, saved.ResultText, "test ok")
	_, seen := executor.keys.Load(delivery.IdempotencyKey)
	assert.True(t, seen)

	// The default executor delivery is processed by the due scan.
	_, err = DispatchDueBusinessEvents(ctx, 100)
	require.NoError(t, err)
	defaultDelivery := deliveryOf(t, events[0].ID, "core.default")
	assert.Equal(t, odm_model.BusinessEventDeliverySucceeded, defaultDelivery.Status)
	assert.Contains(t, defaultDelivery.ResultText, "任务完成")
}

func TestBusinessEventFailureRetry(t *testing.T) {
	env := setupTaskTestEnv(t)
	executor := registerTestBusinessEventExecutor()
	ctx := t.Context()

	_, err := EnqueueBusinessEvent(ctx, BusinessEventInput{
		EventKey: "task.cancelled:unit-2", EventType: odm_model.BusinessEventTaskCancelled,
		RequirementID: env.Requirement.ID, TaskID: 998, Status: odm_model.ProjectTaskStatusCancelled,
	})
	require.NoError(t, err)
	event := loadBusinessEvents(t, "event_key = ?", "task.cancelled:unit-2")[0]
	delivery := deliveryOf(t, event.ID, "test.recorder")

	executor.fail.Store(true)
	ran, err := DispatchBusinessEventDelivery(ctx, delivery.ID)
	require.True(t, ran)
	require.Error(t, err)
	failed, err := odm_model.GetBusinessEventDeliveryByID(ctx, delivery.ID)
	require.NoError(t, err)
	assert.Equal(t, odm_model.BusinessEventDeliveryFailed, failed.Status)
	assert.Equal(t, 1, failed.Attempts)
	assert.Contains(t, failed.LastError, "模拟企业系统不可用")
	assert.Greater(t, int64(failed.NextRetryAt), int64(timeutil.TimeStampNow()), "the next automatic retry is in the future")

	// Not due yet: the scan leaves it alone.
	ran, err = DispatchBusinessEventDelivery(ctx, delivery.ID)
	require.NoError(t, err)
	assert.False(t, ran)

	// Manual retry: only administrators, and it runs at once.
	require.Error(t, RetryBusinessEventDelivery(ctx, env.User2, delivery.ID))
	executor.fail.Store(false)
	require.NoError(t, RetryBusinessEventDelivery(ctx, env.Doer, delivery.ID))
	retried, err := odm_model.GetBusinessEventDeliveryByID(ctx, delivery.ID)
	require.NoError(t, err)
	assert.Equal(t, odm_model.BusinessEventDeliverySucceeded, retried.Status)
	assert.Equal(t, 2, retried.Attempts)
	assert.Empty(t, retried.LastError)
	require.Error(t, RetryBusinessEventDelivery(ctx, env.Doer, delivery.ID), "succeeded deliveries cannot be retried")

	rows, total, err := odm_model.ListBusinessEventDeliveries(ctx, odm_model.BusinessEventDeliveryListOptions{
		ExecutorKey: "test.recorder", TaskID: 998,
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, rows, 1)
	require.NotNil(t, rows[0].Event)
	assert.Equal(t, event.ID, rows[0].Event.ID)
}

func TestBusinessEventExhaustedAttemptsWaitForManualRetry(t *testing.T) {
	env := setupTaskTestEnv(t)
	executor := registerTestBusinessEventExecutor()
	ctx := t.Context()

	_, err := EnqueueBusinessEvent(ctx, BusinessEventInput{
		EventKey: "task.completed:unit-3", EventType: odm_model.BusinessEventTaskCompleted,
		RequirementID: env.Requirement.ID, TaskID: 997,
	})
	require.NoError(t, err)
	event := loadBusinessEvents(t, "event_key = ?", "task.completed:unit-3")[0]
	delivery := deliveryOf(t, event.ID, "test.recorder")
	executor.fail.Store(true)
	for i := 0; i < businessEventMaxAttempts; i++ { // 8 automatic attempts, including the first
		// Make the delivery due again without waiting for the backoff.
		_, err := db.GetEngine(ctx).ID(delivery.ID).Cols("next_retry_at").
			Update(&odm_model.BusinessEventDelivery{NextRetryAt: timeutil.TimeStampNow()})
		require.NoError(t, err)
		ran, _ := DispatchBusinessEventDelivery(ctx, delivery.ID)
		require.True(t, ran)
	}
	exhausted, err := odm_model.GetBusinessEventDeliveryByID(ctx, delivery.ID)
	require.NoError(t, err)
	assert.Equal(t, odm_model.BusinessEventDeliveryFailed, exhausted.Status)
	assert.Equal(t, businessEventMaxAttempts, exhausted.Attempts)
	assert.Zero(t, exhausted.NextRetryAt, "after the automatic attempts only a manual retry runs it")
	executor.fail.Store(false)
}

func TestTaskCompleteAndCancelRecordEvents(t *testing.T) {
	env := setupTaskTestEnv(t)
	registerTestBusinessEventExecutor()
	ctx := t.Context()

	done := newWorkTask(env, "T05 完成事件任务")
	createReleasedTask(t, env, done)
	_, err := db.GetEngine(ctx).ID(done.ID).Cols("result_text").Update(&odm_model.ProjectTask{ResultText: "已交付样机"})
	require.NoError(t, err)
	require.NoError(t, CompleteProjectTaskBy(ctx, env.Doer, done.ID))
	require.Error(t, CompleteProjectTaskBy(ctx, env.Doer, done.ID), "a completed task cannot complete again")

	events := loadBusinessEvents(t, "task_id = ? AND event_type = ?", done.ID, odm_model.BusinessEventTaskCompleted)
	require.Len(t, events, 1)
	assert.Equal(t, fmt.Sprintf("task.completed:%d", done.ID), events[0].EventKey)
	assert.Equal(t, env.Requirement.ID, events[0].RequirementID)
	assert.Equal(t, odm_model.ProjectTaskStatusCompleted, events[0].Status)
	assert.Equal(t, "已交付样机", events[0].ResultText)
	assert.Equal(t, env.Doer.ID, events[0].OperatorID)

	cancelled := newWorkTask(env, "T05 取消事件任务")
	createReleasedTask(t, env, cancelled)
	require.NoError(t, ChangeProjectTaskStatus(ctx, env.Doer, cancelled.ID, odm_model.ProjectTaskStatusCancelled))
	events = loadBusinessEvents(t, "task_id = ? AND event_type = ?", cancelled.ID, odm_model.BusinessEventTaskCancelled)
	require.Len(t, events, 1)
	assert.Equal(t, odm_model.ProjectTaskStatusCancelled, events[0].Status)
	assert.Equal(t, env.Requirement.ID, events[0].RequirementID)

	// Other status changes record nothing.
	started := newWorkTask(env, "T05 开始任务")
	createReleasedTask(t, env, started)
	require.NoError(t, ChangeProjectTaskStatus(ctx, env.Doer, started.ID, odm_model.ProjectTaskStatusInProgress))
	assert.Empty(t, loadBusinessEvents(t, "task_id = ?", started.ID))

	// The events wait for delivery and are processed once.
	_, err = DispatchDueBusinessEvents(ctx, 100)
	require.NoError(t, err)
	delivery := deliveryOf(t, events[0].ID, "test.recorder")
	assert.Equal(t, odm_model.BusinessEventDeliverySucceeded, delivery.Status)
}

func TestRequirementEffectiveAndUpdatedEvents(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()
	require.NoError(t, SaveRequirementType(ctx, 0, "T05类型", "", "enabled", 0))
	customer := &odm_model.Customer{CustomerCode: "T05-C", CustomerName: "T05 客户", Status: "enabled"}
	require.NoError(t, odm_model.CreateCustomer(ctx, customer))

	item, err := CreateRequirement(ctx, RequirementInput{CustomerID: customer.ID, OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID,
		LeadID: insertTestOwnerLead(t, customer.ID, env.Doer.ID),
		Title:  "T05 需求", ExpectedResult: "预期", RequirementType: "T05类型"})
	require.NoError(t, err)
	require.True(t, item.IsApproved, "no approval flow is configured in the test database")
	effective := loadBusinessEvents(t, "requirement_id = ? AND event_type = ?", item.ID, odm_model.BusinessEventRequirementEffective)
	require.Len(t, effective, 1)
	assert.Equal(t, fmt.Sprintf("requirement.effective:%d", item.ID), effective[0].EventKey)
	// The effective event is one per requirement.
	require.NoError(t, emitRequirementEffective(ctx, item.ID, env.Doer.ID, ""))
	assert.Len(t, loadBusinessEvents(t, "requirement_id = ? AND event_type = ?", item.ID, odm_model.BusinessEventRequirementEffective), 1)

	input := RequirementInput{OwnerID: env.Doer.ID, Title: "T05 需求（改）", ExpectedResult: "预期"}
	require.NoError(t, UpdateRequirement(ctx, env.Doer, item.ID, input))
	updated := loadBusinessEvents(t, "requirement_id = ? AND event_type = ?", item.ID, odm_model.BusinessEventRequirementUpdated)
	require.Len(t, updated, 1)
	assert.Contains(t, updated[0].PayloadJSON, `"changed_fields":["title"]`)
	assert.Equal(t, env.Doer.ID, updated[0].OperatorID)

	// Saving without changes records nothing.
	require.NoError(t, UpdateRequirement(ctx, env.Doer, item.ID, input))
	assert.Len(t, loadBusinessEvents(t, "requirement_id = ? AND event_type = ?", item.ID, odm_model.BusinessEventRequirementUpdated), 1)
}

func TestBusinessEventStaleClaimDoesNotOverwrite(t *testing.T) {
	env := setupTaskTestEnv(t)
	registerTestBusinessEventExecutor()
	ctx := t.Context()

	_, err := EnqueueBusinessEvent(ctx, BusinessEventInput{
		EventKey: "task.completed:unit-stale", EventType: odm_model.BusinessEventTaskCompleted,
		RequirementID: env.Requirement.ID, TaskID: 996,
	})
	require.NoError(t, err)
	event := loadBusinessEvents(t, "event_key = ?", "task.completed:unit-stale")[0]
	delivery := deliveryOf(t, event.ID, "test.recorder")

	first, claimed, err := claimBusinessEventDelivery(ctx, delivery.ID)
	require.NoError(t, err)
	require.True(t, claimed)
	require.NotEmpty(t, first.ClaimToken)

	// Expire the lease so another worker can claim the same delivery.
	_, err = db.GetEngine(ctx).ID(delivery.ID).Cols("locked_until").
		Update(&odm_model.BusinessEventDelivery{LockedUntil: 1})
	require.NoError(t, err)

	second, claimed, err := claimBusinessEventDelivery(ctx, delivery.ID)
	require.NoError(t, err)
	require.True(t, claimed)
	require.NotEmpty(t, second.ClaimToken)
	require.NotEqual(t, first.ClaimToken, second.ClaimToken)
	assert.Equal(t, 2, second.Attempts)

	require.NoError(t, recordBusinessEventResult(ctx, second, "new worker ok", nil))
	saved, err := odm_model.GetBusinessEventDeliveryByID(ctx, delivery.ID)
	require.NoError(t, err)
	assert.Equal(t, odm_model.BusinessEventDeliverySucceeded, saved.Status)
	assert.Equal(t, "new worker ok", saved.ResultText)
	assert.Equal(t, second.ClaimToken, saved.ClaimToken)

	// The first worker returns late; its write-back must be discarded.
	require.NoError(t, recordBusinessEventResult(ctx, first, "old worker stale", errors.New("旧处理者晚返回")))
	saved, err = odm_model.GetBusinessEventDeliveryByID(ctx, delivery.ID)
	require.NoError(t, err)
	assert.Equal(t, odm_model.BusinessEventDeliverySucceeded, saved.Status)
	assert.Equal(t, "new worker ok", saved.ResultText)
	assert.Empty(t, saved.LastError)
	assert.Equal(t, second.ClaimToken, saved.ClaimToken)
}
