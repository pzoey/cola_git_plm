package odm

import (
	"encoding/json"
	"net/http"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const (
	tplAttributeList templates.TplName = "odm/attribute_list"
	tplAttributeEdit templates.TplName = "odm/attribute_form"
)

// attributeView is the presentation model used by attribute_edit.tmpl.
type attributeView struct {
	*odm_model.Attribute
	Options    []odm_service.AttributeOption
	Validation odm_service.AttributeValidation
}

// AttributeList renders the attribute definition list.
func AttributeList(ctx *context.Context) {
	page := ctx.FormInt("page")
	if page <= 0 {
		page = 1
	}

	pageSize := setting.UI.Admin.UserPagingNum
	if pageSize <= 0 {
		pageSize = 20
	}

	keyword := ctx.FormTrim("q")
	dataType := ctx.FormTrim("data_type")
	status := ctx.FormTrim("status")

	attributes, total, err := odm_service.ListAttributes(ctx, odm_model.AttributeListOptions{
		Keyword:  keyword,
		DataType: dataType,
		Status:   status,
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	enabledCount, err := odm_service.CountAttributes(ctx, "enabled")
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	disabledCount, err := odm_service.CountAttributes(ctx, "disabled")
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "属性定义库"
	ctx.Data["Attributes"] = attributes
	ctx.Data["Keyword"] = keyword
	ctx.Data["DataType"] = dataType
	ctx.Data["Status"] = status
	ctx.Data["Total"] = total
	ctx.Data["EnabledCount"] = enabledCount
	ctx.Data["DisabledCount"] = disabledCount

	ctx.Data["PageIsODMAttributes"] = true

	ctx.Data["Page"] = context.NewPagerBuilder(ctx).
		TotalCount(total).
		PerPageLimit(pageSize).
		CurPage(page).
		Build()

	ctx.HTML(http.StatusOK, tplAttributeList)
}

// AttributeNew renders the attribute creation page.
func AttributeNew(ctx *context.Context) {
	ctx.Data["Title"] = "新增属性"
	ctx.Data["PageIsODMAttributes"] = true
	ctx.HTML(http.StatusOK, tplAttributeEdit)
}

// AttributeEdit renders the attribute editing page.
func AttributeEdit(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}

	attribute, err := odm_service.GetAttribute(ctx, id)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	view, err := buildAttributeView(attribute)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "编辑属性"
	ctx.Data["Attribute"] = view
	ctx.Data["PageIsODMAttributes"] = true
	ctx.HTML(http.StatusOK, tplAttributeEdit)
}

// AttributeCreate handles attribute creation.
func AttributeCreate(ctx *context.Context) {
	input := readAttributeInput(ctx)
	// A new attribute starts enabled; disabling has its own button.
	input.Status = "enabled"

	if err := odm_service.CreateAttribute(ctx, ctx.Doer.ID, input); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(setting.AppSubURL + "/odm/attributes/new")
		return
	}

	ctx.Flash.Success("属性创建成功")
	ctx.Redirect(setting.AppSubURL + "/odm/attributes")
}

// AttributeUpdate handles attribute updates.
func AttributeUpdate(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}

	attribute, err := odm_service.GetAttribute(ctx, id)
	if err != nil {
		ctx.NotFound()
		return
	}

	input := readAttributeInput(ctx)
	// Enabling or disabling has its own button; editing keeps the status.
	input.Status = attribute.Status

	if err := odm_service.UpdateAttribute(ctx, id, input); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(setting.AppSubURL + "/odm/attributes/" + ctx.PathParam("id") + "/edit")
		return
	}

	ctx.Flash.Success("属性更新成功")
	ctx.Redirect(setting.AppSubURL + "/odm/attributes")
}

// AttributeUpdateStatus handles enabling and disabling attributes.
func AttributeUpdateStatus(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}

	status := ctx.FormTrim("status")

	if err := odm_service.SetAttributeStatus(ctx, id, status); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(setting.AppSubURL + "/odm/attributes")
		return
	}

	ctx.Flash.Success("属性状态更新成功")
	ctx.Redirect(setting.AppSubURL + "/odm/attributes")
}

// readAttributeInput converts the HTML form into a service input.
func readAttributeInput(ctx *context.Context) odm_service.AttributeInput {
	input := odm_service.AttributeInput{
		AttributeCode: ctx.FormTrim("attribute_code"),
		AttributeName: ctx.FormTrim("attribute_name"),
		DataType:      ctx.FormTrim("data_type"),
		Description:   ctx.FormTrim("description"),
		Unit:          ctx.FormTrim("unit"),
		DefaultValue:  ctx.FormTrim("default_value"),
		Status:        ctx.FormTrim("status"),
	}

	values := ctx.FormStrings("option_value[]")
	labels := ctx.FormStrings("option_label[]")

	for i, value := range values {
		if i >= len(labels) {
			break
		}

		input.Options = append(input.Options, odm_service.AttributeOption{
			Value: value,
			Label: labels[i],
		})
	}

	input.Validation = odm_service.AttributeValidation{
		MinValue:      ctx.FormTrim("min_value"),
		MaxValue:      ctx.FormTrim("max_value"),
		DecimalPlaces: ctx.FormInt("decimal_places"),
		MinLength:     ctx.FormInt("min_length"),
		MaxLength:     ctx.FormInt("max_length"),
	}

	return input
}

// buildAttributeView decodes JSON fields for template rendering.
func buildAttributeView(
	attribute *odm_model.Attribute,
) (*attributeView, error) {
	view := &attributeView{
		Attribute: attribute,
	}

	if attribute.OptionsJSON != "" {
		if err := json.Unmarshal(
			[]byte(attribute.OptionsJSON),
			&view.Options,
		); err != nil {
			return nil, err
		}
	}

	if attribute.ValidationJSON != "" {
		if err := json.Unmarshal(
			[]byte(attribute.ValidationJSON),
			&view.Validation,
		); err != nil {
			return nil, err
		}
	}

	return view, nil
}
