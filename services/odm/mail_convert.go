// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"crypto/sha256"
	"time"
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

func requirementForMail(ctx context.Context,messageID int64)(*odm_model.ProjectRequirement,error){
	item:=new(odm_model.ProjectRequirement)
	found,err:=db.GetEngine(ctx).Where("source_mail_message_id = ?",messageID).Asc("id").Get(item)
	if err!=nil || !found{return nil,err}
	return item,nil
}

func CreateRequirementFromMail(ctx context.Context, doer *user_model.User, messageID int64, input RequirementInput) (*odm_model.ProjectRequirement, error) {
	item,_,err:=createRequirementFromMailOnce(ctx,doer,messageID,input,nil)
	return item,err
}

// The mail ID is the idempotency key shared by manual conversion and the worker.
// The source row, approval and receipt commit together.
func createRequirementFromMailOnce(ctx context.Context,doer *user_model.User,messageID int64,input RequirementInput,run *mail_model.RequirementRun)(*odm_model.ProjectRequirement,bool,error){
	if doer==nil || doer.ID<=0{return nil,false,fmt.Errorf("请先登录")}
	message,err:=mail_service.Message(ctx,doer.ID,messageID)
	if err!=nil{return nil,false,fmt.Errorf("邮件不存在或无权查看")}
	reuse:=func(row *odm_model.ProjectRequirement)(*odm_model.ProjectRequirement,bool,error){
		if EnsureCanReadRequirement(ctx,doer,row)!=nil {return nil,false,fmt.Errorf("这封邮件已有工作事项，请由原处理人查看")}
		return row,true,nil
	}
	if prior,err:=requirementForMail(ctx,messageID);err!=nil{return nil,false,err
	} else if prior!=nil{return reuse(prior)}
	input.SourceType=odm_model.RequirementSourceMail
	input.SourceMailMessageID=message.ID
	if strings.TrimSpace(input.SourceNote)=="" {input.SourceNote="由邮件转工作事项生成，原始邮件已保留。"}
	if strings.TrimSpace(input.Title)=="" {input.Title=MailSubjectOrDefault(message)}
	if strings.TrimSpace(input.Description)=="" {input.Description=MailBodyForRequirement(message)}
	if input.DescriptionFormat=="" {input.DescriptionFormat="plain"}
	input.CreatedBy=doer.ID
	receiptKey:=fmt.Sprintf("%x",sha256.Sum256([]byte(fmt.Sprintf("mail:requirement:%d",messageID))))
	receipt:=odm_model.MCPRequestReceipt{Key:receiptKey,Digest:receiptKey}
	var item *odm_model.ProjectRequirement
	var added []*odm_model.RequirementAttachment
	reserveFailed:=false
	reused:=false
	err=db.WithTx(ctx,func(tx context.Context)error{
		if _,e:=db.GetEngine(tx).Insert(&receipt);e!=nil {reserveFailed=true;return e}
		prior,e:=requirementForMail(tx,messageID)
		if e!=nil{return e}
		if prior!=nil {
			item,reused=prior,true
		} else {
			item,e=CreateRequirement(tx,input)
			if e!=nil{return e}
			if item==nil || item.ID<=0{return fmt.Errorf("工作事项未返回有效编号")}
			if run==nil {
				added,e=copyMailAttachmentsToRequirement(tx,doer,message.ID,item.ID)
				if e!=nil{return e}
			} else {
				// Commit the successful run log in the same transaction, so a crash
				// after business creation cannot leave a false failure or lose the link.
				n,e:=db.GetEngine(tx).ID(run.ID).Where("status = ?","running").
					Cols("status","stage","reason","customer_id","lead_id","category_id","work_item_id","interaction_id","finished_at").
					Update(&mail_model.RequirementRun{Status:"created",Stage:"create",Reason:"已创建工作事项，并提交原有审批流程。",
						CustomerID:run.CustomerID,LeadID:run.LeadID,CategoryID:run.CategoryID,WorkItemID:item.ID,InteractionID:run.InteractionID,FinishedAt:time.Now()})
				if e!=nil{return e}
				if n!=1{return fmt.Errorf("邮件运行状态已变化")}
				n,e=db.GetEngine(tx).Where("id = ? AND user_id = ? AND process_status = ?",message.ID,doer.ID,mail_model.ProcessPending).
					Cols("process_status","process_updated_at").Update(&mail_model.Message{ProcessStatus:mail_model.ProcessProcessed,ProcessUpdatedAt:time.Now()})
				if e!=nil{return e}
				if n!=1{return fmt.Errorf("邮件已进入手工处理")}
			}
		}
		receipt.ResultID=item.ID
		_,e=db.GetEngine(tx).ID(receiptKey).Cols("result_id").Update(&receipt)
		return e
	})
	if err!=nil{
		cleanupRequirementObjects(added)
		if reserveFailed {
			if prior,e:=requirementForMail(ctx,messageID);e==nil && prior!=nil{return reuse(prior)}
		}
		return nil,false,err
	}
	if reused{return reuse(item)}
	return item,false,nil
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
