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
	AccountIDs []int64
	Lead struct {
		Followup bool
		ShareName bool
		ShareStatus bool
	}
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
