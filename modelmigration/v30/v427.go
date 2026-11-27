// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

// leadProductV427 adds the single product (Git repository) binding of a lead.
type leadProductV427 struct {
	ID        int64 `xorm:"pk autoincr"`
	ProductID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
}

func (leadProductV427) TableName() string { return "odm_lead" }

// AddODMLeadProduct adds odm_lead.product_id (PRD/SDD §24.7). A lead whose
// legacy product_version_id points to an existing configuration version gets
// that version's product; a version belongs to exactly one product, so the
// product is unambiguous. Leads whose version no longer exists keep
// product_id = 0 and are listed for manual confirmation by
// docs/cola_plm_doc/演示闭环跟进与测试包/sql/12_lead_ownership_pending.sql.
// product_version_id itself is kept unchanged.
func AddODMLeadProduct(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(leadProductV427)); err != nil {
		return fmt.Errorf("同步线索产品列失败: %w", err)
	}
	if _, err := x.Exec(`UPDATE odm_lead SET product_id = (SELECT v.product_id FROM odm_product_version v WHERE v.id = odm_lead.product_version_id)
WHERE product_id = 0 AND product_version_id > 0
AND EXISTS (SELECT 1 FROM odm_product_version v WHERE v.id = odm_lead.product_version_id AND v.product_id > 0)`); err != nil {
		return fmt.Errorf("回填线索产品失败: %w", err)
	}
	return nil
}
