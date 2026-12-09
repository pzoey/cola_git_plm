// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

func isUnboundScheme(version *odm_model.ProductVersion) bool {
	return version != nil && version.BranchID == 0 && version.BranchName == ""
}

// CanEditPlanningBOM describes only the scheme state, not user permissions.
// A sibling scheme may already be in engineering in the very same repo.
func CanEditPlanningBOM(version *odm_model.ProductVersion) bool {
	return isUnboundScheme(version) && version.ActiveWorkspaceID == 0 && version.ActiveReleaseID == 0 &&
		(version.VersionStatus == odm_model.ProductVersionStatusDraft || version.VersionStatus == odm_model.ProductVersionStatusDiscussing)
}

type PlanningBOMChange struct {
	Operation   string
	BOMID       int64
	Revision    int64
	Line        BOMLineInput
	NewMaterial *MaterialInput
	Reason      string
}

// SavePlanningBOM writes the BOM itself and its complete business history.
// It deliberately cannot be routed into the engineering workspace workflow.
func SavePlanningBOM(ctx context.Context, doer *user_model.User, productID, versionID int64, change PlanningBOMChange) error {
	if doer == nil || doer.ID <= 0 || !doer.IsActive || doer.ProhibitLogin {
		return fmt.Errorf("当前用户无效")
	}
	allowed, err := UserHasPerm(ctx, doer, "odm:product:bom-edit")
	if err != nil {
		return err
	}
	if !allowed {
		return fmt.Errorf("没有编辑物料清单的权限")
	}
	if err := EnsureUserCanWriteProductVersion(ctx, doer, productID, versionID); err != nil {
		return err
	}
	change.Reason = strings.TrimSpace(change.Reason)
	if utf8.RuneCountInString(change.Reason) > 500 {
		return fmt.Errorf("变更说明不能超过 500 字")
	}
	if change.NewMaterial != nil {
		if change.Operation != odm_model.BOMOperationCreate || change.Line.MaterialID != 0 {
			return fmt.Errorf("仅新增明细时可新建物料，不能同时选择已有物料")
		}
		if err := ensureCanCreateMaterialInBOM(ctx, doer); err != nil {
			return err
		}
	}

	// Confirmation takes this same row lock, so its frozen BOM is exactly
	// the one committed before confirmation, even across server processes.
	err = odm_model.WithProductVersionCoordination(ctx, versionID, func(tx context.Context, version *odm_model.ProductVersion) error {
		if version.ProductID != productID {
			return ErrProductNotExist
		}
		if !CanEditPlanningBOM(version) {
			return fmt.Errorf("方案已确认或进入工程阶段，不能直接修改物料清单")
		}
		if change.Revision < 0 || version.CoordinationRevision-1 != change.Revision {
			return fmt.Errorf("方案或物料清单已被更新，请刷新后再试")
		}
		if err := EnsureUserCanWriteProductVersion(tx, doer, productID, versionID); err != nil {
			return err
		}
		before, err := schemeState(tx, version)
		if err != nil {
			return err
		}

		materialID, err := applyPlanningBOMChange(tx, doer, version, change)
		if err != nil {
			return err
		}
		description := BOMOperationLabel(change.Operation) + " BOM 明细"
		if material, err := odm_model.GetMaterialByID(tx, materialID); err == nil {
			description += "：" + material.MaterialCode + " " + material.MaterialName
		}
		if change.Reason != "" {
			description += "；" + change.Reason
		}
		return recordSchemeSnapshot(tx, version, doer.ID, "bom_"+change.Operation, description, before)
	})
	if errors.Is(err, errPlanningBOMUnchanged) {
		return nil
	}
	return err
}

var errPlanningBOMUnchanged = errors.New("planning BOM unchanged")

func applyPlanningBOMChange(ctx context.Context, doer *user_model.User, version *odm_model.ProductVersion, change PlanningBOMChange) (int64, error) {
	in := change.Line
	switch change.Operation {
	case odm_model.BOMOperationCreate:
		if change.BOMID != 0 {
			return 0, fmt.Errorf("新增 BOM 明细参数不正确")
		}
		if change.NewMaterial != nil {
			material, err := insertMaterialFromBOM(ctx, *change.NewMaterial, in.Unit)
			if err != nil {
				return 0, err
			}
			in.MaterialID, in.Unit = material.ID, material.Unit
		}
		if err := normalizeBOMLineInput(&in); err != nil {
			return 0, err
		}
		if err := lockInquiryMaterial(ctx, in.MaterialID); err != nil {
			return 0, err
		}
		var material *odm_model.Material
		var err error
		if change.NewMaterial == nil {
			material, err = GetMaterialForUser(ctx, doer, in.MaterialID)
		} else {
			material, err = odm_model.GetMaterialByID(ctx, in.MaterialID)
		}
		if err != nil {
			return 0, err
		}
		if material.Status != "enabled" {
			return 0, fmt.Errorf("停用物料不能用于新增BOM")
		}
		in.Unit, err = validateBOMUnit(ctx, in.Unit, "")
		if err != nil {
			return 0, err
		}
		used, err := db.GetEngine(ctx).Where("product_version_id = ? AND material_id = ?", version.ID, in.MaterialID).Exist(new(odm_model.BOM))
		if err != nil {
			return 0, err
		}
		if used {
			return 0, fmt.Errorf("该物料已经存在于当前BOM中")
		}
		_, err = db.GetEngine(ctx).Insert(&odm_model.BOM{
			ProductVersionID: version.ID, MaterialID: in.MaterialID, Quantity: in.Quantity,
			Unit: in.Unit, Remark: in.Remark, EstimatedUnitPrice: in.EstimatedUnitPrice,
		})
		return in.MaterialID, err

	case odm_model.BOMOperationUpdate, odm_model.BOMOperationDelete:
		row, err := odm_model.GetBOMByID(ctx, change.BOMID)
		if err != nil {
			return 0, err
		}
		if row.ProductVersionID != version.ID {
			return 0, fmt.Errorf("BOM 明细不属于当前方案")
		}
		if change.Operation == odm_model.BOMOperationDelete {
			n, err := db.GetEngine(ctx).ID(row.ID).Where("product_version_id = ?", version.ID).Delete(new(odm_model.BOM))
			if err != nil {
				return 0, err
			}
			if n != 1 {
				return 0, fmt.Errorf("BOM 明细已变化，请刷新后再试")
			}
			return row.MaterialID, nil
		}

		if in.MaterialID != 0 && in.MaterialID != row.MaterialID {
			return 0, fmt.Errorf("不能直接更换 BOM 明细的物料")
		}
		in.MaterialID = row.MaterialID
		if err := normalizeBOMLineInput(&in); err != nil {
			return 0, err
		}
		in.Unit, err = validateBOMUnit(ctx, in.Unit, row.Unit)
		if err != nil {
			return 0, err
		}
		oldQty, oldOK := new(big.Rat).SetString(row.Quantity)
		newQty, newOK := new(big.Rat).SetString(in.Quantity)
		if oldOK && newOK && oldQty.Cmp(newQty) == 0 && row.Unit == in.Unit &&
			row.Remark == in.Remark && row.EstimatedUnitPrice == in.EstimatedUnitPrice {
			return 0, errPlanningBOMUnchanged
		}
		n, err := db.GetEngine(ctx).ID(row.ID).Where("product_version_id = ?", version.ID).
			Cols("quantity", "unit", "remark", "estimated_unit_price").Update(&odm_model.BOM{
			Quantity: in.Quantity, Unit: in.Unit, Remark: in.Remark, EstimatedUnitPrice: in.EstimatedUnitPrice,
		})
		if err != nil {
			return 0, err
		}
		if n != 1 {
			return 0, fmt.Errorf("BOM 明细已变化，请刷新后再试")
		}
		return row.MaterialID, nil
	default:
		return 0, fmt.Errorf("不支持的 BOM 操作")
	}
}
