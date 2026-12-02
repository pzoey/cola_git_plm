// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const (
	tplAdminTaskTypes    templates.TplName = "odm/task_types"
	tplAdminSchemaList   templates.TplName = "odm/schema_list"
	tplAdminSchemaDetail templates.TplName = "odm/schema_detail"
)

func adminSchemaBaseURL() string { return setting.AppSubURL + "/odm/schemas" }

func adminSchemaCategoryURL(objectType string, categoryID int64) string {
	return fmt.Sprintf("%s/%s/%d", adminSchemaBaseURL(), objectType, categoryID)
}

func adminSchemaVersionURL(objectType string, categoryID int64, version int) string {
	return fmt.Sprintf("%s?version=%d", adminSchemaCategoryURL(objectType, categoryID), version)
}

// AdminTaskTypes lists task categories (SDD §15.3.1).
func AdminTaskTypes(ctx *context.Context) {
	types, err := odm_model.ListTaskTypes(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "任务分类"
	ctx.Data["PageIsODMTaskTypes"] = true
	ctx.Data["TaskTypes"] = types
	ctx.HTML(http.StatusOK, tplAdminTaskTypes)
}

// AdminTaskTypeSave creates or updates a task category.
func AdminTaskTypeSave(ctx *context.Context) {
	err := odm_service.SaveTaskType(ctx, odm_service.TaskTypeInput{
		ID: ctx.FormInt64("id"), Code: ctx.FormTrim("code"), Name: ctx.FormTrim("name"),
		Description: ctx.FormTrim("description"), Enabled: ctx.FormString("status") != "disabled",
		SortOrder: ctx.FormInt("sort_order"), OperatorID: ctx.Doer.ID,
	})
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("任务分类已保存")
	}
	ctx.Redirect(setting.AppSubURL + "/odm/task-types")
}

// AdminSchemaList shows requirement and task categories with their schema state.
func AdminSchemaList(ctx *context.Context) {
	requirementCategories, err := odm_service.ListSchemaCategories(ctx, odm_model.SchemaObjectRequirement)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	taskCategories, err := odm_service.ListSchemaCategories(ctx, odm_model.SchemaObjectTask)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	materialCategories, err := odm_service.ListSchemaCategories(ctx, odm_model.SchemaObjectMaterial)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	productCategories, err := odm_service.ListSchemaCategories(ctx, odm_model.SchemaObjectProduct)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	productVersionCategories, err := odm_service.ListSchemaCategories(ctx, odm_model.SchemaObjectProductVersion)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "分类 Schema"
	ctx.Data["PageIsODMSchemas"] = true
	// Five tables share one page size; each keeps its own page parameter.
	ctx.Data["RequirementCategories"], ctx.Data["RequirementPager"] = paginateList(ctx, "schema", "requirement_page", requirementCategories)
	ctx.Data["TaskCategories"], ctx.Data["TaskPager"] = paginateList(ctx, "schema", "task_page", taskCategories)
	ctx.Data["MaterialCategories"], ctx.Data["MaterialPager"] = paginateList(ctx, "schema", "material_page", materialCategories)
	ctx.Data["ProductCategories"], ctx.Data["ProductPager"] = paginateList(ctx, "schema", "product_page", productCategories)
	ctx.Data["ProductVersionCategories"], ctx.Data["ProductVersionPager"] = paginateList(ctx, "schema", "product_version_page", productVersionCategories)
	ctx.HTML(http.StatusOK, tplAdminSchemaList)
}

// AdminSchemaInitialize adds missing standard versions from the repository files.
func AdminSchemaInitialize(ctx *context.Context) {
	result, err := odm_service.ApplyStandardSchemas(ctx, ctx.Doer.ID)
	switch {
	case err != nil:
		ctx.Flash.Error(err.Error())
	case len(result.Inserted) == 0:
		ctx.Flash.Info("没有需要补齐的标准版本，现有配置未改动")
	default:
		ctx.Flash.Success("已补齐标准版本：" + strings.Join(result.Inserted, "、"))
	}
	ctx.Redirect(adminSchemaBaseURL())
}

func schemaCategoryFromPath(ctx *context.Context) (*odm_service.SchemaCategory, bool) {
	objectType := ctx.PathParam("object_type")
	if !odm_model.IsValidSchemaObjectType(objectType) {
		ctx.NotFound()
		return nil, false
	}
	category, err := odm_service.GetSchemaCategory(ctx, objectType, ctx.PathParamInt64("category_id"))
	if err != nil {
		ctx.NotFound()
		return nil, false
	}
	return category, true
}

// schemaDetailState is what a POST action may hand back to the detail page
// instead of redirecting, so typed JSON or preview values are not lost.
type schemaDetailState struct {
	EditorJSON    string
	SchemaErrors  []string
	Warnings      []string
	CheckPassed   bool
	PreviewValues map[string]any
	PreviewErrors odm_service.FieldErrors
	PreviewOK     bool
	PreviewJSON   string
}

func schemaErrorList(err error) []string {
	var schemaErrs odm_service.SchemaErrors
	if errors.As(err, &schemaErrs) {
		return schemaErrs
	}
	return []string{err.Error()}
}

func renderSchemaDetail(ctx *context.Context, category *odm_service.SchemaCategory, version int, state *schemaDetailState) {
	versions, err := odm_model.ListSchemaDefinitions(ctx, category.ObjectType, category.ID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	// Without ?version= show the active version, else the newest one.
	if version == 0 {
		version = category.ActiveVersion
	}
	var selected *odm_model.SchemaDefinition
	for _, item := range versions {
		if item.Version == version {
			selected = item
		}
	}
	if selected == nil && version == 0 && len(versions) > 0 {
		selected = versions[0]
	}
	if state == nil {
		state = &schemaDetailState{}
	}
	ctx.Data["Title"] = category.Name + " · 分类 Schema"
	ctx.Data["PageIsODMSchemas"] = true
	ctx.Data["Category"] = category
	ctx.Data["ObjectLabel"] = odm_service.SchemaObjectLabel(category.ObjectType)
	ctx.Data["Versions"] = versions
	ctx.Data["Selected"] = selected
	ctx.Data["State"] = state
	ctx.Data["SchemaControls"] = odm_service.SchemaControls
	ctx.Data["RelationCatalog"] = odm_service.SchemaRelationCatalog()
	ctx.Data["CategoryURL"] = adminSchemaCategoryURL(category.ObjectType, category.ID)
	if selected != nil {
		editor := selected.SchemaJSON
		if state.EditorJSON != "" {
			editor = state.EditorJSON
		}
		ctx.Data["EditorJSON"] = editor
		if doc, err := odm_service.ParseSchemaDocument([]byte(selected.SchemaJSON)); err == nil {
			ctx.Data["PreviewFields"] = doc.FormFields(odm_service.SchemaFormPrefix, state.PreviewValues, state.PreviewErrors)
			ctx.Data["PreviewFieldCount"] = len(doc.Fields)
			if catalog, err := odm_service.BuildFieldCatalog(category.ObjectType, category, selected.Version, doc); err == nil {
				ctx.Data["Catalog"] = catalog
				ctx.Data["CatalogJSON"] = odm_service.MarshalFieldCatalog(catalog)
			} else {
				ctx.Data["CatalogError"] = err.Error()
			}
		} else {
			ctx.Data["StoredSchemaErrors"] = schemaErrorList(err)
		}
	}
	ctx.HTML(http.StatusOK, tplAdminSchemaDetail)
}

// AdminSchemaDetail shows the versions of one category; ?version= selects one.
func AdminSchemaDetail(ctx *context.Context) {
	category, ok := schemaCategoryFromPath(ctx)
	if !ok {
		return
	}
	renderSchemaDetail(ctx, category, ctx.FormInt("version"), nil)
}

// AdminSchemaDraftCreate creates the next version as a draft.
func AdminSchemaDraftCreate(ctx *context.Context) {
	category, ok := schemaCategoryFromPath(ctx)
	if !ok {
		return
	}
	draft, err := odm_service.CreateSchemaDraft(ctx, ctx.Doer, category.ObjectType, category.ID, ctx.FormInt("from_version"))
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(adminSchemaCategoryURL(category.ObjectType, category.ID))
		return
	}
	ctx.Flash.Success(fmt.Sprintf("已创建草稿版本 %d", draft.Version))
	ctx.Redirect(adminSchemaVersionURL(category.ObjectType, category.ID, draft.Version))
}

// AdminSchemaDraftSave saves or only checks the edited JSON of a draft
// (form field action = save | check).
func AdminSchemaDraftSave(ctx *context.Context) {
	category, ok := schemaCategoryFromPath(ctx)
	if !ok {
		return
	}
	version := ctx.PathParamInt("version")
	raw := ctx.FormString("schema_json")
	if ctx.FormString("action") == "check" {
		state := &schemaDetailState{EditorJSON: raw}
		warnings, err := odm_service.CheckSchemaPublishable(ctx, category.ObjectType, category.ID, raw)
		if err != nil {
			state.SchemaErrors = schemaErrorList(err)
		} else {
			state.CheckPassed = true
			state.Warnings = warnings
		}
		renderSchemaDetail(ctx, category, version, state)
		return
	}
	if err := odm_service.SaveSchemaDraft(ctx, ctx.Doer, category.ObjectType, category.ID, version, raw, ctx.FormString("note")); err != nil {
		renderSchemaDetail(ctx, category, version, &schemaDetailState{EditorJSON: raw, SchemaErrors: schemaErrorList(err)})
		return
	}
	ctx.Flash.Success(fmt.Sprintf("草稿版本 %d 已保存", version))
	ctx.Redirect(adminSchemaVersionURL(category.ObjectType, category.ID, version))
}

// AdminSchemaPublish publishes a draft; activate=1 also makes it current.
func AdminSchemaPublish(ctx *context.Context) {
	category, ok := schemaCategoryFromPath(ctx)
	if !ok {
		return
	}
	version := ctx.PathParamInt("version")
	warnings, err := odm_service.PublishSchemaVersion(ctx, ctx.Doer, category.ObjectType, category.ID, version, ctx.FormString("activate") == "1")
	if err != nil {
		renderSchemaDetail(ctx, category, version, &schemaDetailState{SchemaErrors: schemaErrorList(err)})
		return
	}
	message := fmt.Sprintf("版本 %d 已发布", version)
	if len(warnings) > 0 {
		message += "。请留意：" + strings.Join(warnings, "；")
	}
	ctx.Flash.Success(message)
	ctx.Redirect(adminSchemaVersionURL(category.ObjectType, category.ID, version))
}

// AdminSchemaStatus enables or disables a published version.
func AdminSchemaStatus(ctx *context.Context) {
	category, ok := schemaCategoryFromPath(ctx)
	if !ok {
		return
	}
	version := ctx.PathParamInt("version")
	enabled := ctx.FormString("enabled") == "1"
	if err := odm_service.SetSchemaVersionEnabled(ctx, ctx.Doer, category.ObjectType, category.ID, version, enabled); err != nil {
		ctx.Flash.Error(err.Error())
	} else if enabled {
		ctx.Flash.Success(fmt.Sprintf("版本 %d 已启用", version))
	} else {
		ctx.Flash.Success(fmt.Sprintf("版本 %d 已停用，历史单据仍按该版本显示", version))
	}
	ctx.Redirect(adminSchemaVersionURL(category.ObjectType, category.ID, version))
}

// AdminSchemaActivate makes a published version the one new records use.
func AdminSchemaActivate(ctx *context.Context) {
	category, ok := schemaCategoryFromPath(ctx)
	if !ok {
		return
	}
	version := ctx.PathParamInt("version")
	if err := odm_service.ActivateSchemaVersion(ctx, ctx.Doer, category.ObjectType, category.ID, version); err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success(fmt.Sprintf("新单据将使用版本 %d", version))
	}
	ctx.Redirect(adminSchemaVersionURL(category.ObjectType, category.ID, version))
}

// AdminSchemaDraftDelete deletes a draft.
func AdminSchemaDraftDelete(ctx *context.Context) {
	category, ok := schemaCategoryFromPath(ctx)
	if !ok {
		return
	}
	version := ctx.PathParamInt("version")
	if err := odm_service.DeleteSchemaVersionDraft(ctx, ctx.Doer, category.ObjectType, category.ID, version); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(adminSchemaVersionURL(category.ObjectType, category.ID, version))
		return
	}
	ctx.Flash.Success(fmt.Sprintf("草稿版本 %d 已删除", version))
	ctx.Redirect(adminSchemaCategoryURL(category.ObjectType, category.ID))
}

// AdminSchemaPreview validates sample values entered in the rendered preview
// form against the selected version, using the same server-side validation as
// business records. Nothing is saved.
func AdminSchemaPreview(ctx *context.Context) {
	category, ok := schemaCategoryFromPath(ctx)
	if !ok {
		return
	}
	version := ctx.PathParamInt("version")
	item, err := odm_model.GetSchemaDefinition(ctx, category.ObjectType, category.ID, version)
	if err != nil || item == nil {
		ctx.NotFound()
		return
	}
	doc, err := odm_service.ParseSchemaDocument([]byte(item.SchemaJSON))
	if err != nil {
		renderSchemaDetail(ctx, category, version, &schemaDetailState{SchemaErrors: schemaErrorList(err)})
		return
	}
	if err := ctx.Req.ParseForm(); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	state := &schemaDetailState{}
	form := url.Values(ctx.Req.PostForm)
	state.PreviewValues = doc.ReadForm(form, odm_service.SchemaFormPrefix)
	if unknown := doc.UnknownFormKeys(form, odm_service.SchemaFormPrefix); len(unknown) > 0 {
		state.SchemaErrors = []string{"提交了 Schema 中不存在的字段：" + strings.Join(unknown, "、")}
	}
	normalized, err := doc.ValidateData(state.PreviewValues)
	if err != nil {
		var fieldErrs odm_service.FieldErrors
		if errors.As(err, &fieldErrs) {
			state.PreviewErrors = fieldErrs
		} else {
			state.SchemaErrors = append(state.SchemaErrors, err.Error())
		}
	} else if len(state.SchemaErrors) == 0 {
		state.PreviewOK = true
		state.PreviewValues = normalized
		if encoded, err := json.MarshalIndent(normalized, "", "  "); err == nil {
			state.PreviewJSON = string(encoded)
		}
	}
	renderSchemaDetail(ctx, category, version, state)
}
