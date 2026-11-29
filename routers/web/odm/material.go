// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"

	"gitea.dev/modules/log"
)

const (
	tplMaterialList templates.TplName = "admin/odm/material_list"
	tplMaterialEdit templates.TplName = "admin/odm/material_edit"
)

// MaterialList renders the material management page.
func MaterialList(ctx *context.Context) {
	page := ctx.FormInt("page")
	if page <= 0 {
		page = 1
	}

	pageSize := setting.UI.Admin.UserPagingNum
	if pageSize <= 0 {
		pageSize = 20
	}

	keyword := ctx.FormTrim("q")
	status := ctx.FormTrim("status")
	categoryID := ctx.FormInt64("category_id")
	supplierID := ctx.FormInt64("supplier_id")

	if status != "" && status != "enabled" && status != "disabled" {
		status = ""
	}

	materials, total, err := odm_service.ListMaterialsForUser(
		ctx,
		ctx.Doer,
		odm_model.MaterialListOptions{
			Keyword:    keyword,
			Status:     status,
			CategoryID: categoryID,
			SupplierID: supplierID,
			Page:       page,
			PageSize:   pageSize,
		},
	)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	categories, _, err := odm_service.ListCategories(
		ctx,
		odm_model.CategoryListOptions{
			Status:   "enabled",
			Page:     1,
			PageSize: 1000,
		},
	)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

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
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "物料管理"
	ctx.Data["Materials"] = materials
	ctx.Data["Categories"] = categories
	ctx.Data["Suppliers"] = suppliers
	ctx.Data["Keyword"] = keyword
	ctx.Data["Status"] = status
	ctx.Data["CategoryID"] = categoryID
	ctx.Data["SupplierID"] = supplierID
	ctx.Data["Total"] = total
	ctx.Data["PageIsAdminODMMaterials"] = true

	ctx.Data["Page"] = context.NewPagerBuilder(ctx).
		TotalCount(total).
		PerPageLimit(pageSize).
		CurPage(page).
		Build()

	ctx.HTML(http.StatusOK, tplMaterialList)
}

// MaterialNew renders the material creation page.
func MaterialNew(ctx *context.Context) {
	categoryID := ctx.FormInt64("category_id")

	log.Info(
		"ODM MaterialNew: URL=%s, categoryID=%d",
		ctx.Req.URL.String(),
		categoryID,
	)

	if err := loadMaterialEditData(ctx, nil, categoryID); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "新增物料"
	ctx.Data["SelectedCategoryID"] = categoryID
	ctx.Data["PageIsAdminODMMaterials"] = true
	ctx.Data["ApprovalSubmitToken"] = odm_service.NewApprovalTraceID()

	ctx.HTML(http.StatusOK, tplMaterialEdit)
}

// MaterialEdit renders the material editing page.
func MaterialEdit(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}

	material, err := odm_service.GetMaterialForUser(ctx, ctx.Doer, id)
	if err != nil {
		ctx.NotFound()
		return
	}

	categoryID := ctx.FormInt64("category_id")
	if categoryID <= 0 {
		categoryID = material.CategoryID
	}

	if err := loadMaterialEditData(ctx, material, categoryID); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "编辑物料"
	ctx.Data["Material"] = material
	ctx.Data["SelectedCategoryID"] = categoryID
	ctx.Data["PageIsAdminODMMaterials"] = true

	ctx.HTML(http.StatusOK, tplMaterialEdit)
}

// loadMaterialEditData loads categories, suppliers and dynamic attributes.

func loadMaterialEditData(
	ctx *context.Context,
	material *odm_model.Material,
	selectedCategoryID int64,
	submitted ...map[int64]string,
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

	ctx.Data["Categories"] = categories
	ctx.Data["Suppliers"] = suppliers

	if selectedCategoryID <= 0 {
		ctx.Data["MaterialAttributeFields"] = []odm_service.WizardAttribute{}
		ctx.Data["PageIsAdminODMMaterials"] = true
		return attachMaterialCategoryOwner(ctx, 0)
	}

	var values []*odm_model.AttributeValue
	if material != nil && material.ID > 0 {
		values, err = odm_model.ListMaterialAttributeValues(ctx, material.ID)
		if err != nil {
			return err
		}
	}
	var input map[int64]string
	if len(submitted) > 0 {
		input = submitted[0]
	}
	var fields []odm_service.WizardAttribute
	if material != nil && material.ID > 0 {
		fields, err = odm_service.EditableAttributeFields(ctx, selectedCategoryID, "material", values, input)
	} else {
		fields, err = odm_service.ProductWizardAttributes(ctx, selectedCategoryID, "material", nil, input)
	}
	if err != nil {
		return err
	}
	ctx.Data["MaterialAttributeFields"] = fields

	ctx.Data["PageIsAdminODMMaterials"] = true

	if err := attachMaterialSchemaForm(ctx, material, selectedCategoryID); err != nil {
		return err
	}

	return attachMaterialCategoryOwner(ctx, selectedCategoryID)
}

// MaterialCreate handles material creation.
func MaterialCreate(ctx *context.Context) {
	var material *odm_model.Material
	input, err := readMaterialInput(ctx)
	if err == nil {
		material, err = odm_service.CreateMaterial(ctx, input)
	}
	if err != nil {
		renderMaterialInputError(ctx, nil, input, err)
		return
	}
	reportApprovalStatus(ctx, "物料创建成功", material.IsApproved)
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/materials")
}

func MaterialUpdate(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	material, err := odm_service.GetMaterialForUser(ctx, ctx.Doer, id)
	if err != nil {
		ctx.NotFound()
		return
	}
	input, err := readMaterialInput(ctx)
	if err == nil {
		err = odm_service.UpdateMaterial(ctx, id, input)
	}
	if err != nil {
		renderMaterialInputError(ctx, material, input, err)
		return
	}
	ctx.Flash.Success("物料更新成功")
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/materials")
}

func renderMaterialInputError(ctx *context.Context, original *odm_model.Material, input odm_service.MaterialInput, inputErr error) {
	material := &odm_model.Material{
		MaterialCode: input.MaterialCode, MaterialName: input.MaterialName, CategoryID: input.CategoryID,
		Specification: input.Specification, Unit: input.Unit, SupplierID: input.SupplierID,
		SupplierMaterialCode: input.SupplierMaterialCode, Brand: input.Brand, ShelfLifeDays: input.ShelfLifeDays,
		PurchasePrice: input.PurchasePrice, Currency: input.Currency, MinPurchaseQty: input.MinPurchaseQty,
		StorageCondition: input.StorageCondition, Status: input.Status, Remark: input.Remark,
		SchemaVersion: input.SchemaVersion, ExtJSON: input.ExtJSON,
	}
	if original != nil {
		material.ID = original.ID
		material.MaterialCode = original.MaterialCode
		material.SchemaVersion = original.SchemaVersion
		material.ExtJSON = original.ExtJSON
		if input.CategoryID == original.CategoryID && original.SchemaVersion > 0 {
			material.SchemaVersion = original.SchemaVersion
			material.ExtJSON = original.ExtJSON
		}
	}
	ctx.Data["ErrorMsg"] = inputErr.Error()
	if err := loadMaterialEditData(ctx, material, input.CategoryID, input.Attributes); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Material"] = material
	ctx.Data["SelectedCategoryID"] = input.CategoryID
	ctx.Data["Title"] = "维护物料"
	ctx.HTML(http.StatusOK, tplMaterialEdit)
}

// MaterialUpdateStatus handles material status changes.
func MaterialUpdateStatus(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}

	if err := odm_service.SetMaterialStatus(
		ctx,
		id,
		ctx.FormTrim("status"),
	); err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/-/admin/odm/materials")
		return
	}

	ctx.Flash.Success("物料状态更新成功")
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/materials")
}

// MaterialDelete handles material deletion.
func MaterialDelete(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}

	if err := odm_service.RemoveMaterial(ctx, id); err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/-/admin/odm/materials")
		return
	}

	ctx.Flash.Success("物料删除成功")
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/materials")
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
		Attributes:           make(map[int64]string),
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

	// Dynamic attribute form field:
	// attributes[ATTRIBUTE_ID]
	for key, values := range ctx.Req.PostForm {
		if !strings.HasPrefix(key, "attributes[") ||
			!strings.HasSuffix(key, "]") {
			continue
		}

		idText := strings.TrimSuffix(
			strings.TrimPrefix(key, "attributes["),
			"]",
		)

		attributeID, err := strconv.ParseInt(idText, 10, 64)
		if err != nil || attributeID <= 0 {
			return input, fmt.Errorf("物料属性参数无效")
		}

		encoded, err := json.Marshal(values)
		if err != nil {
			return input, err
		}

		input.Attributes[attributeID] = string(encoded)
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
	ctx.Data["MaterialAttributeFields"] = []odm_service.WizardAttribute{}
	return nil
}
