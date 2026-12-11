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

	mail_model "gitea.dev/models/mail"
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
	// ParentObjectCode is required for sub objects and must reference a main
	// object. Sub objects inherit the parent's data permission boundary.
	ParentObjectCode string

	// SupportsDataPermission marks objects that already have a real read
	// boundary. Sub objects always inherit, so they never set it themselves.
	SupportsDataPermission bool
	ResolverKey            string

	// SupportsApproval marks objects whose create action may run through the
	// unified approval flow. Only main objects can be approved on their own.
	SupportsApproval bool
	// SupportsChangeHistory marks objects that record field-level changes in
	// odm_business_change_record.
	SupportsChangeHistory bool

	// Enabled declares whether the current source registers the object.
	Enabled   bool
	SortOrder int

	// Model is an instance of the Go model, used to derive model and table names.
	Model any

	// Ownership declares who owns the rows (T33 ORG-03); set by
	// SetBusinessObjectOwnership for main objects. Sub objects follow their
	// main object.
	Ownership *BusinessObjectOwnership

	ModelName string
	TableName string
}

// DataPermissionResolver declares the read boundary of one business object.
// Implementations live in data_permission_resolvers.go so object definitions
// and permission logic stay separate.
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

// RegisterBusinessObject adds one object to the source registry. Cross-object
// checks (parent existence and type) run in ValidateBusinessObjectRegistry once
// every definition has been registered.
func RegisterBusinessObject(def BusinessObjectDefinition) {
	def.Code = strings.TrimSpace(def.Code)
	def.Name = strings.TrimSpace(def.Name)
	def.Description = strings.TrimSpace(def.Description)
	def.ResolverKey = strings.TrimSpace(def.ResolverKey)
	def.ParentObjectCode = strings.TrimSpace(def.ParentObjectCode)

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
	if def.SupportsApproval && def.ObjectType != odm_model.BusinessObjectTypeMain {
		registryErrors = append(registryErrors, fmt.Errorf("子业务对象 %s 不能独立审批，应随所属主对象审批", def.Code))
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

	if def.ObjectType == odm_model.BusinessObjectTypeSub {
		// Sub objects inherit the parent boundary and must not carry their own.
		if def.ResolverKey != "" {
			registryErrors = append(registryErrors, fmt.Errorf("子业务对象 %s 不能单独注册数据权限解析器 %s，应继承主对象", def.Code, def.ResolverKey))
			return
		}
		def.SupportsDataPermission = false
	} else if def.ResolverKey != "" {
		if _, ok := dataPermissionResolvers[def.ResolverKey]; !ok {
			registryErrors = append(registryErrors, fmt.Errorf("业务对象 %s 引用了未注册的数据权限解析器 %s", def.Code, def.ResolverKey))
			return
		}
		def.SupportsDataPermission = true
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

// ValidateBusinessObjectRegistry reports registration errors, including parent
// existence, parent type and duplicate table mappings. It must fail the startup
// sync so a broken definition is visible instead of being ignored.
func ValidateBusinessObjectRegistry() error {
	errs := make([]error, 0, len(registryErrors)+4)
	errs = append(errs, registryErrors...)

	byCode := make(map[string]BusinessObjectDefinition, len(businessObjectDefinitions))
	for _, def := range businessObjectDefinitions {
		byCode[def.Code] = def
	}

	tableOwner := make(map[string]string, len(businessObjectDefinitions))
	for _, def := range businessObjectDefinitions {
		if owner, ok := tableOwner[def.TableName]; ok {
			errs = append(errs, fmt.Errorf("业务对象 %s 与 %s 映射到同一张表 %s", def.Code, owner, def.TableName))
		} else {
			tableOwner[def.TableName] = def.Code
		}

		switch def.ObjectType {
		case odm_model.BusinessObjectTypeMain:
			if def.ParentObjectCode != "" {
				errs = append(errs, fmt.Errorf("主业务对象 %s 不能声明所属主对象 %s", def.Code, def.ParentObjectCode))
			}
		case odm_model.BusinessObjectTypeSub:
			if def.ParentObjectCode == "" {
				errs = append(errs, fmt.Errorf("子业务对象 %s 未声明所属主对象", def.Code))
				continue
			}
			if def.ParentObjectCode == def.Code {
				errs = append(errs, fmt.Errorf("子业务对象 %s 不能把自己作为所属主对象", def.Code))
				continue
			}
			parent, ok := byCode[def.ParentObjectCode]
			if !ok {
				errs = append(errs, fmt.Errorf("子业务对象 %s 的所属主对象 %s 未注册", def.Code, def.ParentObjectCode))
				continue
			}
			if parent.ObjectType != odm_model.BusinessObjectTypeMain {
				errs = append(errs, fmt.Errorf("子业务对象 %s 的所属对象 %s 不是主业务对象", def.Code, def.ParentObjectCode))
				continue
			}
			if !parent.Enabled {
				errs = append(errs, fmt.Errorf("子业务对象 %s 的所属主对象 %s 未启用", def.Code, def.ParentObjectCode))
			}
		}
	}

	errs = append(errs, validateBusinessObjectOwnerships(byCode)...)

	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("业务对象注册定义有误: %w", errors.Join(errs...))
}

// ListBusinessObjectDefinitions returns enabled definitions in their declared
// order, which is also the order used when inserting new rows. Parents are
// always sorted before their children.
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

func init() {
	registerDataPermissionResolvers()
}

// 主业务对象按业务域排列，sort_order 决定后台展示与同步顺序。
func init() {
	registerMainObject("customer", "客户", "客户主数据，品牌、需求与机会点的归属方", new(odm_model.Customer), 10, "")
	registerMainObject("brand", "品牌", "客户名下的品牌库", new(odm_model.Brand), 20, "")
	registerMainObject("lead", "线索", "销售线索及其跟进记录的业务主体", new(odm_model.Lead), 30, "lead_scope")
	registerMainObject("project", "机会点", "销售机会点，承载订单、里程碑和任务", new(odm_model.Project), 40, "project_team")
	registerMainObject("requirement", "工作事项", "组织内部办理的工作事项及其跟进、确认记录", new(odm_model.ProjectRequirement), 50, "requirement_scope")
	registerMainObject("project_task", "工作任务", "由工作事项安排、引用具体业务记录的工作任务", new(odm_model.ProjectTask), 60, "")
	registerMainObject("product", "产品", "产品主对象，对应唯一的工程仓库", new(odm_model.Product), 70, "product_team")
	registerMainObject("product_version", "产品版本", "产品研发版本及其派生关系", new(odm_model.ProductVersion), 80, "product_version_team")
	registerMainObject("product_release", "产品发布", "产品正式发布版本", new(odm_model.ProductRelease), 90, "")
	registerMainObject("bom", "BOM", "产品版本物料清单", new(odm_model.BOM), 100, "")
	registerMainObject("material", "物料", "物料主数据", new(odm_model.Material), 110, "")
	registerMainObject("material_inquiry", "物料询价", "针对物料的供应商询价", new(odm_model.MaterialInquiry), 120, "")
	registerMainObject("supplier", "供应商", "供应商主数据", new(odm_model.Supplier), 130, "")
	registerMainObject("category", "物料与产品分类", "物料与产品的分类树", new(odm_model.Category), 140, "")
	registerMainObject("commit_workspace", "资料提交工作区", "产品工程资料待提交工作区", new(odm_model.CommitWorkspace), 160, "")

	registerMainObject("project_type", "机会点类型", "机会点类型字典", new(odm_model.ProjectType), 170, "")
	registerMainObject("project_stage", "机会点阶段配置", "机会点阶段、条件与推进字段配置", new(odm_model.ProjectStageConfig), 180, "")
	registerMainObject("requirement_type", "需求类型", "需求类型字典", new(odm_model.RequirementType), 190, "")
	registerMainObject("requirement_followup_type", "需求跟进类型", "需求跟进的类型字典", new(odm_model.RequirementFollowupType), 200, "")
	registerMainObject("task_type", "任务分类", "工作任务分类字典", new(odm_model.TaskType), 201, "")
	registerMainObject("schema_definition", "分类 Schema", "需求与任务分类的扩展字段 Schema 版本", new(odm_model.SchemaDefinition), 202, "")

	registerMainObject("digital_employee", "数字员工", "AI 数字员工及其交互记录的业务主体", new(odm_model.DigitalEmployee), 210, "")
	registerMainObject("department", "部门", "组织架构中的部门", new(odm_model.Department), 220, "")
	registerMainObject("organization_employee", "组织员工", "组织架构中的员工档案", new(odm_model.OrganizationEmployee), 230, "")
	registerMainObject("mail_message", "邮件", "用户邮箱中的邮件，归属邮箱所有者", new(mail_model.Message), 240, "")

	// 子业务对象必须声明所属主对象，数据权限随主对象。
	registerSubObject("customer_team_member", "客户团队成员", "客户团队成员关系", new(odm_model.CustomerTeamMember), 310, "customer")
	registerSubObject("customer_contact", "客户联系人", "客户方的外部联系人与邮箱", new(odm_model.CustomerContact), 311, "customer")

	registerSubObject("lead_followup", "线索跟进", "线索的进展记录", new(odm_model.LeadFollowup), 320, "lead")

	registerSubObject("project_team", "机会点团队", "机会点业务管理团队", new(odm_model.ProjectTeam), 330, "project")
	registerSubObject("project_team_member", "机会点团队成员", "机会点团队与用户的关系", new(odm_model.ProjectTeamMember), 331, "project")
	registerSubObject("project_order", "机会点订单", "机会点对应的销售订单", new(odm_model.ProjectOrder), 340, "project")
	registerSubObject("project_order_delivery", "订单交付", "订单的交付记录", new(odm_model.ProjectOrderDelivery), 341, "project")
	registerSubObject("project_order_payment", "订单回款", "订单的回款记录", new(odm_model.ProjectOrderPayment), 342, "project")
	registerSubObject("project_order_line", "订单明细", "订单商品、赠品、样品及价格数量", new(odm_model.ProjectOrderLine), 343, "project")
	registerSubObject("project_order_shipment_plan", "订单发货计划", "明细的分批发货安排", new(odm_model.ProjectOrderShipmentPlan), 344, "project")
	registerSubObject("project_product", "机会点产品", "机会点关联的产品与版本", new(odm_model.ProjectProduct), 350, "project")
	registerSubObject("project_milestone", "机会点里程碑", "机会点的阶段里程碑", new(odm_model.ProjectMilestone), 351, "project")
	registerSubObject("project_log", "机会点日志", "机会点的客户沟通记录", new(odm_model.ProjectLog), 352, "project")
	registerSubObject("project_log_attachment", "机会点日志附件", "机会点日志的附件", new(odm_model.ProjectLogAttachment), 353, "project")
	registerSubObject("project_attachment", "机会点附件", "机会点的资料附件", new(odm_model.ProjectAttachment), 354, "project")
	registerSubObject("project_lifecycle_log", "机会点生命周期日志", "机会点状态与阶段变更记录", new(odm_model.ProjectLifecycleLog), 355, "project")

	registerSubObject("project_task_issue", "工作任务事项", "工作任务下的事项记录", new(odm_model.ProjectTaskIssue), 360, "project_task")

	registerSubObject("requirement_followup", "需求跟进", "需求的跟进与状态变更记录", new(odm_model.RequirementFollowup), 370, "requirement")
	registerSubObject("requirement_confirmation", "需求确认", "需求内部评审与客户确认记录", new(odm_model.RequirementConfirmation), 371, "requirement")
	registerSubObject("requirement_attachment", "工作事项附件", "需求正文与邮件转换带来的附件", new(odm_model.RequirementAttachment), 372, "requirement")
	registerSubObject("requirement_lead", "需求线索关联", "需求与线索的多对多关联", new(odm_model.RequirementLead), 373, "requirement")

	registerSubObject("material_inquiry_supplier", "询价供应商报价", "物料询价中单个供应商的报价", new(odm_model.MaterialInquirySupplier), 390, "material_inquiry")
	registerSubObject("material_attachment", "物料附件", "物料与询价的附件", new(odm_model.MaterialAttachment), 391, "material")

	registerSubObject("bom_update_record", "BOM 变更记录", "BOM 的变更历史", new(odm_model.BOMUpdateRecord), 410, "bom")

	registerSubObject("project_stage_condition", "阶段推进条件", "机会点阶段推进条件配置", new(odm_model.ProjectStageCondition), 420, "project_stage")
	registerSubObject("project_stage_advance_field", "阶段推进字段", "机会点阶段推进字段配置", new(odm_model.ProjectStageAdvanceField), 421, "project_stage")

	registerSubObject("org_pending_change", "组织待处理变动", "钉钉同步检测到、待管理员确认或交接的主部门、调动与人员状态变动", new(odm_model.OrgPendingChange), 430, "department")
	registerSubObject("user_org", "用户组织关系", "系统用户与部门的对应关系", new(odm_model.UserOrg), 431, "department")
	registerSubObject("org_share_rule", "组织共享规则", "来源部门的数据按业务对象共享给目标部门只读查看", new(odm_model.OrgShareRule), 432, "department")
	registerSubObject("org_share_rule_object", "组织共享规则对象", "共享规则选定的业务对象", new(odm_model.OrgShareRuleObject), 433, "department")
	registerSubObject("handover_record", "调动离职交接记录", "调动与离职交接的接收人、类别处置、转移数量与执行结果", new(odm_model.HandoverRecord), 434, "department")

	registerSubObject("ai_interaction", "AI 交互记录", "数字员工的 AI 交互与产出记录", new(odm_model.AIInteraction), 440, "digital_employee")
}

// 统一审批与变更历史能力声明。审批只覆盖新建，因此只对主业务对象开放；
// 子业务对象随所属主对象一起受控，不单独审批。
//
// 审批能力只对已经接上 CreateBusinessWithApproval 的创建流程置真：能力为真
// 却仍有创建路径绕过审批，会在启用流程后静默写入已审批行。其余对象先只开
// 变更历史，等创建流程接入后再提升。
func init() {
	// Every object listed here runs its create path through
	// CreateBusinessWithApproval, so enabling a flow can never be bypassed by a
	// direct store. The list is the source of truth for the default
	// "直属上级审批" flow initialisation SQL.
	approvalObjects := []string{
		"customer", "supplier", "brand", "lead",
		"project", "requirement", "project_task", "material",
	}
	for _, code := range approvalObjects {
		SetBusinessObjectCapability(code, true, true)
	}
	// Objects with change history but no create approval yet:
	//   product / product_version / bom — their create path also initialises the
	//     Gitea repository, the version tree and the BOM tree; a pending row can
	//     not be handed to that initialisation before approval.
	//   product_release — a release is an immutable Git tag action that already
	//     runs through the workspace commit approval, not a create of a draft.
	//   material_inquiry — one submit creates 1..100 inquiries with attachments,
	//     so "one approval instance per record" needs a product decision first.
	for _, code := range []string{
		"material_inquiry", "product_release",
		"product", "product_version", "bom",
	} {
		SetBusinessObjectCapability(code, false, true)
	}
}

// Ownership declarations (T33 ORG-03) run after every object is registered.
func init() {
	declareBusinessObjectOwnerships()
}

// SetBusinessObjectCapability declares the approval and change history support of
// one registered object. It must run after the object has been registered; an
// unknown code is a source error and fails the startup sync.
func SetBusinessObjectCapability(code string, supportsApproval, supportsChangeHistory bool) {
	code = strings.TrimSpace(code)
	for i := range businessObjectDefinitions {
		if businessObjectDefinitions[i].Code != code {
			continue
		}
		if supportsApproval && businessObjectDefinitions[i].ObjectType != odm_model.BusinessObjectTypeMain {
			registryErrors = append(registryErrors, fmt.Errorf("子业务对象 %s 不能声明审批能力", code))
			return
		}
		businessObjectDefinitions[i].SupportsApproval = supportsApproval
		businessObjectDefinitions[i].SupportsChangeHistory = supportsChangeHistory
		return
	}
	registryErrors = append(registryErrors, fmt.Errorf("业务对象 %s 尚未注册，无法声明审批能力", code))
}

// BusinessObjectDefinitionByCode returns one enabled definition from the source
// registry. The database registration row is never used for capability checks.
func BusinessObjectDefinitionByCode(code string) (BusinessObjectDefinition, bool) {
	code = strings.TrimSpace(code)
	for _, def := range businessObjectDefinitions {
		if def.Code == code && def.Enabled {
			return def, true
		}
	}
	return BusinessObjectDefinition{}, false
}

// ListApprovalBusinessObjectDefinitions returns the enabled objects that can be
// created under an approval flow, in registry order.
func ListApprovalBusinessObjectDefinitions() []BusinessObjectDefinition {
	result := make([]BusinessObjectDefinition, 0, 16)
	for _, def := range ListBusinessObjectDefinitions() {
		if def.SupportsApproval {
			result = append(result, def)
		}
	}
	return result
}

func registerMainObject(code, name, description string, model any, sortOrder int, resolverKey string) {
	RegisterBusinessObject(BusinessObjectDefinition{
		Code:                   code,
		Name:                   name,
		Description:            description,
		ObjectType:             odm_model.BusinessObjectTypeMain,
		SupportsDataPermission: resolverKey != "",
		ResolverKey:            resolverKey,
		Enabled:                true,
		SortOrder:              sortOrder,
		Model:                  model,
	})
}

func registerSubObject(code, name, description string, model any, sortOrder int, parentCode string) {
	RegisterBusinessObject(BusinessObjectDefinition{
		Code:             code,
		Name:             name,
		Description:      description,
		ObjectType:       odm_model.BusinessObjectTypeSub,
		ParentObjectCode: parentCode,
		Enabled:          true,
		SortOrder:        sortOrder,
		Model:            model,
	})
}
