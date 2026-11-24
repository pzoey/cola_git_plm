// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v1

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strings"

	"gitea.dev/models/db"
	mail_model "gitea.dev/models/mail"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/optional"
	"gitea.dev/modules/web"
	webctx "gitea.dev/services/context"
	mail_service "gitea.dev/services/mail"
	odm_service "gitea.dev/services/odm"
)

func colaPage(ctx *webctx.APIContext) int {
	return min(max(ctx.FormInt("page"), 1), 100000)
}

func colaMailError(ctx *webctx.APIContext, err error) {
	switch {
	case errors.Is(err, mail_service.ErrNotFound):
		ctx.APIErrorNotFound()
	case errors.Is(err, mail_service.ErrInvalidProcessStatus), errors.Is(err, mail_service.ErrProcessStatusTransition):
		ctx.APIError(http.StatusBadRequest, err.Error())
	case errors.Is(err, mail_service.ErrProcessStatusConflict):
		ctx.APIError(http.StatusConflict, err.Error())
	default:
		ctx.APIErrorInternal(err)
	}
}

func colaPendingMail(ctx *webctx.APIContext) {
	accountID := ctx.FormInt64("account_id")
	if accountID > 0 {
		if _, err := mail_service.Account(ctx, ctx.Doer.ID, accountID); err != nil {
			colaMailError(ctx, err)
			return
		}
	}
	page := colaPage(ctx)
	rows, total, err := mail_service.Messages(ctx, ctx.Doer.ID, mail_service.ListOptions{
		AccountID: accountID, Direction: "in", ProcessStatus: mail_model.ProcessPending, Page: page,
	})
	if err != nil {
		colaMailError(ctx, err)
		return
	}
	items := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		items = append(items, map[string]any{
			"id": row.ID, "account_id": row.AccountID, "subject": row.Subject,
			"from_address": row.FromAddress, "summary": row.Summary,
			"received_at": row.ReceivedAt, "has_attachments": row.HasAttachments,
		})
	}
	ctx.JSON(http.StatusOK, map[string]any{"items": items, "total": total, "page": page})
}

func colaMailDetail(ctx *webctx.APIContext) {
	m, err := mail_service.Message(ctx, ctx.Doer.ID, ctx.PathParamInt64("id"))
	if err != nil {
		colaMailError(ctx, err)
		return
	}
	senderEmail := ""
	if sender, err := mail.ParseAddress(m.FromAddress); err == nil {
		senderEmail = sender.Address
	}
	ctx.JSON(http.StatusOK, map[string]any{
		"id": m.ID, "account_id": m.AccountID, "subject": m.Subject, "direction": m.Direction,
		"from_address": m.FromAddress, "sender_email": senderEmail, "to_addresses": m.ToAddresses, "cc_addresses": m.CcAddresses,
		"text_body": m.TextBody, "received_at": m.ReceivedAt,
		"process_status": m.ProcessStatus, "has_attachments": m.HasAttachments,
	})
}

func colaMailAttachments(ctx *webctx.APIContext) {
	rows, err := mail_service.Attachments(ctx, ctx.Doer.ID, ctx.PathParamInt64("id"))
	if err != nil {
		colaMailError(ctx, err)
		return
	}
	items := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		items = append(items, map[string]any{
			"id": row.ID, "name": row.Name, "mime_type": row.MIMEType,
			"size": row.Size, "is_inline": row.IsInline,
		})
	}
	ctx.JSON(http.StatusOK, items)
}

type colaMailStatusInput struct {
	ProcessStatus string `json:"process_status"`
}

func colaMailStatus(ctx *webctx.APIContext) {
	input := web.GetForm[*colaMailStatusInput](ctx)
	id := ctx.PathParamInt64("id")
	if err := mail_service.ChangeProcessStatus(ctx, ctx.Doer.ID, id, input.ProcessStatus); err != nil {
		colaMailError(ctx, err)
		return
	}
	ctx.JSON(http.StatusOK, map[string]any{"id": id, "process_status": input.ProcessStatus})
}

func colaCustomerProjects(ctx *webctx.APIContext) {
	customer, err := odm_service.GetCustomer(ctx, ctx.PathParamInt64("id"))
	if err != nil {
		ctx.APIErrorNotFound()
		return
	}
	rows, err := odm_service.ListCustomerProjects(ctx, customer)
	if err != nil {
		ctx.APIErrorInternal(err)
		return
	}
	items := make([]map[string]any, 0)
	for _, project := range rows {
		allowed, err := odm_service.CanReadProject(ctx, ctx.Doer, project.ID)
		if err != nil {
			ctx.APIErrorInternal(err)
			return
		}
		if allowed {
			items = append(items, map[string]any{
				"id": project.ID, "code": project.ProjectCode, "name": project.ProjectName,
				"status": project.ProjectStatus, "stage": project.ProjectStage,
			})
		}
	}
	ctx.JSON(http.StatusOK, items)
}

func colaRequirementSummary(row *odm_model.ProjectRequirement) map[string]any {
	return map[string]any{
		"id": row.ID, "code": row.RequirementCode, "title": row.Title,
		"customer_id": row.CustomerID, "project_id": row.ProjectID, "owner_id": row.OwnerID,
		"requirement_type": row.RequirementType, "status": row.Status,
	}
}

func colaCustomerRequirements(ctx *webctx.APIContext) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.APIErrorNotFound()
		return
	}
	page := colaPage(ctx)
	rows, total, err := odm_model.ListProjectRequirements(ctx, odm_model.RequirementListOptions{
		CustomerID: id, UserID: ctx.Doer.ID, Page: page, PageSize: 20,
	})
	if err != nil {
		ctx.APIErrorInternal(err)
		return
	}
	items := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		items = append(items, colaRequirementSummary(row))
	}
	ctx.JSON(http.StatusOK, map[string]any{"items": items, "total": total, "page": page})
}

func colaReadableRequirement(ctx *webctx.APIContext) *odm_model.ProjectRequirement {
	row, err := odm_model.GetProjectRequirementByID(ctx, ctx.PathParamInt64("id"))
	if err != nil || odm_service.EnsureCanReadRequirement(ctx, ctx.Doer, row) != nil {
		ctx.APIErrorNotFound()
		return nil
	}
	return row
}

func colaRequirementDetail(ctx *webctx.APIContext) {
	row := colaReadableRequirement(ctx)
	if row == nil {
		return
	}
	followups, err := odm_model.ListRequirementFollowups(ctx, row.ID)
	if err != nil {
		ctx.APIErrorInternal(err)
		return
	}
	detail := colaRequirementSummary(row)
	detail["description"] = row.Description
	detail["description_format"] = row.DescriptionFormat
	if row.DescriptionFormat == odm_service.RequirementDescriptionHTML {
		detail["description"] = odm_service.RequirementDescriptionForDisplay(row.Description, row.DescriptionFormat)
	}
	detail["expected_result"] = row.ExpectedResult
	detail["acceptance_criteria"] = row.AcceptanceCriteria
	detail["followups"] = followups
	ctx.JSON(http.StatusOK, detail)
}

func colaBusinessPeople(ctx *webctx.APIContext) {
	page := colaPage(ctx)
	rows, total, err := user_model.SearchUsers(ctx, user_model.SearchUserOptions{
		ListOptions: db.ListOptions{Page: page, PageSize: 20},
		Types:       []user_model.UserType{user_model.UserTypeIndividual}, Actor: ctx.Doer,
		IsActive: optional.Some(true), IsProhibitLogin: optional.Some(false),
	})
	if err != nil {
		ctx.APIErrorInternal(err)
		return
	}
	items := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		items = append(items, map[string]any{"id": row.ID, "username": row.Name, "full_name": row.FullName})
	}
	ctx.JSON(http.StatusOK, map[string]any{"items": items, "total": total, "page": page})
}

func colaWrite(ctx *webctx.APIContext, operation, key string, input any, write func(context.Context) (int64, error)) {
	if strings.TrimSpace(key) == "" || len(key) > 128 {
		ctx.APIError(http.StatusBadRequest, "idempotency_key 必填，最多 128 字节")
		return
	}
	data, err := json.Marshal(input)
	if err != nil {
		ctx.APIErrorInternal(err)
		return
	}
	receiptKey := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d:%s:%s", ctx.Doer.ID, operation, key))))
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	receipt := odm_model.MCPRequestReceipt{Key: receiptKey, Digest: digest}
	var reserveFailed bool
	var businessErr error
	err = db.WithTx(ctx, func(tx context.Context) error {
		if _, err := db.GetEngine(tx).Insert(&receipt); err != nil {
			reserveFailed = true
			return err
		}
		receipt.ResultID, businessErr = write(tx)
		if businessErr != nil {
			return businessErr
		}
		_, err := db.GetEngine(tx).ID(receiptKey).Cols("result_id").Update(&receipt)
		return err
	})
	if err == nil {
		ctx.JSON(http.StatusCreated, map[string]any{"id": receipt.ResultID})
		return
	}
	if reserveFailed {
		prior := new(odm_model.MCPRequestReceipt)
		found, readErr := db.GetEngine(ctx).ID(receiptKey).Get(prior)
		if readErr != nil {
			ctx.APIErrorInternal(readErr)
			return
		}
		if found {
			if prior.Digest != digest {
				ctx.APIError(http.StatusConflict, "幂等键已用于其他请求内容")
				return
			}
			ctx.JSON(http.StatusOK, map[string]any{"id": prior.ResultID})
			return
		}
	}
	if businessErr != nil {
		ctx.APIError(http.StatusUnprocessableEntity, "业务校验或保存失败，请检查输入和当前状态")
		return
	}
	ctx.APIErrorInternal(err)
}

type colaRequirementInput struct {
	IdempotencyKey     string `json:"idempotency_key"`
	CustomerID         int64  `json:"customer_id"`
	ProjectID          int64  `json:"project_id"`
	OwnerName          string `json:"owner_name"`
	Title              string `json:"title"`
	Description        string `json:"description"`
	ExpectedResult     string `json:"expected_result"`
	AcceptanceCriteria string `json:"acceptance_criteria"`
	RequirementType    string `json:"requirement_type"`
}

func colaCreateRequirement(ctx *webctx.APIContext) {
	input := web.GetForm[*colaRequirementInput](ctx)
	if input.ProjectID > 0 {
		allowed, err := odm_service.CanReadProject(ctx, ctx.Doer, input.ProjectID)
		if err != nil {
			ctx.APIErrorInternal(err)
			return
		}
		if !allowed {
			ctx.APIErrorNotFound()
			return
		}
	}
	colaWrite(ctx, "create_requirement", input.IdempotencyKey, input, func(tx context.Context) (int64, error) {
		ownerID, err := odm_service.ResolveBusinessOwner(tx, input.OwnerName, ctx.Doer.ID, 0)
		if err != nil {
			return 0, err
		}
		row, err := odm_service.SaveRequirementContent(tx, ctx.Doer, 0, odm_service.RequirementInput{
			CustomerID: input.CustomerID, ProjectID: input.ProjectID, OwnerID: ownerID,
			Title: input.Title, Description: input.Description, ExpectedResult: input.ExpectedResult,
			AcceptanceCriteria: input.AcceptanceCriteria, RequirementType: input.RequirementType,
		}, nil, nil)
		if err != nil {
			return 0, err
		}
		return row.ID, nil
	})
}

type colaFollowupInput struct {
	IdempotencyKey string `json:"idempotency_key"`
	FollowupTypeID int64  `json:"followup_type_id"`
	Content        string `json:"content"`
	ContactPerson  string `json:"contact_person"`
	NextStep       string `json:"next_step"`
	StatusAfter    string `json:"status_after"`
}

func colaCreateFollowup(ctx *webctx.APIContext) {
	row := colaReadableRequirement(ctx)
	if row == nil {
		return
	}
	input := web.GetForm[*colaFollowupInput](ctx)
	colaWrite(ctx, fmt.Sprintf("followup:%d", row.ID), input.IdempotencyKey, input, func(tx context.Context) (int64, error) {
		err := odm_service.AddRequirementFollowup(tx, row.ID, ctx.Doer.ID, input.FollowupTypeID,
			"", input.ContactPerson, input.Content, input.NextStep, input.StatusAfter)
		return row.ID, err
	})
}
