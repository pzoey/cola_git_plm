// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"slices"

	"gitea.dev/models/db"
	system_model "gitea.dev/models/system"
)

const aiAssistantKey = "odm.ai.assistant"

// AIAssistantSettings controls account access separately from model credentials.
// Object policies are maintained once per object, not once per page.
type AIAssistantSettings struct {
	Revision string
	MCPEnabled bool
	MCPBusinessReads bool
	ProjectReviewAutomation bool
	OpportunityTools bool
	AccountIDs []int64
	FormPrefill []string
	BatchImport []string
	Lead struct {
		Followup bool
		ShareName bool
		ShareStatus bool
	}
}

type AIAssistantActionOption struct {
	Key string
	Label string
}

// AIFormOptions are the business objects that opt into the shared form adapter.
// Field definitions themselves still come from the rendered business form.
func AIFormOptions() []AIAssistantActionOption {
	return []AIAssistantActionOption{
		{"客户","客户"}, {"供应商","供应商"}, {"物料","物料"}, {"品牌","品牌"},
		{"机会点","机会点"}, {"线索","线索"}, {"工作事项","工作事项"}, {"工作任务","工作任务"},
		{"产品","产品"}, {"产品版本","产品版本"}, {"物料询价","物料询价"}, {"订单单头","订单单头"},
	}
}

func AIBatchOptions() []AIAssistantActionOption {
	return []AIAssistantActionOption{
		{"/odm/customers","客户"}, {"/odm/suppliers","供应商"}, {"/odm/materials","物料"},
	}
}

func (cfg AIAssistantSettings) AllowsForm(title string) bool {
	return slices.Contains(cfg.FormPrefill, title)
}

func (cfg AIAssistantSettings) AllowsImport(path string) bool {
	return slices.Contains(cfg.BatchImport, path)
}

func SelectAIAssistantActions(options []AIAssistantActionOption, requested []string) []string {
	var selected []string
	for _, option := range options {
		if slices.Contains(requested, option.Key) {
			selected = append(selected, option.Key)
		}
	}
	return selected
}

func (cfg AIAssistantSettings) AllowsAccount(id int64) bool {
	return id > 0 && slices.Contains(cfg.AccountIDs, id)
}

func GetAIAssistantSettings(ctx context.Context) (cfg AIAssistantSettings, serviceEnabled bool, err error) {
	_, values, err := system_model.GetAllSettings(ctx)
	if err != nil {
		return cfg, false, err
	}
	if raw := values[aiAssistantKey]; raw != "" {
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return AIAssistantSettings{}, false, err
		}
	}
	return cfg, values[aiEnabledKey] == "true", nil
}

func SaveAIAssistantSettings(ctx context.Context, cfg AIAssistantSettings) error {
	cfg.Revision = rand.Text()
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return system_model.SetSettings(ctx, map[string]string{aiAssistantKey: string(raw)})
}

// ClaimAILeadDraft is called in the same transaction as the business write.
// Record a status change only; the signed preview is not logged here.
func ClaimAILeadDraft(ctx context.Context, id, leadID, authorID int64, scenario string) (bool, error) {
	return ClaimAIDraft(ctx, id, "lead", leadID, authorID, scenario, "confirmed")
}

func ClaimAIDraft(ctx context.Context, id int64, businessType string, businessID, authorID int64, scenario, newStatus string) (bool, error) {
	result, err := db.GetEngine(ctx).Exec("UPDATE odm_ai_interaction SET status = ? WHERE id = ? AND business_type = ? AND business_id = ? AND initiator_id = ? AND scenario = ? AND status = ?",
		newStatus, id, businessType, businessID, authorID, scenario, "draft")
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

// FinishAIImportAudit records the real importer outcome separately from the model's draft.
func FinishAIImportAudit(ctx context.Context, id, actor int64, status, summary string) error {
	_, err := db.GetEngine(ctx).Exec("UPDATE odm_ai_interaction SET status = ?, query_manifest = ? WHERE id = ? AND initiator_id = ? AND scenario = ? AND status = ?",
		status, summary, id, actor, "assistant_batch_import", "import_started")
	return err
}
