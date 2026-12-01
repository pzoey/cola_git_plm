// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// Meiyuan V2 requirement configuration (V2.18 固定发起).
//
// The files under config_init/meiyuan_v2 hold, per existing requirement
// category, requirement schema v2 and action item template v2 with
// initiation. They are installed only by the admin action, never at startup
// or in a migration. Unlike V1 nothing else is created: no requirement or
// task category, no task schema, no approval flow, and V1 rows are neither
// changed nor disabled.
//
// Each category runs in its own transaction. Existing rows with different
// content are reported as conflicts and never overwritten; no v3 is created.
// Before enabling, the installer checks what is actually in effect: when a
// schema or template version above 2 is active it reports a conflict and
// keeps the current configuration. Otherwise it activates schema v2, enables
// template v2 and re-reads both, so the pair new requirements use always
// matches.

//go:embed config_init/meiyuan_v2/*.json
var meiyuanV2Files embed.FS

const (
	meiyuanV2Dir            = "config_init/meiyuan_v2"
	meiyuanV2RequirementPfx = "requirement_"
	meiyuanV2Version        = 2
)

// MeiyuanV2InitResult lists what one V2 installation run did. Status has one
// line per category telling whether schema v2 and template v2 are the
// enabled pair after the run.
type MeiyuanV2InitResult struct {
	Inserted  []string
	Skipped   []string
	Conflicts []string
	Failed    []string
	Status    []string
}

// meiyuanV2Conflict rolls back a category transaction and is reported as a
// conflict instead of a failure.
type meiyuanV2Conflict struct{ msg string }

func (e *meiyuanV2Conflict) Error() string { return e.msg }

// loadMeiyuanV2Config reads every embedded file. Versions, initiation and
// field references are checked per category when installing.
func loadMeiyuanV2Config() ([]*meiyuanRequirementFile, error) {
	entries, err := meiyuanV2Files.ReadDir(meiyuanV2Dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() && path.Ext(entry.Name()) == ".json" {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	files := make([]*meiyuanRequirementFile, 0, len(names))
	for _, name := range names {
		if !strings.HasPrefix(name, meiyuanV2RequirementPfx) {
			return nil, fmt.Errorf("无法识别的配置文件 %s", name)
		}
		data, err := meiyuanV2Files.ReadFile(meiyuanV2Dir + "/" + name)
		if err != nil {
			return nil, err
		}
		file := &meiyuanRequirementFile{Name: name}
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(file); err != nil {
			return nil, fmt.Errorf("配置文件 %s 格式错误：%w", name, err)
		}
		if validateCategoryCode(file.Category.Code) != nil || strings.TrimSpace(file.Category.Name) == "" {
			return nil, fmt.Errorf("配置文件 %s 的工作事项分类缺少有效编码或名称", name)
		}
		if len(file.Schema.Schema) == 0 || len(file.Template.Config) == 0 {
			return nil, fmt.Errorf("配置文件 %s 缺少 Schema 或行动项模板", name)
		}
		files = append(files, file)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("美源 V2 配置文件不完整")
	}
	sort.SliceStable(files, func(i, j int) bool {
		return files[i].Category.SortOrder < files[j].Category.SortOrder
	})
	return files, nil
}

// ApplyMeiyuanV2Config installs schema v2 and template v2 of every existing
// Meiyuan requirement category and enables them as a pair.
func ApplyMeiyuanV2Config(ctx context.Context, doer *user_model.User) (*MeiyuanV2InitResult, error) {
	if err := ensureSchemaActor(doer); err != nil {
		return nil, err
	}
	files, err := loadMeiyuanV2Config()
	if err != nil {
		return nil, err
	}
	result := &MeiyuanV2InitResult{}
	for _, file := range files {
		installMeiyuanV2Category(ctx, doer, file, result)
	}
	return result, nil
}

// installMeiyuanV2Category runs one category in one transaction. Lines are
// collected locally and only kept when the transaction commits; a conflict
// found after inserting the schema rolls the insert back.
func installMeiyuanV2Category(ctx context.Context, doer *user_model.User, file *meiyuanRequirementFile, result *MeiyuanV2InitResult) {
	label := fmt.Sprintf("工作事项分类 %s（%s）", file.Category.Code, file.Category.Name)
	local := &MeiyuanV2InitResult{}
	status := ""
	err := db.WithTx(ctx, func(ctx context.Context) error {
		local.Inserted, local.Skipped, local.Conflicts = nil, nil, nil
		var err error
		status, err = applyMeiyuanV2Category(ctx, doer, file, label, local)
		return err
	})
	var conflict *meiyuanV2Conflict
	switch {
	case errors.As(err, &conflict):
		result.Conflicts = append(result.Conflicts, label+"："+conflict.msg+"（文件 "+file.Name+"，未写入）")
		result.Status = append(result.Status, label+"：未配套启用（冲突，保留现有配置）")
	case err != nil:
		result.Failed = append(result.Failed, label+"："+err.Error()+"（文件 "+file.Name+"，本分类未写入）")
		result.Status = append(result.Status, label+"：未配套启用（失败，已回滚）")
	default:
		result.Inserted = append(result.Inserted, local.Inserted...)
		result.Skipped = append(result.Skipped, local.Skipped...)
		result.Conflicts = append(result.Conflicts, local.Conflicts...)
		result.Status = append(result.Status, label+"："+status)
	}
}

// applyMeiyuanV2Category is the transaction body of one category. It returns
// the status line of the category.
func applyMeiyuanV2Category(ctx context.Context, doer *user_model.User, file *meiyuanRequirementFile, label string, out *MeiyuanV2InitResult) (string, error) {
	category, err := odm_model.GetRequirementTypeByCode(ctx, file.Category.Code)
	if err != nil {
		return "", err
	}
	if category == nil {
		out.Skipped = append(out.Skipped, label+"：分类不存在，未写入（V2 不创建分类，请先安装 V1 或新建该编码的分类）")
		return "未配套启用（分类不存在）", nil
	}
	if file.Schema.Version != meiyuanV2Version || file.Template.Version != meiyuanV2Version {
		return "", fmt.Errorf("文件内 Schema 版本 v%d 与模板版本 v%d 必须都为 v%d", file.Schema.Version, file.Template.Version, meiyuanV2Version)
	}
	version := meiyuanV2Version
	_, canonical, hash, err := ValidateSchemaJSON(odm_model.SchemaObjectRequirement, string(file.Schema.Schema))
	if err != nil {
		return "", fmt.Errorf("Schema 无效：%w", err)
	}
	schemaLabel := fmt.Sprintf("%s Schema v%d", label, version)
	templateLabel := fmt.Sprintf("%s 行动项模板 v%d", label, version)

	// Schema v2: different content is a conflict; the same content is kept.
	existingSchema, err := odm_model.GetSchemaDefinition(ctx, odm_model.SchemaObjectRequirement, category.ID, version)
	if err != nil {
		return "", err
	}
	switch {
	case existingSchema == nil:
		// Inserted published and enabled, but not activated here: the
		// active version is only switched after the pair check below.
		if err := odm_model.InsertSchemaDefinition(ctx, &odm_model.SchemaDefinition{
			ObjectType: odm_model.SchemaObjectRequirement, CategoryID: category.ID, Version: version,
			Status: odm_model.SchemaStatusPublished, Enabled: true, SchemaJSON: canonical, ContentHash: hash,
			Source: odm_model.SchemaSourceInit, Note: file.Schema.Note, CreatedBy: doer.ID, UpdatedBy: doer.ID,
			PublishedBy: doer.ID, PublishedAt: time.Now(),
		}); err != nil {
			return "", fmt.Errorf("写入 Schema v%d 失败：%w", version, err)
		}
		out.Inserted = append(out.Inserted, schemaLabel)
	case existingSchema.ContentHash != hash:
		return "", &meiyuanV2Conflict{fmt.Sprintf("Schema v%d 已存在，内容与基线不同，保留现有", version)}
	case !existingSchema.IsPublished() || !existingSchema.Enabled:
		return "", &meiyuanV2Conflict{fmt.Sprintf("Schema v%d 已存在但未发布或已停用，保留现有", version)}
	default:
		out.Skipped = append(out.Skipped, schemaLabel+"：已存在且内容相同，未改动")
	}

	// Template v2 is checked against schema v2 (just inserted or kept).
	cfg, schemaVersion, err := normalizeProcessTemplateConfigAt(ctx, category.ID, version, string(file.Template.Config))
	if err != nil {
		return "", fmt.Errorf("行动项模板 v%d 校验失败：%w", version, err)
	}
	if !cfg.HasInitiation() {
		return "", fmt.Errorf("行动项模板 v%d 缺少发起字段（initiation）", version)
	}
	if schemaVersion != version {
		return "", fmt.Errorf("行动项模板 v%d 按 Schema v%d 校验，应为 v%d", version, schemaVersion, version)
	}
	if len(cfg.Items) == 0 {
		return "", fmt.Errorf("行动项模板 v%d 没有行动项", version)
	}
	content, err := MarshalProcessTemplateConfig(cfg)
	if err != nil {
		return "", err
	}
	tpl, err := odm_model.GetRequirementProcessTemplate(ctx, category.ID, version)
	if err != nil {
		return "", err
	}
	if tpl != nil {
		if !tpl.IsPublished() {
			return "", &meiyuanV2Conflict{fmt.Sprintf("行动项模板 v%d 已有草稿，保留现有", version)}
		}
		if tpl.RequirementSchemaVersion != version {
			return "", &meiyuanV2Conflict{fmt.Sprintf("已发布的行动项模板 v%d 绑定 Schema v%d，与基线不同，保留现有", version, tpl.RequirementSchemaVersion)}
		}
		existingCfg, _, err := normalizeProcessTemplateConfigAt(ctx, category.ID, version, tpl.ConfigJSON)
		if err != nil {
			return "", &meiyuanV2Conflict{fmt.Sprintf("已发布的行动项模板 v%d 无法按 Schema v%d 重新校验，保留现有", version, version)}
		}
		existingContent, err := MarshalProcessTemplateConfig(existingCfg)
		if err != nil {
			return "", err
		}
		if existingContent != content {
			return "", &meiyuanV2Conflict{fmt.Sprintf("已发布的行动项模板 v%d 内容与基线不同，保留现有", version)}
		}
		out.Skipped = append(out.Skipped, templateLabel+"：已发布且内容相同，未改动")
	} else {
		// Inserted published but disabled; it is only enabled together
		// with schema v2 after the pair check below.
		tpl = &odm_model.RequirementProcessTemplate{
			RequirementTypeID: category.ID, Version: version, Name: cfg.Name,
			Status: odm_model.ProcessTemplateStatusPublished, Enabled: false,
			RequirementSchemaVersion: schemaVersion, ConfigJSON: content, Note: file.Template.Note,
			CreatedBy: doer.ID, UpdatedBy: doer.ID, PublishedBy: doer.ID, PublishedAt: time.Now(),
		}
		if _, err := db.GetEngine(ctx).Insert(tpl); err != nil {
			return "", fmt.Errorf("写入行动项模板 v%d 失败：%w", version, err)
		}
		out.Inserted = append(out.Inserted, fmt.Sprintf("%s（%d 项，发起字段 %d 个）", templateLabel, len(cfg.Items), len(cfg.Initiation.Fields)))
	}

	// What is actually in effect before enabling.
	current, err := odm_model.GetRequirementTypeByID(ctx, category.ID)
	if err != nil || current == nil {
		return "", fmt.Errorf("重新读取工作事项分类失败：%v", err)
	}
	activeTpl, err := odm_model.GetActiveRequirementProcessTemplate(ctx, category.ID)
	if err != nil {
		return "", err
	}
	if current.ActiveSchemaVersion > version {
		out.Conflicts = append(out.Conflicts, fmt.Sprintf("%s：已有更高版本 Schema v%d 生效，保留当前配置；Schema v%d 未启用，行动项模板 v%d 保持停用", label, current.ActiveSchemaVersion, version, version))
		return fmt.Sprintf("未配套启用（已有更高版本 Schema v%d 生效，保留当前配置）", current.ActiveSchemaVersion), nil
	}
	if activeTpl != nil && activeTpl.Version > version {
		out.Conflicts = append(out.Conflicts, fmt.Sprintf("%s：已有更高版本行动项模板 v%d 生效，保留当前配置；Schema v%d 未启用，行动项模板 v%d 保持停用", label, activeTpl.Version, version, version))
		return fmt.Sprintf("未配套启用（已有更高版本行动项模板 v%d 生效，保留当前配置）", activeTpl.Version), nil
	}
	if current.ActiveSchemaVersion == version && activeTpl != nil && activeTpl.ID == tpl.ID && activeTpl.RequirementSchemaVersion == version {
		out.Skipped = append(out.Skipped, label+"：已配套启用，未改动")
		return fmt.Sprintf("已配套启用（Schema v%d + 行动项模板 v%d）", version, version), nil
	}

	// The pair to enable: template v2 bound to schema v2, with initiation,
	// and schema v2 published and enabled.
	if tpl.RequirementSchemaVersion != version || !tpl.IsPublished() {
		return "", fmt.Errorf("行动项模板 v%d 未发布或未绑定 Schema v%d，不能配套启用", version, version)
	}
	schemaRow, err := odm_model.GetSchemaDefinition(ctx, odm_model.SchemaObjectRequirement, category.ID, version)
	if err != nil {
		return "", err
	}
	if schemaRow == nil || !schemaRow.IsPublished() || !schemaRow.Enabled {
		return "", fmt.Errorf("Schema v%d 未发布或已停用，不能配套启用", version)
	}
	if current.ActiveSchemaVersion != version {
		if err := setCategoryActiveVersion(ctx, odm_model.SchemaObjectRequirement, category.ID, version); err != nil {
			return "", err
		}
	}
	if !tpl.Enabled {
		affected, err := db.GetEngine(ctx).
			Where("id = ? AND status = ?", tpl.ID, odm_model.ProcessTemplateStatusPublished).
			Cols("enabled", "updated_by").
			Update(&odm_model.RequirementProcessTemplate{Enabled: true, UpdatedBy: doer.ID})
		if err != nil {
			return "", fmt.Errorf("启用行动项模板 v%d 失败：%w", version, err)
		}
		if affected == 0 {
			return "", fmt.Errorf("行动项模板 v%d 状态已变化，请刷新后重试", version)
		}
	}

	// Re-read: the pair new requirements use must now be v2 + v2.
	after, err := odm_model.GetRequirementTypeByID(ctx, category.ID)
	if err != nil || after == nil {
		return "", fmt.Errorf("启用后重新读取工作事项分类失败：%v", err)
	}
	afterTpl, err := odm_model.GetActiveRequirementProcessTemplate(ctx, category.ID)
	if err != nil {
		return "", err
	}
	if after.ActiveSchemaVersion != version || afterTpl == nil || afterTpl.Version != version || afterTpl.RequirementSchemaVersion != version {
		return "", fmt.Errorf("启用后核对失败：当前生效 Schema v%d、行动项模板不是 v%d 或未绑定 Schema v%d，已回滚", after.ActiveSchemaVersion, version, version)
	}
	out.Inserted = append(out.Inserted, fmt.Sprintf("%s：已配套启用 Schema v%d 与行动项模板 v%d", label, version, version))
	return fmt.Sprintf("已配套启用（Schema v%d + 行动项模板 v%d）", version, version), nil
}
