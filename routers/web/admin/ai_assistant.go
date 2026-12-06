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
	type option struct {
		odm_model.AIAssistantActionOption
		Enabled bool
	}
	options := func(all []odm_model.AIAssistantActionOption, allowed func(string) bool) []option {
		out := make([]option, 0, len(all))
		for _, action := range all {
			out = append(out, option{AIAssistantActionOption:action, Enabled:allowed(action.Key)})
		}
		return out
	}
	ctx.Data["AIFormOptions"] = options(odm_model.AIFormOptions(), cfg.AllowsForm)
	ctx.Data["AIBatchOptions"] = options(odm_model.AIBatchOptions(), cfg.AllowsImport)
	ctx.Data["AIAssistant"] = cfg
	ctx.Data["AIAssistantAccounts"] = strings.Join(ids, ", ")
	return nil
}

func SaveAIAssistantSettings(ctx *context.Context) {
	target := setting.AppSubURL + "/-/admin/config/ai"
	var cfg odm_model.AIAssistantSettings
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
	cfg.FormPrefill = odm_model.SelectAIAssistantActions(odm_model.AIFormOptions(), ctx.FormStrings("form_prefill"))
	cfg.BatchImport = odm_model.SelectAIAssistantActions(odm_model.AIBatchOptions(), ctx.FormStrings("batch_import"))
	cfg.MCPEnabled = ctx.FormTrim("mcp_enabled") == "on"
	cfg.OpportunityTools = ctx.FormTrim("opportunity_tools") == "on"
	cfg.Lead.Followup = ctx.FormTrim("lead_followup") == "on"
	cfg.Lead.ShareName = ctx.FormTrim("lead_share_name") == "on"
	cfg.Lead.ShareStatus = ctx.FormTrim("lead_share_status") == "on"
	if err := odm_model.SaveAIAssistantSettings(ctx, cfg); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Flash.Success("AI 助手设置已保存")
	ctx.Redirect(target)
}
