// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"net/http"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// Action item template administration (T07, SDD §26.2). The pages follow
// the category Schema pages: one list of requirement categories, one detail
// page per category with its versions, a JSON editor for the draft and the
// field catalogs the items may reference.

const (
	tplAdminProcessTemplateList   templates.TplName = "odm/process_template_list"
	tplAdminProcessTemplateDetail templates.TplName = "odm/process_template_detail"
)

func adminProcessTemplateBaseURL() string {
	return setting.AppSubURL + "/odm/process-templates"
}

func adminProcessTemplateURL(typeID int64, version int) string {
	link := fmt.Sprintf("%s/%d", adminProcessTemplateBaseURL(), typeID)
	if version > 0 {
		link += fmt.Sprintf("?version=%d", version)
	}
	return link
}

// ProcessTaskTypeCatalog is one task category on the reference panel.
type ProcessTaskTypeCatalog struct {
	Type    *odm_model.TaskType
	Catalog *odm_service.FieldCatalog
	Error   string
}

type processTemplateState struct {
	EditorJSON  string
	Errors      []string
	CheckPassed bool
}

// AdminProcessTemplateList lists requirement categories with their template state.
func AdminProcessTemplateList(ctx *context.Context) {
	rows, err := odm_service.ListProcessTemplateCategories(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "行动项模板"
	ctx.Data["PageIsODMProcessTemplates"] = true
	ctx.Data["Rows"], ctx.Data["ListPager"] = paginateList(ctx, "process_template", "page", rows)
	ctx.HTML(http.StatusOK, tplAdminProcessTemplateList)
}

func processTemplateCategory(ctx *context.Context) (*odm_model.RequirementType, bool) {
	typ, err := odm_model.GetRequirementTypeByID(ctx, ctx.PathParamInt64("type_id"))
	if err != nil || typ == nil {
		ctx.NotFound()
		return nil, false
	}
	return typ, true
}

func renderProcessTemplateDetail(ctx *context.Context, typ *odm_model.RequirementType, version int, state *processTemplateState) {
	versions, err := odm_model.ListRequirementProcessTemplates(ctx, typ.ID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	var selected *odm_model.RequirementProcessTemplate
	for _, item := range versions {
		if (version > 0 && item.Version == version) || (version == 0 && selected == nil) {
			selected = item
		}
	}
	active, err := odm_model.GetActiveRequirementProcessTemplate(ctx, typ.ID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if state == nil {
		state = &processTemplateState{}
	}
	ctx.Data["Title"] = typ.Name + " · 行动项模板"
	ctx.Data["PageIsODMProcessTemplates"] = true
	ctx.Data["Category"] = typ
	ctx.Data["Versions"] = versions
	ctx.Data["Selected"] = selected
	ctx.Data["ActiveTemplate"] = active
	ctx.Data["State"] = state
	ctx.Data["CategoryURL"] = fmt.Sprintf("%s/%d", adminProcessTemplateBaseURL(), typ.ID)
	if selected != nil {
		editor := selected.ConfigJSON
		if state.EditorJSON != "" {
			editor = state.EditorJSON
		}
		ctx.Data["EditorJSON"] = editor
		if cfg, err := odm_service.ParseProcessTemplateConfig(selected.ConfigJSON); err == nil {
			ctx.Data["SelectedConfig"] = cfg
		} else {
			ctx.Data["StoredConfigError"] = err.Error()
		}
	}
	if catalog, err := odm_service.GetRequirementFieldCatalog(ctx, typ.ID, 0); err == nil {
		ctx.Data["RequirementCatalog"] = catalog
	} else {
		ctx.Data["RequirementCatalogError"] = err.Error()
	}
	taskTypes, err := odm_model.ListTaskTypes(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	taskCatalogs := make([]*ProcessTaskTypeCatalog, 0, len(taskTypes))
	for _, taskType := range taskTypes {
		if !taskType.Enabled {
			continue
		}
		row := &ProcessTaskTypeCatalog{Type: taskType}
		if catalog, err := odm_service.GetFieldCatalog(ctx, odm_model.SchemaObjectTask, taskType.ID, 0); err == nil {
			row.Catalog = catalog
		} else {
			row.Error = err.Error()
		}
		taskCatalogs = append(taskCatalogs, row)
	}
	ctx.Data["TaskTypeCatalogs"] = taskCatalogs
	ctx.HTML(http.StatusOK, tplAdminProcessTemplateDetail)
}

// AdminProcessTemplateDetail shows the versions of one category; ?version=
// selects one (default: the newest).
func AdminProcessTemplateDetail(ctx *context.Context) {
	typ, ok := processTemplateCategory(ctx)
	if !ok {
		return
	}
	renderProcessTemplateDetail(ctx, typ, ctx.FormInt("version"), nil)
}

// AdminProcessTemplateDraftCreate creates the next version as a draft.
func AdminProcessTemplateDraftCreate(ctx *context.Context) {
	typ, ok := processTemplateCategory(ctx)
	if !ok {
		return
	}
	draft, err := odm_service.CreateProcessTemplateDraft(ctx, ctx.Doer, typ.ID, ctx.FormInt("from_version"))
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(adminProcessTemplateURL(typ.ID, 0))
		return
	}
	ctx.Flash.Success(fmt.Sprintf("已创建草稿版本 v%d", draft.Version))
	ctx.Redirect(adminProcessTemplateURL(typ.ID, draft.Version))
}

// AdminProcessTemplateDraftSave saves or only checks a draft (action = save | check).
func AdminProcessTemplateDraftSave(ctx *context.Context) {
	typ, ok := processTemplateCategory(ctx)
	if !ok {
		return
	}
	version := ctx.PathParamInt("version")
	raw := ctx.FormString("config_json")
	if ctx.FormString("action") == "check" {
		state := &processTemplateState{EditorJSON: raw}
		if _, _, err := odm_service.NormalizeProcessTemplateConfig(ctx, typ.ID, raw); err != nil {
			state.Errors = schemaErrorList(err)
		} else {
			state.CheckPassed = true
		}
		renderProcessTemplateDetail(ctx, typ, version, state)
		return
	}
	if err := odm_service.SaveProcessTemplateDraft(ctx, ctx.Doer, typ.ID, version, raw, ctx.FormString("note")); err != nil {
		renderProcessTemplateDetail(ctx, typ, version, &processTemplateState{EditorJSON: raw, Errors: schemaErrorList(err)})
		return
	}
	ctx.Flash.Success(fmt.Sprintf("草稿版本 v%d 已保存", version))
	ctx.Redirect(adminProcessTemplateURL(typ.ID, version))
}

// AdminProcessTemplatePublish publishes a saved draft.
func AdminProcessTemplatePublish(ctx *context.Context) {
	typ, ok := processTemplateCategory(ctx)
	if !ok {
		return
	}
	version := ctx.PathParamInt("version")
	if err := odm_service.PublishProcessTemplate(ctx, ctx.Doer, typ.ID, version); err != nil {
		renderProcessTemplateDetail(ctx, typ, version, &processTemplateState{Errors: schemaErrorList(err)})
		return
	}
	ctx.Flash.Success(fmt.Sprintf("版本 v%d 已发布，新登记的该分类需求将使用最新的已发布启用版本", version))
	ctx.Redirect(adminProcessTemplateURL(typ.ID, version))
}

// AdminProcessTemplateStatus enables or disables a published version.
func AdminProcessTemplateStatus(ctx *context.Context) {
	typ, ok := processTemplateCategory(ctx)
	if !ok {
		return
	}
	version := ctx.PathParamInt("version")
	enabled := ctx.FormString("enabled") == "1"
	if err := odm_service.SetProcessTemplateEnabled(ctx, ctx.Doer, typ.ID, version, enabled); err != nil {
		ctx.Flash.Error(err.Error())
	} else if enabled {
		ctx.Flash.Success(fmt.Sprintf("版本 v%d 已启用", version))
	} else {
		ctx.Flash.Success(fmt.Sprintf("版本 v%d 已停用", version))
	}
	ctx.Redirect(adminProcessTemplateURL(typ.ID, version))
}

// AdminProcessTemplateDraftDelete deletes a draft.
func AdminProcessTemplateDraftDelete(ctx *context.Context) {
	typ, ok := processTemplateCategory(ctx)
	if !ok {
		return
	}
	version := ctx.PathParamInt("version")
	if err := odm_service.DeleteProcessTemplateDraft(ctx, ctx.Doer, typ.ID, version); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(adminProcessTemplateURL(typ.ID, version))
		return
	}
	ctx.Flash.Success(fmt.Sprintf("草稿版本 v%d 已删除", version))
	ctx.Redirect(adminProcessTemplateURL(typ.ID, 0))
}
