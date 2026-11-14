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
)

const (
	tplProductCreate        templates.TplName = "odm/product_create"
	tplProductVersionCreate templates.TplName = "odm/product_version_create"
)

// ProductNew renders the new product creation page.
func ProductNew(ctx *context.Context) {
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

	ctx.Data["Title"] = "创建全新产品"
	ctx.Data["Categories"] = categories

	ctx.HTML(http.StatusOK, tplProductCreate)
}

// ProductCreate handles new product submission.
func ProductCreate(ctx *context.Context) {
	if err := ctx.Req.ParseForm(); err != nil {
		ctx.Flash.Error("读取产品表单失败。", true)
		ctx.Redirect(setting.AppSubURL + "/odm/products/new")
		return
	}

	input := odm_service.ProductInput{
		ProductName:        ctx.FormString("product_name"),
		ProductCode:        ctx.FormString("product_code"),
		CategoryID:         ctx.FormInt64("category_id"),
		Description:        ctx.FormString("description"),
		VersionCode:        ctx.FormString("version_code"),
		VersionName:        ctx.FormString("version_name"),
		VersionDescription: ctx.FormString("version_description"),
		Attributes:         make(map[int64]string),
	}

	// 接收动态属性。
	// 前端字段名称：attributes[属性ID]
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
			ctx.Flash.Error("产品属性参数不正确。", true)
			ctx.Redirect(setting.AppSubURL + "/odm/products/new")
			return
		}

		encoded, err := json.Marshal(values)
		if err != nil {
			ctx.Flash.Error("产品属性数据格式不正确。", true)
			ctx.Redirect(setting.AppSubURL + "/odm/products/new")
			return
		}

		input.Attributes[attributeID] = string(encoded)
	}

	product, err := odm_service.CreateProduct(
		ctx,
		ctx.Doer,
		input,
	)
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(setting.AppSubURL + "/odm/products/new")
		return
	}

	ctx.Flash.Success("产品创建成功。")
	ctx.Redirect(setting.AppSubURL + "/odm/products")

	_ = product
}

// ProductAttributeResponse represents one dynamic product attribute.
type ProductAttributeResponse struct {
	AttributeID   int64  `json:"attribute_id"`
	AttributeCode string `json:"attribute_code"`
	AttributeName string `json:"attribute_name"`
	DataType      string `json:"data_type"`
	Unit          string `json:"unit"`
	Required      bool   `json:"required"`
	Visible       bool   `json:"visible"`
	Editable      bool   `json:"editable"`
	DefaultValue  string `json:"default_value"`
	Options       any    `json:"options"`
}

// ProductAttributes returns the product-level attributes
// configured for a category.
func ProductAttributes(ctx *context.Context) {
	categoryID := ctx.PathParamInt64("id")
	if categoryID <= 0 {
		ctx.JSONError("产品分类ID不正确")
		return
	}

	configurations, err := odm_service.ListCategoryAttributeConfigs(
		ctx,
		categoryID,
	)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	result := make([]ProductAttributeResponse, 0)

	for _, config := range configurations {
		if config.ValueScope != "product" || !config.Visible {
			continue
		}

		attribute, err := odm_service.GetAttribute(ctx, config.AttributeID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}

		if attribute.Status != "enabled" {
			continue
		}

		var options any

		if attribute.OptionsJSON != "" {
			if err := json.Unmarshal(
				[]byte(attribute.OptionsJSON),
				&options,
			); err != nil {
				ctx.ServerErrorAuto(err)
				return
			}
		}

		result = append(result, ProductAttributeResponse{
			AttributeID:   attribute.ID,
			AttributeCode: attribute.AttributeCode,
			AttributeName: attribute.AttributeName,
			DataType:      attribute.DataType,
			Unit:          attribute.Unit,
			Required:      config.Required,
			Visible:       config.Visible,
			Editable:      config.Editable,
			DefaultValue:  attribute.DefaultValue,
			Options:       options,
		})
	}

	ctx.JSON(http.StatusOK, result)
}

// ProductDetail renders the product workspace.
func ProductDetail(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")

	if productID <= 0 {
		ctx.NotFound()
		return
	}

	detail, err := odm_service.GetProductDetail(
		ctx,
		productID,
	)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = detail.Product.ProductName
	ctx.Data["Product"] = detail.Product
	ctx.Data["Repository"] = detail.Repository
	ctx.Data["CreatorName"] = detail.CreatorName
	ctx.Data["ProductAttributes"] = detail.ProductAttributes
	ctx.Data["Versions"] = detail.Versions

	ctx.HTML(
		http.StatusOK,
		templates.TplName("odm/product_detail"),
	)
}
