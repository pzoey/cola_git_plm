// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/url"
	"testing"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"

	"github.com/stretchr/testify/require"
)

// publishCatalogTestSchema publishes raw as the next version of the category
// Schema of a product, product version or material and makes it the active
// one. It replaces the attribute library fixtures (odm_attribute and
// odm_category_attribute, removed by migration v452): extension fields now are
// Schema fields whose values live in ext_json.
func publishCatalogTestSchema(t *testing.T, doer *user_model.User, objectType string, categoryID int64, raw string) int {
	t.Helper()
	ctx := t.Context()
	draft, err := CreateSchemaDraft(ctx, doer, objectType, categoryID, 0)
	require.NoError(t, err)
	require.NoError(t, SaveSchemaDraft(ctx, doer, objectType, categoryID, draft.Version, raw, ""))
	_, err = PublishSchemaVersion(ctx, doer, objectType, categoryID, draft.Version, true)
	require.NoError(t, err)
	return draft.Version
}

// Extension Schemas of the core field tests. Every field is optional unless
// the test needs the required-field rule, so that saving the common fields
// alone never trips over a required extension field.
const (
	coreProductSchemaV1 = `{
  "type": "object",
  "additionalProperties": false,
  "required": [],
  "properties": {
    "stage_tag": {"title": "阶段标签", "x-control": "select", "type": "string", "enum": ["old", "new"], "x-enum-labels": ["旧值", "新值"]},
    "origin_note": {"title": "产地说明", "x-control": "text", "type": "string", "maxLength": 20}
  }
}`
	// v2 drops the "old" choice; removing an option only warns when publishing.
	coreProductSchemaV2 = `{
  "type": "object",
  "additionalProperties": false,
  "required": [],
  "properties": {
    "stage_tag": {"title": "阶段标签", "x-control": "select", "type": "string", "enum": ["new"], "x-enum-labels": ["新值"]},
    "origin_note": {"title": "产地说明", "x-control": "text", "type": "string", "maxLength": 20}
  }
}`
	coreVersionSchema = `{
  "type": "object",
  "additionalProperties": false,
  "required": [],
  "properties": {
    "net_content": {"title": "净含量", "x-control": "number", "type": "number", "minimum": 0}
  }
}`
	coreMaterialSchema = `{
  "type": "object",
  "additionalProperties": false,
  "required": [],
  "properties": {
    "tags": {
      "title": "多选标签", "x-control": "multi_select", "type": "array", "uniqueItems": true,
      "items": {"type": "string", "enum": ["a,b", "c"]}, "x-enum-labels": ["带逗号的选项", "第二项"]
    }
  }
}`
	coreValidationSchema = `{
  "type": "object",
  "additionalProperties": false,
  "required": [],
  "properties": {
    "ranged": {"title": "范围数值", "x-control": "number", "type": "number", "minimum": 10, "maximum": 20},
    "plain": {"title": "数值", "x-control": "number", "type": "number"},
    "flag": {"title": "开关", "x-control": "boolean", "type": "boolean"},
    "tags": {
      "title": "多选", "x-control": "multi_select", "type": "array", "uniqueItems": true,
      "items": {"type": "string", "enum": ["a", "b"]}, "x-enum-labels": ["甲", "乙"]
    }
  }
}`
)

func TestCoreTaskTextFieldRoundTrip(t *testing.T) {
	env := setupTaskTestEnv(t)
	task := newWorkTask(env, "完整字段任务")
	task.Description, task.WorkGoal, task.AcceptanceCriteria = "任务说明", "工作目标", "完成标准"
	task.ResultText = "初始结果说明"
	createReleasedTask(t, env, task)
	saved, err := GetProjectTaskByID(t.Context(), task.ID)
	require.NoError(t, err)
	require.Equal(t, task.Description, saved.Description)
	require.Equal(t, task.WorkGoal, saved.WorkGoal)
	require.Equal(t, task.AcceptanceCriteria, saved.AcceptanceCriteria)
	require.Equal(t, task.ResultText, saved.ResultText)
	require.NoError(t, UpdateProjectTaskStatus(t.Context(), task.ID, odm_model.ProjectTaskStatusInProgress))
	require.NoError(t, UpdateProjectTask(t.Context(), env.Doer, task.ID, UpdateProjectTaskInput{
		TaskTitle: task.TaskTitle, TaskType: task.TaskType, ClearDueAt: true,
		Description: "修改后的说明", WorkGoal: "", AcceptanceCriteria: "新的标准",
	}))
	saved, err = GetProjectTaskByID(t.Context(), task.ID)
	require.NoError(t, err)
	require.Equal(t, "修改后的说明", saved.Description)
	require.Empty(t, saved.WorkGoal)
	require.Equal(t, "新的标准", saved.AcceptanceCriteria)
	require.Empty(t, saved.ResultText)
	require.False(t, saved.StartedAt.IsZero())
	cleared := time.Time{}
	require.NoError(t, UpdateProjectTask(t.Context(), env.Doer, task.ID, UpdateProjectTaskInput{TaskTitle: task.TaskTitle, TaskType: task.TaskType, StartedAt: &cleared, ResultText: "补充结果"}))
	saved, err = GetProjectTaskByID(t.Context(), task.ID)
	require.NoError(t, err)
	require.True(t, saved.StartedAt.IsZero())
	require.Equal(t, "补充结果", saved.ResultText)

}

// TestCoreExtensionPreservationAndRollback replaces
// TestCoreAttributePreservationAndRollback. The attribute library table writes
// became ext_json of the product with its own Schema version.
func TestCoreExtensionPreservationAndRollback(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()
	category := &odm_model.Category{Code: "CORE-EDIT-CAT", Name: "扩展保全分类", CategoryType: odm_model.CategoryTypeProduct, Status: "enabled"}
	_, err := db.GetEngine(ctx).Insert(category)
	require.NoError(t, err)
	prefix := CatalogExtPrefix(category.ID)
	v1 := publishCatalogTestSchema(t, env.Doer, odm_model.SchemaObjectProduct, category.ID, coreProductSchemaV1)
	require.NoError(t, UpdateProductMainInfoWithExt(ctx, env.Doer, env.Product.ID, "扩展保全产品", category.ID, "说明", "development",
		url.Values{prefix + "stage_tag": {"old"}}))
	saved, err := odm_model.GetProductByID(ctx, env.Product.ID)
	require.NoError(t, err)
	require.Equal(t, v1, saved.SchemaVersion)
	require.JSONEq(t, `{"stage_tag":"old"}`, saved.ExtJSON)

	// Unchanged historical options remain valid even after configuration
	// changes: v2 no longer offers "old", the product keeps its v1.
	v2 := publishCatalogTestSchema(t, env.Doer, odm_model.SchemaObjectProduct, category.ID, coreProductSchemaV2)
	require.Greater(t, v2, v1)
	require.NoError(t, UpdateProductMainInfoWithExt(ctx, env.Doer, env.Product.ID, "扩展保全产品", category.ID, "说明", "development",
		url.Values{prefix + "stage_tag": {"old"}}))
	saved, err = odm_model.GetProductByID(ctx, env.Product.ID)
	require.NoError(t, err)
	require.Equal(t, v1, saved.SchemaVersion)
	require.JSONEq(t, `{"stage_tag":"old"}`, saved.ExtJSON)

	// A forged field fails the whole write: neither the common fields nor the
	// earlier valid ext_json change.
	err = UpdateProductMainInfoWithExt(ctx, env.Doer, env.Product.ID, "不应保存", category.ID, "不应保存", "development",
		url.Values{prefix + "stage_tag": {"new"}, prefix + "forged": {"x"}})
	require.Error(t, err)
	saved, err = odm_model.GetProductByID(ctx, env.Product.ID)
	require.NoError(t, err)
	require.Equal(t, "扩展保全产品", saved.ProductName)
	require.Equal(t, "说明", saved.Description)
	require.JSONEq(t, `{"stage_tag":"old"}`, saved.ExtJSON)

	// Without a posted extension form (nothing editable was rendered) the
	// stored values stay untouched.
	require.NoError(t, UpdateProductMainInfoWithExt(ctx, env.Doer, env.Product.ID, "扩展保全产品", category.ID, "新的说明", "development", nil))
	saved, err = odm_model.GetProductByID(ctx, env.Product.ID)
	require.NoError(t, err)
	require.Equal(t, "新的说明", saved.Description)
	require.Equal(t, v1, saved.SchemaVersion)
	require.JSONEq(t, `{"stage_tag":"old"}`, saved.ExtJSON)
}

// TestCoreSchemaValueValidation replaces TestCoreAttributeValidation
// (normalizeProductAttribute): the same number, boolean and multi-select
// edge cases against the Schema validation.
func TestCoreSchemaValueValidation(t *testing.T) {
	doc, err := ParseSchemaDocument([]byte(coreValidationSchema))
	require.NoError(t, err)
	for _, raw := range []string{"NaN", "+Inf", "9", "21"} {
		_, err := doc.ValidateData(map[string]any{"ranged": raw})
		require.Error(t, err, raw)
	}
	values, err := doc.ValidateData(map[string]any{"plain": "0", "flag": "false", "tags": ""})
	require.NoError(t, err)
	require.Equal(t, float64(0), values["plain"], "zero is a value, not an empty field")
	require.Equal(t, false, values["flag"], "false is a value, not an empty field")
	require.NotContains(t, values, "tags", "an empty optional multi-select is dropped")
	values, err = doc.ValidateData(map[string]any{"ranged": "10", "tags": []string{"b", "a"}})
	require.NoError(t, err)
	require.Equal(t, float64(10), values["ranged"])
	require.Equal(t, []string{"a", "b"}, values["tags"], "multi-select values follow option order")
	_, err = doc.ValidateData(map[string]any{"tags": []string{"c"}})
	require.Error(t, err)
}

func TestCoreRequirementRoundTripAndAccess(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()
	// Requirement types became configured options in task 004.
	require.NoError(t, SaveRequirementType(ctx, 0, "原类型", "", "enabled", 0))
	require.NoError(t, SaveRequirementType(ctx, 0, "新类型", "", "enabled", 0))
	customer := &odm_model.Customer{CustomerCode: "CORE-REQ-C", CustomerName: "需求字段客户", Status: "enabled"}
	require.NoError(t, odm_model.CreateCustomer(ctx, customer))
	item, err := CreateRequirement(ctx, RequirementInput{CustomerID: customer.ID, OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID,
		LeadID: insertTestOwnerLead(t, customer.ID, env.Doer.ID),
		Title:  "原始需求", Description: "描述", ExpectedResult: "预期结果", AcceptanceCriteria: "验收标准", RequirementType: "原类型"})
	require.NoError(t, err)
	// T03: the category is fixed after creation.
	require.Error(t, UpdateRequirement(ctx, env.Doer, item.ID, RequirementInput{OwnerID: env.Doer.ID, Title: "更新后的需求", RequirementType: "新类型"}))
	input := RequirementInput{OwnerID: env.Doer.ID, Title: "更新后的需求", ExpectedResult: "更新后的预期"}
	require.Error(t, UpdateRequirement(ctx, env.User2, item.ID, input))
	require.NoError(t, UpdateRequirement(ctx, env.Doer, item.ID, input))
	saved, err := odm_model.GetProjectRequirementByID(ctx, item.ID)
	require.NoError(t, err)
	require.Equal(t, customer.ID, saved.CustomerID)
	require.Equal(t, "更新后的需求", saved.Title)
	require.Equal(t, "更新后的预期", saved.ExpectedResult)
	require.Empty(t, saved.Description)
	require.Empty(t, saved.AcceptanceCriteria)
	require.Equal(t, "原类型", saved.RequirementType)
	items, _, err := odm_model.ListProjectRequirements(ctx, odm_model.RequirementListOptions{Keyword: "更新后的需求", UserID: env.Doer.ID})
	require.NoError(t, err)
	require.Len(t, items, 1)
}

func TestCoreProjectFieldsAndDisabledType(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()
	require.NoError(t, SaveProjectType(ctx, 0, "字段回归分类", "enabled", 2))
	typ := new(odm_model.ProjectType)
	has, err := db.GetEngine(ctx).Where("name = ?", "字段回归分类").Get(typ)
	require.NoError(t, err)
	require.True(t, has)
	input := CreateProjectInput{ProjectName: "项目资料已更新", OwnerName: env.Doer.Name, ProjectTypeID: typ.ID,
		ProjectStatus: env.Project.ProjectStatus, TargetQuantity: 100, TargetAmount: "12345.67", PlanStartDate: "2026-11-01", PlanEndDate: "2026-11-30", Description: "说明"}
	require.NoError(t, UpdateProjectMainInfo(ctx, env.Doer, env.Project.ID, input))
	saved, err := odm_model.GetProjectByID(ctx, env.Project.ID)
	require.NoError(t, err)
	require.EqualValues(t, 1234567, saved.TargetAmountFen)
	require.EqualValues(t, 100, saved.TargetQuantity)
	require.Equal(t, "2026-11-30", saved.PlanEndAt.Format("2006-01-02"))
	require.Equal(t, env.Project.ProjectCode, saved.ProjectCode)
	require.Equal(t, env.Project.CustomerID, saved.CustomerID)
	require.NoError(t, SaveProjectType(ctx, typ.ID, typ.Name, "disabled", 2))
	require.NoError(t, UpdateProjectMainInfo(ctx, env.Doer, env.Project.ID, input), "historical disabled type must remain editable")
	require.Error(t, ValidateProjectType(ctx, typ.ID, 0), "disabled type cannot be newly selected")
	input.PlanStartDate, input.PlanEndDate, input.TargetAmount, input.Description = "", "", "", ""
	input.TargetQuantity = 0
	require.NoError(t, UpdateProjectMainInfo(ctx, env.Doer, env.Project.ID, input))
	saved, err = odm_model.GetProjectByID(ctx, env.Project.ID)
	require.NoError(t, err)
	require.True(t, saved.PlanStartAt.IsZero())
	require.True(t, saved.PlanEndAt.IsZero())
	require.Zero(t, saved.TargetAmountFen)
	require.Zero(t, saved.TargetQuantity)
	require.Empty(t, saved.Description)
	input.OwnerName = env.User2.Name
	require.NoError(t, UpdateProjectMainInfo(ctx, env.Doer, env.Project.ID, input))
	saved, err = odm_model.GetProjectByID(ctx, env.Project.ID)
	require.NoError(t, err)
	require.Equal(t, env.User2.ID, saved.OwnerID)
	allowed, err := CanReadProject(ctx, env.User2, env.Project.ID)
	require.NoError(t, err)
	require.True(t, allowed)

}

func TestCoreCustomerFieldsRoundTrip(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	actor := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 1})
	// Contact name, phone and email moved to odm_customer_contact (migration
	// v450), so the customer row only round-trips the remaining fields.
	input := CustomerInput{CustomerCode: "CORE-CUSTOMER", CustomerName: "字段客户", Country: "中国", Address: "地址", Status: "enabled", Remark: "备注", Website: "https://example.com"}
	_, err := CreateCustomer(ctx, actor, input)
	require.NoError(t, err)
	item := new(odm_model.Customer)
	has, err := db.GetEngine(ctx).Where("customer_code = ?", input.CustomerCode).Get(item)
	require.NoError(t, err)
	require.True(t, has)
	require.Equal(t, input.Country, item.Country)
	require.Equal(t, input.Address, item.Address)
	require.Equal(t, input.Website, item.Website)
	input.Country, input.Address, input.Remark, input.Website = "", "", "", ""
	input.CustomerCode = "client-cannot-change-code"
	require.NoError(t, UpdateCustomer(ctx, actor, item.ID, input))
	saved, err := GetCustomer(ctx, item.ID)
	require.NoError(t, err)
	require.Equal(t, "CORE-CUSTOMER", saved.CustomerCode)
	require.Empty(t, saved.Country)
	require.Empty(t, saved.Address)
	require.Empty(t, saved.Remark)
	require.Empty(t, saved.Website)
}

// TestCoreProductAndVersionExtensionRoundTrip replaces
// TestCoreProductAndVersionAttributeRoundTrip: the product extension and the
// product version (scheme) extension are Schema fields stored in ext_json.
func TestCoreProductAndVersionExtensionRoundTrip(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()
	category := &odm_model.Category{Code: "CORE-PRODUCT-CAT", Name: "产品测试分类", CategoryType: "product", Status: "enabled"}
	_, err := db.GetEngine(ctx).Insert(category)
	require.NoError(t, err)
	prefix := CatalogExtPrefix(category.ID)
	productSchema := publishCatalogTestSchema(t, env.Doer, odm_model.SchemaObjectProduct, category.ID, coreProductSchemaV1)
	versionSchema := publishCatalogTestSchema(t, env.Doer, odm_model.SchemaObjectProductVersion, category.ID, coreVersionSchema)
	require.NoError(t, UpdateProductMainInfoWithExt(ctx, env.Doer, env.Product.ID, "更新后的产品", category.ID, "产品说明", "development",
		url.Values{prefix + "origin_note": {"产品值"}}))
	require.NoError(t, UpdateProductVersionInfoWithExt(ctx, env.Doer, env.Product.ID, env.Version.ID, "版本名称", "版本说明",
		url.Values{prefix + "net_content": {"0"}}))
	product, err := odm_model.GetProductByID(ctx, env.Product.ID)
	require.NoError(t, err)
	require.Equal(t, "更新后的产品", product.ProductName)
	require.Equal(t, "产品说明", product.Description)
	require.Equal(t, productSchema, product.SchemaVersion)
	require.JSONEq(t, `{"origin_note":"产品值"}`, product.ExtJSON)
	version, err := odm_model.GetProductVersionByID(ctx, env.Version.ID)
	require.NoError(t, err)
	require.Equal(t, "版本说明", version.Description)
	require.Equal(t, env.Version.BranchName, version.BranchName)
	require.Equal(t, category.ID, version.SchemaCategoryID)
	require.Equal(t, versionSchema, version.SchemaVersion)
	require.JSONEq(t, `{"net_content":0}`, version.ExtJSON)
	view := CatalogExtForDisplay(ctx, odm_model.SchemaObjectProductVersion, category.ID, version.SchemaVersion, version.ExtJSON)
	require.Empty(t, view.Error)
	require.Len(t, view.Fields, 1)
	require.Equal(t, "净含量", view.Fields[0].Label)
	require.Equal(t, "0", view.Fields[0].Value, "a zero number is a value that is displayed")
	require.Error(t, UpdateProductVersionInfo(ctx, env.Doer, env.Product.ID, env.Version2.ID, "错误版本", ""))
	require.NoError(t, UpdateProductVersionInfo(ctx, env.Doer, env.Product.ID, env.Version.ID, "", ""))
	version, err = odm_model.GetProductVersionByID(ctx, env.Version.ID)
	require.NoError(t, err)
	require.Empty(t, version.VersionName)
	require.Empty(t, version.Description)
	require.JSONEq(t, `{"net_content":0}`, version.ExtJSON, "no posted extension form keeps the stored values")
}

func TestCoreMaterialFieldsAndMultiSelect(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	doer := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 1})
	base := materialInputForTest(t, "CORE-MATERIAL") // also initialises the unit and currency dictionaries
	category := &odm_model.Category{Code: "CORE-MAT-CAT", Name: "物料分类", CategoryType: "material", Status: "enabled"}
	supplier := &odm_model.Supplier{SupplierCode: "CORE-SUPPLIER", SupplierName: "测试供应商", Status: "enabled"}
	_, err := db.GetEngine(ctx).Insert(category, supplier)
	require.NoError(t, err)
	prefix := CatalogExtPrefix(category.ID)
	schemaVersion := publishCatalogTestSchema(t, doer, odm_model.SchemaObjectMaterial, category.ID, coreMaterialSchema)
	input := MaterialInput{MaterialCode: base.MaterialCode, MaterialName: "完整字段物料", CategoryID: category.ID, SupplierID: supplier.ID,
		Specification: "规格", Unit: base.Unit, SupplierMaterialCode: "S-1", Brand: "品牌", ShelfLifeDays: 365, PurchasePrice: 12.5,
		Currency: "CNY", MinPurchaseQty: 10, StorageCondition: "阴凉", Status: "enabled", Remark: "备注", CreatedBy: doer.ID,
		ExtForm: url.Values{prefix + "tags": {"a,b", "c"}}}
	_, err = CreateMaterial(ctx, input)
	require.NoError(t, err)
	item := new(odm_model.Material)
	has, err := db.GetEngine(ctx).Where("material_code = ?", input.MaterialCode).Get(item)
	require.NoError(t, err)
	require.True(t, has)
	require.Equal(t, input.Specification, item.Specification)
	require.Equal(t, input.SupplierMaterialCode, item.SupplierMaterialCode)
	require.Equal(t, input.Brand, item.Brand)
	require.Equal(t, input.ShelfLifeDays, item.ShelfLifeDays)
	require.Equal(t, input.PurchasePrice, item.PurchasePrice)
	require.Equal(t, input.MinPurchaseQty, item.MinPurchaseQty)
	require.Equal(t, schemaVersion, item.SchemaVersion)
	require.JSONEq(t, `{"tags":["a,b","c"]}`, item.ExtJSON, "a comma inside an option value is not a separator")
	section, err := MaterialExtForm(ctx, item, category.ID, nil, nil)
	require.NoError(t, err)
	require.NotNil(t, section)
	require.Len(t, section.Fields, 1)
	require.Len(t, section.Fields[0].Options, 2)
	require.True(t, section.Fields[0].Options[0].Selected)
	require.True(t, section.Fields[0].Options[1].Selected)
	input.MaterialName, input.ExtForm = "不应保存", url.Values{prefix + "tags": {"invalid"}}
	require.Error(t, UpdateMaterial(ctx, item.ID, input))
	saved, err := GetMaterial(ctx, item.ID)
	require.NoError(t, err)
	require.Equal(t, "完整字段物料", saved.MaterialName)
	require.JSONEq(t, `{"tags":["a,b","c"]}`, saved.ExtJSON)
	input.MaterialName, input.Brand, input.Remark = "已更新物料", "", ""
	input.ShelfLifeDays, input.MinPurchaseQty, input.PurchasePrice = 0, 0, 0
	input.ExtForm = url.Values{}
	require.NoError(t, UpdateMaterial(ctx, item.ID, input))
	saved, err = GetMaterial(ctx, item.ID)
	require.NoError(t, err)
	require.Equal(t, input.MaterialName, saved.MaterialName)
	require.Empty(t, saved.Brand)
	require.Empty(t, saved.Remark)
	require.Zero(t, saved.ShelfLifeDays)
	require.Zero(t, saved.PurchasePrice)
	require.Zero(t, saved.MinPurchaseQty)
	require.Empty(t, saved.ExtJSON, "optional multi-select can be cleared")
}
