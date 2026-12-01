// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// Meiyuan V1 requirement configuration (PRD §26.7,
// docs/cola_plm_doc/ColaGitPLM_Meiyuan_Requirement_Config.md).
//
// The files under config_init/meiyuan_v1 are installed only by the admin
// action, never at startup or in a migration. Installing only inserts rows
// whose stable key is missing: task and requirement categories by code,
// schema versions by (object type, category, version), action item template
// versions by (category, version) and the requirement review flow when the
// requirement object has no flow at all. Existing rows are never updated or
// deleted, so published versions and administrator changes are kept and a
// second run inserts nothing.

//go:embed config_init/meiyuan_v1/*.json
var meiyuanV1Files embed.FS

const (
	meiyuanV1Dir            = "config_init/meiyuan_v1"
	meiyuanV1TaskTypesFile  = "task_types.json"
	meiyuanV1ApprovalFile   = "approval_requirement.json"
	meiyuanV1TaskSchemaPfx  = "task_"
	meiyuanV1RequirementPfx = "requirement_"
)

type meiyuanTaskType struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Description string `json:"description"`
	SortOrder   int    `json:"sort_order"`
}

type meiyuanTaskTypesFile struct {
	TaskTypes []*meiyuanTaskType `json:"task_types"`
}

type meiyuanCategory struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Description string `json:"description"`
	SortOrder   int    `json:"sort_order"`
}

type meiyuanSchemaPart struct {
	Version int             `json:"version"`
	Note    string          `json:"note"`
	Schema  json.RawMessage `json:"schema"`
}

type meiyuanTemplatePart struct {
	Version int             `json:"version"`
	Note    string          `json:"note"`
	Config  json.RawMessage `json:"config"`
}

type meiyuanRequirementFile struct {
	Name     string              `json:"-"`
	Category meiyuanCategory     `json:"category"`
	Schema   meiyuanSchemaPart   `json:"schema"`
	Template meiyuanTemplatePart `json:"template"`
}

type meiyuanApprovalFile struct {
	BusinessObjectCode string            `json:"business_object_code"`
	Name               string            `json:"name"`
	Description        string            `json:"description"`
	Spec               *ApprovalFlowSpec `json:"spec"`
}

type meiyuanV1Config struct {
	TaskTypes    []*meiyuanTaskType
	TaskSchemas  []*StandardSchemaFile
	Requirements []*meiyuanRequirementFile
	Approval     *meiyuanApprovalFile
}

// ConfigInitResult lists what one installation run did. Conflicts are only
// reported: nothing is overwritten, renamed or merged.
type ConfigInitResult struct {
	Inserted  []string
	Skipped   []string
	Conflicts []string
	Failed    []string
}

func decodeMeiyuanFile(name string, target any) error {
	data, err := meiyuanV1Files.ReadFile(meiyuanV1Dir + "/" + name)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return fmt.Errorf("配置文件 %s 格式错误：%w", name, err)
	}
	return nil
}

// loadMeiyuanV1Config reads and checks every embedded file. Template
// references are checked when installing, against the installed versions.
func loadMeiyuanV1Config() (*meiyuanV1Config, error) {
	entries, err := meiyuanV1Files.ReadDir(meiyuanV1Dir)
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
	cfg := &meiyuanV1Config{}
	for _, name := range names {
		switch {
		case name == meiyuanV1TaskTypesFile:
			file := new(meiyuanTaskTypesFile)
			if err := decodeMeiyuanFile(name, file); err != nil {
				return nil, err
			}
			for _, item := range file.TaskTypes {
				if item == nil || validateCategoryCode(item.Code) != nil || strings.TrimSpace(item.Name) == "" {
					return nil, fmt.Errorf("配置文件 %s 的任务分类缺少有效编码或名称", name)
				}
			}
			cfg.TaskTypes = file.TaskTypes
		case name == meiyuanV1ApprovalFile:
			file := new(meiyuanApprovalFile)
			if err := decodeMeiyuanFile(name, file); err != nil {
				return nil, err
			}
			if file.BusinessObjectCode != "requirement" || file.Spec == nil || strings.TrimSpace(file.Name) == "" {
				return nil, fmt.Errorf("配置文件 %s 缺少工作事项对象、名称或审批节点", name)
			}
			if err := validateApprovalFlowShape(file.Spec); err != nil {
				return nil, fmt.Errorf("配置文件 %s 的审批流程无效：%w", name, err)
			}
			cfg.Approval = file
		case strings.HasPrefix(name, meiyuanV1TaskSchemaPfx):
			file := &StandardSchemaFile{Name: name}
			if err := decodeMeiyuanFile(name, file); err != nil {
				return nil, err
			}
			if file.ObjectType != odm_model.SchemaObjectTask || file.CategoryCode == "" || file.Version <= 0 {
				return nil, fmt.Errorf("配置文件 %s 缺少任务对象类型、分类编码或版本号", name)
			}
			if _, _, _, err := ValidateSchemaJSON(file.ObjectType, string(file.Schema)); err != nil {
				return nil, fmt.Errorf("配置文件 %s 的 Schema 无效：%w", name, err)
			}
			cfg.TaskSchemas = append(cfg.TaskSchemas, file)
		case strings.HasPrefix(name, meiyuanV1RequirementPfx):
			file := &meiyuanRequirementFile{Name: name}
			if err := decodeMeiyuanFile(name, file); err != nil {
				return nil, err
			}
			if validateCategoryCode(file.Category.Code) != nil || strings.TrimSpace(file.Category.Name) == "" {
				return nil, fmt.Errorf("配置文件 %s 的工作事项分类缺少有效编码或名称", name)
			}
			if file.Schema.Version <= 0 || file.Template.Version <= 0 || len(file.Template.Config) == 0 {
				return nil, fmt.Errorf("配置文件 %s 缺少 Schema 或行动项模板版本", name)
			}
			if _, _, _, err := ValidateSchemaJSON(odm_model.SchemaObjectRequirement, string(file.Schema.Schema)); err != nil {
				return nil, fmt.Errorf("配置文件 %s 的 Schema 无效：%w", name, err)
			}
			cfg.Requirements = append(cfg.Requirements, file)
		default:
			return nil, fmt.Errorf("无法识别的配置文件 %s", name)
		}
	}
	if cfg.Approval == nil || len(cfg.Requirements) == 0 {
		return nil, fmt.Errorf("美源 V1 配置文件不完整")
	}
	sort.SliceStable(cfg.Requirements, func(i, j int) bool {
		return cfg.Requirements[i].Category.SortOrder < cfg.Requirements[j].Category.SortOrder
	})
	return cfg, nil
}

// ApplyMeiyuanV1Config installs the missing parts of the Meiyuan V1
// requirement configuration in dependency order: task categories, task
// schemas, then per requirement category its category, schema and action
// item template, and finally the requirement review flow. Each object runs
// in its own transaction; a failure is recorded and the run continues, so a
// later run fills the gaps.
func ApplyMeiyuanV1Config(ctx context.Context, doer *user_model.User) (*ConfigInitResult, error) {
	if err := ensureSchemaActor(doer); err != nil {
		return nil, err
	}
	cfg, err := loadMeiyuanV1Config()
	if err != nil {
		return nil, err
	}
	result := &ConfigInitResult{}
	for _, item := range cfg.TaskTypes {
		installMeiyuanTaskType(ctx, doer, item, result)
	}
	for _, file := range cfg.TaskSchemas {
		installMeiyuanSchema(ctx, doer, file, "任务分类 "+file.CategoryCode, result)
	}
	for _, file := range cfg.Requirements {
		label := fmt.Sprintf("工作事项分类 %s（%s）", file.Category.Code, file.Category.Name)
		installMeiyuanRequirementCategory(ctx, file, label, result)
		installMeiyuanSchema(ctx, doer, &StandardSchemaFile{
			Name: file.Name, ObjectType: odm_model.SchemaObjectRequirement, CategoryCode: file.Category.Code,
			Version: file.Schema.Version, Note: file.Schema.Note, Schema: file.Schema.Schema,
		}, label, result)
		installMeiyuanTemplate(ctx, doer, file, label, result)
	}
	installMeiyuanApproval(ctx, doer, cfg.Approval, result)
	return result, nil
}

func installMeiyuanTaskType(ctx context.Context, doer *user_model.User, item *meiyuanTaskType, result *ConfigInitResult) {
	label := fmt.Sprintf("任务分类 %s（%s）", item.Code, item.Name)
	err := db.WithTx(ctx, func(ctx context.Context) error {
		existing, err := odm_model.GetTaskTypeByCode(ctx, item.Code)
		if err != nil {
			return err
		}
		if existing != nil {
			result.Skipped = append(result.Skipped, label+"：已存在，未改动")
			return nil
		}
		taken, err := db.GetEngine(ctx).Where("name = ? AND code <> ?", item.Name, item.Code).Exist(new(odm_model.TaskType))
		if err != nil {
			return err
		}
		if taken {
			result.Conflicts = append(result.Conflicts, label+"：名称已被其它编码的任务分类使用，未创建")
			return nil
		}
		if _, err := db.GetEngine(ctx).Insert(&odm_model.TaskType{
			Code: item.Code, Name: item.Name, Description: item.Description, Enabled: true,
			SortOrder: item.SortOrder, ApprovalTrigger: odm_model.TaskTypeApprovalTriggerNone,
			CreatedBy: doer.ID, UpdatedBy: doer.ID,
		}); err != nil {
			return fmt.Errorf("创建任务分类失败：%w", err)
		}
		result.Inserted = append(result.Inserted, label)
		return nil
	})
	if err != nil {
		result.Failed = append(result.Failed, label+"："+err.Error())
	}
}

func installMeiyuanSchema(ctx context.Context, doer *user_model.User, file *StandardSchemaFile, owner string, result *ConfigInitResult) {
	label := fmt.Sprintf("%s Schema v%d", owner, file.Version)
	err := db.WithTx(ctx, func(ctx context.Context) error {
		outcome, err := applyStandardSchemaFile(ctx, file, doer.ID)
		if err != nil {
			return err
		}
		switch outcome {
		case standardSchemaInserted:
			result.Inserted = append(result.Inserted, label)
		case standardSchemaCategoryMissing:
			result.Skipped = append(result.Skipped, label+"：分类不存在，未写入")
		case standardSchemaExistsDifferent:
			result.Conflicts = append(result.Conflicts, label+fmt.Sprintf("：已存在 v%d，内容与基线不同，保留现有", file.Version))
		default:
			result.Skipped = append(result.Skipped, label+"：已存在，未改动")
		}
		return nil
	})
	if err != nil {
		result.Failed = append(result.Failed, label+"："+err.Error())
	}
}

func installMeiyuanRequirementCategory(ctx context.Context, file *meiyuanRequirementFile, label string, result *ConfigInitResult) {
	err := db.WithTx(ctx, func(ctx context.Context) error {
		existing, err := odm_model.GetRequirementTypeByCode(ctx, file.Category.Code)
		if err != nil {
			return err
		}
		if existing != nil {
			result.Skipped = append(result.Skipped, label+"：已存在，未改动")
			return nil
		}
		taken, err := odm_model.GetRequirementTypeByName(ctx, file.Category.Name)
		if err != nil {
			return err
		}
		if taken != nil {
			result.Conflicts = append(result.Conflicts, fmt.Sprintf("%s：名称已被编码 %s 的分类使用，未创建", label, taken.Code))
			return nil
		}
		if _, err := db.GetEngine(ctx).Insert(&odm_model.RequirementType{
			Code: file.Category.Code, Name: file.Category.Name, Description: file.Category.Description,
			Status: "enabled", SortOrder: file.Category.SortOrder,
		}); err != nil {
			return fmt.Errorf("创建工作事项分类失败：%w", err)
		}
		result.Inserted = append(result.Inserted, label)
		return nil
	})
	if err != nil {
		result.Failed = append(result.Failed, label+"："+err.Error())
	}
}

// installMeiyuanTemplate inserts the template version as published and
// enabled when the category has no row for that version. The items are
// checked against the requirement schema version of the file, not the
// category's active version.
func installMeiyuanTemplate(ctx context.Context, doer *user_model.User, file *meiyuanRequirementFile, owner string, result *ConfigInitResult) {
	label := fmt.Sprintf("%s 行动项模板 v%d", owner, file.Template.Version)
	err := db.WithTx(ctx, func(ctx context.Context) error {
		category, err := odm_model.GetRequirementTypeByCode(ctx, file.Category.Code)
		if err != nil {
			return err
		}
		if category == nil {
			result.Skipped = append(result.Skipped, label+"：分类不存在，未写入")
			return nil
		}
		existing, err := odm_model.GetRequirementProcessTemplate(ctx, category.ID, file.Template.Version)
		if err != nil {
			return err
		}
		if existing != nil {
			result.Skipped = append(result.Skipped, label+"：已存在（草稿或已发布），未改动")
			return nil
		}
		cfg, schemaVersion, err := normalizeProcessTemplateConfigAt(ctx, category.ID, file.Schema.Version, string(file.Template.Config))
		if err != nil {
			return err
		}
		if len(cfg.Items) == 0 {
			return fmt.Errorf("模板没有行动项")
		}
		content, err := MarshalProcessTemplateConfig(cfg)
		if err != nil {
			return err
		}
		if _, err := db.GetEngine(ctx).Insert(&odm_model.RequirementProcessTemplate{
			RequirementTypeID: category.ID, Version: file.Template.Version, Name: cfg.Name,
			Status: odm_model.ProcessTemplateStatusPublished, Enabled: true,
			RequirementSchemaVersion: schemaVersion, ConfigJSON: content, Note: file.Template.Note,
			CreatedBy: doer.ID, UpdatedBy: doer.ID, PublishedBy: doer.ID, PublishedAt: time.Now(),
		}); err != nil {
			return fmt.Errorf("写入行动项模板失败：%w", err)
		}
		result.Inserted = append(result.Inserted, fmt.Sprintf("%s（%d 项）", label, len(cfg.Items)))
		return nil
	})
	if err != nil {
		result.Failed = append(result.Failed, label+"："+err.Error())
	}
}

// installMeiyuanApproval creates the basic requirement review flow only when
// the requirement object has no flow at all, enabled or disabled, so an
// administrator's flow (or a flow disabled on purpose) is never touched.
func installMeiyuanApproval(ctx context.Context, doer *user_model.User, file *meiyuanApprovalFile, result *ConfigInitResult) {
	label := "审批流程「" + file.Name + "」"
	err := db.WithTx(ctx, func(ctx context.Context) error {
		exists, err := db.GetEngine(ctx).Where("business_object_code = ?", file.BusinessObjectCode).Exist(new(odm_model.ApprovalDefinition))
		if err != nil {
			return err
		}
		if exists {
			result.Skipped = append(result.Skipped, label+"：需求对象已有审批流程（含已停用），未改动")
			return nil
		}
		if _, err := SaveApprovalDefinition(ctx, doer, ApprovalDefinitionInput{
			BusinessObjectCode: file.BusinessObjectCode, Name: file.Name, Description: file.Description, Spec: file.Spec,
		}); err != nil {
			return err
		}
		result.Inserted = append(result.Inserted, label)
		return nil
	})
	if err != nil {
		result.Failed = append(result.Failed, label+"："+err.Error())
	}
}
