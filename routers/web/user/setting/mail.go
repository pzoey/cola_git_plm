// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package setting

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	mail_model "gitea.dev/models/mail"
	"gitea.dev/modules/httplib"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/storage"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	"gitea.dev/services/context/upload"
	mail_service "gitea.dev/services/mail"
	odm_service "gitea.dev/services/odm"
	"github.com/google/uuid"
)

const mailBase = "/user/settings/mail"

func mailURL(suffix string) string { return setting.AppSubURL + mailBase + suffix }
func mailData(ctx *context.Context, title string) {
	ctx.Data["PageIsODMMail"] = true
	ctx.Data["Title"] = title
	ctx.Data["PageIsSettingsMail"] = true
	ctx.Data["MailIntervals"] = []int{1, 5, 10, 15, 30, 60}
	ctx.Data["MailUploadMaxFiles"] = min(mail_service.MaxAttachmentCount, setting.Attachment.MaxFiles)
	ctx.Data["MailUploadMaxSize"] = setting.Attachment.MaxSize
	ctx.Resp.Header().Set("Cache-Control", "no-store")
}
func mailFailure(ctx *context.Context, err error) {
	if errors.Is(err, mail_service.ErrNotFound) {
		ctx.NotFound()
		return
	}
	// Database/network errors are not copied into pages or logs with form values.
	ctx.Flash.Error("邮件操作未完成，请检查配置及服务状态后重试")
	ctx.Redirect(mailURL(""))
}
func mailAccountsURL(ctx *context.Context) string {
	dest := mailURL("/accounts")
	if back := mailReturnURL(ctx); back != "" {
		dest = mailURLWithParam(dest, "return_to", back)
	}
	return dest
}

type mailAccountSettingsRow struct {
	*mail_model.Account
	ConfigureURL string
}

func mailRenderAccounts(ctx *context.Context, account *mail_model.Account, status int) {
	mailData(ctx, "邮箱设置")
	returnURL := mailReturnURL(ctx)
	ctx.Data["MailReturnURL"] = returnURL
	backURL := returnURL
	if backURL == "" {
		backURL = mailURL("")
	}
	ctx.Data["MailSettingsBackURL"] = backURL
	ctx.Data["PageIsSettingsMailAccounts"] = true
	accountsURL := mailAccountsURL(ctx)
	ctx.Data["MailAccountsURL"] = accountsURL
	ctx.Data["MailAccountNewURL"] = mailURLWithParam(accountsURL, "configure", "true")
	ctx.Data["MailAccount"] = account
	if account == nil {
		accounts, err := mail_service.Accounts(ctx, ctx.Doer.ID)
		if err != nil {
			ctx.HTTPError(http.StatusInternalServerError, "读取邮箱设置失败")
			return
		}
		rows := make([]mailAccountSettingsRow, 0, len(accounts))
		for _, a := range accounts {
			rows = append(rows, mailAccountSettingsRow{
				Account:      a,
				ConfigureURL: mailURLWithParam(accountsURL, "id", strconv.FormatInt(a.ID, 10)),
			})
		}
		ctx.Data["MailAccountSettingsRows"] = rows
	}
	page := templates.TplName("user/settings/mail_accounts")
	if ctx.Req.Header.Get(mailWorkspaceHeader) == "1" {
		ctx.Data["MailSettingsPartial"] = true
		page = "user/settings/mail_accounts_panel"
	}
	ctx.Resp.Header().Set("Cache-Control", "private, no-store")
	ctx.Resp.Header().Add("Vary", mailWorkspaceHeader)
	ctx.HTML(status, page)
}

func MailAccounts(ctx *context.Context) {
	var a *mail_model.Account
	if id := ctx.FormInt64("id"); id > 0 {
		var err error
		a, err = mail_service.Account(ctx, ctx.Doer.ID, id)
		if err != nil {
			ctx.NotFound()
			return
		}
	} else if ctx.FormBool("configure") {
		a = &mail_model.Account{Provider: "custom", IMAPPort: 993, SMTPPort: 465, IMAPSecurity: "tls", SMTPSecurity: "tls", IntervalMinutes: 5}
	}
	ctx.Data["MailOpenProtocol"] = ctx.FormTrim("protocol")
	mailRenderAccounts(ctx, a, http.StatusOK)
}

func mailAccountInput(ctx *context.Context) mail_service.AccountInput {
	return mail_service.AccountInput{Account: mail_model.Account{ID: ctx.FormInt64("id"), Revision: ctx.FormInt64("revision"), Name: ctx.FormTrim("name"), Address: ctx.FormTrim("address"), Provider: ctx.FormTrim("provider"), IMAPHost: ctx.FormTrim("imap_host"), IMAPPort: ctx.FormInt("imap_port"), IMAPSecurity: ctx.FormTrim("imap_security"), IMAPUsername: ctx.FormTrim("imap_username"), IMAPEnabled: ctx.FormBool("imap_enabled"), SMTPHost: ctx.FormTrim("smtp_host"), SMTPPort: ctx.FormInt("smtp_port"), SMTPSecurity: ctx.FormTrim("smtp_security"), SMTPUsername: ctx.FormTrim("smtp_username"), SMTPEnabled: ctx.FormBool("smtp_enabled"), AutoReceive: ctx.FormBool("auto_receive"), IntervalMinutes: ctx.FormInt("interval_minutes")}, IMAPPassword: ctx.FormString("imap_password"), SMTPPassword: ctx.FormString("smtp_password")}
}
func MailAccountSave(ctx *context.Context) {
	in := mailAccountInput(ctx)
	if in.Account.ID > 0 {
		if _, err := mail_service.Account(ctx, ctx.Doer.ID, in.Account.ID); err != nil {
			ctx.NotFound()
			return
		}
	}
	_, err := mail_service.SaveAccount(ctx, ctx.Doer.ID, in)
	if err != nil {
		// Do not echo credentials, service errors or remote server responses.
		ctx.Data["MailError"] = "保存失败，请核对必填项、频率及授权码；若配置已更新或正在收件，请刷新后重试"
		ctx.Data["MailShowProtocolFields"] = true
		mailRenderAccounts(ctx, &in.Account, http.StatusBadRequest)
		return
	}
	const saved = "邮箱设置已保存"
	if ctx.Req.Header.Get(mailWorkspaceHeader) == "1" {
		ctx.Data["MailAccountSaved"] = true
		ctx.Flash.Success(saved, true)
		mailRenderAccounts(ctx, nil, http.StatusOK)
		return
	}
	ctx.Flash.Success(saved)
	ctx.Redirect(mailAccountsURL(ctx))
}

func MailAccountTest(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	a, err := mail_service.Account(ctx, ctx.Doer.ID, id)
	if err != nil {
		ctx.NotFound()
		return
	}
	partial := ctx.Req.Header.Get(mailWorkspaceHeader) == "1"
	protocol := ctx.FormTrim("protocol")
	switch protocol {
	case "imap":
		err = mail_service.TestIMAP(ctx, ctx.Doer.ID, id)
	case "smtp":
		err = mail_service.TestSMTP(ctx, ctx.Doer.ID, id)
	default:
		ctx.HTTPError(http.StatusBadRequest, "测试协议无效")
		return
	}
	if err != nil {
		ctx.Flash.Error("连接测试失败，请检查服务器、加密方式、授权码及网络", partial)
	} else {
		ctx.Flash.Success("连接及认证测试成功", partial)
	}
	if partial {
		ctx.Data["MailOpenProtocol"] = protocol
		mailRenderAccounts(ctx, a, http.StatusOK)
		return
	}
	dest := mailURLWithParam(mailAccountsURL(ctx), "id", strconv.FormatInt(id, 10))
	ctx.Redirect(mailURLWithParam(dest, "protocol", protocol))
}

func MailReceive(ctx *context.Context) {
	id := ctx.FormInt64("account_id")
	if _, err := mail_service.Account(ctx, ctx.Doer.ID, id); err != nil {
		ctx.NotFound()
		return
	}
	n, err := mail_service.Receive(ctx, ctx.Doer.ID, id)
	if err != nil {
		if errors.Is(err, mail_service.ErrBusy) {
			ctx.Flash.Error("该邮箱正在收件，请稍后刷新")
		} else {
			ctx.Flash.Error("收件未全部完成，请到邮箱设置查看结果；已保存邮件不会重复收取")
		}
	} else {
		ctx.Flash.Success(fmt.Sprintf("收件完成，新增 %d 封邮件", n))
	}
	dest := mailReturnURL(ctx)
	if dest == "" {
		dest = mailURL("?account_id=" + strconv.FormatInt(id, 10))
	}
	ctx.Redirect(dest)
}
func MailHTML(ctx *context.Context) {
	owner, readOnly, ok := mailboxOwner(ctx)
	if !ok {
		return
	}
	id := ctx.PathParamInt64("id")
	m, err := mail_service.Message(ctx, owner, id)
	if err != nil {
		ctx.NotFound()
		return
	}
	attachments, err := mail_service.Attachments(ctx, owner, id)
	if err != nil {
		ctx.HTTPError(http.StatusInternalServerError, "读取正文失败")
		return
	}
	ctx.Resp.Header().Set("Content-Type", "text/html; charset=utf-8")
	ctx.Resp.Header().Set("Cache-Control", "no-store")
	ctx.Resp.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; base-uri 'none'; form-action 'none'; sandbox")
	ctx.Resp.Header().Set("X-Content-Type-Options", "nosniff")
	ctx.Resp.Header().Set("Referrer-Policy", "no-referrer")
	_, _ = fmt.Fprint(ctx.Resp, "<!doctype html><html><head><meta charset=\"utf-8\"></head><body>", mailSafeHTML(m.HTMLBody, id, attachments, owner, readOnly), "</body></html>")
}
func MailDownload(ctx *context.Context) {
	owner, _, ok := mailboxOwner(ctx)
	if !ok {
		return
	}
	a, err := mail_service.Attachment(ctx, owner, ctx.PathParamInt64("id"), ctx.PathParamInt64("attachment_id"))
	if err != nil {
		ctx.NotFound()
		return
	}
	if storage.Attachments == nil {
		ctx.HTTPError(http.StatusServiceUnavailable, "附件存储不可用")
		return
	}
	r, err := storage.Attachments.Open(mail_service.ObjectPath(a.UUID))
	if err != nil {
		ctx.NotFound()
		return
	}
	defer r.Close()
	opts := context.ServeHeaderOptions{Filename: a.Name, ContentType: "application/octet-stream", ContentDisposition: httplib.ContentDispositionAttachment}
	if ctx.FormBool("inline") && a.IsInline {
		buf := make([]byte, 512)
		n, _ := r.Read(buf)
		_, _ = r.Seek(0, 0)
		typ := http.DetectContentType(buf[:n])
		if typ == "image/png" || typ == "image/jpeg" || typ == "image/gif" || typ == "image/webp" {
			opts.ContentType = typ
			opts.ContentDisposition = httplib.ContentDispositionInline
		}
	}
	ctx.SetServeHeaders(opts)
	ctx.Resp.Header().Set("Cache-Control", "private, no-store")
	ctx.Resp.Header().Set("Referrer-Policy", "no-referrer")
	http.ServeContent(ctx.Resp, ctx.Req, a.Name, time.Time{}, r)
}
func mailRenderCompose(ctx *context.Context, in *mail_service.ComposeInput, status int) {
	accounts, err := mail_service.Accounts(ctx, ctx.Doer.ID)
	if err != nil {
		ctx.HTTPError(http.StatusInternalServerError, "读取邮箱配置失败")
		return
	}
	if in.DraftID > 0 {
		files, err := mail_service.DraftFiles(ctx, ctx.Doer.ID, in.DraftID)
		if errors.Is(err, mail_service.ErrNotFound) {
			ctx.NotFound()
			return
		}
		if err != nil {
			ctx.HTTPError(http.StatusInternalServerError, "读取草稿附件失败")
			return
		}
		ctx.Data["MailDraftFiles"] = files
	}
	if in.ForwardMessageID > 0 {
		ctx.Data["ForwardAttachments"], _ = mail_service.Attachments(ctx, ctx.Doer.ID, in.ForwardMessageID)
	}
	nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation)
	ctx.Data["MailCanDraft"] = nav != nil && nav.HasPerm("odm:mail:draft")
	if in.ReplyMessageID > 0 && nav != nil &&
		nav.HasPerm("odm:mail:ai-reply") && odm_service.MailReaderAIEnabled(ctx, ctx.Doer) {
		source, err := mail_service.Message(ctx, ctx.Doer.ID, in.ReplyMessageID)
		ctx.Data["MailCanAIReply"] = err == nil && source.Direction == "in"
	}
	ctx.Data["MailRichTextEnabled"] = mail_service.RichTextEnabled()
	ctx.Data["MailAccounts"] = accounts
	ctx.Data["MailCompose"] = in
	in.Files = nil // Never pass uploaded file bytes to a template.
	returnURL := mailReturnURL(ctx)
	ctx.Data["MailReturnURL"] = returnURL
	ctx.Data["MailCancelURL"] = mailURL("")
	if returnURL != "" {
		ctx.Data["MailCancelURL"] = returnURL
	}
	page := templates.TplName("user/settings/mail_compose")
	if ctx.Req.Method == http.MethodGet && ctx.Req.Header.Get(mailWorkspaceHeader) == "1" {
		page = "user/settings/mail_compose_panel"
	}
	ctx.Resp.Header().Set("Cache-Control", "private, no-store")
	ctx.Resp.Header().Add("Vary", mailWorkspaceHeader)
	ctx.HTML(status, page)
}

func MailCompose(ctx *context.Context) {
	mailData(ctx, "撰写邮件")
	in := mail_service.ComposeInput{Token: uuid.NewString(), AccountID: ctx.FormInt64("account_id")}
	if draftID := ctx.FormInt64("draft_id"); draftID > 0 {
		draft, err := mail_service.Draft(ctx, ctx.Doer.ID, draftID)
		if err != nil {
			mailFailure(ctx, err)
			return
		}
		if sent, err := mail_service.DraftSendRecord(ctx, draft); err != nil {
			mailFailure(ctx, err)
			return
		} else if sent != nil {
			ctx.Flash.Info("这份草稿已有发件记录，请先核对发送结果")
			ctx.Redirect(mailURL("/messages/" + strconv.FormatInt(sent.ID, 10)))
			return
		}
		in = mail_service.ComposeFromDraft(draft)
	} else if id := ctx.FormInt64("source_id"); id > 0 {
		m, err := mail_service.Message(ctx, ctx.Doer.ID, id)
		if err != nil {
			mailFailure(ctx, err)
			return
		}
		in.AccountID = m.AccountID
		if ctx.FormTrim("mode") == "forward" {
			in.Subject = "转发：" + m.Subject
			in.ForwardMessageID = m.ID
		} else {
			accounts, err := mail_service.Accounts(ctx, ctx.Doer.ID)
			if err != nil {
				mailFailure(ctx, err)
				return
			}
			in.Subject = m.Subject
			if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(in.Subject)), "re:") && !strings.HasPrefix(in.Subject, "回复：") {
				in.Subject = "回复：" + in.Subject
			}
			in.To, in.Cc = mail_service.ReplyRecipients(m, accounts, ctx.FormTrim("mode") == "reply-all")
			in.InReplyTo = m.MessageID
			in.ReplyMessageID = m.ID
		}
		in.Body = "\n\n---- 原邮件 ----\n发件人：" + m.FromAddress + "\n收件人：" + m.ToAddresses + "\n主题：" + m.Subject + "\n\n" + m.TextBody
	}
	mailRenderCompose(ctx, &in, http.StatusOK)
}

func mailComposeInput(ctx *context.Context) (mail_service.ComposeInput, error) {
	in := mail_service.ComposeInput{
		AccountID: ctx.FormInt64("account_id"), Token: ctx.FormTrim("token"),
		To: ctx.FormTrim("to"), Cc: ctx.FormTrim("cc"), Subject: ctx.FormString("subject"),
		Body: ctx.FormString("body"), InReplyTo: ctx.FormTrim("in_reply_to"),
		ForwardMessageID: ctx.FormInt64("forward_message_id"), ReplyMessageID: ctx.FormInt64("reply_message_id"),
		DraftID: ctx.FormInt64("draft_id"), DraftRevision: ctx.FormInt64("draft_revision"), RichText: ctx.FormBool("rich_text"),
	}
	for _, value := range ctx.FormStrings("remove_draft_file") {
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil || id <= 0 || len(in.RemoveDraftFiles) >= mail_service.MaxAttachmentCount {
			return in, errors.New("无效的草稿附件")
		}
		in.RemoveDraftFiles = append(in.RemoveDraftFiles, id)
	}
	var inputErr error
	if form := ctx.Req.MultipartForm; form != nil {
		files := form.File["attachments"]
		if len(files) > mail_service.MaxAttachmentCount || len(files) > setting.Attachment.MaxFiles {
			inputErr = errors.New("附件数量超限")
		}
		var total int64
		for _, f := range files {
			total += f.Size
			if f.Size < 0 || total > mail_service.MaxMessageBytes || inputErr != nil {
				inputErr = errors.New("附件总大小超过 25 MiB 或数量超限")
				break
			}
			if !setting.Attachment.Enabled {
				inputErr = errors.New("系统已关闭附件上传")
				break
			}
			r, err := f.Open()
			if err != nil {
				inputErr = errors.New("读取附件失败")
				break
			}
			data, err := mail_service.ReadUpload(r)
			r.Close()
			if err != nil {
				inputErr = err
				break
			}
			if err := upload.Verify(data[:min(len(data), 1024)], f.Filename, setting.Attachment.AllowedTypes); err != nil {
				inputErr = errors.New("附件类型不符合系统上传设置")
				break
			}
			in.Files = append(in.Files, mail_service.File{Name: f.Filename, MIMEType: http.DetectContentType(data), Data: data})
		}
	}
	return in, inputErr
}

func MailSend(ctx *context.Context) {
	in, err := mailComposeInput(ctx)
	if _, accountErr := mail_service.Account(ctx, ctx.Doer.ID, in.AccountID); accountErr != nil {
		mailFailure(ctx, accountErr)
		return
	}
	var m *mail_model.Message
	if err == nil {
		m, err = mail_service.Send(ctx, ctx.Doer.ID, in)
	}
	if errors.Is(err, mail_service.ErrNotFound) {
		ctx.NotFound()
		return
	}
	if err != nil {
		if m != nil {
			ctx.Flash.Info("请在发件记录核对发送结果，不要重复发送")
			ctx.Redirect(mailURL("/messages/" + strconv.FormatInt(m.ID, 10)))
			return
		}
		mailData(ctx, "撰写邮件")
		ctx.Data["MailError"] = "邮件未完成发送。请检查地址、主题、正文及附件限制；新附件需重新选择。若已产生记录，请先查看已发送状态，勿重复提交。"
		if errors.Is(err, mail_service.ErrDraftConflict) {
			ctx.Data["MailError"] = err.Error()
		}
		mailRenderCompose(ctx, &in, http.StatusBadRequest)
		return
	}
	if m.Status == "sent" && in.DraftID > 0 {
		// SMTP has already accepted delivery. Cleanup failure must not become a resend.
		_ = mail_service.DiscardDraft(ctx, ctx.Doer.ID, in.DraftID, in.DraftRevision)
	}
	switch m.Status {
	case "sent":
		ctx.Flash.Success("邮件已被 SMTP 服务器接收")
	case "failed":
		ctx.Flash.Error("邮件发送失败，请查看失败原因")
	default:
		ctx.Flash.Info("请查看发送状态；结果待核实时请先确认，勿重复发送")
	}
	ctx.Redirect(mailURL("/messages/" + strconv.FormatInt(m.ID, 10)))
}
