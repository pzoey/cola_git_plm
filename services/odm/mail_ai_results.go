// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gitea.dev/models/db"
	mail_model "gitea.dev/models/mail"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	mail_service "gitea.dev/services/mail"

	"github.com/google/uuid"
	"xorm.io/xorm"
)

const mailResultLimit = 20

var errMailAIResult = errors.New("无法保存或读取邮件 AI 结果")

type MailAIResultVersion struct {
	ID        int64     `json:"id,string"`
	CreatedAt time.Time `json:"created_at"`
}

type MailAIResultHistory struct {
	Versions  []MailAIResultVersion `json:"versions"`
	Selected  int64                 `json:"selected_id,string,omitempty"`
	Result    any                   `json:"result,omitempty"`
	Request   string                `json:"request_token,omitempty"`
	Confirmed bool                  `json:"confirmed,omitempty"`
}

// Persist successful validated output and audit status in the same transaction.
// Failures still retain only the existing audit diagnostics and usage.
func finishMailAIRun(ctx context.Context, m *mail_model.Message, leadID int64, run *odm_model.AIInteraction, value any) error {
	if value == nil {
		return odm_model.UpdateAIInteraction(ctx, run)
	}
	payload, err := json.Marshal(value)
	if err != nil || len(payload) > 256*1024 {
		run.Status, run.ErrorMessage = "failed", errMailAIResult.Error()
		_ = odm_model.UpdateAIInteraction(ctx, run)
		return errMailAIResult
	}
	err = db.WithTx(ctx, func(tx context.Context) error {
		if err := odm_model.UpdateAIInteraction(tx, run); err != nil {
			return err
		}
		_, err := db.GetEngine(tx).Insert(&mail_model.AIResult{
			UserID: m.UserID, AccountID: m.AccountID, MessageID: m.ID,
			Kind: run.Scenario, LeadID: leadID, InteractionID: run.ID, ResultJSON: string(payload),
		})
		return err
	})
	if err != nil {
		// Keep token/usage accounting even if the private output write failed.
		run.Status, run.ErrorMessage = "failed", errMailAIResult.Error()
		_ = odm_model.UpdateAIInteraction(ctx, run)
		return errMailAIResult
	}
	return nil
}

func readMailAIResult(ctx context.Context, m *mail_model.Message, kind string, leadID, id int64) (*MailAIResultHistory, *mail_model.AIResult, error) {
	out := &MailAIResultHistory{Versions: make([]MailAIResultVersion, 0)}
	q := func() *xorm.Session {
		return db.GetEngine(ctx).Where("user_id = ? AND account_id = ? AND message_id = ? AND kind = ? AND lead_id = ?", m.UserID, m.AccountID, m.ID, kind, leadID)
	}
	var rows []mail_model.AIResult
	if err := q().Cols("id", "created_at").Desc("id").Limit(mailResultLimit).Find(&rows); err != nil {
		return nil, nil, err
	}
	for _, row := range rows {
		out.Versions = append(out.Versions, MailAIResultVersion{ID: row.ID, CreatedAt: row.CreatedAt})
	}
	if id == 0 {
		if len(rows) == 0 {
			return out, nil, nil
		}
		id = rows[0].ID
	}
	record := new(mail_model.AIResult)
	ok, err := q().And("id = ?", id).Get(record)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, nil, mail_service.ErrNotFound
	}
	out.Selected = id
	return out, record, nil
}

func MailReaderAIHistory(ctx context.Context, doer *user_model.User, messageID, resultID int64, action string) (*MailAIResultHistory, error) {
	if !MailReaderAIEnabled(ctx, doer) {
		return nil, ErrMailReaderAIDisabled
	}
	var kind string
	switch action {
	case "translate":
		kind = "mail_translate"
	case "summarize":
		kind = "mail_summarize"
	case "reply":
		kind = "mail_reply_draft"
	default:
		return nil, ErrMailReaderAIAction
	}
	m, err := mail_service.Message(ctx, doer.ID, messageID)
	if err != nil {
		return nil, err
	}
	if action == "reply" && m.Direction != "in" {
		return nil, mail_service.ErrNotFound
	}
	out, record, err := readMailAIResult(ctx, m, kind, 0, resultID)
	if err != nil || record == nil {
		return out, err
	}
	var result MailReaderAIPreview
	if json.Unmarshal([]byte(record.ResultJSON), &result) != nil {
		return nil, errMailAIResult
	}
	out.Result = result
	return out, nil
}

func MailDemandAIHistory(ctx context.Context, doer *user_model.User, messageID, leadID, resultID int64) (*MailAIResultHistory, error) {
	if !MailDemandAIEnabled(ctx, doer) {
		return nil, ErrMailDemandDisabled
	}
	m, _, err := captureMailTarget(ctx, doer, messageID, leadID)
	if err != nil {
		return nil, err
	}
	out, record, err := readMailAIResult(ctx, m, mailDemandScenario, leadID, resultID)
	if err != nil || record == nil {
		return out, err
	}
	var result MailDemandPreview
	if json.Unmarshal([]byte(record.ResultJSON), &result) != nil {
		return nil, errMailAIResult
	}
	result.Token = ""
	if len(result.Requirements) != 0 {
		run, err := odm_model.GetAIInteraction(ctx, record.InteractionID)
		if err != nil {
			return nil, errMailAIResult
		}
		out.Confirmed = run.Status == "confirmed"
		if run.Status == "draft" && run.BusinessType == "mail" && run.BusinessID == messageID &&
			run.InitiatorID == doer.ID && run.Scenario == mailDemandScenario {
			out.Request = uuid.NewString()
			result.Token = signMailDemandDraft(mailDemandDraft{
				AuditID: run.ID, MessageID: messageID, LeadID: leadID, ActorID: doer.ID, FormToken: out.Request,
				Expires: time.Now().Add(15 * time.Minute).Unix(),
			})
		}
	}
	out.Result = result
	return out, nil
}

func MailLeadAIHistory(ctx context.Context, doer *user_model.User, messageID, resultID int64, query string) (*MailAIResultHistory, error) {
	if !MailReaderAIEnabled(ctx, doer) {
		return nil, ErrMailReaderAIDisabled
	}
	m, err := mail_service.Message(ctx, doer.ID, messageID)
	if err != nil {
		return nil, err
	}
	view, err := GetMailBusinessContext(ctx, doer, m, false, false)
	if err != nil {
		return nil, err
	}
	leads, _, err := listMailLeadCandidates(ctx, doer, m, view, query, 1, MailLeadAICandidateLimit)
	if err != nil {
		return nil, err
	}
	out, record, err := readMailAIResult(ctx, m, "mail_lead_recommend", 0, resultID)
	if err != nil || record == nil {
		return out, err
	}
	var result MailLeadAIPreview
	if json.Unmarshal([]byte(record.ResultJSON), &result) != nil {
		return nil, errMailAIResult
	}
	visible := make(map[int64]*odm_model.Lead, len(leads))
	for _, lead := range leads {
		visible[lead.ID] = lead
	}
	// Check current customer scope and lead visibility again, not only when
	// the version was created. The existing write action rechecks once more.
	allowed := make([]MailLeadAISuggestion, 0, len(result.Suggestions))
	for _, item := range result.Suggestions {
		if lead := visible[item.LeadID]; lead != nil {
			item.LeadCode, item.Name = lead.LeadCode, lead.Name
			allowed = append(allowed, item)
		}
	}
	result.Suggestions = allowed
	out.Result = result
	return out, nil
}
