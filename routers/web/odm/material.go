// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"encoding/json"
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

	materials, total, err := odm_service.ListMaterials(
		ctx,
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
			Status:       "enabled",
			CategoryType: odm_model.CategoryTypeMaterial,
			Page:         1,
			PageSize:     1000,
		},
	)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	suppliers, _, err := odm_service.ListSuppliers(
		ctx,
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

	ctx.HTML(http.StatusOK, tplMaterialEdit)
}

// MaterialEdit renders the material editing page.
func MaterialEdit(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}

	material, err := odm_service.GetMaterial(ctx, id)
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

	ctx.HTML(http.StatusOK, tplMaterialEdit)

	ctx.Data["Title"] = "编辑物料"
	ctx.Data["Material"] = material
	ctx.Data["PageIsAdminODMMaterials"] = true

	ctx.HTML(http.StatusOK, tplMaterialEdit)
}

// loadMaterialEditData loads categories, suppliers and dynamic attributes.

func loadMaterialEditData(
	ctx *context.Context,
	material *odm_model.Material,
	selectedCategoryID int64,
) error {
	// 1. 加载物料分类
	categories, _, err := odm_service.ListCategories(
		ctx,
		odm_model.CategoryListOptions{
			Status:       "enabled",
			CategoryType: odm_model.CategoryTypeMaterial,
			Page:         1,
			PageSize:     1000,
		},
	)
	if err != nil {
		return err
	}

	// 2. 加载供应商
	suppliers, _, err := odm_service.ListSuppliers(
		ctx,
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
			supplier, err := odm_service.GetSupplier(ctx, material.SupplierID)
			if err != nil {
				return err
			}
			suppliers = append(suppliers, supplier)
		}
	}

	ctx.Data["Categories"] = categories
	ctx.Data["Suppliers"] = suppliers

	// 5. 根据选中的分类加载动态属性
	// 注意：新增物料时 material == nil，也必须执行这里。
	if selectedCategoryID > 0 {
		configurations, err := odm_service.ListCategoryAttributeConfigs(
			ctx,
			selectedCategoryID,
		)
		if err != nil {
			return err
		}

		log.Info(
			"ODM Material: selectedCategoryID=%d, configurations=%d",
			selectedCategoryID,
			len(configurations),
		)

		for _, config := range configurations {
			log.Info(
				"ODM Material Attribute: ID=%d, Name=%s, Scope=%s, Visible=%v, Required=%v",
				config.AttributeID,
				config.AttributeName,
				config.ValueScope,
				config.Visible,
				config.Required,
			)
		}

		attributes := make([]odm_service.CategoryAttributeConfig, 0)

		for _, config := range configurations {
			if config.ValueScope != "material" || !config.Visible {
				continue
			}

			attribute, err := odm_service.GetAttribute(ctx, config.AttributeID)
			if err != nil {
				return err
			}

			if attribute.Status != "enabled" {
				continue
			}

			attributes = append(attributes, config)
		}

		ctx.Data["MaterialAttributes"] = attributes

		log.Info(
			"ODM Material: rendered attributes count=%d",
			len(attributes),
		)
	}

	// 6. 只有编辑已有物料时，才加载历史属性值
	if material != nil {
		values, err := odm_model.ListMaterialAttributeValues(
			ctx,
			material.ID,
		)
		if err != nil {
			return err
		}

		attributeValues := make(map[int64]string)

		for _, value := range values {
			var items []string

			if err := json.Unmarshal(
				[]byte(value.ValueJSON),
				&items,
			); err == nil {
				attributeValues[value.AttributeID] = strings.Join(items, ",")
			} else {
				attributeValues[value.AttributeID] = value.ValueJSON
			}
		}

		ctx.Data["MaterialAttributeValues"] = attributeValues
	}

	ctx.Data["PageIsAdminODMMaterials"] = true

	return nil
}

// MaterialCreate handles material creation.
func MaterialCreate(ctx *context.Context) {
	input, err := readMaterialInput(ctx)
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/-/admin/odm/materials/new")
		return
	}

	if err := odm_service.CreateMaterial(ctx, input); err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/-/admin/odm/materials/new")
		return
	}

	ctx.Flash.Success("物料创建成功")
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/materials")
}

// MaterialUpdate handles material updates.
func MaterialUpdate(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}

	input, err := readMaterialInput(ctx)
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/-/admin/odm/materials/" + ctx.PathParam("id") + "/edit")
		return
	}

	if err := odm_service.UpdateMaterial(ctx, id, input); err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/-/admin/odm/materials/" + ctx.PathParam("id") + "/edit")
		return
	}

	ctx.Flash.Success("物料更新成功")
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/materials")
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
	}

	if err := ctx.Req.ParseForm(); err != nil {
		return input, err
	}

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
	for key, values := range ctx.Req.Form {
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
			return input, err
		}

		encoded, err := json.Marshal(values)
		if err != nil {
			return input, err
		}

		input.Attributes[attributeID] = string(encoded)
	}

	return input, nil
}
