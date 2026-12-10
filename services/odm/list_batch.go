// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// SetLeadOwner changes the owner of one lead the caller may read and write.
// The routes (detail dialog and batch bar) check odm:lead:owner-change; the
// new owner must be active, allowed to sign in and still employed.
func SetLeadOwner(ctx context.Context, doer *user_model.User, id, ownerID int64) error {
	if err := EnsureBusinessWritable(ctx, "lead", id); err != nil {
		return err
	}
	if _, err := RequireActiveStaff(ctx, ownerID, "负责人"); err != nil {
		return err
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		lead, err := GetReadableLead(ctx, doer, id)
		if err != nil {
			return err
		}
		if err := requireUnfinished(ctx, "odm_lead", lead.ID, unfinishedOwnershipConds.Lead, finishedLeadOwnerMessage); err != nil {
			return err
		}
		if lead.OwnerID == ownerID {
			return nil
		}
		_, err = db.GetEngine(ctx).ID(id).Cols("owner_id", "updated_at").
			Update(&odm_model.Lead{OwnerID: ownerID, UpdatedAt: time.Now()})
		return err
	})
}

// AssignProjectTaskForUser assigns one task after the same checks as the task
// detail page: the task must be visible to the caller and still open.
func AssignProjectTaskForUser(ctx context.Context, doer *user_model.User, taskID, assigneeID int64) error {
	task, err := GetProjectTaskByID(ctx, taskID)
	if err != nil {
		return fmt.Errorf("任务不存在")
	}
	if task.ProjectID > 0 {
		allowed, err := CanReadProject(ctx, doer, task.ProjectID)
		if err != nil {
			return err
		}
		if !allowed {
			return fmt.Errorf("任务不存在")
		}
	} else if err := EnsureProjectTaskDataVisible(ctx, doer, task.ID); err != nil {
		return fmt.Errorf("任务不存在")
	}
	if !canMutateProjectTask(task) {
		return fmt.Errorf("当前状态不允许指派任务")
	}
	if task.AssigneeID == assigneeID {
		return nil
	}
	if _, err := RequireActiveStaff(ctx, assigneeID, "处理人"); err != nil {
		return err
	}
	return AssignProjectTaskWithReason(ctx, doer, task.ID, assigneeID, TaskAssignReasonBatch)
}
