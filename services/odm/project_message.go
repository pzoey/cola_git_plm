// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"
	api "gitea.dev/modules/structs"

	"github.com/google/uuid"
)

type PortalError struct {
	Status        int
	Code, Message string
}

func (e *PortalError) Error() string                     { return e.Message }
func portalError(status int, code, message string) error { return &PortalError{status, code, message} }
func PortalErrorStatus(err error) (int, api.PortalError) {
	var e *PortalError
	if errors.As(err, &e) {
		return e.Status, api.PortalError{Code: e.Code, Message: e.Message}
	}
	return 500, api.PortalError{Code: "internal_error", Message: "消息处理暂时失败，请稍后重试"}
}
func portalMissing() error {
	return portalError(404, "not_found", "消息或项目不存在，或没有访问权限")
}
func portalConflict() error {
	return portalError(409, "conflict", "记录已发生变化或标识对应内容不一致，请刷新后重试")
}
func portalInvalid(message string) error { return portalError(422, "invalid_message", message) }
func portalHash(v any) string {
	data, _ := json.Marshal(v)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
func PortalUUID(s string) bool { u, err := uuid.Parse(s); return err == nil && u.String() == s }
func PortalEmail(s string) (string, error) {
	s = strings.TrimSpace(s)
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || len(s) > 254 || strings.ContainsAny(s, "\r\n") || !strings.Contains(s, "@") {
		return "", portalInvalid("邮箱地址无效")
	}
	return strings.ToLower(s), nil
}
func getMessage(ctx context.Context, id string) (*odm_model.ProjectMessage, error) {
	m := new(odm_model.ProjectMessage)
	has, err := db.GetEngine(ctx).Where("message_id = ?", id).Get(m)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, portalMissing()
	}
	return m, nil
}
func getMapping(ctx context.Context, id string) (*odm_model.ProjectExternalRequirement, error) {
	m := new(odm_model.ProjectExternalRequirement)
	has, err := db.GetEngine(ctx).Where("source_system = ? AND requirement_id = ?", "website", id).Get(m)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, portalMissing()
	}
	return m, nil
}
func messageAudit(ctx context.Context, m *odm_model.ProjectMessage, actor int64, action, detail string) error {
	return db.Insert(ctx, &odm_model.ProjectMessageAudit{MessageID: m.MessageID, ProjectID: m.ProjectID, ActorID: actor, Action: action, Detail: detail})
}

// All message surfaces use this project business permission, not repository access.
// A project without a team remains limited to its owner and instance administrators.
func CanAccessProjectMessages(ctx context.Context, doer *user_model.User, projectID int64) (bool, error) {
	if doer == nil || doer.ID <= 0 || projectID <= 0 {
		return false, nil
	}
	project, err := odm_model.GetProjectByID(ctx, projectID)
	if err != nil {
		return false, err
	}
	if doer.IsAdmin || project.OwnerID == doer.ID {
		return true, nil
	}
	team := new(odm_model.ProjectTeam)
	has, err := db.GetEngine(ctx).Where("project_id = ?", projectID).Get(team)
	if err != nil || !has {
		return false, err
	}
	if team.TeamLeaderID == doer.ID {
		return true, nil
	}
	return db.GetEngine(ctx).Where("project_team_id = ? AND user_id = ?", team.ID, doer.ID).Exist(new(odm_model.ProjectTeamMember))
}
func requireMessageProject(ctx context.Context, doer *user_model.User, id int64) error {
	ok, err := CanAccessProjectMessages(ctx, doer, id)
	if err != nil {
		return err
	}
	if !ok {
		return portalMissing()
	}
	return nil
}
func GetProjectMessage(ctx context.Context, doer *user_model.User, id string) (*odm_model.ProjectMessage, error) {
	m, err := getMessage(ctx, id)
	if err != nil {
		return nil, err
	}
	if m.ProjectID == 0 {
		if doer == nil || !doer.IsAdmin {
			return nil, portalMissing()
		}
	} else if err = requireMessageProject(ctx, doer, m.ProjectID); err != nil {
		return nil, err
	}
	return m, nil
}
func PortalCategories(ctx context.Context, enabledOnly bool) ([]*odm_model.ProjectMessageCategory, error) {
	items := make([]*odm_model.ProjectMessageCategory, 0)
	q := db.GetEngine(ctx)
	if enabledOnly {
		q = q.Where("enabled = ?", true)
	}
	err := q.Asc("sort_order", "id").Find(&items)
	return items, err
}
func enabledMessageCategory(ctx context.Context, code string) (*odm_model.ProjectMessageCategory, error) {
	c := new(odm_model.ProjectMessageCategory)
	has, err := db.GetEngine(ctx).Where("code = ? AND enabled = ?", code, true).Get(c)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, portalInvalid("消息类别不存在或已停用")
	}
	return c, nil
}
func SavePortalCategory(ctx context.Context, doer *user_model.User, c *odm_model.ProjectMessageCategory) error {
	if doer == nil || !doer.IsAdmin {
		return portalMissing()
	}
	c.Code = strings.TrimSpace(c.Code)
	c.Name = strings.TrimSpace(c.Name)
	if !regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`).MatchString(c.Code) || c.Name == "" || utf8.RuneCountInString(c.Name) > 255 || len(c.Description) > 8000 {
		return portalInvalid("请填写有效的类别编码、名称和说明")
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		if c.ID > 0 {
			old := new(odm_model.ProjectMessageCategory)
			has, err := db.GetEngine(ctx).ID(c.ID).Get(old)
			if err != nil {
				return err
			}
			if !has {
				return portalMissing()
			}
			if old.Code != c.Code {
				return portalInvalid("类别编码创建后不可修改")
			}
		}
		c.UpdatedBy = doer.ID
		var err error
		if c.ID == 0 {
			err = db.Insert(ctx, c)
		} else {
			_, err = db.GetEngine(ctx).ID(c.ID).Cols("name", "description", "sort_order", "enabled", "requires_ack", "updated_by").Update(c)
		}
		if err != nil {
			return err
		}
		return db.Insert(ctx, &odm_model.ProjectMessageAudit{ActorID: doer.ID, Action: "category.updated", Detail: c.Code})
	})
}

type MessageFilter struct {
	ProjectID, TaskID                         int64
	RequirementID, Category, Direction, State string
	Page                                      int
}

func ListProjectMessages(ctx context.Context, doer *user_model.User, f MessageFilter) ([]*odm_model.ProjectMessage, int64, error) {
	if err := requireMessageProject(ctx, doer, f.ProjectID); err != nil {
		return nil, 0, err
	}
	q := func() db.Engine {
		s := db.GetEngine(ctx).Where("project_id = ?", f.ProjectID)
		if f.TaskID > 0 {
			s = s.And("source_task_id = ?", f.TaskID)
		}
		if f.RequirementID != "" {
			s = s.And("external_requirement_id = ?", f.RequirementID)
		}
		if f.Category != "" {
			s = s.And("category_code = ?", f.Category)
		}
		if f.Direction != "" {
			s = s.And("direction = ?", f.Direction)
		}
		if f.State != "" {
			s = s.And("sync_state = ?", f.State)
		}
		return s
	}
	total, err := q().Count(new(odm_model.ProjectMessage))
	if err != nil {
		return nil, 0, err
	}
	items := make([]*odm_model.ProjectMessage, 0)
	err = q().Desc("created_at", "id").Limit(20, (max(1, f.Page)-1)*20).Find(&items)
	return items, total, err
}
func ProjectPortalMappings(ctx context.Context, doer *user_model.User, id int64) ([]*odm_model.ProjectExternalRequirement, error) {
	if err := requireMessageProject(ctx, doer, id); err != nil {
		return nil, err
	}
	items := make([]*odm_model.ProjectExternalRequirement, 0)
	err := db.GetEngine(ctx).Where("project_id = ?", id).Desc("id").Find(&items)
	return items, err
}

type ProjectMessageInput struct {
	MessageID                                                    string
	TaskID                                                       int64
	Revision                                                     int64
	RequirementID, CategoryCode, Subject, Body, ReplyToMessageID string
}

func validateMessageText(subject, body string) error {
	if strings.TrimSpace(subject) == "" || utf8.RuneCountInString(subject) > 255 || len(body) > 256<<10 || !utf8.ValidString(body) || strings.ContainsRune(body, 0) {
		return portalInvalid("主题不能为空且不超过255字，正文不超过256KB")
	}
	return nil
}
func taskForMessage(ctx context.Context, doer *user_model.User, id int64) (*odm_model.ProjectTask, error) {
	t, err := GetProjectTaskByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err = requireMessageProject(ctx, doer, t.ProjectID); err != nil {
		return nil, err
	}
	if t.TaskStatus == odm_model.ProjectTaskStatusCancelled || t.TaskStatus == odm_model.ProjectTaskStatusRejected {
		return nil, portalInvalid("已取消或拒绝的任务不能创建新的对外消息")
	}
	return t, nil
}
func fillMessageDraft(ctx context.Context, m *odm_model.ProjectMessage, in ProjectMessageInput) error {
	if err := validateMessageText(in.Subject, in.Body); err != nil {
		return err
	}
	c, err := enabledMessageCategory(ctx, in.CategoryCode)
	if err != nil {
		return err
	}
	m.Subject = strings.TrimSpace(in.Subject)
	m.Body = in.Body
	m.BodyFormat = "markdown"
	m.CategoryCode = c.Code
	m.CategoryNameSnapshot = c.Name
	m.RequiresAckSnapshot = c.RequiresAck
	m.ExternalRequirementID = ""
	m.ExternalRequirementNo = ""
	m.RecipientEmail = ""
	if in.RequirementID != "" {
		binding, err := getMapping(ctx, in.RequirementID)
		if err != nil {
			return err
		}
		if binding.ProjectID != m.ProjectID {
			return portalInvalid("外部需求不属于来源任务的项目")
		}
		m.ExternalRequirementID = binding.RequirementID
		m.ExternalRequirementNo = binding.RequirementNo
		m.RecipientEmail = binding.CustomerEmail
	}
	m.ReplyToMessageID = in.ReplyToMessageID
	if in.ReplyToMessageID != "" {
		ref, err := getMessage(ctx, in.ReplyToMessageID)
		if err != nil {
			return err
		}
		if ref.PublishState != "published" || ref.ProjectID != m.ProjectID || ref.ExternalRequirementID != m.ExternalRequirementID {
			return portalInvalid("回复目标与项目或外部需求不一致")
		}
	}
	return nil
}
func CreateProjectMessageDraft(ctx context.Context, doer *user_model.User, in ProjectMessageInput) (*odm_model.ProjectMessage, error) {
	task, err := taskForMessage(ctx, doer, in.TaskID)
	if err != nil {
		return nil, err
	}
	if !PortalUUID(in.MessageID) {
		return nil, portalInvalid("草稿标识无效")
	}
	if existing, err := getMessage(ctx, in.MessageID); err == nil {
		if existing.CreatedBy == doer.ID && existing.SourceTaskID == task.ID && existing.Direction == "outbound" {
			return existing, nil
		}
		return nil, portalConflict()
	}
	m := &odm_model.ProjectMessage{MessageID: in.MessageID, MessageNo: "MSG-" + strings.ReplaceAll(in.MessageID, "-", ""), ProjectID: task.ProjectID, SourceTaskID: task.ID, SourceTaskCodeSnapshot: task.TaskCode, SourceTaskTitleSnapshot: task.TaskTitle, Direction: "outbound", PublishState: "draft", SyncState: "draft", CreatedBy: doer.ID, Revision: 1}
	err = db.WithTx(ctx, func(ctx context.Context) error {
		if err := fillMessageDraft(ctx, m, in); err != nil {
			return err
		}
		if err := db.Insert(ctx, m); err != nil {
			return err
		}
		return messageAudit(ctx, m, doer.ID, "draft.created", "")
	})
	if err != nil {
		if old, e := getMessage(ctx, in.MessageID); e == nil && old.CreatedBy == doer.ID && old.SourceTaskID == task.ID {
			return old, nil
		}
	}
	return m, err
}
func SaveProjectMessageDraft(ctx context.Context, doer *user_model.User, in ProjectMessageInput) error {
	return db.WithTx(ctx, func(ctx context.Context) error {
		m, err := GetProjectMessage(ctx, doer, in.MessageID)
		if err != nil {
			return err
		}
		if m.Direction != "outbound" || m.PublishState != "draft" {
			return portalConflict()
		}
		if _, err = taskForMessage(ctx, doer, m.SourceTaskID); err != nil {
			return err
		}
		if err = fillMessageDraft(ctx, m, in); err != nil {
			return err
		}
		m.Revision = in.Revision + 1
		n, err := db.GetEngine(ctx).Where("id = ? AND revision = ? AND publish_state = ?", m.ID, in.Revision, "draft").Cols("external_requirement_id", "external_requirement_no", "recipient_email", "subject", "body", "body_format", "category_code", "category_name_snapshot", "requires_ack_snapshot", "reply_to_message_id", "revision").Update(m)
		if err != nil {
			return err
		}
		if n != 1 {
			return portalConflict()
		}
		return messageAudit(ctx, m, doer.ID, "draft.updated", "")
	})
}
func MessageAttachments(ctx context.Context, id string) ([]*odm_model.ProjectMessageAttachment, error) {
	items := make([]*odm_model.ProjectMessageAttachment, 0)
	err := db.GetEngine(ctx).Where("message_id = ? AND selected = ?", id, true).Asc("id").Find(&items)
	return items, err
}
func WireProjectMessage(ctx context.Context, m *odm_model.ProjectMessage) (*api.PortalMessage, error) {
	atts, err := MessageAttachments(ctx, m.MessageID)
	if err != nil {
		return nil, err
	}
	wire := &api.PortalMessage{MessageID: m.MessageID, RequirementID: m.ExternalRequirementID, RequirementNo: m.ExternalRequirementNo, CategoryCode: m.CategoryCode, CategoryName: m.CategoryNameSnapshot, RequiresAck: m.RequiresAckSnapshot, Subject: m.Subject, Body: m.Body, BodyFormat: m.BodyFormat, SenderEmail: m.SenderEmail, RecipientEmail: m.RecipientEmail, SentAt: m.SentAt, ReplyToMessageID: m.ReplyToMessageID, Attachments: make([]api.PortalAttachment, 0)}
	for _, a := range atts {
		wire.Attachments = append(wire.Attachments, api.PortalAttachment{AttachmentID: a.AttachmentID, Filename: a.Filename, MimeType: a.MimeType, Size: a.ByteSize, SHA256: a.SHA256})
	}
	return wire, nil
}
func PublishProjectMessage(ctx context.Context, doer *user_model.User, id string, revision int64) error {
	if !setting.ODMPortal.Enabled {
		return portalInvalid("客户门户协同尚未启用，请先配置集成连接")
	}
	sender, err := PortalEmail(setting.ODMPortal.SenderEmail)
	if err != nil {
		return err
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		m, err := GetProjectMessage(ctx, doer, id)
		if err != nil {
			return err
		}
		if m.Direction != "outbound" {
			return portalInvalid("客户来信不能作为内部消息发布")
		}
		if m.PublishState == "published" {
			return nil
		}
		task, err := taskForMessage(ctx, doer, m.SourceTaskID)
		if err != nil {
			return err
		}
		if task.ProjectID != m.ProjectID {
			return portalInvalid("任务归属已改变")
		}
		binding, err := getMapping(ctx, m.ExternalRequirementID)
		if err != nil {
			return portalInvalid("发送前必须关联 Website 外部需求")
		}
		if binding.ProjectID != m.ProjectID || binding.CustomerEmail != m.RecipientEmail {
			return portalInvalid("外部需求与收件人授权关系不一致")
		}
		category, err := enabledMessageCategory(ctx, m.CategoryCode)
		if err != nil {
			return err
		}
		n, err := db.GetEngine(ctx).Where("id = ? AND publish_state = ? AND revision = ?", m.ID, "draft", revision).Cols("publish_state", "revision").Update(&odm_model.ProjectMessage{PublishState: "publishing", Revision: revision + 1})
		if err != nil {
			return err
		}
		if n != 1 {
			return portalConflict()
		}
		atts, err := MessageAttachments(ctx, id)
		if err != nil {
			return err
		}
		var total int64
		if len(atts) > 0 {
			if err = requirePortalAttachmentStorage(); err != nil {
				return err
			}
		}
		for _, a := range atts {
			if a.State != "ready" || a.SourceSystem != "plm" {
				return portalInvalid("附件尚未完整上传")
			}
			total += a.ByteSize
		}
		if len(atts) > setting.ODMPortal.MaxFiles || total > setting.ODMPortal.MaxTotalSize {
			return portalInvalid("附件数量或总大小超限")
		}
		// The user must see the same category/ack semantics in the saved preview.
		if category.Name != m.CategoryNameSnapshot || category.RequiresAck != m.RequiresAckSnapshot {
			return portalInvalid("类别配置已改变，请重新保存并预览消息")
		}
		m.SenderEmail = sender
		m.PublishState = "published"
		m.SyncState = "pending"
		m.SentAt = time.Now().UTC()
		m.PublishedBy = doer.ID
		m.Revision = revision + 1
		m.AckState = "not_required"
		if m.RequiresAckSnapshot {
			m.AckState = "pending"
		}
		wire, err := WireProjectMessage(ctx, m)
		if err != nil {
			return err
		}
		m.PayloadHash = portalHash(wire)
		event := api.PortalEvent{SchemaVersion: "1.1", EventID: uuid.NewString(), EventType: "message.created", OccurredAt: m.SentAt, Message: wire}
		data, err := json.Marshal(event)
		if err != nil {
			return err
		}
		if _, err = db.GetEngine(ctx).ID(m.ID).Cols("sender_email", "publish_state", "sync_state", "sent_at", "published_by", "revision", "payload_hash", "ack_state").Update(m); err != nil {
			return err
		}
		if err = db.Insert(ctx, &odm_model.ProjectMessageExchange{EventID: event.EventID, MessageID: id, EventType: event.EventType, SourceSystem: "plm", TargetSystem: "website", Direction: "outbound", Payload: string(data), PayloadHash: portalHash(event), State: "pending", NextRetryAt: time.Now().Unix()}); err != nil {
			return err
		}
		if _, err = db.GetEngine(ctx).Where("message_id = ?", id).Cols("expires_at").Update(&odm_model.ProjectMessageAttachment{ExpiresAt: 0}); err != nil {
			return err
		}
		return messageAudit(ctx, m, doer.ID, "message.published", event.EventID)
	})
}
func LinkMessageTask(ctx context.Context, doer *user_model.User, id string, taskID int64) error {
	return db.WithTx(ctx, func(ctx context.Context) error {
		m, err := GetProjectMessage(ctx, doer, id)
		if err != nil {
			return err
		}
		if m.Direction != "inbound" {
			return portalInvalid("外发来源任务不可修改")
		}
		t, err := GetProjectTaskByID(ctx, taskID)
		if err != nil {
			return err
		}
		if t.ProjectID != m.ProjectID {
			return portalInvalid("任务不属于消息项目")
		}
		n, err := db.GetEngine(ctx).Where("id = ? AND source_task_id = ?", m.ID, 0).Cols("source_task_id", "source_task_code_snapshot", "source_task_title_snapshot").Update(&odm_model.ProjectMessage{SourceTaskID: t.ID, SourceTaskCodeSnapshot: t.TaskCode, SourceTaskTitleSnapshot: t.TaskTitle})
		if err != nil {
			return err
		}
		if n != 1 {
			if m.SourceTaskID == t.ID {
				return nil
			}
			return portalConflict()
		}
		if err = messageAudit(ctx, m, doer.ID, "message.task_linked", t.TaskCode); err != nil {
			return err
		}
		queue := []string{m.MessageID}
		for len(queue) > 0 {
			parent := queue[0]
			queue = queue[1:]
			children := make([]*odm_model.ProjectMessage, 0)
			if err = db.GetEngine(ctx).Where("reply_to_message_id = ? AND project_id = ? AND external_requirement_id = ? AND source_task_id = ? AND direction = ?", parent, m.ProjectID, m.ExternalRequirementID, 0, "inbound").Find(&children); err != nil {
				return err
			}
			for _, child := range children {
				n, err := db.GetEngine(ctx).Where("id = ? AND source_task_id = ?", child.ID, 0).Cols("source_task_id", "source_task_code_snapshot", "source_task_title_snapshot").Update(&odm_model.ProjectMessage{SourceTaskID: t.ID, SourceTaskCodeSnapshot: t.TaskCode, SourceTaskTitleSnapshot: t.TaskTitle})
				if err != nil {
					return err
				}
				if n == 1 {
					queue = append(queue, child.MessageID)
					if err = messageAudit(ctx, child, doer.ID, "message.task_inherited", t.TaskCode); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
}
func RetryProjectMessage(ctx context.Context, doer *user_model.User, id string) error {
	m, err := GetProjectMessage(ctx, doer, id)
	if err != nil {
		return err
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		// Active leases cannot be reset: a late worker must never overwrite a retry.
		_, err := db.GetEngine(ctx).Where("message_id = ? AND state IN (?, ?, ?) AND lease_until < ?", id, "failed", "retry_wait", "pending_mapping", time.Now().Unix()).Cols("state", "attempts", "next_retry_at", "last_error").Update(&odm_model.ProjectMessageExchange{State: "pending", Attempts: 0, NextRetryAt: time.Now().Unix()})
		if err != nil {
			return err
		}
		return messageAudit(ctx, m, doer.ID, "exchange.retry_requested", "")
	})
}
func PortalMessageExchanges(ctx context.Context, id string) ([]*odm_model.ProjectMessageExchange, error) {
	rows := make([]*odm_model.ProjectMessageExchange, 0)
	err := db.GetEngine(ctx).Where("message_id = ?", id).Desc("id").Find(&rows)
	return rows, err
}
func PortalMessageAcks(ctx context.Context, id string) ([]*odm_model.ProjectMessageAck, error) {
	rows := make([]*odm_model.ProjectMessageAck, 0)
	err := db.GetEngine(ctx).Where("message_id = ?", id).Asc("occurred_at", "ack_id").Find(&rows)
	return rows, err
}
func PortalMessageAudits(ctx context.Context, id string) ([]*odm_model.ProjectMessageAudit, error) {
	rows := make([]*odm_model.ProjectMessageAudit, 0)
	err := db.GetEngine(ctx).Where("message_id = ?", id).Desc("id").Find(&rows)
	return rows, err
}
func MessageThread(ctx context.Context, doer *user_model.User, m *odm_model.ProjectMessage, page int) ([]*odm_model.ProjectMessage, error) {
	if m.ProjectID == 0 {
		return []*odm_model.ProjectMessage{m}, nil
	}
	if err := requireMessageProject(ctx, doer, m.ProjectID); err != nil {
		return nil, err
	}
	rows := make([]*odm_model.ProjectMessage, 0)
	err := db.GetEngine(ctx).Where("project_id = ? AND external_requirement_id = ? AND publish_state = ?", m.ProjectID, m.ExternalRequirementID, "published").Desc("sent_at", "id").Limit(20, (max(page, 1)-1)*20).Find(&rows)
	return rows, err
}
