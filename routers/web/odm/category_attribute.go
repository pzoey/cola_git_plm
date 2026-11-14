package odm

import (
	"net/http"
	"strconv"

	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"

	odm_model "gitea.dev/models/odm"
)

const (
	tplCategoryAttribute templates.TplName = "admin/odm/category_attribute"
)

func CategoryAttribute(ctx *context.Context) {
	categoryID := ctx.PathParamInt64("id")
	if categoryID <= 0 {
		ctx.NotFound()
		return
	}

	// 查询真实产品分类
	category, err := odm_service.GetCategory(ctx, categoryID)
	if err != nil {
		ctx.NotFound()
		return
	}

	// 查询当前分类已装配的属性
	configurations, err := odm_service.ListCategoryAttributeConfigs(ctx, categoryID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	// 查询属性定义库中尚未装配的可用属性
	availableAttributes, err := odm_service.ListAvailableCategoryAttributes(ctx, categoryID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "分类属性配置"
	ctx.Data["CategoryID"] = categoryID
	ctx.Data["Category"] = category
	ctx.Data["Mappings"] = configurations
	ctx.Data["AvailableAttributes"] = availableAttributes

	ctx.Data["PageIsAdminODMAttributes"] = true

	ctx.HTML(http.StatusOK, tplCategoryAttribute)
}

// CategoryAttributeCreate saves the complete category attribute configuration.
func CategoryAttributeCreate(ctx *context.Context) {
	categoryID := ctx.PathParamInt64("id")
	if categoryID <= 0 {
		ctx.NotFound()
		return
	}

	// 查询当前分类，判断是产品分类还是物料分类
	category, err := odm_service.GetCategory(ctx, categoryID)
	if err != nil {
		ctx.NotFound()
		return
	}

	if err := ctx.Req.ParseForm(); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	// Log all received form fields.
	log.Info(
		"ODM category attribute raw form: PostForm=%+v, Form=%+v",
		ctx.Req.PostForm,
		ctx.Req.Form,
	)

	// Read attribute IDs.
	attributeIDs := ctx.Req.Form["attribute_id[]"]

	log.Info(
		"ODM category attribute save: categoryID=%d, attributeIDs=%v",
		categoryID,
		attributeIDs,
	)

	if len(attributeIDs) == 0 {
		ctx.Flash.Error("没有接收到属性配置", true)
		ctx.Redirect(categoryAttributeURL(categoryID))
		return
	}

	inputs := make([]odm_service.CategoryAttributeInput, 0, len(attributeIDs))

	for index, rawID := range attributeIDs {
		attributeID, err := strconv.ParseInt(rawID, 10, 64)
		if err != nil || attributeID <= 0 {
			ctx.Flash.Error("属性ID不正确", true)
			ctx.Redirect(categoryAttributeURL(categoryID))
			return
		}

		input := odm_service.CategoryAttributeInput{
			AttributeID: attributeID,
			ValueScope:  ctx.FormTrim("value_scope_" + rawID),
			Required:    ctx.FormBool("required_" + rawID),
			Visible:     ctx.FormBool("visible_" + rawID),
			Editable:    ctx.FormBool("editable_" + rawID),
			SortOrder:   ctx.FormInt("sort_order_" + rawID),
		}

		if input.ValueScope == "" {
			if category.CategoryType == odm_model.CategoryTypeMaterial {
				input.ValueScope = "material"
			} else {
				input.ValueScope = "product"
			}
		}

		if input.SortOrder <= 0 {
			input.SortOrder = index + 1
		}

		inputs = append(inputs, input)
	}

	if err := odm_service.SaveCategoryAttributeConfigs(
		ctx,
		categoryID,
		inputs,
	); err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(categoryAttributeURL(categoryID))
		return
	}

	ctx.Flash.Success("分类属性配置保存成功")
	ctx.Redirect(categoryAttributeURL(categoryID))
}

// CategoryAttributeUpdate is kept as a compatibility handler.
// The page submits the complete configuration through CategoryAttributeCreate.
func CategoryAttributeUpdate(ctx *context.Context) {
	CategoryAttributeCreate(ctx)
}

// CategoryAttributeDelete removes an attribute from a category.
func CategoryAttributeDelete(ctx *context.Context) {
	categoryID := ctx.PathParamInt64("id")
	attributeID := ctx.FormInt64("attribute_id")

	if categoryID <= 0 || attributeID <= 0 {
		ctx.NotFound()
		return
	}

	configurations, err := odm_service.ListCategoryAttributeConfigs(ctx, categoryID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	inputs := make([]odm_service.CategoryAttributeInput, 0, len(configurations))

	found := false

	for _, config := range configurations {
		if config.AttributeID == attributeID {
			found = true
			continue
		}

		inputs = append(inputs, odm_service.CategoryAttributeInput{
			AttributeID: config.AttributeID,
			ValueScope:  config.ValueScope,
			Required:    config.Required,
			Visible:     config.Visible,
			Editable:    config.Editable,
			SortOrder:   config.SortOrder,
		})
	}

	if !found {
		ctx.NotFound()
		return
	}

	if err := odm_service.SaveCategoryAttributeConfigs(
		ctx,
		categoryID,
		inputs,
	); err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(categoryAttributeURL(categoryID))
		return
	}

	ctx.Flash.Success("分类属性移除成功")
	ctx.Redirect(categoryAttributeURL(categoryID))
}

func categoryAttributeURL(categoryID int64) string {
	return setting.AppSubURL + "/-/admin/odm/categories/" +
		strconv.FormatInt(categoryID, 10) + "/attributes"
}
