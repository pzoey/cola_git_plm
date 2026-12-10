// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package setting

import (
	"errors"
	"net/http"
	"strconv"

	"gitea.dev/services/context"
	mail_service "gitea.dev/services/mail"
)

func MailDrafts(ctx *context.Context) {
	opts := mailWorkspaceOptions(ctx)
	opts.Direction = mailDraftFolder
	ctx.Redirect(mailWorkspaceURL(opts, 0))
}

func MailSaveDraft(ctx *context.Context) {
	in, err := mailComposeInput(ctx)
	if err == nil {
		draft, saveErr := mail_service.SaveDraft(ctx, ctx.Doer.ID, in)
		if saveErr == nil {
			ctx.Flash.Success("草稿已保存")
			dest := mailReturnURL(ctx)
			if dest == "" {
				dest = mailURL("/compose?draft_id=" + strconv.FormatInt(draft.ID, 10))
			}
			ctx.Redirect(dest)
			return
		}
		err = saveErr
	}
	if errors.Is(err, mail_service.ErrNotFound) {
		ctx.NotFound()
		return
	}
	mailData(ctx, "撰写邮件")
	message := "草稿未保存。请检查邮箱、正文和附件限制；新附件需重新选择。"
	status := http.StatusBadRequest
	if errors.Is(err, mail_service.ErrDraftConflict) {
		message, status = err.Error(), http.StatusConflict
	}
	ctx.Data["MailError"] = message
	mailRenderCompose(ctx, &in, status)
}

func MailDiscardDraft(ctx *context.Context) {
	err := mail_service.DiscardDraft(ctx, ctx.Doer.ID, ctx.PathParamInt64("id"), ctx.FormInt64("draft_revision"))
	if errors.Is(err, mail_service.ErrNotFound) {
		ctx.NotFound()
		return
	}
	if err == nil {
		ctx.Flash.Success("草稿已丢弃")
	} else {
		ctx.Flash.Error("草稿未丢弃，请刷新后重试")
	}
	opts := mailWorkspaceOptions(ctx)
	opts.Direction = mailDraftFolder
	ctx.Redirect(mailWorkspaceURL(opts, 0))
}
