// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"math/big"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// Estimates are in CNY per BOM unit. They do not write a material purchase
// price or create an inquiry quote. Blank clears an existing estimate.
func normalizeBOMEstimatedPrice(input *BOMLineInput) error {
	input.EstimatedUnitPrice = strings.TrimSpace(input.EstimatedUnitPrice)
	if input.EstimatedUnitPrice == "" {
		return nil
	}
	if !bomQuantityPattern.MatchString(input.EstimatedUnitPrice) {
		return fmt.Errorf("预估单价必须为正数，最多保留6位小数")
	}
	price, ok := new(big.Rat).SetString(input.EstimatedUnitPrice)
	if !ok || price.Sign() <= 0 {
		return fmt.Errorf("预估单价必须大于0；若未知，请留空")
	}
	input.EstimatedUnitPrice = formatCostRat(price)
	return nil
}

// CreateBOMLineWithNewMaterial inserts an enabled, unquoted material immediately.
// The material insert and the BOM draft share the workspace edit transaction;
// the BOM itself still becomes formal only on engineering commit.
func CreateBOMLineWithNewMaterial(ctx context.Context, versionID int64, doer *user_model.User, line BOMLineInput, input MaterialInput, expected WorkspaceExpectation) error {
	if err := ensureCanCreateMaterialInBOM(ctx, doer); err != nil {
		return err
	}
	if line.MaterialID != 0 {
		return fmt.Errorf("请选择已有物料或新建物料，不能同时操作")
	}
	return withBOMWorkspaceEdit(ctx, versionID, doer.ID, expected, func(tx context.Context, workspace *odm_model.CommitWorkspace) error {
		material, err := insertMaterialFromBOM(tx, input, line.Unit)
		if err != nil {
			return err
		}
		line.MaterialID, line.Unit = material.ID, material.Unit
		return createBOMLineChange(tx, workspace, versionID, doer.ID, line)
	})
}

func ensureCanCreateMaterialInBOM(ctx context.Context, doer *user_model.User) error {
	allowed, err := UserHasPerm(ctx, doer, "odm:product:material-add")
	if err != nil {
		return err
	}
	if !allowed || doer == nil {
		return fmt.Errorf("没有从产品工程新增物料的权限")
	}
	return nil
}

// insertMaterialFromBOM is shared by the engineering workspace and the
// planning BOM path. Its caller saves the BOM change in the same transaction.
func insertMaterialFromBOM(tx context.Context, input MaterialInput, unit string) (*odm_model.Material, error) {
	input.Status, input.Currency, input.Unit = "enabled", effectiveQuoteCurrency, unit
	input.normalize()
	if err := input.Validate(true); err != nil {
		return nil, err
	}
	if err := input.validateMeasurementDictionaries(tx, nil); err != nil {
		return nil, err
	}
	if err := validateMaterialReferences(tx, input, 0, 0); err != nil {
		return nil, err
	}
	exists, err := db.GetEngine(tx).Where("material_code = ?", input.MaterialCode).Exist(new(odm_model.Material))
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, fmt.Errorf("物料编码已存在，请从物料库选择")
	}
	extension, err := resolveMaterialExtension(tx, input, nil)
	if err != nil {
		return nil, err
	}
	material := &odm_model.Material{
		MaterialCode: input.MaterialCode, MaterialName: input.MaterialName, CategoryID: input.CategoryID,
		Specification: input.Specification, Unit: input.Unit, Currency: effectiveQuoteCurrency,
		Status: "enabled", InquiryStatus: odm_model.MaterialInquiryPending, IsApproved: true,
		SchemaVersion: extension.Version, ExtJSON: extension.ExtJSON,
	}
	if err := odm_model.CreateMaterial(tx, material); err != nil {
		return nil, err
	}
	return material, nil
}
