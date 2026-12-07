// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package setting

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	mail_model "gitea.dev/models/mail"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/httplib"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/storage"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	"gitea.dev/services/context/upload"
	mail_service "gitea.dev/services/mail"
	"github.com/google/uuid"
)

const mailBase = "/user/settings/mail"

func mailURL(suffix string) string { return setting.AppSubURL + mailBase + suffix }
func mailData(ctx *context.Context, title string) {
	ctx.Data["PageIsODMMail"] = true
	ctx.Data["Title"] = title
	ctx.Data["PageIsSettingsMail"] = true
	ctx.Data["MailIntervals"] = []int{1, 5, 10, 15, 30, 60}
	ctx.Data["MailProtocols"] = []string{"imap", "smtp"}
	ctx.Data["MailProcessStatuses"] = mail_model.ProcessStatuses()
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
func MailAccounts(ctx *context.Context) {
	mailData(ctx, "邮箱设置")
	ctx.Data["PageIsSettingsMailAccounts"] = true
	tasks, err := odm_model.GetAutomationTasks(ctx)
	if err != nil { ctx.ServerErrorAuto(err); return }
	ctx.Data["MailAutomationSiteEnabled"] = !tasks.MailWorkItemsSince.IsZero()
	ctx.Data["MailAutomationAIEnabled"] = tasks.AIEnabled
	accounts, err := mail_service.Accounts(ctx, ctx.Doer.ID)
	if err != nil {
		ctx.HTTPError(http.StatusInternalServerError, "读取邮箱设置失败")
		return
	}
	ctx.Data["MailAccounts"] = accounts
	a := &mail_model.Account{Provider: "custom", IMAPPort: 993, SMTPPort: 465, IMAPSecurity: "tls", SMTPSecurity: "tls", IntervalMinutes: 5}
	if id := ctx.FormInt64("id"); id > 0 {
		a, err = mail_service.Account(ctx, ctx.Doer.ID, id)
		if err != nil {
			ctx.NotFound()
			return
		}
	}
	ctx.Data["MailAccount"] = a
	ctx.HTML(http.StatusOK, templates.TplName("user/settings/mail_accounts"))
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
	a, err := mail_service.SaveAccount(ctx, ctx.Doer.ID, in)
	if err != nil {
		// Validation messages are fixed text produced by the service. Cipher/database
		// errors use a generic response and passwords are never put into template data.
		mailData(ctx, "邮箱设置")
		ctx.Data["PageIsSettingsMailAccounts"] = true
		ctx.Data["MailAccount"] = &in.Account
		ctx.Data["MailAccounts"], _ = mail_service.Accounts(ctx, ctx.Doer.ID)
		ctx.Data["MailError"] = "保存失败，请核对必填项、频率及授权码；若配置已更新或正在收件，请刷新后重试"
		ctx.HTML(http.StatusBadRequest, templates.TplName("user/settings/mail_accounts"))
		return
	}
	ctx.Flash.Success("邮箱设置已保存；密码不会回显，留空时保留原凭据")
	ctx.Redirect(mailURL("/accounts?id=" + strconv.FormatInt(a.ID, 10)))
}
func MailAccountTest(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if _, err := mail_service.Account(ctx, ctx.Doer.ID, id); err != nil {
		ctx.NotFound()
		return
	}
	var err error
	switch ctx.FormTrim("protocol") {
	case "imap":
		err = mail_service.TestIMAP(ctx, ctx.Doer.ID, id)
	case "smtp":
		err = mail_service.TestSMTP(ctx, ctx.Doer.ID, id)
	default:
		ctx.HTTPError(http.StatusBadRequest, "测试协议无效")
		return
	}
	if err != nil {
		ctx.Flash.Error("连接测试失败，请检查服务器、加密方式、授权码及网络")
	} else {
		ctx.Flash.Success("连接及认证测试成功")
	}
	ctx.Redirect(mailURL("/accounts?id=" + strconv.FormatInt(id, 10)))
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
	ctx.Redirect(mailURL("?account_id=" + strconv.FormatInt(id, 10)))
}
func MailList(ctx *context.Context) {
	mailData(ctx, "邮件")
	accounts, err := mail_service.Accounts(ctx, ctx.Doer.ID)
	if err != nil {
		ctx.HTTPError(http.StatusInternalServerError, "读取邮箱失败")
		return
	}
	opts := mail_service.ListOptions{AccountID: ctx.FormInt64("account_id"), Direction: ctx.FormTrim("folder"), Query: ctx.FormTrim("q"), Unread: ctx.FormBool("unread"), Page: ctx.FormInt("page"), ProcessStatus: ctx.FormTrim("process_status")}
	if opts.ProcessStatus != "" && !mail_model.IsValidProcessStatus(opts.ProcessStatus) {
		ctx.HTTPError(http.StatusBadRequest, "邮件处理状态无效")
		return
	}
	if opts.Page < 1 {
		opts.Page = 1
	}
	if opts.Page > 100000 {
		opts.Page = 100000
	}
	if opts.Direction != "out" {
		opts.Direction = "in"
	}
	if opts.AccountID > 0 {
		if _, err = mail_service.Account(ctx, ctx.Doer.ID, opts.AccountID); err != nil {
			ctx.NotFound()
			return
		}
	}
	rows, total, err := mail_service.Messages(ctx, ctx.Doer.ID, opts)
	if err != nil {
		ctx.HTTPError(http.StatusInternalServerError, "读取邮件失败")
		return
	}
	ctx.Data["MailAccounts"] = accounts
	ctx.Data["MailRows"] = rows
	ctx.Data["MailFilter"] = opts
	ctx.Data["MailTotal"] = total
	query := ctx.Req.URL.Query()
	query.Set("page", strconv.Itoa(opts.Page-1))
	if opts.Page > 1 {
		ctx.Data["MailPrevious"] = mailURL("?" + query.Encode())
	}
	query.Set("page", strconv.Itoa(opts.Page+1))
	if int64(opts.Page)*20 < total {
		ctx.Data["MailNext"] = mailURL("?" + query.Encode())
	}
	ctx.HTML(http.StatusOK, templates.TplName("user/settings/mail_list"))
}
func MailDetail(ctx *context.Context) {
	m, err := mail_service.Message(ctx, ctx.Doer.ID, ctx.PathParamInt64("id"))
	if err != nil {
		ctx.NotFound()
		return
	}
	// Reading is updated through a POST to avoid mutations during previews/prefetch.
	attachments, err := mail_service.Attachments(ctx, ctx.Doer.ID, m.ID)
	if err != nil {
		mailFailure(ctx, err)
		return
	}
	mailData(ctx, m.Subject)
	ctx.Data["MailMessage"] = m
	ctx.Data["MailAttachments"] = attachments
	ctx.HTML(http.StatusOK, templates.TplName("user/settings/mail_detail"))
}
func MailRead(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if err := mail_service.MarkRead(ctx, ctx.Doer.ID, id, ctx.FormBool("read")); err != nil {
		ctx.NotFound()
		return
	}
	ctx.Redirect(mailURL("/messages/" + strconv.FormatInt(id, 10)))
}

func MailProcessStatus(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	err := mail_service.ChangeProcessStatus(ctx, ctx.Doer.ID, id, ctx.FormTrim("process_status"))
	switch {
	case errors.Is(err, mail_service.ErrNotFound):
		ctx.NotFound()
		return
	case errors.Is(err, mail_service.ErrInvalidProcessStatus), errors.Is(err, mail_service.ErrProcessStatusTransition):
		ctx.HTTPError(http.StatusBadRequest, err.Error())
		return
	case errors.Is(err, mail_service.ErrProcessStatusConflict):
		ctx.HTTPError(http.StatusConflict, err.Error())
		return
	case err != nil:
		ctx.HTTPError(http.StatusInternalServerError, "更新邮件处理状态失败")
		return
	}
	ctx.Flash.Success("邮件处理状态已更新")
	ctx.Redirect(mailURL("/messages/" + strconv.FormatInt(id, 10)))
}
func MailHTML(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	m, err := mail_service.Message(ctx, ctx.Doer.ID, id)
	if err != nil {
		ctx.NotFound()
		return
	}
	attachments, err := mail_service.Attachments(ctx, ctx.Doer.ID, id)
	if err != nil {
		ctx.HTTPError(http.StatusInternalServerError, "读取正文失败")
		return
	}
	ctx.Resp.Header().Set("Content-Type", "text/html; charset=utf-8")
	ctx.Resp.Header().Set("Cache-Control", "no-store")
	ctx.Resp.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; base-uri 'none'; form-action 'none'; sandbox")
	ctx.Resp.Header().Set("X-Content-Type-Options", "nosniff")
	ctx.Resp.Header().Set("Referrer-Policy", "no-referrer")
	_, _ = fmt.Fprint(ctx.Resp, "<!doctype html><html><head><meta charset=\"utf-8\"></head><body>", mail_service.SafeHTML(m.HTMLBody, id, attachments), "</body></html>")
}
func MailDownload(ctx *context.Context) {
	a, err := mail_service.Attachment(ctx, ctx.Doer.ID, ctx.PathParamInt64("id"), ctx.PathParamInt64("attachment_id"))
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
func MailCompose(ctx *context.Context) {
	mailData(ctx, "撰写邮件")
	accounts, err := mail_service.Accounts(ctx, ctx.Doer.ID)
	if err != nil {
		mailFailure(ctx, err)
		return
	}
	in := mail_service.ComposeInput{Token: uuid.NewString(), AccountID: ctx.FormInt64("account_id")}
	if id := ctx.FormInt64("source_id"); id > 0 {
		m, err := mail_service.Message(ctx, ctx.Doer.ID, id)
		if err != nil {
			ctx.NotFound()
			return
		}
		in.AccountID = m.AccountID
		if ctx.FormTrim("mode") == "forward" {
			in.Subject = "转发：" + m.Subject
			in.ForwardMessageID = m.ID
			ctx.Data["ForwardAttachments"], _ = mail_service.Attachments(ctx, ctx.Doer.ID, m.ID)
		} else {
			in.Subject = "回复：" + m.Subject
			in.To = m.FromAddress
			in.InReplyTo = m.MessageID
		}
		in.Body = "\n\n---- 原邮件 ----\n发件人：" + m.FromAddress + "\n收件人：" + m.ToAddresses + "\n主题：" + m.Subject + "\n\n" + m.TextBody
	}
	ctx.Data["MailAccounts"] = accounts
	ctx.Data["MailCompose"] = &in
	ctx.HTML(http.StatusOK, templates.TplName("user/settings/mail_compose"))
}
func MailSend(ctx *context.Context) {
	in := mail_service.ComposeInput{AccountID: ctx.FormInt64("account_id"), Token: ctx.FormTrim("token"), To: ctx.FormTrim("to"), Cc: ctx.FormTrim("cc"), Subject: ctx.FormString("subject"), Body: ctx.FormString("body"), InReplyTo: ctx.FormTrim("in_reply_to"), ForwardMessageID: ctx.FormInt64("forward_message_id")}
	if _, err := mail_service.Account(ctx, ctx.Doer.ID, in.AccountID); err != nil {
		ctx.NotFound()
		return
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
	var m *mail_model.Message
	var err error
	if inputErr == nil {
		m, err = mail_service.Send(ctx, ctx.Doer.ID, in)
	} else {
		err = inputErr
	}
	if err != nil {
		mailData(ctx, "撰写邮件")
		ctx.Data["MailAccounts"], _ = mail_service.Accounts(ctx, ctx.Doer.ID)
		ctx.Data["MailCompose"] = &in
		ctx.Data["MailError"] = "邮件未完成发送。请检查地址、主题、正文及附件限制；附件需重新选择。若已产生记录，请先查看已发送状态，勿重复提交。"
		// Never place uploaded file bytes or credentials into template data.
		in.Files = nil
		if in.ForwardMessageID > 0 {
			ctx.Data["ForwardAttachments"], _ = mail_service.Attachments(ctx, ctx.Doer.ID, in.ForwardMessageID)
		}
		ctx.HTML(http.StatusBadRequest, templates.TplName("user/settings/mail_compose"))
		return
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
