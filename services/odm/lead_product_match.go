// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// GetLeadForProductMatch validates the business state common to matching and creating.
func GetLeadForProductMatch(ctx context.Context, doer *user_model.User, leadID int64) (*odm_model.Lead, error) {
	allowed, err := UserHasPerm(ctx, doer, "odm:lead:edit")
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, fmt.Errorf("没有编辑线索的权限")
	}
	lead, err := GetReadableLead(ctx, doer, leadID)
	if err != nil {
		return nil, err
	}
	if lead.ProductID > 0 {
		return nil, fmt.Errorf("线索已绑定产品仓库，不能更换")
	}
	if !lead.IsApproved || !odm_model.IsLeadEffectiveStatus(lead.Status) {
		return nil, fmt.Errorf("只有已生效的线索可以匹配产品")
	}
	if err := EnsureBusinessWritable(ctx, "lead", leadID); err != nil {
		return nil, err
	}
	return lead, nil
}

func MatchLeadProduct(ctx context.Context, doer *user_model.User, leadID, productID int64) error {
	if _, err := GetLeadForProductMatch(ctx, doer, leadID); err != nil {
		return err
	}
	if productID <= 0 || EnsureUserCanReadProduct(ctx, doer, productID) != nil {
		return fmt.Errorf("请选择有权查看的产品仓库")
	}
	return db.WithTx(ctx, func(tx context.Context) error {
		return bindLeadProductInTx(tx, doer, leadID, productID)
	})
}

// bindLeadProductInTx uses the same lead/customer lock order as UpdateLead.
func bindLeadProductInTx(ctx context.Context, doer *user_model.User, leadID, productID int64) error {
	if _, err := db.GetEngine(ctx).ID(leadID).SetExpr("id", "id").NoAutoTime().Update(new(odm_model.Lead)); err != nil {
		return err
	}
	lead, err := GetLeadForProductMatch(ctx, doer, leadID)
	if err != nil {
		return err
	}
	if _, err := odm_model.GetCustomerByIDForUpdate(ctx, lead.CustomerID); err != nil {
		return err
	}
	if err := ensureLeadProductUnique(ctx, lead.CustomerID, productID, lead.ID); err != nil {
		return err
	}
	lead.ProductID = productID
	_, err = db.GetEngine(ctx).ID(lead.ID).Cols("product_id").Update(lead)
	return err
}
