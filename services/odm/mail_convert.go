// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"net/mail"
	"strings"

	"gitea.dev/models/db"
	mail_model "gitea.dev/models/mail"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/storage"
	mail_service "gitea.dev/services/mail"

	"github.com/google/uuid"
)

func ExtractMailAddresses(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	seen := map[string]bool{}
	add := func(items []string) {
		for _, item := range items {
			email := strings.ToLower(strings.TrimSpace(item))
			if email != "" && strings.Contains(email, "@") && !seen[email] {
				seen[email] = true
			}
		}
	}
	if list, err := mail.ParseAddressList(raw); err == nil {
		for _, addr := range list {
			if addr != nil {
				add([]string{addr.Address})
			}
		}
	} else if addr, err := mail.ParseAddress(raw); err == nil && addr != nil {
		add([]string{addr.Address})
	}
	if len(seen) == 0 {
		add([]string{raw})
	}
	out := make([]string, 0, len(seen))
	for email := range seen {
		out = append(out, email)
	}
	return out
}

func FindCustomersForMail(ctx context.Context, message *mail_model.Message) ([]*odm_model.Customer, error) {
	if message == nil {
		return nil, fmt.Errorf("邮件不存在")
	}
	emails := ExtractMailAddresses(message.FromAddress)
	matched := make([]*odm_model.Customer, 0)
	seen := map[int64]bool{}
	for _, email := range emails {
		items, err := odm_model.FindCustomersByContactEmail(ctx, email)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if !seen[item.ID] {
				seen[item.ID] = true
				matched = append(matched, item)
			}
		}
	}
	return matched, nil
}

func MailBodyForRequirement(message *mail_model.Message) string {
	if message == nil {
		return ""
	}
	if body := strings.TrimSpace(message.TextBody); body != "" {
		return body
	}
	if strings.TrimSpace(message.HTMLBody) != "" {
		return "该邮件仅有 HTML 正文，请在原始邮件中查看完整内容。"
	}
	return ""
}

func MailSubjectOrDefault(message *mail_model.Message) string {
	if message == nil {
		return "邮件工作事项"
	}
	if subject := strings.TrimSpace(message.Subject); subject != "" {
		return subject
	}
	return "（无主题）邮件工作事项"
}

func CreateRequirementFromMail(ctx context.Context, doer *user_model.User, messageID int64, input RequirementInput) (*odm_model.ProjectRequirement, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, fmt.Errorf("请先登录")
	}
	message, err := mail_service.Message(ctx, doer.ID, messageID)
	if err != nil {
		return nil, fmt.Errorf("邮件不存在或无权查看")
	}
	input.SourceType = odm_model.RequirementSourceMail
	input.SourceMailMessageID = message.ID
	if strings.TrimSpace(input.SourceNote) == "" {
		input.SourceNote = "由邮件转工作事项生成，原始邮件已保留。"
	}
	if strings.TrimSpace(input.Title) == "" {
		input.Title = MailSubjectOrDefault(message)
	}
	if strings.TrimSpace(input.Description) == "" {
		input.Description = MailBodyForRequirement(message)
		if input.DescriptionFormat == "" {
			input.DescriptionFormat = "plain"
		}
	}
	var item *odm_model.ProjectRequirement
	var added []*odm_model.RequirementAttachment
	err = db.WithTx(ctx, func(tx context.Context) error {
		input.CreatedBy = doer.ID
		created, err := CreateRequirement(tx, input)
		if err != nil {
			return err
		}
		item = created
		copied, err := copyMailAttachmentsToRequirement(tx, doer, message.ID, created.ID)
		if err != nil {
			return err
		}
		added = copied
		return nil
	})
	if err != nil {
		cleanupRequirementObjects(added)
		return nil, err
	}
	return item, nil
}

func AddRequirementFollowupFromMail(ctx context.Context, doer *user_model.User, messageID, requirementID, followupTypeID int64, contactedAt, contactPerson, content, nextStep, statusAfter string) error {
	if doer == nil || doer.ID <= 0 {
		return fmt.Errorf("请先登录")
	}
	message, err := mail_service.Message(ctx, doer.ID, messageID)
	if err != nil {
		return fmt.Errorf("邮件不存在或无权查看")
	}
	if strings.TrimSpace(content) == "" {
		content = MailBodyForRequirement(message)
	}
	if strings.TrimSpace(content) == "" {
		content = MailSubjectOrDefault(message)
	}
	return addRequirementFollowup(ctx, requirementID, doer.ID, followupTypeID, contactedAt, contactPerson, content, nextStep, statusAfter, message.ID)
}

func copyMailAttachmentsToRequirement(ctx context.Context, doer *user_model.User, messageID, requirementID int64) ([]*odm_model.RequirementAttachment, error) {
	attachments, err := mail_service.Attachments(ctx, doer.ID, messageID)
	if err != nil {
		return nil, err
	}
	if len(attachments) == 0 {
		return nil, nil
	}
	if storage.Attachments == nil {
		return nil, fmt.Errorf("附件存储尚未初始化，无法复制邮件附件")
	}
	added := make([]*odm_model.RequirementAttachment, 0, len(attachments))
	for _, item := range attachments {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = "mail-attachment"
		}
		attachment := &odm_model.RequirementAttachment{
			RequirementID: requirementID,
			UUID:          uuid.NewString(),
			Name:          name,
			UploaderID:    doer.ID,
		}
		if err := copyStoredAttachment(item.UUID, item.Size, attachment); err != nil {
			return added, err
		}
		if _, err := db.GetEngine(ctx).Insert(attachment); err != nil {
			return added, fmt.Errorf("保存工作事项附件失败：%w", err)
		}
		added = append(added, attachment)
	}
	return added, nil
}

func copyStoredAttachment(sourceUUID string, sourceSize int64, attachment *odm_model.RequirementAttachment) error {
	src, err := storage.Attachments.Open(mail_service.ObjectPath(sourceUUID))
	if err != nil {
		return fmt.Errorf("读取邮件附件失败：%w", err)
	}
	defer src.Close()
	size, err := storage.Attachments.Save(attachment.RelativePath(), src, sourceSize)
	if err != nil {
		return fmt.Errorf("复制邮件附件失败：%w", err)
	}
	attachment.Size = size
	return nil
}
