// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package setting

import (
	"errors"
	"net/http"
	netmail "net/mail"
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
const mailDraftFolder = "draft"

func normalizeMailWorkspaceFolder(folder string) string {
	if folder == mailDraftFolder {
		return mailDraftFolder
	}
	return mail_service.NormalizeFolder(folder)
}

func mailURLWithParam(raw, key, value string) string {
	u, _ := url.Parse(raw) // All callers pass a URL constructed by this package.
	q := u.Query()
	q.Set(key, value)
	u.RawQuery = q.Encode()
	return u.String()
}

// Only an internal workspace URL may be used after submitting a compose form.
func mailReturnURL(ctx *context.Context) string {
	u, err := url.Parse(ctx.FormString("return_to"))
	if err != nil || u.IsAbs() || u.Host != "" || u.Path != mailURL("") || u.Opaque != "" || u.Fragment != "" {
		return ""
	}
	// Rebuild from known fields, never trust a target supplied by a form.
	q := u.Query()
	number := func(key string) int64 {
		n, _ := strconv.ParseInt(q.Get(key), 10, 64)
		return max(0, n)
	}
	folder := normalizeMailWorkspaceFolder(q.Get("folder"))
	query := []rune(strings.TrimSpace(q.Get("q")))
	opts := mail_service.ListOptions{
		AccountID:      number("account_id"),
		Direction:      folder,
		Query:          string(query[:min(len(query), 200)]),
		Unread:         folder == "in" && q.Get("unread") == "true",
		HasAttachments: folder != mailDraftFolder && q.Get("has_attachments") == "true",
		Page:           int(min(100000, max(1, number("page")))),
	}
	if folder == mailDraftFolder && number("draft_id") > 0 {
		return mailURLWithParam(mailWorkspaceURL(opts, 0), "draft_id", strconv.FormatInt(number("draft_id"), 10))
	}
	return mailWorkspaceURL(opts, number("message_id"))
}

type mailWorkspaceRow struct {
	mail_service.MessageRow
	URL, SenderName string
}

type mailWorkspaceFolder struct {
	Code, Label, URL string
}

type mailThreadRow struct {
	*mail_model.Message
	URL string
}

type mailWorkspaceAccount struct {
	*mail_model.Account
	URL string
}

func mailWorkspaceOptions(ctx *context.Context) mail_service.ListOptions {
	folder := normalizeMailWorkspaceFolder(ctx.FormTrim("folder"))
	query := []rune(ctx.FormTrim("q"))
	return mail_service.ListOptions{
		AccountID:      max(0, ctx.FormInt64("account_id")),
		Direction:      folder,
		Query:          string(query[:min(len(query), 200)]),
		Unread:         folder == "in" && ctx.FormBool("unread"),
		HasAttachments: folder != mailDraftFolder && ctx.FormBool("has_attachments"),
		Page:           min(100000, max(1, ctx.FormInt("page"))),
		MailboxUserID:  requestedMailbox(ctx),
	}
}

func mailWorkspaceURL(opts mail_service.ListOptions, messageID int64) string {
	query := url.Values{}
	if opts.MailboxUserID > 0 {
		query.Set(mailboxParam, strconv.FormatInt(opts.MailboxUserID, 10))
	}
	if opts.AccountID > 0 {
		query.Set("account_id", strconv.FormatInt(opts.AccountID, 10))
	}
	if folder := normalizeMailWorkspaceFolder(opts.Direction); folder != "in" {
		query.Set("folder", folder)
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
	if opts.Direction == mailDraftFolder {
		messageID = 0
	} else if messageID > 0 {
		query.Set("message_id", strconv.FormatInt(messageID, 10))
	}
	if opts.HasAttachments {
		query.Set("has_attachments", "true")
	}
	if len(query) == 0 {
		return mailURL("")
	}
	return mailURL("?" + query.Encode())
}

func mailAddressDisplay(raw string) (name, address string) {
	if parsed, err := netmail.ParseAddress(raw); err == nil && parsed.Name != "" {
		return parsed.Name, parsed.Address
	}
	return raw, ""
}

func MailList(ctx *context.Context) {
	mailData(ctx, "邮件")
	ctx.Resp.Header().Add("Vary", mailWorkspaceHeader)
	ctx.Resp.Header().Set("Cache-Control", "private, no-store")
	owner, readOnly, ok := mailboxOwner(ctx)
	if !ok {
		return
	}
	accounts, err := mail_service.Accounts(ctx, owner)
	if err != nil {
		ctx.HTTPError(http.StatusInternalServerError, "读取邮箱失败")
		return
	}

	opts := mailWorkspaceOptions(ctx)
	if !readOnly {
		opts.MailboxUserID = 0
	} else if opts.Direction == mailDraftFolder {
		// Drafts are private to their author (D6): never browsable.
		ctx.NotFound()
		return
	}
	ctx.Data["MailReadOnly"] = readOnly
	publishMailboxes(ctx, owner)
	messageID := ctx.FormInt64("message_id")
	accountFound := opts.AccountID == 0
	accountLinks := make([]mailWorkspaceAccount, 0, len(accounts))
	accountFilter := opts
	accountFilter.Page = 1
	accountFilter.AccountID = 0
	ctx.Data["MailAllAccountsURL"] = mailWorkspaceURL(accountFilter, 0)
	for _, account := range accounts {
		if account.ID == opts.AccountID || len(accounts) == 1 {
			ctx.Data["MailActiveAccount"] = account
		}
		accountFound = accountFound || account.ID == opts.AccountID
		accountFilter.AccountID = account.ID
		accountLinks = append(accountLinks, mailWorkspaceAccount{Account: account, URL: mailWorkspaceURL(accountFilter, 0)})
	}
	if !accountFound {
		ctx.NotFound()
		return
	}

	var selected *mail_model.Message
	if opts.Direction == mailDraftFolder {
		messageID = 0
	} else if messageID > 0 {
		m, err := mail_service.Message(ctx, owner, messageID)
		if errors.Is(err, mail_service.ErrNotFound) {
			ctx.NotFound()
			return
		}
		if err != nil {
			ctx.HTTPError(http.StatusInternalServerError, "读取邮件失败")
			return
		}
		if !mail_service.FolderContains(m, opts.Direction) || (opts.AccountID > 0 && opts.AccountID != m.AccountID) {
			// An old detail link or a hand-edited URL still opens the message in
			// its actual account/folder, but only after ownership was checked.
			ctx.Redirect(mailWorkspaceURL(mail_service.ListOptions{AccountID: m.AccountID, Direction: mail_service.PrimaryFolder(m), MailboxUserID: opts.MailboxUserID}, m.ID))
			return
		}
		attachments, err := mail_service.Attachments(ctx, owner, m.ID)
		if err != nil {
			ctx.HTTPError(http.StatusInternalServerError, "读取邮件附件失败")
			return
		}
		ctx.Data["MailMessage"] = m
		selected = m
		senderName, senderAddress := mailAddressDisplay(m.FromAddress)
		ctx.Data["MailSenderName"] = senderName
		ctx.Data["MailSenderAddress"] = senderAddress
		words := strings.Fields(senderName)
		mark := "邮"
		if len(words) > 0 {
			mark = string([]rune(words[0])[0])
			if len(words) > 1 {
				mark += string([]rune(words[len(words)-1])[0])
			}
		}
		ctx.Data["MailSenderInitials"] = strings.ToUpper(mark)
		if !readOnly {
			if draftID := mail_service.LatestReplyDraft(ctx, m); draftID > 0 {
				ctx.Data["MailResumeReplyURL"] = mailURLWithParam(mailURL("/compose?draft_id="+strconv.FormatInt(draftID, 10)), "return_to", mailWorkspaceURL(opts, m.ID))
			}
		}
		ctx.Data["MailAttachments"] = attachments
		if nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation); !readOnly && nav != nil &&
			nav.Can("mail") && nav.HasPerm("odm:mail:ai-read") && odm_service.MailReaderAIEnabled(ctx, ctx.Doer) {
			ctx.Data["MailReaderAIEnabled"] = true
			ctx.Data["MailReaderAIHasText"] = strings.TrimSpace(m.TextBody) != ""
			ctx.Data["MailReaderAIMaxRunes"] = odm_service.MailReaderAIMaxRunes
		}
		if thread, err := mail_service.RelatedMail(ctx, owner, m); err == nil {
			threadRows := make([]mailThreadRow, 0, len(thread))
			for _, row := range thread {
				view := mail_service.ListOptions{AccountID: row.AccountID, Direction: mail_service.PrimaryFolder(row), MailboxUserID: opts.MailboxUserID}
				threadRows = append(threadRows, mailThreadRow{Message: row, URL: mailWorkspaceURL(view, row.ID)})
			}
			ctx.Data["MailThreadRows"] = threadRows
		} else {
			ctx.Data["MailThreadUnavailable"] = true
		}
		if !readOnly {
			// Lead relations carry link, capture and AI actions: own mailbox only.
			publishMailRelations(ctx, m, opts)
		}
	}

	currentURL := mailWorkspaceURL(opts, messageID)
	var total int64
	var hasNext bool
	if opts.Direction == mailDraftFolder {
		drafts, more, err := mail_service.Drafts(ctx, ctx.Doer.ID, opts)
		if err != nil {
			ctx.HTTPError(http.StatusInternalServerError, "读取草稿失败")
			return
		}
		ctx.Data["MailDraftRows"] = drafts
		hasNext = more
		if draftID := ctx.FormInt64("draft_id"); draftID > 0 {
			draft, err := mail_service.Draft(ctx, ctx.Doer.ID, draftID)
			if err != nil || (opts.AccountID > 0 && draft.AccountID != opts.AccountID) {
				ctx.NotFound()
				return
			}
			ctx.Data["MailDraft"] = draft
			currentURL = mailURLWithParam(currentURL, "draft_id", strconv.FormatInt(draftID, 10))
			ctx.Data["MailEditDraftURL"] = mailURLWithParam(mailURL("/compose?draft_id="+strconv.FormatInt(draftID, 10)), "return_to", currentURL)
			if sourceID := max(draft.ReplyMessageID, draft.ForwardMessageID); sourceID > 0 {
				if source, err := mail_service.Message(ctx, ctx.Doer.ID, sourceID); err == nil {
					ctx.Data["MailDraftSourceURL"] = mailWorkspaceURL(mail_service.ListOptions{AccountID: source.AccountID, Direction: mail_service.PrimaryFolder(source)}, source.ID)
				}
			}
		}
		urls := make(map[int64]string, len(drafts))
		for _, draft := range drafts {
			urls[draft.ID] = mailURLWithParam(mailWorkspaceURL(opts, 0), "draft_id", strconv.FormatInt(draft.ID, 10))
		}
		ctx.Data["MailDraftURLs"] = urls
	} else {
		rows, count, err := mail_service.Messages(ctx, owner, opts)
		if err != nil {
			ctx.HTTPError(http.StatusInternalServerError, "读取邮件列表失败")
			return
		}
		total = count
		hasNext = int64(opts.Page)*20 < total
		rowLinks := make([]mailWorkspaceRow, 0, len(rows))
		for _, row := range rows {
			sender, _ := mailAddressDisplay(row.FromAddress)
			rowLinks = append(rowLinks, mailWorkspaceRow{MessageRow: row, URL: mailWorkspaceURL(opts, row.ID), SenderName: sender})
		}
		ctx.Data["MailRows"] = rowLinks
	}
	ctx.Data["MailAccounts"] = accounts
	ctx.Data["MailWorkspaceAccounts"] = accountLinks
	ctx.Data["MailFilter"] = opts
	ctx.Data["MailTotal"] = total
	ctx.Data["MailListURL"] = mailWorkspaceURL(opts, 0)
	ctx.Data["MailCurrentURL"] = currentURL
	composeURL := mailURL("/compose")
	if readOnly {
		// Compose always works on the viewer's own accounts.
		ctx.Data["MailComposeURL"] = composeURL
	} else if opts.AccountID > 0 {
		composeURL = mailURLWithParam(composeURL, "account_id", strconv.FormatInt(opts.AccountID, 10))
	}
	if !readOnly {
		ctx.Data["MailComposeURL"] = mailURLWithParam(composeURL, "return_to", currentURL)
	}
	ctx.Data["MailSettingsURL"] = mailURL("/accounts")
	if !readOnly {
		ctx.Data["MailSettingsURL"] = mailURLWithParam(mailURL("/accounts"), "return_to", currentURL)
	}
	if messageID > 0 && !readOnly {
		replyURL := mailURLWithParam(mailURL("/compose?source_id="+strconv.FormatInt(messageID, 10)), "return_to", currentURL)
		ctx.Data["MailReplyURL"] = mailURLWithParam(replyURL, "mode", "reply")
		ctx.Data["MailReplyAllURL"] = mailURLWithParam(replyURL, "mode", "reply-all")
		ctx.Data["MailForwardURL"] = mailURLWithParam(replyURL, "mode", "forward")
	}

	folderFilter := mail_service.ListOptions{AccountID: opts.AccountID, MailboxUserID: opts.MailboxUserID}
	folders := []mailWorkspaceFolder{
		{Code: "in", Label: "收件箱"}, {Code: mailDraftFolder, Label: "草稿"}, {Code: "out", Label: "已发送"}, {Code: "starred", Label: "星标"},
		{Code: "archive", Label: "归档"}, {Code: "trash", Label: "废纸篓"},
	}
	if readOnly {
		// Local folders group the mail itself and are shown read-only; the
		// private drafts are not (D6).
		folders = append(folders[:1], folders[2:]...)
	}
	for i := range folders {
		folderFilter.Direction = folders[i].Code
		folders[i].URL = mailWorkspaceURL(folderFilter, 0)
		if opts.Direction == folders[i].Code {
			ctx.Data["MailFolderName"] = folders[i].Label
		}
	}
	ctx.Data["MailFolders"] = folders
	clearSearch := opts
	clearSearch.Query, clearSearch.Page = "", 1
	ctx.Data["MailClearURL"] = mailWorkspaceURL(clearSearch, 0)
	visible := opts
	visible.Page, visible.Unread, visible.HasAttachments = 1, false, false
	ctx.Data["MailAllFilterURL"] = mailWorkspaceURL(visible, messageID)
	visible.Unread = true
	unreadID := int64(0)
	if selected != nil && !selected.IsRead {
		unreadID = messageID
	}
	ctx.Data["MailUnreadFilterURL"] = mailWorkspaceURL(visible, unreadID)
	visible.Unread, visible.HasAttachments = false, true
	fileID := int64(0)
	if selected != nil && selected.HasAttachments {
		fileID = messageID
	}
	ctx.Data["MailFilesFilterURL"] = mailWorkspaceURL(visible, fileID)

	if opts.Page > 1 {
		previous := opts
		previous.Page--
		ctx.Data["MailPrevious"] = mailWorkspaceURL(previous, 0)
	}
	if hasNext && opts.Page < 100000 {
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
	owner, readOnly, ok := mailboxOwner(ctx)
	if !ok {
		return
	}
	m, err := mail_service.Message(ctx, owner, ctx.PathParamInt64("id"))
	if err != nil {
		ctx.NotFound()
		return
	}
	view := mail_service.ListOptions{AccountID: m.AccountID, Direction: mail_service.PrimaryFolder(m)}
	if readOnly {
		view.MailboxUserID = owner
	}
	ctx.Redirect(mailWorkspaceURL(view, m.ID))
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

func MailOrganize(ctx *context.Context) {
	m, err := mail_service.SetLocalMailView(ctx, ctx.Doer.ID, ctx.PathParamInt64("id"), ctx.FormTrim("mail_op"))
	switch {
	case errors.Is(err, mail_service.ErrNotFound):
		ctx.NotFound()
		return
	case errors.Is(err, mail_service.ErrLocalMailAction):
		ctx.HTTPError(http.StatusBadRequest, err.Error())
		return
	case err != nil:
		ctx.HTTPError(http.StatusInternalServerError, "邮件未能移动或标记，请重试")
		return
	}
	opts := mailWorkspaceOptions(ctx)
	messageID := int64(0)
	if mail_service.FolderContains(m, opts.Direction) && (opts.AccountID == 0 || opts.AccountID == m.AccountID) {
		messageID = m.ID
	}
	ctx.Redirect(mailWorkspaceURL(opts, messageID))
}
