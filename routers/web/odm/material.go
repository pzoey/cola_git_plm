// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"strconv"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// loadMaterialEditData loads categories, suppliers and the category Schema form.

func loadMaterialEditData(
	ctx *context.Context,
	material *odm_model.Material,
	selectedCategoryID int64,
) error {
	// 1. 加载物料分类
	categories, _, err := odm_service.ListCategories(
		ctx,
		odm_model.CategoryListOptions{
			Status:   "enabled",
			Page:     1,
			PageSize: 1000,
		},
	)
	if err != nil {
		return err
	}

	// 2. 加载供应商
	suppliers, _, err := odm_service.ListSuppliersForUser(
		ctx,
		ctx.Doer,
		odm_model.SupplierListOptions{
			Status:   "enabled",
			Page:     1,
			PageSize: 1000,
		},
	)
	if err != nil {
		return err
	}

	// 3. 编辑时保留原来关联的分类
	if material != nil && material.CategoryID > 0 {
		found := false
		for _, category := range categories {
			if category.ID == material.CategoryID {
				found = true
				break
			}
		}

		if !found {
			category, err := odm_service.GetCategory(ctx, material.CategoryID)
			if err != nil {
				return err
			}
			categories = append(categories, category)
		}
	}

	// 4. 编辑时保留原来关联的供应商
	if material != nil && material.SupplierID > 0 {
		found := false
		for _, supplier := range suppliers {
			if supplier.ID == material.SupplierID {
				found = true
				break
			}
		}

		if !found {
			supplier, err := odm_service.GetSupplierForUser(ctx, ctx.Doer, material.SupplierID)
			if err != nil {
				return err
			}
			suppliers = append(suppliers, supplier)
		}
	}

	var unit, currency string
	if material != nil {
		unit, currency = material.Unit, material.Currency
	}
	measurement, err := odm_service.MaterialMeasurementOptions(ctx, unit, currency)
	if err != nil {
		return err
	}
	ctx.Data["MaterialMeasurements"] = measurement
	ctx.Data["Categories"] = categories
	ctx.Data["Suppliers"] = suppliers

	if selectedCategoryID <= 0 {
		return attachMaterialCategoryOwner(ctx, 0)
	}

	if err := attachMaterialSchemaForm(ctx, material, selectedCategoryID); err != nil {
		return err
	}

	return attachMaterialCategoryOwner(ctx, selectedCategoryID)
}

// MaterialUpdateStatus enables or disables one material from its detail page.
func MaterialUpdateStatus(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}
	if _, err := odm_service.GetMaterialForUser(ctx, ctx.Doer, id); err != nil {
		ctx.NotFound()
		return
	}
	if err := odm_service.SetMaterialStatus(ctx, id, ctx.FormTrim("status")); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(materialURL(id))
		return
	}
	ctx.Flash.Success("物料状态更新成功")
	ctx.Redirect(materialURL(id))
}

// MaterialDelete removes one material; the service refuses a material that a
// BOM, an inquiry or a product still references.
func MaterialDelete(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}
	if _, err := odm_service.GetMaterialForUser(ctx, ctx.Doer, id); err != nil {
		ctx.NotFound()
		return
	}
	if err := odm_service.RemoveMaterial(ctx, id); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(materialURL(id))
		return
	}
	ctx.Flash.Success("物料删除成功")
	ctx.Redirect(setting.AppSubURL + "/odm/materials")
}

// readMaterialInput reads the material form.
func readMaterialInput(ctx *context.Context) (odm_service.MaterialInput, error) {
	input := odm_service.MaterialInput{
		Model: ctx.FormTrim("model"), Manufacturer: ctx.FormTrim("manufacturer"),
		MaterialCode:         ctx.FormTrim("material_code"),
		MaterialName:         ctx.FormTrim("material_name"),
		CategoryID:           ctx.FormInt64("category_id"),
		Specification:        ctx.FormTrim("specification"),
		Unit:                 ctx.FormTrim("unit"),
		SupplierID:           ctx.FormInt64("supplier_id"),
		SupplierMaterialCode: ctx.FormTrim("supplier_material_code"),
		Brand:                ctx.FormTrim("brand"),
		ShelfLifeDays:        ctx.FormInt("shelf_life_days"),
		Currency:             ctx.FormTrim("currency"),
		StorageCondition:     ctx.FormTrim("storage_condition"),
		Status:               ctx.FormTrim("status"),
		Remark:               ctx.FormTrim("remark"),
		CreatedBy:            ctx.Doer.ID,
		SubmitToken:          ctx.FormString("submit_token"),
	}

	if err := ctx.Req.ParseForm(); err != nil {
		return input, err
	}
	input.ExtForm = ctx.Req.PostForm

	if price, err := strconv.ParseFloat(ctx.FormTrim("purchase_price"), 64); err == nil {
		input.PurchasePrice = price
	} else if ctx.FormTrim("purchase_price") != "" {
		return input, err
	}

	if quantity, err := strconv.ParseFloat(ctx.FormTrim("min_purchase_qty"), 64); err == nil {
		input.MinPurchaseQty = quantity
	} else if ctx.FormTrim("min_purchase_qty") != "" {
		return input, err
	}

	return input, nil
}

func attachMaterialCategoryOwner(ctx *context.Context, categoryID int64) error {
	owner, err := odm_service.GetMaterialCategoryOwner(ctx, categoryID)
	if err != nil {
		return err
	}
	ctx.Data["MaterialCategoryOwner"] = owner
	return nil
}

func attachMaterialSchemaForm(ctx *context.Context, material *odm_model.Material, selectedCategoryID int64) error {
	section, err := odm_service.MaterialExtForm(ctx, material, selectedCategoryID, ctx.Req.PostForm, nil)
	if err != nil {
		return err
	}
	if section == nil {
		return nil
	}
	ctx.Data["MaterialUseSchema"] = true
	ctx.Data["MaterialExtSection"] = section
	return nil
}
