// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package admin

import (
	"strconv"
	"strings"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
)

func loadAIAssistantSettings(ctx *context.Context) error {
	cfg, _, err := odm_model.GetAIAssistantSettings(ctx)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(cfg.AccountIDs))
	for _, id := range cfg.AccountIDs {
		ids = append(ids, strconv.FormatInt(id, 10))
	}
	ctx.Data["AIAssistant"] = cfg
	ctx.Data["AIAssistantAccounts"] = strings.Join(ids, ", ")
	return nil
}

func SaveAIAssistantSettings(ctx *context.Context) {
	target := setting.AppSubURL + "/-/admin/config/ai"
	cfg, _, err := odm_model.GetAIAssistantSettings(ctx)
	if err != nil { ctx.ServerErrorAuto(err); return }
	cfg.AccountIDs = nil
	raw := ctx.FormTrim("account_ids")
	if len(raw) > 8192 {
		ctx.Flash.Error("试用账号列表过长")
		ctx.Redirect(target)
		return
	}
	seen := make(map[int64]bool)
	for _, field := range strings.Fields(strings.NewReplacer(",", " ", "，", " ").Replace(raw)) {
		id, err := strconv.ParseInt(field, 10, 64)
		if err != nil || id <= 0 {
			ctx.Flash.Error("请填写有效的用户数字 ID，用逗号或空格分隔")
			ctx.Redirect(target)
			return
		}
		if !seen[id] {
			seen[id] = true
			cfg.AccountIDs = append(cfg.AccountIDs, id)
		}
	}
	cfg.MCPEnabled = ctx.FormTrim("mcp_enabled") == "on"
	cfg.MCPBusinessReads = ctx.FormTrim("mcp_business_reads") == "on"
	cfg.ProjectReviewAutomation = ctx.FormTrim("project_review_automation") == "on"
	cfg.OpportunityTools = ctx.FormTrim("opportunity_tools") == "on"
	if err := odm_model.SaveAIAssistantSettings(ctx, cfg); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Flash.Success("自动化与 MCP 设置已保存")
	ctx.Redirect(target)
}
