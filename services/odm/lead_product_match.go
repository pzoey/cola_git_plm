// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"

	"xorm.io/builder"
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

// ListLeadProductMatchCandidates filters before pagination. Do not display
// products from other opportunities as selectable merely because the viewer
// can read them there.
func ListLeadProductMatchCandidates(ctx context.Context, doer *user_model.User, projectID int64, keyword string, page, size int) ([]*odm_model.Product, int64, error) {
	if projectID <= 0 {
		return nil, 0, fmt.Errorf("产品必须从有效机会点下的线索绑定")
	}
	scope, err := DataScopeCond(ctx, doer, "product")
	if err != nil {
		return nil, 0, err
	}
	otherProjects := builder.Select("product_id").From("odm_lead").
		Where(builder.And(builder.Gt{"product_id": 0, "project_id": 0}, builder.Neq{"project_id": projectID}))
	eligible := builder.NotIn("id", otherProjects)
	if scope != nil {
		eligible = builder.And(scope, eligible)
	}
	return odm_model.ListProductsScoped(ctx, eligible, keyword, page, size, "alphabetically")
}

func MatchLeadProduct(ctx context.Context, doer *user_model.User, leadID, productID int64) error {
	if _, err := GetLeadForProductMatch(ctx, doer, leadID); err != nil {
		return err
	}
	if productID <= 0 || EnsureUserCanReadProduct(ctx, doer, productID) != nil {
		return fmt.Errorf("请选择有权查看的产品仓库")
	}
	err := db.WithTx(ctx, func(tx context.Context) error {
		return bindLeadProductInTx(tx, doer, leadID, productID)
	})
	if err == nil {
		syncProductGitAccessAfterChange(ctx, productID)
	}
	return err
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
	if err := ensureLeadProductProject(ctx, doer, lead.ProjectID, productID); err != nil {
		return err
	}
	if err := ensureLeadProductUnique(ctx, lead.CustomerID, productID, lead.ID); err != nil {
		return err
	}
	lead.ProductID = productID
	_, err = db.GetEngine(ctx).ID(lead.ID).Cols("product_id").Update(lead)
	return err
}

// ensureLeadProductProject guards new access-granting links. In particular, a
// user who can read a product cannot grant it to another opportunity merely
// by matching its ID on an editable lead. Historical links are left intact.
func ensureLeadProductProject(ctx context.Context, doer *user_model.User, projectID, productID int64) error {
	if productID <= 0 {
		return nil
	}
	if projectID <= 0 || doer == nil || doer.ID <= 0 {
		return fmt.Errorf("产品必须从有效机会点下的线索绑定")
	}
	scope, err := ResolveDataScope(ctx, doer, "project")
	if err != nil {
		return err
	}
	if err := EnsureCanReadProject(ctx, doer, projectID); err != nil {
		return err
	}
	if !scope.SystemAdmin {
		ok, err := projectTeamCanRead(ctx, doer, projectID)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("仅所属机会点团队可在线索上绑定产品")
		}
	}
	// Serialize competing links even if they belong to different customers.
	if _, err := db.GetEngine(ctx).ID(productID).NoAutoTime().SetExpr("id", "id").Update(new(odm_model.Product)); err != nil {
		return err
	}
	otherProject, err := db.GetEngine(ctx).
		Where("product_id = ? AND project_id > 0 AND project_id <> ?", productID, projectID).
		Exist(new(odm_model.Lead))
	if err != nil {
		return err
	}
	if otherProject {
		return fmt.Errorf("该产品已归属其他机会点，请派生为独立产品后再绑定")
	}
	return nil
}
