// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"

	odm_model "gitea.dev/models/odm"
)

// The functions below turn business changes into T05 events. Each one runs
// inside the transaction of the change it describes.

func requirementEventPayload(item *odm_model.ProjectRequirement) map[string]any {
	return map[string]any{
		"requirement_code":    item.RequirementCode,
		"title":               item.Title,
		"customer_id":         item.CustomerID,
		"project_id":          item.ProjectID,
		"requirement_type_id": item.RequirementTypeID,
		"schema_version":      item.SchemaVersion,
		"owner_id":            item.OwnerID,
		"priority":            item.Priority,
		"is_approved":         item.IsApproved,
	}
}

// emitRequirementEffective records that a requirement took effect: created
// without an approval flow, or its create approval passed. The key is one per
// requirement, so a repeated approval path never produces a second event.
func emitRequirementEffective(ctx context.Context, requirementID, operatorID int64, traceID string) error {
	item, err := odm_model.GetProjectRequirementByID(ctx, requirementID)
	if err != nil {
		return err
	}
	_, err = EnqueueBusinessEvent(ctx, BusinessEventInput{
		EventKey:      fmt.Sprintf("%s:%d", odm_model.BusinessEventRequirementEffective, item.ID),
		EventType:     odm_model.BusinessEventRequirementEffective,
		RequirementID: item.ID,
		Status:        item.Status,
		Payload:       requirementEventPayload(item),
		OperatorID:    operatorID,
		TraceID:       traceID,
	})
	return err
}

// requirementChangedFields lists the edited columns of one requirement save.
func requirementChangedFields(before, after *odm_model.ProjectRequirement) []string {
	changed := make([]string, 0)
	add := func(key string, differs bool) {
		if differs {
			changed = append(changed, key)
		}
	}
	add("title", before.Title != after.Title)
	add("description", before.Description != after.Description || before.DescriptionFormat != after.DescriptionFormat)
	add("expected_result", before.ExpectedResult != after.ExpectedResult)
	add("acceptance_criteria", before.AcceptanceCriteria != after.AcceptanceCriteria)
	add("owner_id", before.OwnerID != after.OwnerID)
	add("product_version_id", before.ProductVersionID != after.ProductVersionID)
	add("source_type", before.SourceType != after.SourceType)
	add("priority", before.Priority != after.Priority)
	add("expected_completion_at", !before.ExpectedCompletionAt.Equal(after.ExpectedCompletionAt))
	add("ext_json", before.ExtJSON != after.ExtJSON)
	return changed
}

// emitRequirementUpdated records an edit of an effective requirement. A save
// without changes, or of a requirement that has not taken effect yet, records
// nothing. Every save is its own event (keyed by the save's trace id).
func emitRequirementUpdated(ctx context.Context, before, after *odm_model.ProjectRequirement, operatorID int64) error {
	if after == nil || before == nil || !after.IsApproved {
		return nil
	}
	changed := requirementChangedFields(before, after)
	if len(changed) == 0 {
		return nil
	}
	traceID := NewApprovalTraceID()
	payload := requirementEventPayload(after)
	payload["changed_fields"] = changed
	_, err := EnqueueBusinessEvent(ctx, BusinessEventInput{
		EventKey:      fmt.Sprintf("%s:%d:%s", odm_model.BusinessEventRequirementUpdated, after.ID, traceID),
		EventType:     odm_model.BusinessEventRequirementUpdated,
		RequirementID: after.ID,
		Status:        after.Status,
		Payload:       payload,
		OperatorID:    operatorID,
		TraceID:       traceID,
	})
	return err
}

// emitTaskFinished records the completion or cancellation of a task with its
// requirement, status and result. A task without a requirement (historical
// data) has no requirement to report back to and records nothing. The key is
// one per task and outcome, so repeated calls deliver once.
func emitTaskFinished(ctx context.Context, task *odm_model.ProjectTask, eventType string, operatorID int64) error {
	if task == nil || task.RequirementID <= 0 {
		return nil
	}
	payload := map[string]any{
		"task_code":    task.TaskCode,
		"task_title":   task.TaskTitle,
		"task_type":    task.TaskType,
		"task_type_id": task.TaskTypeID,
		"assignee_id":  task.AssigneeID,
		"initiator_id": task.InitiatorID,
	}
	if !task.CompletedAt.IsZero() {
		payload["finished_at"] = task.CompletedAt.Unix()
	}
	if task.SchemaVersion > 0 && task.ExtJSON != "" {
		payload["schema_version"] = task.SchemaVersion
		payload["ext"] = decodeRequirementExt(task.ExtJSON)
	}
	_, err := EnqueueBusinessEvent(ctx, BusinessEventInput{
		EventKey:      fmt.Sprintf("%s:%d", eventType, task.ID),
		EventType:     eventType,
		RequirementID: task.RequirementID,
		TaskID:        task.ID,
		Status:        task.TaskStatus,
		Result:        task.ResultText,
		Payload:       payload,
		OperatorID:    operatorID,
	})
	return err
}
