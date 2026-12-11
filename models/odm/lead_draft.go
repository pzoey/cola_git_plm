// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gitea.dev/models/db"
)

// Lead draft statuses (T34). A draft is private to its creator. It stays
// "draft" while edited, becomes "submitted" while its lead review round is
// open and "approved" once the lead review is approved. A returned or
// withdrawn round puts it back to "draft" with the payload kept.
const (
	LeadDraftStatusDraft     = "draft"
	LeadDraftStatusSubmitted = "submitted"
	LeadDraftStatusApproved  = "approved"
)

// LeadDraftStaleDays is the age after which an untouched draft is only
// reminded on the page; nothing is deleted automatically.
const LeadDraftStaleDays = 30

// ErrLeadDraftVersionConflict means the draft was saved elsewhere in between.
var ErrLeadDraftVersionConflict = errors.New("草稿已在其他页面保存，请刷新后再编辑")

// LeadDraft is one private draft of the T34 lead creation page (v484). The
// three steps and the initial work items are kept in PayloadJSON; the lead
// and its work items are only written when the draft is submitted.
type LeadDraft struct {
	ID          int64     `xorm:"pk autoincr"`
	ProjectID   int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	CreatedBy   int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	Title       string    `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	PayloadJSON string    `xorm:"LONGTEXT"`
	Version     int       `xorm:"NOT NULL DEFAULT 0"`
	LeadID      int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	Status      string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'draft' INDEX"`
	CreatedAt   time.Time `xorm:"created"`
	UpdatedAt   time.Time `xorm:"updated"`
}

func (LeadDraft) TableName() string { return "odm_lead_draft" }

func init() {
	db.RegisterModel(new(LeadDraft))
}

// IsStale reports whether the draft has not been saved for
// LeadDraftStaleDays days.
func (d *LeadDraft) IsStale() bool {
	return d != nil && d.Status == LeadDraftStatusDraft && !d.UpdatedAt.IsZero() &&
		time.Since(d.UpdatedAt) > LeadDraftStaleDays*24*time.Hour
}

// GetLeadDraftByID returns a draft by ID.
func GetLeadDraftByID(ctx context.Context, id int64) (*LeadDraft, error) {
	if id <= 0 {
		return nil, fmt.Errorf("线索草稿ID无效")
	}
	item := new(LeadDraft)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, fmt.Errorf("读取线索草稿失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("线索草稿不存在")
	}
	return item, nil
}

// GetLeadDraftByLeadID returns the draft a lead was submitted from, or nil.
func GetLeadDraftByLeadID(ctx context.Context, leadID int64) (*LeadDraft, error) {
	if leadID <= 0 {
		return nil, nil
	}
	item := new(LeadDraft)
	has, err := db.GetEngine(ctx).Where("lead_id = ?", leadID).Desc("id").Get(item)
	if err != nil {
		return nil, fmt.Errorf("读取线索草稿失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return item, nil
}

// ListLeadDraftsByCreator lists the creator's drafts that are not approved
// yet, newest first; projectID 0 lists every opportunity.
func ListLeadDraftsByCreator(ctx context.Context, userID, projectID int64) ([]*LeadDraft, error) {
	items := make([]*LeadDraft, 0)
	if userID <= 0 {
		return items, nil
	}
	sess := db.GetEngine(ctx).Where("created_by = ? AND status <> ?", userID, LeadDraftStatusApproved)
	if projectID > 0 {
		sess = sess.And("project_id = ?", projectID)
	}
	if err := sess.Desc("updated_at").Desc("id").Find(&items); err != nil {
		return nil, fmt.Errorf("读取线索草稿失败: %w", err)
	}
	return items, nil
}

// InsertLeadDraft stores a new draft at version 1.
func InsertLeadDraft(ctx context.Context, item *LeadDraft) error {
	item.Version = 1
	if item.Status == "" {
		item.Status = LeadDraftStatusDraft
	}
	if _, err := db.GetEngine(ctx).Insert(item); err != nil {
		return fmt.Errorf("保存线索草稿失败: %w", err)
	}
	return nil
}

// UpdateLeadDraftPayload saves the payload when the draft is still at
// expectedVersion and in the draft status, and moves it to the next version.
func UpdateLeadDraftPayload(ctx context.Context, item *LeadDraft, expectedVersion int) error {
	affected, err := db.GetEngine(ctx).Table(new(LeadDraft)).
		Where("id = ? AND version = ? AND status = ?", item.ID, expectedVersion, LeadDraftStatusDraft).
		Update(map[string]any{
			"title": item.Title, "payload_json": item.PayloadJSON, "project_id": item.ProjectID,
			"version": expectedVersion + 1, "updated_at": time.Now(),
		})
	if err != nil {
		return fmt.Errorf("保存线索草稿失败: %w", err)
	}
	if affected == 0 {
		return ErrLeadDraftVersionConflict
	}
	item.Version = expectedVersion + 1
	return nil
}

// SetLeadDraftState moves the draft to status and records its lead; the
// payload is kept.
func SetLeadDraftState(ctx context.Context, id int64, status string, leadID int64) error {
	cols := map[string]any{"status": status, "updated_at": time.Now()}
	if leadID > 0 {
		cols["lead_id"] = leadID
	}
	if _, err := db.GetEngine(ctx).Table(new(LeadDraft)).Where("id = ?", id).Update(cols); err != nil {
		return fmt.Errorf("更新线索草稿状态失败: %w", err)
	}
	return nil
}

// DeleteLeadDraft removes a draft that was never submitted.
func DeleteLeadDraft(ctx context.Context, id, userID int64) error {
	affected, err := db.GetEngine(ctx).Where("id = ? AND created_by = ? AND status = ? AND lead_id = 0", id, userID, LeadDraftStatusDraft).Delete(new(LeadDraft))
	if err != nil {
		return fmt.Errorf("删除线索草稿失败: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("只能删除本人未提交过的草稿")
	}
	return nil
}

// MarkLeadDraftSubmitted moves a draft that is still at expectedVersion and
// in the draft status to submitted and records its lead.
func MarkLeadDraftSubmitted(ctx context.Context, id int64, expectedVersion int, leadID int64) error {
	affected, err := db.GetEngine(ctx).Table(new(LeadDraft)).
		Where("id = ? AND version = ? AND status = ?", id, expectedVersion, LeadDraftStatusDraft).
		Update(map[string]any{"status": LeadDraftStatusSubmitted, "lead_id": leadID, "updated_at": time.Now()})
	if err != nil {
		return fmt.Errorf("更新线索草稿状态失败: %w", err)
	}
	if affected == 0 {
		return ErrLeadDraftVersionConflict
	}
	return nil
}
