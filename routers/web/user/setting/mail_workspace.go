// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package setting

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	mail_model "gitea.dev/models/mail"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	mail_service "gitea.dev/services/mail"
	odm_service "gitea.dev/services/odm"
)

const mailWorkspaceHeader = "X-ColaFlow-Mail-Workspace"

type mailWorkspaceRow struct {
	mail_service.MessageRow
	URL string
}

type mailWorkspaceAccount struct {
	*mail_model.Account
	URL string
}

func mailWorkspaceOptions(ctx *context.Context) mail_service.ListOptions {
	folder := "in"
	if ctx.FormTrim("folder") == "out" {
		folder = "out"
	}
	query := []rune(ctx.FormTrim("q"))
	return mail_service.ListOptions{
		AccountID: max(0, ctx.FormInt64("account_id")),
		Direction: folder,
		Query:     string(query[:min(len(query), 200)]),
		Unread:    folder == "in" && ctx.FormBool("unread"),
		Page:      min(100000, max(1, ctx.FormInt("page"))),
	}
}

func mailWorkspaceURL(opts mail_service.ListOptions, messageID int64) string {
	query := url.Values{}
	if opts.AccountID > 0 {
		query.Set("account_id", strconv.FormatInt(opts.AccountID, 10))
	}
	if opts.Direction == "out" {
		query.Set("folder", "out")
	}
	if opts.Query != "" {
		query.Set("q", opts.Query)
	}
	if opts.Unread {
		query.Set("unread", "true")
	}
	if opts.Page > 1 {
		query.Set("page", strconv.Itoa(opts.Page))
	}
	if messageID > 0 {
		query.Set("message_id", strconv.FormatInt(messageID, 10))
	}
	if len(query) == 0 {
		return mailURL("")
	}
	return mailURL("?" + query.Encode())
}

func MailList(ctx *context.Context) {
	mailData(ctx, "邮件")
	ctx.Resp.Header().Add("Vary", mailWorkspaceHeader)
	accounts, err := mail_service.Accounts(ctx, ctx.Doer.ID)
	if err != nil {
		ctx.HTTPError(http.StatusInternalServerError, "读取邮箱失败")
		return
	}

	opts := mailWorkspaceOptions(ctx)
	messageID := ctx.FormInt64("message_id")
	accountFound := opts.AccountID == 0
	accountLinks := make([]mailWorkspaceAccount, 0, len(accounts))
	accountFilter := opts
	accountFilter.Page = 1
	accountFilter.AccountID = 0
	ctx.Data["MailAllAccountsURL"] = mailWorkspaceURL(accountFilter, 0)
	for _, account := range accounts {
		accountFound = accountFound || account.ID == opts.AccountID
		accountFilter.AccountID = account.ID
		accountLinks = append(accountLinks, mailWorkspaceAccount{Account: account, URL: mailWorkspaceURL(accountFilter, 0)})
	}
	if !accountFound {
		ctx.NotFound()
		return
	}

	if messageID > 0 {
		m, err := mail_service.Message(ctx, ctx.Doer.ID, messageID)
		if errors.Is(err, mail_service.ErrNotFound) {
			ctx.NotFound()
			return
		}
		if err != nil {
			ctx.HTTPError(http.StatusInternalServerError, "读取邮件失败")
			return
		}
		if m.Direction != opts.Direction || (opts.AccountID > 0 && opts.AccountID != m.AccountID) {
			// An old detail link or a hand-edited URL still opens the message in
			// its actual account/folder, but only after ownership was checked.
			ctx.Redirect(mailWorkspaceURL(mail_service.ListOptions{AccountID: m.AccountID, Direction: m.Direction}, m.ID))
			return
		}
		attachments, err := mail_service.Attachments(ctx, ctx.Doer.ID, m.ID)
		if err != nil {
			ctx.HTTPError(http.StatusInternalServerError, "读取邮件附件失败")
			return
		}
		ctx.Data["MailMessage"] = m
		ctx.Data["MailAttachments"] = attachments
		if nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation); nav != nil &&
			nav.Can("mail") && nav.HasPerm("odm:mail:ai-read") && odm_service.MailReaderAIEnabled(ctx, ctx.Doer) {
			ctx.Data["MailReaderAIEnabled"] = true
			ctx.Data["MailReaderAIHasText"] = strings.TrimSpace(m.TextBody) != ""
			ctx.Data["MailReaderAIMaxRunes"] = odm_service.MailReaderAIMaxRunes
		}
		publishMailRelations(ctx, m, opts)
	}

	rows, total, err := mail_service.Messages(ctx, ctx.Doer.ID, opts)
	if err != nil {
		ctx.HTTPError(http.StatusInternalServerError, "读取邮件列表失败")
		return
	}
	rowLinks := make([]mailWorkspaceRow, 0, len(rows))
	for _, row := range rows {
		rowLinks = append(rowLinks, mailWorkspaceRow{MessageRow: row, URL: mailWorkspaceURL(opts, row.ID)})
	}
	ctx.Data["MailAccounts"] = accounts
	ctx.Data["MailWorkspaceAccounts"] = accountLinks
	ctx.Data["MailRows"] = rowLinks
	ctx.Data["MailFilter"] = opts
	ctx.Data["MailTotal"] = total
	ctx.Data["MailListURL"] = mailWorkspaceURL(opts, 0)
	ctx.Data["MailCurrentURL"] = mailWorkspaceURL(opts, messageID)
	ctx.Data["MailComposeURL"] = mailURL("/compose") // Account context is preserved for new messages.
	if opts.AccountID > 0 {
		ctx.Data["MailComposeURL"] = mailURL("/compose?account_id=" + strconv.FormatInt(opts.AccountID, 10))
	}

	folderFilter := mail_service.ListOptions{AccountID: opts.AccountID}
	ctx.Data["MailInboxURL"] = mailWorkspaceURL(folderFilter, 0)
	folderFilter.Direction = "out"
	ctx.Data["MailSentURL"] = mailWorkspaceURL(folderFilter, 0)
	folderFilter.Direction = opts.Direction
	ctx.Data["MailClearURL"] = mailWorkspaceURL(folderFilter, 0)

	if opts.Page > 1 {
		previous := opts
		previous.Page--
		ctx.Data["MailPrevious"] = mailWorkspaceURL(previous, 0)
	}
	if int64(opts.Page)*20 < total && opts.Page < 100000 {
		next := opts
		next.Page++
		ctx.Data["MailNext"] = mailWorkspaceURL(next, 0)
	}

	page := templates.TplName("user/settings/mail_list")
	if ctx.Req.Header.Get(mailWorkspaceHeader) == "1" {
		page = "user/settings/mail_workspace"
	}
	ctx.HTML(http.StatusOK, page)
}

// MailDetail preserves historical links, including links in the run log. GET is
// read-only; the workspace marks a message read only after the user opens it.
func MailDetail(ctx *context.Context) {
	m, err := mail_service.Message(ctx, ctx.Doer.ID, ctx.PathParamInt64("id"))
	if err != nil {
		ctx.NotFound()
		return
	}
	ctx.Redirect(mailWorkspaceURL(mail_service.ListOptions{AccountID: m.AccountID, Direction: m.Direction}, m.ID))
}

func MailRead(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if err := mail_service.MarkRead(ctx, ctx.Doer.ID, id, ctx.FormBool("read")); err != nil {
		ctx.NotFound()
		return
	}
	if ctx.Req.Header.Get(mailWorkspaceHeader) == "1" {
		ctx.Status(http.StatusNoContent)
		return
	}
	ctx.Redirect(mailWorkspaceURL(mailWorkspaceOptions(ctx), id))
}
