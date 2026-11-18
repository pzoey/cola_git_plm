// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	api "gitea.dev/modules/structs"

	"github.com/google/uuid"
)

func processPortalAck(ctx context.Context, event *api.PortalEvent) error {
	a := event.Ack
	return db.WithTx(ctx, func(ctx context.Context) error {
		m, err := getMessage(ctx, a.MessageID)
		if err != nil {
			if _, ok := err.(*PortalError); ok {
				return portalError(202, "pending_reference", "等待原消息到达")
			}
			return err
		}
		if m.Direction != "outbound" || m.PublishState != "published" || !m.RequiresAckSnapshot || m.ExternalRequirementID != a.RequirementID || m.ExternalRequirementNo != a.RequirementNo || m.RecipientEmail != a.ActorEmail {
			return portalError(403, "invalid_ack", "回执与已发布消息的客户或需求不一致")
		}
		old := new(odm_model.ProjectMessageAck)
		has, err := db.GetEngine(ctx).Where("ack_id = ?", a.AckID).Get(old)
		if err != nil {
			return err
		}
		if has {
			if old.PayloadHash != portalHash(a) {
				return portalConflict()
			}
			return nil
		}
		ack := &odm_model.ProjectMessageAck{AckID: a.AckID, MessageID: a.MessageID, ActorEmail: a.ActorEmail, Action: a.Action, Comment: a.Comment, OccurredAt: event.OccurredAt.UTC(), PayloadHash: portalHash(a)}
		if err = db.Insert(ctx, ack); err != nil {
			return err
		}
		// Last event-time wins with a deterministic UUID tie-breaker. Late receipts
		// stay in the audit trail without reversing a newer confirmation.
		if event.OccurredAt.After(m.AckOccurredAt) || (event.OccurredAt.Equal(m.AckOccurredAt) && a.AckID > m.AckID) {
			n, err := db.GetEngine(ctx).Where("id = ? AND revision = ?", m.ID, m.Revision).Cols("ack_state", "ack_occurred_at", "ack_id", "revision").Update(&odm_model.ProjectMessage{AckState: a.Action, AckOccurredAt: event.OccurredAt.UTC(), AckID: a.AckID, Revision: m.Revision + 1})
			if err != nil {
				return err
			}
			if n != 1 {
				return portalError(503, "concurrent_update", "等待并发回执处理完成后重试")
			}
		}
		return messageAudit(ctx, m, 0, "message.acknowledged", a.AckID)
	})
}
func processPortalInbox(ctx context.Context, exchange *odm_model.ProjectMessageExchange) error {
	var event api.PortalEvent
	if err := json.Unmarshal([]byte(exchange.Payload), &event); err != nil {
		return err
	}
	if event.Ack != nil {
		return processPortalAck(ctx, &event)
	}
	m, err := getMessage(ctx, event.Message.MessageID)
	if err != nil {
		return err
	}
	// Attachments are made durable even if customer/project mapping needs intervention.
	for _, a := range event.Message.Attachments {
		if err = hydratePortalAttachment(ctx, m, a); err != nil {
			return err
		}
	}
	if err = resolvePortalMapping(ctx, m.ExternalRequirementID); err != nil {
		return err
	}
	binding, err := getMapping(ctx, m.ExternalRequirementID)
	if err != nil {
		return err
	}
	if m.ReplyToMessageID != "" {
		ref, err := getMessage(ctx, m.ReplyToMessageID)
		if err != nil {
			if _, ok := err.(*PortalError); ok {
				return portalError(202, "pending_reference", "等待回复的原消息到达")
			}
			return err
		}
		if ref.ExternalRequirementID != m.ExternalRequirementID || ref.ProjectID != binding.ProjectID || ref.PublishState != "published" || (ref.SenderEmail != m.SenderEmail && ref.RecipientEmail != m.SenderEmail) {
			return portalError(403, "invalid_reply", "回复不属于该客户需求")
		}
		if ref.SourceTaskID > 0 && m.SourceTaskID == 0 {
			_, err = db.GetEngine(ctx).Where("id = ? AND source_task_id = ?", m.ID, 0).Cols("source_task_id", "source_task_code_snapshot", "source_task_title_snapshot").Update(&odm_model.ProjectMessage{SourceTaskID: ref.SourceTaskID, SourceTaskCodeSnapshot: ref.SourceTaskCodeSnapshot, SourceTaskTitleSnapshot: ref.SourceTaskTitleSnapshot})
			if err != nil {
				return err
			}
		}
	}
	_, err = db.GetEngine(ctx).ID(m.ID).Cols("project_id").Update(&odm_model.ProjectMessage{ProjectID: binding.ProjectID})
	return err
}
func sendPortalOutbox(ctx context.Context, e *odm_model.ProjectMessageExchange) (bool, error) {
	m, err := getMessage(ctx, e.MessageID)
	if err != nil {
		return false, err
	}
	method := http.MethodPost
	endpoint := "/messages"
	var body io.Reader = bytes.NewReader([]byte(e.Payload))
	digest := PortalBodyDigest([]byte(e.Payload))
	query := url.Values{}
	if e.AwaitingRemote {
		method = http.MethodGet
		endpoint = "/events/" + url.PathEscape(e.EventID)
		body = nil
		digest = PortalBodyDigest(nil)
		query.Set("customer_email", m.RecipientEmail)
	}
	response, err := portalRemoteRequest(ctx, method, endpoint, query, body, digest)
	if err != nil {
		return false, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		// Do not persist the peer response body: it can contain credentials or customer data.
		status := response.StatusCode
		if status == 429 || status >= 500 {
			return false, fmt.Errorf("对端暂时不可用（HTTP %d）", status)
		}
		return false, portalError(422, "remote_rejected", fmt.Sprintf("对端拒绝消息（HTTP %d），请检查契约或配置后重试", status))
	}
	var result api.PortalResult
	if err = json.NewDecoder(io.LimitReader(response.Body, 65536)).Decode(&result); err != nil {
		return false, fmt.Errorf("对端响应不是有效的消息处理结果")
	}
	if result.EventID != e.EventID || result.MessageID != e.MessageID {
		return false, portalConflict()
	}
	if result.State == "failed" {
		return false, portalError(422, "remote_failed", "对端处理失败，请检查对端事件日志后重试")
	}
	return (result.State == "processed" || result.State == "delivered") && result.AttachmentsReady, nil
}

// RunPortalMessageExchange is registered with Gitea cron. Leases and conditional
// finalization permit multiple instances and recover interrupted deliveries.
func RunPortalMessageExchange(ctx context.Context) error {
	if !setting.ODMPortal.Enabled {
		return nil
	}
	rows := make([]*odm_model.ProjectMessageExchange, 0)
	now := time.Now().Unix()
	err := db.GetEngine(ctx).Where("state IN (?, ?, ?, ?, ?, ?, ?) AND next_retry_at <= ? AND lease_until < ?", "pending", "received", "retry_wait", "pending_mapping", "pending_reference", "awaiting_remote", "processing", now, now).Asc("next_retry_at", "id").Limit(20).Find(&rows)
	if err != nil {
		return err
	}
	for _, e := range rows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		token := uuid.NewString()
		lease := time.Now().Add(10 * time.Minute).Unix()
		n, err := db.GetEngine(ctx).Where("id = ? AND lease_until < ? AND state = ?", e.ID, time.Now().Unix(), e.State).Cols("lease_until", "lease_token", "state").Update(&odm_model.ProjectMessageExchange{LeaseUntil: lease, LeaseToken: token, State: "processing"})
		if err != nil {
			return err
		}
		if n != 1 {
			continue
		}
		e.LeaseToken = token
		e.LeaseUntil = lease
		e.Attempts++
		workCtx, cancel := context.WithTimeout(ctx, 8*time.Minute)
		delivered := true
		if e.Direction == "outbound" {
			delivered, err = sendPortalOutbox(workCtx, e)
		} else {
			err = processPortalInbox(workCtx, e)
		}
		cancel()
		state := "processed"
		lastError := ""
		next := int64(0)
		if e.Direction == "outbound" {
			state = "delivered"
			if err == nil && !delivered {
				state = "awaiting_remote"
				e.AwaitingRemote = true
				next = time.Now().Add(15 * time.Second).Unix()
			}
		}
		if err != nil {
			status, detail := PortalErrorStatus(err)
			state = "retry_wait"
			lastError = detail.Message
			if status == 202 {
				state = detail.Code
				lastError = detail.Message
				next = time.Now().Add(time.Minute).Unix()
			} else {
				if status >= 400 && status < 500 || e.Attempts >= 10 {
					state = "failed"
				} else {
					next = time.Now().Add(time.Duration(1<<min(e.Attempts, 10)) * 5 * time.Second).Unix()
				}
			}
		}
		err = db.WithTx(ctx, func(ctx context.Context) error {
			update := &odm_model.ProjectMessageExchange{State: state, Attempts: e.Attempts, NextRetryAt: next, LastError: lastError, AwaitingRemote: e.AwaitingRemote, LeaseToken: "", LeaseUntil: 0}
			n, err := db.GetEngine(ctx).Where("id = ? AND lease_token = ?", e.ID, token).Cols("state", "attempts", "next_retry_at", "last_error", "awaiting_remote", "lease_token", "lease_until").Update(update)
			if err != nil {
				return err
			}
			if n != 1 {
				return nil
			}
			// An acknowledgement's processing state must not replace the original
			// message's outgoing delivery status.
			if e.EventType == "message.created" {
				if _, err = db.GetEngine(ctx).Where("message_id = ?", e.MessageID).Cols("sync_state").Update(&odm_model.ProjectMessage{SyncState: state}); err != nil {
					return err
				}
			}
			if state == "pending_mapping" {
				var event api.PortalEvent
				if json.Unmarshal([]byte(e.Payload), &event) == nil && event.Message != nil {
					if _, err = db.GetEngine(ctx).Where("requirement_id = ? AND source_system = ?", event.Message.RequirementID, "website").Cols("last_error").Update(&odm_model.ProjectExternalRequirement{LastError: lastError}); err != nil {
						return err
					}
				}
			}
			if state == e.State && (state == "pending_mapping" || state == "pending_reference") {
				return nil
			}
			return db.Insert(ctx, &odm_model.ProjectMessageAudit{MessageID: e.MessageID, Action: "exchange." + state, Detail: e.EventID})
		})
		if err != nil {
			log.Error("Portal exchange persistence failed for event %s: %v", e.EventID, err)
			return err
		}
	}
	return cleanupPortalAttachments(ctx)
}
