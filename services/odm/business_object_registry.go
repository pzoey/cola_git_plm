// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// BusinessObjectDefinition is the source-of-truth declaration of one business
// object. ModelName and TableName are derived from Model so a definition can
// never point at a table that has no Go model.
type BusinessObjectDefinition struct {
	Code        string
	Name        string
	Description string
	// ObjectType is main or sub.
	ObjectType string

	// SupportsDataPermission marks objects that already have a real read
	// boundary. Sub objects inherit the boundary of their main object instead.
	SupportsDataPermission bool
	ResolverKey            string

	// Enabled declares whether the current source registers the object.
	Enabled   bool
	SortOrder int

	// Model is an instance of the Go model, used to derive model and table names.
	Model any

	ModelName string
	TableName string
}

// DataPermissionResolver resolves the read boundary of one business object.
// Each object registers its own resolver, so team, ownership and future rules
// are not hard-coded in one shared function.
type DataPermissionResolver struct {
	Key         string
	Name        string
	Description string
	CanRead     func(ctx context.Context, doer *user_model.User, objectID int64) (bool, error)
}

var (
	businessObjectDefinitions []BusinessObjectDefinition
	businessObjectCodes       = map[string]struct{}{}
	dataPermissionResolvers   = map[string]DataPermissionResolver{}
	registryErrors            []error
)

func RegisterDataPermissionResolver(resolver DataPermissionResolver) {
	key := strings.TrimSpace(resolver.Key)
	switch {
	case key == "":
		registryErrors = append(registryErrors, errors.New("数据权限解析器缺少标识"))
		return
	case resolver.CanRead == nil:
		registryErrors = append(registryErrors, fmt.Errorf("数据权限解析器 %s 缺少解析实现", key))
		return
	}
	if _, ok := dataPermissionResolvers[key]; ok {
		registryErrors = append(registryErrors, fmt.Errorf("数据权限解析器 %s 重复注册", key))
		return
	}
	resolver.Key = key
	resolver.Name = strings.TrimSpace(resolver.Name)
	if resolver.Name == "" {
		resolver.Name = key
	}
	dataPermissionResolvers[key] = resolver
}

// RegisterBusinessObject adds one object to the source registry. Invalid
// definitions are collected and reported by ValidateBusinessObjectRegistry at
// startup instead of silently creating a half-registered object.
func RegisterBusinessObject(def BusinessObjectDefinition) {
	def.Code = strings.TrimSpace(def.Code)
	def.Name = strings.TrimSpace(def.Name)
	def.Description = strings.TrimSpace(def.Description)
	def.ResolverKey = strings.TrimSpace(def.ResolverKey)

	switch {
	case def.Code == "":
		registryErrors = append(registryErrors, errors.New("业务对象缺少编码"))
		return
	case def.Name == "":
		registryErrors = append(registryErrors, fmt.Errorf("业务对象 %s 缺少名称", def.Code))
		return
	case !odm_model.IsValidBusinessObjectType(def.ObjectType):
		registryErrors = append(registryErrors, fmt.Errorf("业务对象 %s 的类型 %q 不正确", def.Code, def.ObjectType))
		return
	}
	if _, ok := businessObjectCodes[def.Code]; ok {
		registryErrors = append(registryErrors, fmt.Errorf("业务对象编码 %s 重复注册", def.Code))
		return
	}

	modelName, tableName, err := businessObjectModelMeta(def.Code, def.Model)
	if err != nil {
		registryErrors = append(registryErrors, err)
		return
	}
	def.ModelName, def.TableName = modelName, tableName

	if def.SupportsDataPermission && def.ResolverKey == "" {
		registryErrors = append(registryErrors, fmt.Errorf("业务对象 %s 声明支持数据权限但未指定解析器", def.Code))
		return
	}
	if def.ResolverKey != "" {
		if _, ok := dataPermissionResolvers[def.ResolverKey]; !ok {
			registryErrors = append(registryErrors, fmt.Errorf("业务对象 %s 引用了未注册的数据权限解析器 %s", def.Code, def.ResolverKey))
			return
		}
	}

	businessObjectCodes[def.Code] = struct{}{}
	businessObjectDefinitions = append(businessObjectDefinitions, def)
}

func businessObjectModelMeta(code string, model any) (modelName, tableName string, err error) {
	if model == nil {
		return "", "", fmt.Errorf("业务对象 %s 未绑定 Go Model", code)
	}
	typ := reflect.TypeOf(model)
	if typ.Kind() == reflect.Ptr {
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Struct {
		return "", "", fmt.Errorf("业务对象 %s 绑定的 Model 不是结构体", code)
	}
	namer, ok := model.(interface{ TableName() string })
	if !ok {
		return "", "", fmt.Errorf("业务对象 %s 绑定的 Model 未定义 TableName", code)
	}
	tableName = strings.TrimSpace(namer.TableName())
	if tableName == "" {
		return "", "", fmt.Errorf("业务对象 %s 绑定的 Model 表名为空", code)
	}
	return typ.Name(), tableName, nil
}

// ValidateBusinessObjectRegistry reports registration errors. It must fail the
// startup sync so a broken definition is visible instead of being ignored.
func ValidateBusinessObjectRegistry() error {
	if len(registryErrors) == 0 {
		return nil
	}
	return fmt.Errorf("业务对象注册定义有误: %w", errors.Join(registryErrors...))
}

// ListBusinessObjectDefinitions returns enabled definitions in their declared
// order, which is also the order used when inserting new rows.
func ListBusinessObjectDefinitions() []BusinessObjectDefinition {
	definitions := make([]BusinessObjectDefinition, 0, len(businessObjectDefinitions))
	for _, def := range businessObjectDefinitions {
		if def.Enabled {
			definitions = append(definitions, def)
		}
	}
	sort.SliceStable(definitions, func(i, j int) bool {
		if definitions[i].SortOrder != definitions[j].SortOrder {
			return definitions[i].SortOrder < definitions[j].SortOrder
		}
		return definitions[i].Code < definitions[j].Code
	})
	return definitions
}

// GetDataPermissionResolver looks up one registered resolver.
func GetDataPermissionResolver(key string) (DataPermissionResolver, bool) {
	resolver, ok := dataPermissionResolvers[key]
	return resolver, ok
}

// ListDataPermissionResolvers returns resolver metadata for display. It never
// exposes the resolver functions to templates.
func ListDataPermissionResolvers() map[string]string {
	names := make(map[string]string, len(dataPermissionResolvers))
	for key, resolver := range dataPermissionResolvers {
		names[key] = resolver.Name
	}
	return names
}

// canReadRequirementByID mirrors the requirement visibility rule: a bound
// opportunity limits access to its team, otherwise owner and creator can read.
func canReadRequirementByID(ctx context.Context, doer *user_model.User, requirementID int64) (bool, error) {
	if doer == nil || doer.ID <= 0 || requirementID <= 0 {
		return false, nil
	}
	requirement, err := odm_model.GetProjectRequirementByID(ctx, requirementID)
	if err != nil {
		return false, err
	}
	if requirement.ProjectID > 0 {
		return CanReadProject(ctx, doer, requirement.ProjectID)
	}
	return requirement.OwnerID == doer.ID || requirement.CreatedBy == doer.ID, nil
}

func canReadLeadByID(ctx context.Context, doer *user_model.User, leadID int64) (bool, error) {
	if doer == nil || doer.ID <= 0 || leadID <= 0 {
		return false, nil
	}
	lead, err := odm_model.GetLeadByID(ctx, leadID)
	if err != nil {
		return false, err
	}
	return CanReadLead(ctx, doer, lead)
}

func canReadProduct(ctx context.Context, doer *user_model.User, productID int64) (bool, error) {
	if doer == nil || doer.ID <= 0 || productID <= 0 {
		return false, nil
	}
	return odm_model.UserCanReadProduct(ctx, doer.ID, productID)
}

func init() {
	RegisterDataPermissionResolver(DataPermissionResolver{
		Key:         "project_team",
		Name:        "机会点团队",
		Description: "按机会点团队成员判断可见性",
		CanRead:     CanReadProject,
	})
	RegisterDataPermissionResolver(DataPermissionResolver{
		Key:         "product_team",
		Name:        "产品团队",
		Description: "按所属产品团队成员判断可见性",
		CanRead:     canReadProduct,
	})
	RegisterDataPermissionResolver(DataPermissionResolver{
		Key:         "product_version_team",
		Name:        "产品版本所属产品团队",
		Description: "按产品版本所属产品的团队成员判断可见性",
		CanRead:     CanUserReadProductVersion,
	})
	RegisterDataPermissionResolver(DataPermissionResolver{
		Key:         "lead_scope",
		Name:        "线索负责人 / 机会点团队",
		Description: "线索负责人、创建人，或关联机会点的团队成员可见",
		CanRead:     canReadLeadByID,
	})
	RegisterDataPermissionResolver(DataPermissionResolver{
		Key:         "requirement_scope",
		Name:        "需求负责人 / 机会点团队",
		Description: "关联机会点时按机会点团队判断，否则负责人、创建人可见",
		CanRead:     canReadRequirementByID,
	})

	// Main business objects.
	registerObject("customer", "客户", "客户主数据，品牌、需求与机会点的归属方", odm_model.BusinessObjectTypeMain, new(odm_model.Customer), 10, "")
	registerObject("brand", "品牌", "客户名下的品牌库", odm_model.BusinessObjectTypeMain, new(odm_model.Brand), 20, "")
	registerObject("lead", "线索", "销售线索及其跟进记录的业务主体", odm_model.BusinessObjectTypeMain, new(odm_model.Lead), 30, "lead_scope")
	registerObject("project", "机会点", "销售机会点，承载订单、里程碑和任务", odm_model.BusinessObjectTypeMain, new(odm_model.Project), 40, "project_team")
	registerObject("requirement", "需求", "客户需求及其跟进、确认记录", odm_model.BusinessObjectTypeMain, new(odm_model.ProjectRequirement), 50, "requirement_scope")
	registerObject("project_task", "工作任务", "机会点或线索下的工作任务", odm_model.BusinessObjectTypeMain, new(odm_model.ProjectTask), 60, "")
	registerObject("product", "产品", "产品主对象，对应唯一的工程仓库", odm_model.BusinessObjectTypeMain, new(odm_model.Product), 70, "product_team")
	registerObject("product_version", "产品版本", "产品研发版本及其派生关系", odm_model.BusinessObjectTypeMain, new(odm_model.ProductVersion), 80, "product_version_team")
	registerObject("product_release", "产品发布", "产品正式发布版本", odm_model.BusinessObjectTypeMain, new(odm_model.ProductRelease), 90, "")
	registerObject("bom", "BOM", "产品版本物料清单", odm_model.BusinessObjectTypeMain, new(odm_model.BOM), 100, "")
	registerObject("material", "物料", "物料主数据", odm_model.BusinessObjectTypeMain, new(odm_model.Material), 110, "")
	registerObject("material_inquiry", "物料询价", "针对物料的供应商询价", odm_model.BusinessObjectTypeMain, new(odm_model.MaterialInquiry), 120, "")
	registerObject("supplier", "供应商", "供应商主数据", odm_model.BusinessObjectTypeMain, new(odm_model.Supplier), 130, "")
	registerObject("category", "物料与产品分类", "物料与产品的分类树", odm_model.BusinessObjectTypeMain, new(odm_model.Category), 140, "")
	registerObject("attribute", "属性定义", "产品与版本使用的扩展字段定义", odm_model.BusinessObjectTypeMain, new(odm_model.Attribute), 150, "")
	registerObject("commit_workspace", "资料提交工作区", "产品工程资料待提交工作区", odm_model.BusinessObjectTypeMain, new(odm_model.CommitWorkspace), 160, "")

	// Sub business objects.
	registerObject("lead_followup", "线索跟进", "线索的进展记录", odm_model.BusinessObjectTypeSub, new(odm_model.LeadFollowup), 200, "")
	registerObject("project_order", "机会点订单", "机会点对应的销售订单", odm_model.BusinessObjectTypeSub, new(odm_model.ProjectOrder), 210, "")
	registerObject("project_milestone", "机会点里程碑", "机会点的阶段里程碑", odm_model.BusinessObjectTypeSub, new(odm_model.ProjectMilestone), 220, "")
	registerObject("project_log", "机会点日志", "机会点的客户沟通记录", odm_model.BusinessObjectTypeSub, new(odm_model.ProjectLog), 230, "")
	registerObject("project_attachment", "机会点附件", "机会点日志与资料的附件", odm_model.BusinessObjectTypeSub, new(odm_model.ProjectAttachment), 240, "")
	registerObject("requirement_followup", "需求跟进", "需求的跟进与状态变更记录", odm_model.BusinessObjectTypeSub, new(odm_model.RequirementFollowup), 250, "")
	registerObject("requirement_attachment", "需求附件", "需求正文与邮件转换带来的附件", odm_model.BusinessObjectTypeSub, new(odm_model.RequirementAttachment), 260, "")
	registerObject("project_task_issue", "工作任务事项", "工作任务下的事项记录", odm_model.BusinessObjectTypeSub, new(odm_model.ProjectTaskIssue), 270, "")
	registerObject("material_inquiry_supplier", "询价供应商报价", "物料询价中单个供应商的报价", odm_model.BusinessObjectTypeSub, new(odm_model.MaterialInquirySupplier), 280, "")
	registerObject("material_attachment", "物料附件", "物料与询价的附件", odm_model.BusinessObjectTypeSub, new(odm_model.MaterialAttachment), 290, "")
	registerObject("attribute_value", "属性值", "产品或版本上的扩展属性值", odm_model.BusinessObjectTypeSub, new(odm_model.AttributeValue), 300, "")
	registerObject("bom_update_record", "BOM 变更记录", "BOM 的变更历史", odm_model.BusinessObjectTypeSub, new(odm_model.BOMUpdateRecord), 310, "")
}

func registerObject(code, name, description, objectType string, model any, sortOrder int, resolverKey string) {
	RegisterBusinessObject(BusinessObjectDefinition{
		Code:                   code,
		Name:                   name,
		Description:            description,
		ObjectType:             objectType,
		SupportsDataPermission: resolverKey != "",
		ResolverKey:            resolverKey,
		Enabled:                true,
		SortOrder:              sortOrder,
		Model:                  model,
	})
}
