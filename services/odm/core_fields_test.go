// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"testing"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/models/unittest"
	"github.com/stretchr/testify/require"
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

func TestCoreAttributePreservationAndRollback(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	attribute := &odm_model.Attribute{AttributeCode: "CORE_EDIT", AttributeName: "测试属性", DataType: "select", Status: "enabled", OptionsJSON: `[{"value":"new","label":"新值"}]`}
	_, err := db.GetEngine(ctx).Insert(attribute)
	require.NoError(t, err)
	config := &odm_model.CategoryAttribute{CategoryID: 999998, AttributeID: attribute.ID, ValueScope: "product", Visible: true, Editable: true}
	_, err = db.GetEngine(ctx).Insert(config)
	require.NoError(t, err)
	const ownerID int64 = 999998
	_, err = db.GetEngine(ctx).Insert(&odm_model.AttributeValue{ProductID: ownerID, AttributeID: attribute.ID, ValueJSON: `"old"`})
	require.NoError(t, err)
	// Unchanged historical options remain valid even after configuration changes.
	require.NoError(t, db.WithTx(ctx, func(ctx context.Context) error {
		return saveEditableAttributes(ctx, config.CategoryID, "product", ownerID, map[int64]string{attribute.ID: `["old"]`})
	}))
	// A forged field fails the whole transaction, including earlier valid writes.
	err = db.WithTx(ctx, func(ctx context.Context) error {
		return saveEditableAttributes(ctx, config.CategoryID, "product", ownerID, map[int64]string{attribute.ID: `["new"]`, -1: `["forged"]`})
	})
	require.Error(t, err)
	values, err := odm_model.ListProductAttributeValues(ctx, ownerID)
	require.NoError(t, err)
	require.Len(t, values, 1)
	require.Equal(t, `"old"`, values[0].ValueJSON)
	config.Visible = false
	_, err = db.GetEngine(ctx).ID(config.ID).Cols("visible").Update(config)
	require.NoError(t, err)
	require.NoError(t, db.WithTx(ctx, func(ctx context.Context) error {
		return saveEditableAttributes(ctx, config.CategoryID, "product", ownerID, nil)
	}))
	values, err = odm_model.ListProductAttributeValues(ctx, ownerID)
	require.NoError(t, err)
	require.Len(t, values, 1)
}

func TestCoreAttributeValidation(t *testing.T) {
	for _, raw := range []string{`["NaN"]`, `["+Inf"]`, `["9"]`, `["21"]`} {
		_, _, err := normalizeProductAttribute(&odm_model.Attribute{DataType: "number", ValidationJSON: `{"min_value":"10","max_value":"20"}`}, raw)
		require.Error(t, err, raw)
	}
	value, empty, err := normalizeProductAttribute(&odm_model.Attribute{DataType: "number"}, `["0"]`)
	require.NoError(t, err)
	require.False(t, empty)
	require.Equal(t, float64(0), value)
	value, empty, err = normalizeProductAttribute(&odm_model.Attribute{DataType: "boolean"}, `["false"]`)
	require.NoError(t, err)
	require.False(t, empty)
	require.Equal(t, false, value)
	_, empty, err = normalizeProductAttribute(&odm_model.Attribute{DataType: "multi_select"}, "")
	require.NoError(t, err)
	require.True(t, empty)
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
	input := CustomerInput{CustomerCode: "CORE-CUSTOMER", CustomerName: "字段客户", Country: "中国", ContactName: "联系人", ContactPhone: "123456", ContactEmail: "test@example.com", Address: "地址", Status: "enabled", Remark: "备注"}
	require.NoError(t, CreateCustomer(ctx, input))
	item := new(odm_model.Customer)
	has, err := db.GetEngine(ctx).Where("customer_code = ?", input.CustomerCode).Get(item)
	require.NoError(t, err)
	require.True(t, has)
	require.Equal(t, input.ContactEmail, item.ContactEmail)
	require.Equal(t, input.Address, item.Address)
	input.Country, input.ContactName, input.ContactPhone, input.ContactEmail, input.Address, input.Remark = "", "", "", "", "", ""
	input.CustomerCode = "client-cannot-change-code"
	require.NoError(t, UpdateCustomer(ctx, item.ID, input))
	saved, err := GetCustomer(ctx, item.ID)
	require.NoError(t, err)
	require.Equal(t, "CORE-CUSTOMER", saved.CustomerCode)
	require.Empty(t, saved.Country)
	require.Empty(t, saved.ContactName)
	require.Empty(t, saved.ContactPhone)
	require.Empty(t, saved.ContactEmail)
	require.Empty(t, saved.Address)
	require.Empty(t, saved.Remark)
}

func TestCoreProductAndVersionAttributeRoundTrip(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()
	category := &odm_model.Category{Code: "CORE-PRODUCT-CAT", Name: "产品测试分类", CategoryType: "product", Status: "enabled"}
	_, err := db.GetEngine(ctx).Insert(category)
	require.NoError(t, err)
	productAttr := &odm_model.Attribute{AttributeCode: "CORE-PRODUCT-TEXT", AttributeName: "产品属性", DataType: "text", Status: "enabled"}
	versionAttr := &odm_model.Attribute{AttributeCode: "CORE-VERSION-NUMBER", AttributeName: "版本数值", DataType: "number", Status: "enabled"}
	_, err = db.GetEngine(ctx).Insert(productAttr, versionAttr)
	require.NoError(t, err)
	_, err = db.GetEngine(ctx).Insert(
		&odm_model.CategoryAttribute{CategoryID: category.ID, AttributeID: productAttr.ID, ValueScope: "product", Visible: true, Editable: true},
		&odm_model.CategoryAttribute{CategoryID: category.ID, AttributeID: versionAttr.ID, ValueScope: "version", Visible: true, Editable: true},
	)
	require.NoError(t, err)
	require.NoError(t, UpdateProductMainInfo(ctx, env.Doer, env.Product.ID, "更新后的产品", category.ID, "产品说明", "development", map[int64]string{productAttr.ID: `["产品值"]`}))
	require.NoError(t, UpdateProductVersionInfo(ctx, env.Doer, env.Product.ID, env.Version.ID, "版本名称", "版本说明", map[int64]string{versionAttr.ID: `["0"]`}))
	product, err := odm_model.GetProductByID(ctx, env.Product.ID)
	require.NoError(t, err)
	require.Equal(t, "更新后的产品", product.ProductName)
	require.Equal(t, "产品说明", product.Description)
	version, err := odm_model.GetProductVersionByID(ctx, env.Version.ID)
	require.NoError(t, err)
	require.Equal(t, "版本说明", version.Description)
	require.Equal(t, env.Version.BranchName, version.BranchName)
	values, err := odm_model.ListProductAttributeValues(ctx, env.Product.ID)
	require.NoError(t, err)
	require.Len(t, values, 1)
	require.Equal(t, productAttr.ID, values[0].AttributeID)
	displays, err := VersionAttributeDisplays(ctx, category.ID, env.Version.ID)
	require.NoError(t, err)
	require.Len(t, displays, 1)
	require.True(t, displays[0].HasValue)
	require.Equal(t, "0", displays[0].DisplayValue)
	require.Error(t, UpdateProductVersionInfo(ctx, env.Doer, env.Product.ID, env.Version2.ID, "错误版本", "", nil))
	require.NoError(t, UpdateProductVersionInfo(ctx, env.Doer, env.Product.ID, env.Version.ID, "", "", nil))
	version, err = odm_model.GetProductVersionByID(ctx, env.Version.ID)
	require.NoError(t, err)
	require.Empty(t, version.VersionName)
	require.Empty(t, version.Description)
}

func TestCoreMaterialFieldsAndMultiSelect(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	category := &odm_model.Category{Code: "CORE-MAT-CAT", Name: "物料分类", CategoryType: "material", Status: "enabled"}
	supplier := &odm_model.Supplier{SupplierCode: "CORE-SUPPLIER", SupplierName: "测试供应商", Status: "enabled"}
	_, err := db.GetEngine(ctx).Insert(category, supplier)
	require.NoError(t, err)
	attribute := &odm_model.Attribute{AttributeCode: "CORE-MULTI", AttributeName: "多选属性", DataType: "multi_select", Status: "enabled", OptionsJSON: `[{"value":"a,b","label":"带逗号的选项"},{"value":"c","label":"第二项"}]`}
	_, err = db.GetEngine(ctx).Insert(attribute)
	require.NoError(t, err)
	config := &odm_model.CategoryAttribute{CategoryID: category.ID, AttributeID: attribute.ID, ValueScope: "material", Visible: true, Editable: true}
	_, err = db.GetEngine(ctx).Insert(config)
	require.NoError(t, err)
	input := MaterialInput{MaterialCode: "CORE-MATERIAL", MaterialName: "完整字段物料", CategoryID: category.ID, SupplierID: supplier.ID,
		Specification: "规格", Unit: "个", SupplierMaterialCode: "S-1", Brand: "品牌", ShelfLifeDays: 365, PurchasePrice: 12.5,
		Currency: "CNY", MinPurchaseQty: 10, StorageCondition: "阴凉", Status: "enabled", Remark: "备注", Attributes: map[int64]string{attribute.ID: `["a,b","c"]`}}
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
	values, err := odm_model.ListMaterialAttributeValues(ctx, item.ID)
	require.NoError(t, err)
	require.Len(t, values, 1)
	fields, err := EditableAttributeFields(ctx, category.ID, "material", values, nil)
	require.NoError(t, err)
	require.Len(t, fields[0].Options, 2)
	require.True(t, fields[0].Options[0].Selected)
	require.True(t, fields[0].Options[1].Selected)
	input.MaterialName, input.Attributes = "不应保存", map[int64]string{attribute.ID: `["invalid"]`}
	require.Error(t, UpdateMaterial(ctx, item.ID, input))
	saved, err := GetMaterial(ctx, item.ID)
	require.NoError(t, err)
	require.Equal(t, "完整字段物料", saved.MaterialName)
	input.MaterialName, input.Attributes, input.Brand, input.Remark = "已更新物料", nil, "", ""
	input.ShelfLifeDays, input.MinPurchaseQty, input.PurchasePrice = 0, 0, 0
	require.NoError(t, UpdateMaterial(ctx, item.ID, input))
	saved, err = GetMaterial(ctx, item.ID)
	require.NoError(t, err)
	require.Equal(t, input.MaterialName, saved.MaterialName)
	require.Empty(t, saved.Brand)
	require.Empty(t, saved.Remark)
	require.Zero(t, saved.ShelfLifeDays)
	require.Zero(t, saved.PurchasePrice)
	require.Zero(t, saved.MinPurchaseQty)
	values, err = odm_model.ListMaterialAttributeValues(ctx, item.ID)
	require.NoError(t, err)
	require.Empty(t, values, "optional multi-select can be cleared")
}
