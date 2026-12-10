// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package setting

import (
	"html/template"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	mail_model "gitea.dev/models/mail"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	mail_service "gitea.dev/services/mail"
	odm_service "gitea.dev/services/odm"
)

// Read-only browsing of a subordinate's mailbox (T33 ORG-05, D6). The
// mailbox is named by the URL query parameter mailbox=<user id>; without it
// every page and action works on the viewer's own mailbox as before.
//
// Browsable: the message list of every local folder except drafts, the
// message, its HTML body, attachments and the same-thread list. Never shown
// for another mailbox: private drafts, AI result history, the lead relation
// panel and every write action (send, reply, receive, read state, move, star,
// contact match, lead link and capture, draft, AI generation).

const mailboxParam = "mailbox"

// mailBrowseReadPaths are the GET routes that accept another mailbox.
var mailBrowseReadPaths = regexp.MustCompile(`^(|/messages/[0-9]+|/messages/[0-9]+/html|/messages/[0-9]+/attachments/[0-9]+)$`)

func requestedMailbox(ctx *context.Context) int64 {
	id, _ := strconv.ParseInt(ctx.Req.URL.Query().Get(mailboxParam), 10, 64)
	return max(0, id)
}

// MailMailboxGuard runs before every mail route. A request naming another
// user's mailbox is only accepted on the read routes, which check the browse
// right themselves; every other route (all writes, drafts, AI history,
// compose and settings) is rejected. The write handlers additionally only
// ever query the viewer's own rows (user_id = doer).
func MailMailboxGuard(ctx *context.Context) {
	id := requestedMailbox(ctx)
	if id == 0 || id == ctx.Doer.ID {
		return
	}
	rest := strings.TrimPrefix(ctx.Req.URL.Path, strings.TrimSuffix(setting.AppSubURL, "/"))
	rest = strings.TrimSuffix(strings.TrimPrefix(rest, mailBase), "/")
	if ctx.Req.Method == http.MethodGet && mailBrowseReadPaths.MatchString(rest) {
		return
	}
	ctx.HTTPError(http.StatusForbidden, "他人邮箱仅可只读浏览，不能执行此操作")
}

// mailboxOwner resolves the mailbox of a read request: the viewer's own, or
// a mailbox the viewer may browse read-only. It writes the error response and
// returns ok=false otherwise (404, so a mailbox outside the scope is never
// confirmed to exist).
func mailboxOwner(ctx *context.Context) (ownerID int64, readOnly, ok bool) {
	id := requestedMailbox(ctx)
	if id == 0 || id == ctx.Doer.ID {
		return ctx.Doer.ID, false, true
	}
	allowed, err := odm_service.CanBrowseMailbox(ctx, ctx.Doer, id)
	if err != nil {
		log.Error("Mail browse check: %v", err)
		ctx.HTTPError(http.StatusInternalServerError, "读取邮箱失败")
		return 0, false, false
	}
	if !allowed {
		ctx.NotFound()
		return 0, false, false
	}
	return id, true, true
}

type mailMailboxLink struct {
	UserID  int64
	Name    string
	URL     string
	Shared  bool
	Own     bool
	Current bool
}

// publishMailboxes lists the own mailbox and the browsable ones for the
// workspace switch; nothing is shown when there is nothing to switch to.
func publishMailboxes(ctx *context.Context, current int64) {
	owners, err := odm_service.BrowsableMailboxes(ctx, ctx.Doer)
	if err != nil {
		log.Error("List browsable mailboxes: %v", err)
		return
	}
	if len(owners) == 0 {
		return
	}
	links := make([]mailMailboxLink, 0, len(owners)+1)
	links = append(links, mailMailboxLink{UserID: ctx.Doer.ID, Name: "我的邮箱", URL: mailURL(""), Own: true, Current: current == ctx.Doer.ID})
	for _, owner := range owners {
		links = append(links, mailMailboxLink{
			UserID: owner.UserID, Name: owner.Name, Shared: owner.Shared, Current: current == owner.UserID,
			URL: mailURL("?" + mailboxParam + "=" + strconv.FormatInt(owner.UserID, 10)),
		})
		if current == owner.UserID {
			ctx.Data["MailBrowseOwnerName"] = owner.Name
		}
	}
	ctx.Data["MailMailboxes"] = links
}

// mailSafeHTML keeps inline image links on the browsed mailbox.
func mailSafeHTML(body string, id int64, attachments []*mail_model.Attachment, owner int64, readOnly bool) template.HTML {
	if readOnly {
		return mail_service.SafeHTMLInMailbox(body, id, attachments, owner)
	}
	return mail_service.SafeHTML(body, id, attachments)
}
