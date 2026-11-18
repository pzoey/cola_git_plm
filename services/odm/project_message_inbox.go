// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"
	api "gitea.dev/modules/structs"
)

func validatePortalEvent(e *api.PortalEvent) error {
	if (e.SchemaVersion != "1.0" && e.SchemaVersion != "1.1") || !PortalUUID(e.EventID) || e.OccurredAt.IsZero() || e.OccurredAt.After(time.Now().Add(5*time.Minute)) {
		return portalInvalid("事件版本、标识或时间无效")
	}
	switch e.EventType {
	case "message.created":
		if e.Message == nil || e.Ack != nil {
			return portalInvalid("缺少消息内容")
		}
		m := e.Message
		if !PortalUUID(m.MessageID) || !PortalUUID(m.RequirementID) || m.RequirementNo == "" || len(m.RequirementNo) > 100 || m.SentAt.IsZero() || m.SentAt.After(time.Now().Add(5*time.Minute)) || (m.ReplyToMessageID != "" && (!PortalUUID(m.ReplyToMessageID) || m.ReplyToMessageID == m.MessageID)) {
			return portalInvalid("消息标识、需求编号、回复目标或时间无效")
		}
		if m.BodyFormat != "markdown" && m.BodyFormat != "plain" {
			return portalInvalid("正文格式仅支持markdown/plain")
		}
		if err := validateMessageText(m.Subject, m.Body); err != nil {
			return err
		}
		sender, err := PortalEmail(m.SenderEmail)
		if err != nil {
			return err
		}
		recipient, err := PortalEmail(m.RecipientEmail)
		if err != nil {
			return err
		}
		own, err := PortalEmail(setting.ODMPortal.SenderEmail)
		if err != nil {
			return err
		}
		if recipient != own || sender == own {
			return portalInvalid("发送方或接收方与集成邮箱不一致")
		}
		m.SenderEmail = sender
		m.RecipientEmail = recipient
		if len(m.Attachments) > setting.ODMPortal.MaxFiles {
			return portalError(413, "attachment_limit", "附件数量超限")
		}
		var total int64
		seen := map[string]bool{}
		for _, a := range m.Attachments {
			_, hashErr := hex.DecodeString(a.SHA256)
			if !PortalUUID(a.AttachmentID) || seen[a.AttachmentID] || a.Size < 0 || a.Size > setting.ODMPortal.MaxFileSize || len(a.SHA256) != 64 || hashErr != nil || !validMessageFilename(a.Filename) || len(a.MimeType) > 128 {
				return portalInvalid("附件标识、名称、大小或摘要无效")
			}
			seen[a.AttachmentID] = true
			total += a.Size
		}
		if total > setting.ODMPortal.MaxTotalSize {
			return portalError(413, "attachment_limit", "附件总大小超限")
		}
	case "message.acknowledged":
		if e.Ack == nil || e.Message != nil {
			return portalInvalid("缺少确认回执")
		}
		a := e.Ack
		if !PortalUUID(a.AckID) || !PortalUUID(a.MessageID) || !PortalUUID(a.RequirementID) || a.RequirementNo == "" || len(a.RequirementNo) > 100 || (a.Action != "confirmed" && a.Action != "changes_requested") || len(a.Comment) > 16000 {
			return portalInvalid("确认回执内容无效")
		}
		email, err := PortalEmail(a.ActorEmail)
		if err != nil {
			return err
		}
		a.ActorEmail = email
	default:
		return portalInvalid("事件类型不支持")
	}
	return nil
}
func exchangeByEvent(ctx context.Context, id string) (*odm_model.ProjectMessageExchange, error) {
	e := new(odm_model.ProjectMessageExchange)
	has, err := db.GetEngine(ctx).Where("event_id = ?", id).Get(e)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, portalMissing()
	}
	return e, nil
}
func receivePortalMessage(ctx context.Context, e *api.PortalEvent) error {
	w := e.Message
	existing, err := getMessage(ctx, w.MessageID)
	if err == nil {
		if existing.Direction != "inbound" || existing.PayloadHash != portalHash(w) {
			return portalConflict()
		}
		return nil
	}
	if _, ok := err.(*PortalError); !ok {
		return err
	}
	category, err := enabledMessageCategory(ctx, w.CategoryCode)
	if err != nil {
		return err
	}
	binding, err := getMapping(ctx, w.RequirementID)
	if err != nil {
		if _, ok := err.(*PortalError); !ok {
			return err
		}
		binding = &odm_model.ProjectExternalRequirement{SourceSystem: "website", RequirementID: w.RequirementID, RequirementNo: w.RequirementNo, CustomerEmail: w.SenderEmail, HasSubmission: w.CategoryCode == "REQUIREMENT_SUBMIT", Revision: 1}
		if err = db.Insert(ctx, binding); err != nil {
			return err
		}
	} else {
		if binding.CustomerEmail != w.SenderEmail || binding.RequirementNo != w.RequirementNo {
			return portalError(403, "requirement_identity_mismatch", "需求与客户身份不一致")
		}
		if w.CategoryCode == "REQUIREMENT_SUBMIT" && !binding.HasSubmission {
			if _, err = db.GetEngine(ctx).ID(binding.ID).Cols("has_submission").Update(&odm_model.ProjectExternalRequirement{HasSubmission: true}); err != nil {
				return err
			}
		}
	}
	sourceTaskID := int64(0)
	sourceTaskCode, sourceTaskTitle := "", ""
	if w.ReplyToMessageID != "" {
		ref, err := getMessage(ctx, w.ReplyToMessageID)
		if err == nil {
			if ref.PublishState != "published" || ref.ExternalRequirementID != w.RequirementID || (ref.SenderEmail != w.SenderEmail && ref.RecipientEmail != w.SenderEmail) {
				return portalError(403, "invalid_reply", "回复目标不属于当前客户需求")
			}
			sourceTaskID = ref.SourceTaskID
			sourceTaskCode = ref.SourceTaskCodeSnapshot
			sourceTaskTitle = ref.SourceTaskTitleSnapshot
		} else if _, ok := err.(*PortalError); !ok {
			return err
		}
	}
	m := &odm_model.ProjectMessage{MessageID: w.MessageID, MessageNo: "MSG-" + strings.ReplaceAll(w.MessageID, "-", ""), ProjectID: binding.ProjectID, SourceTaskID: sourceTaskID, SourceTaskCodeSnapshot: sourceTaskCode, SourceTaskTitleSnapshot: sourceTaskTitle, ExternalRequirementID: w.RequirementID, ExternalRequirementNo: w.RequirementNo, CategoryCode: category.Code, CategoryNameSnapshot: category.Name, RequiresAckSnapshot: false, Subject: w.Subject, Body: w.Body, BodyFormat: w.BodyFormat, SenderEmail: w.SenderEmail, RecipientEmail: w.RecipientEmail, Direction: "inbound", ReplyToMessageID: w.ReplyToMessageID, PublishState: "published", SyncState: "received", PayloadHash: portalHash(w), Revision: 1, SentAt: w.SentAt.UTC(), ReceivedAt: time.Now().UTC()}
	if err = db.Insert(ctx, m); err != nil {
		return err
	}
	for _, wire := range w.Attachments {
		a, err := getMessageAttachment(ctx, wire.AttachmentID)
		if err == nil {
			if a.SourceSystem != "website" || a.MessageID != m.MessageID || a.ExternalRequirementID != m.ExternalRequirementID || a.ActorEmail != m.SenderEmail || a.SHA256 != wire.SHA256 || a.ByteSize != wire.Size || a.Filename != wire.Filename {
				return portalConflict()
			}
			if _, err = db.GetEngine(ctx).ID(a.ID).Cols("selected", "expires_at").Update(&odm_model.ProjectMessageAttachment{Selected: true, ExpiresAt: 0}); err != nil {
				return err
			}
		} else {
			if _, ok := err.(*PortalError); !ok {
				return err
			}
			if err = db.Insert(ctx, &odm_model.ProjectMessageAttachment{AttachmentID: wire.AttachmentID, MessageID: m.MessageID, ProjectID: m.ProjectID, ExternalRequirementID: m.ExternalRequirementID, StorageKey: messageAttachmentKey(wire.AttachmentID), Filename: wire.Filename, MimeType: wire.MimeType, ByteSize: wire.Size, SHA256: wire.SHA256, SourceSystem: "website", ActorEmail: m.SenderEmail, Selected: true, State: "uploading"}); err != nil {
				return err
			}
		}
	}
	return messageAudit(ctx, m, 0, "message.received", e.EventID)
}

// ReceivePortalEvent commits the inbox and business message before acknowledging receipt.
// Concurrent unique-key races retry the transaction; the database is the arbiter.
func ReceivePortalEvent(ctx context.Context, e *api.PortalEvent) (*odm_model.ProjectMessageExchange, error) {
	if err := validatePortalEvent(e); err != nil {
		return nil, err
	}
	hash := portalHash(e)
	if old, err := exchangeByEvent(ctx, e.EventID); err == nil {
		if old.Direction != "inbound" || old.PayloadHash != hash {
			return nil, portalConflict()
		}
		return old, nil
	}
	var last error
	for range 3 {
		last = db.WithTx(ctx, func(ctx context.Context) error {
			if e.Message != nil {
				if err := receivePortalMessage(ctx, e); err != nil {
					return err
				}
			}
			messageID := ""
			if e.Message != nil {
				messageID = e.Message.MessageID
			} else {
				messageID = e.Ack.MessageID
			}
			data, err := json.Marshal(e)
			if err != nil {
				return err
			}
			return db.Insert(ctx, &odm_model.ProjectMessageExchange{EventID: e.EventID, MessageID: messageID, EventType: e.EventType, SourceSystem: "website", TargetSystem: "plm", Direction: "inbound", PayloadHash: hash, Payload: string(data), State: "received", NextRetryAt: time.Now().Unix()})
		})
		if last == nil {
			return exchangeByEvent(ctx, e.EventID)
		}
		if old, err := exchangeByEvent(ctx, e.EventID); err == nil {
			if old.Direction != "inbound" || old.PayloadHash != hash {
				return nil, portalConflict()
			}
			return old, nil
		}
		if _, ok := last.(*PortalError); ok {
			break
		}
	}
	return nil, last
}

func resolvePortalMapping(ctx context.Context, id string) error {
	return db.WithTx(ctx, func(ctx context.Context) error {
		binding, err := getMapping(ctx, id)
		if err != nil {
			return err
		}
		if binding.ProjectID > 0 {
			return nil
		}
		if !binding.HasSubmission {
			return portalError(202, "pending_mapping", "客户消息尚未关联内部项目")
		}
		if setting.ODMPortal.DefaultOwnerID <= 0 {
			return portalError(202, "pending_mapping", "需配置默认项目负责人或人工关联项目")
		}
		owner, err := user_model.GetUserByID(ctx, setting.ODMPortal.DefaultOwnerID)
		if err != nil {
			return err
		}
		if !owner.IsActive || owner.ProhibitLogin {
			return portalInvalid("默认项目负责人不可用")
		}
		customers := make([]*odm_model.Customer, 0)
		if err = db.GetEngine(ctx).Where("LOWER(contact_email) = ? AND status = ?", binding.CustomerEmail, "enabled").Limit(2).Find(&customers); err != nil {
			return err
		}
		if len(customers) != 1 {
			return portalError(202, "pending_mapping", "需人工匹配唯一客户并关联销售项目")
		}
		n, err := db.GetEngine(ctx).Where("id = ? AND revision = ? AND project_id = ?", binding.ID, binding.Revision, 0).Cols("revision").Update(&odm_model.ProjectExternalRequirement{Revision: binding.Revision + 1})
		if err != nil {
			return err
		}
		if n != 1 {
			return portalError(503, "concurrent_mapping", "等待并发项目关联处理完成后重试")
		}
		initial := new(odm_model.ProjectMessage)
		_, err = db.GetEngine(ctx).Where("external_requirement_id = ? AND category_code = ?", id, "REQUIREMENT_SUBMIT").Asc("id").Get(initial)
		if err != nil {
			return err
		}
		project, err := CreateProject(ctx, CreateProjectInput{ProjectName: initial.Subject, CustomerID: customers[0].ID, CreatedBy: owner.ID, ProjectStatus: odm_model.ProjectStatusPendingFollowup, Description: "来源：Website 客户门户；外部需求编号：" + binding.RequirementNo})
		if err != nil {
			return err
		}
		if _, err = db.GetEngine(ctx).ID(binding.ID).Cols("project_id", "last_error").Update(&odm_model.ProjectExternalRequirement{ProjectID: project.ID}); err != nil {
			return err
		}
		if _, err = db.GetEngine(ctx).Where("external_requirement_id = ? AND direction = ? AND project_id = ?", id, "inbound", 0).Cols("project_id").Update(&odm_model.ProjectMessage{ProjectID: project.ID}); err != nil {
			return err
		}
		return db.Insert(ctx, &odm_model.ProjectMessageAudit{ProjectID: project.ID, Action: "requirement.project_created", Detail: binding.RequirementNo})
	})
}
func ListPendingPortalMappings(ctx context.Context, doer *user_model.User, page int) ([]*odm_model.ProjectExternalRequirement, error) {
	if doer == nil || !doer.IsAdmin {
		return nil, portalMissing()
	}
	rows := make([]*odm_model.ProjectExternalRequirement, 0)
	err := db.GetEngine(ctx).Where("project_id = ?", 0).Asc("id").Limit(30, (max(page, 1)-1)*30).Find(&rows)
	return rows, err
}
func AssociatePortalRequirement(ctx context.Context, doer *user_model.User, requirementID string, projectID int64) error {
	if doer == nil || !doer.IsAdmin {
		return portalMissing()
	}
	if err := requireMessageProject(ctx, doer, projectID); err != nil {
		return err
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		binding, err := getMapping(ctx, requirementID)
		if err != nil {
			return err
		}
		if binding.ProjectID > 0 {
			if binding.ProjectID == projectID {
				return nil
			}
			return portalConflict()
		}
		n, err := db.GetEngine(ctx).Where("id = ? AND project_id = ? AND revision = ?", binding.ID, 0, binding.Revision).Cols("project_id", "revision", "last_error", "linked_by").Update(&odm_model.ProjectExternalRequirement{ProjectID: projectID, Revision: binding.Revision + 1, LinkedBy: doer.ID})
		if err != nil {
			return err
		}
		if n != 1 {
			return portalConflict()
		}
		if _, err = db.GetEngine(ctx).Where("external_requirement_id = ? AND direction = ? AND project_id = ?", requirementID, "inbound", 0).Cols("project_id").Update(&odm_model.ProjectMessage{ProjectID: projectID}); err != nil {
			return err
		}
		if _, err = db.GetEngine(ctx).Where("direction = ? AND state = ?", "inbound", "pending_mapping").Cols("next_retry_at").Update(&odm_model.ProjectMessageExchange{NextRetryAt: time.Now().Unix()}); err != nil {
			return err
		}
		return db.Insert(ctx, &odm_model.ProjectMessageAudit{ProjectID: projectID, ActorID: doer.ID, Action: "requirement.project_linked", Detail: binding.RequirementNo})
	})
}
func authorizePortalRequirement(ctx context.Context, id, no, email string) (*odm_model.ProjectExternalRequirement, error) {
	actor, err := PortalEmail(email)
	if err != nil {
		return nil, portalMissing()
	}
	if id == "" && no != "" {
		rows := make([]*odm_model.ProjectExternalRequirement, 0)
		if err = db.GetEngine(ctx).Where("source_system = ? AND requirement_no = ? AND customer_email = ?", "website", no, actor).Limit(2).Find(&rows); err != nil {
			return nil, err
		}
		if len(rows) != 1 {
			return nil, portalMissing()
		}
		return rows[0], nil
	}
	binding, err := getMapping(ctx, id)
	if err != nil {
		return nil, err
	}
	if binding.CustomerEmail != actor || (no != "" && no != binding.RequirementNo) {
		return nil, portalMissing()
	}
	return binding, nil
}
func GetSharedPortalMessage(ctx context.Context, id, email string) (*odm_model.ProjectMessage, error) {
	m, err := getMessage(ctx, id)
	if err != nil {
		return nil, err
	}
	if m.PublishState != "published" {
		return nil, portalMissing()
	}
	if _, err = authorizePortalRequirement(ctx, m.ExternalRequirementID, m.ExternalRequirementNo, email); err != nil {
		return nil, err
	}
	return m, nil
}
func ListSharedPortalMessages(ctx context.Context, id, no, email string, cursor int64) (*api.PortalMessageList, error) {
	binding, err := authorizePortalRequirement(ctx, id, no, email)
	if err != nil {
		return nil, err
	}
	id = binding.RequirementID
	q := db.GetEngine(ctx).Where("external_requirement_id = ? AND publish_state = ?", id, "published")
	if cursor > 0 {
		q = q.And("id > ?", cursor)
	}
	rows := make([]*odm_model.ProjectMessage, 0)
	if err := q.Asc("id").Limit(51).Find(&rows); err != nil {
		return nil, err
	}
	out := &api.PortalMessageList{Messages: make([]api.PortalMessage, 0)}
	if len(rows) > 50 {
		rows = rows[:50]
		out.NextCursor = rows[49].ID
	}
	for _, m := range rows {
		wire, err := WireProjectMessage(ctx, m)
		if err != nil {
			return nil, err
		}
		out.Messages = append(out.Messages, *wire)
	}
	return out, nil
}
func GetPortalExchangeResult(ctx context.Context, id, email string) (*odm_model.ProjectMessageExchange, error) {
	e, err := exchangeByEvent(ctx, id)
	if err != nil {
		return nil, err
	}
	// Acks may arrive before the referenced message; authorize against their own
	// signed customer requirement instead of requiring the original row to exist.
	if e.EventType == "message.acknowledged" {
		var event api.PortalEvent
		if json.Unmarshal([]byte(e.Payload), &event) != nil || event.Ack == nil {
			return nil, portalMissing()
		}
		actor, err := PortalEmail(email)
		if err != nil || actor != event.Ack.ActorEmail {
			return nil, portalMissing()
		}
		if _, err = authorizePortalRequirement(ctx, event.Ack.RequirementID, event.Ack.RequirementNo, email); err != nil {
			return nil, err
		}
	} else if _, err = GetSharedPortalMessage(ctx, e.MessageID, email); err != nil {
		return nil, err
	}
	return e, nil
}
