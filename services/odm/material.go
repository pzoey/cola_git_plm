package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
)

type MaterialInput struct {
	MaterialCode         string
	MaterialName         string
	CategoryID           int64
	Specification        string
	Unit                 string
	SupplierID           int64
	SupplierMaterialCode string
	Brand                string
	ShelfLifeDays        int
	PurchasePrice        float64
	Currency             string
	MinPurchaseQty       float64
	StorageCondition     string
	Status               string
	Remark               string
	Attributes           map[int64]string
}

func ListMaterials(ctx context.Context, opts odm_model.MaterialListOptions) ([]*odm_model.Material, int64, error) {
	materials, total, err := odm_model.ListMaterials(ctx, opts)
	if err != nil {
		return nil, 0, err
	}

	for _, material := range materials {
		category, err := odm_model.GetCategoryByID(ctx, material.CategoryID)
		if err != nil {
			return nil, 0, err
		}
		material.CategoryName = category.Name

		supplier, err := odm_model.GetSupplierByID(ctx, material.SupplierID)
		if err != nil {
			return nil, 0, err
		}
		material.SupplierName = supplier.SupplierName
	}

	return materials, total, nil
}

func GetMaterial(ctx context.Context, id int64) (*odm_model.Material, error) {
	return odm_model.GetMaterialByID(ctx, id)
}

func CreateMaterial(ctx context.Context, input MaterialInput) error {
	input.normalize()

	if err := input.Validate(true); err != nil {
		return err
	}

	exists, err := db.GetEngine(ctx).
		Where("material_code = ?", input.MaterialCode).
		Exist(new(odm_model.Material))
	if err != nil {
		return err
	}
	if exists {
		return fmt.Errorf("物料编码已经存在")
	}

	if err := validateMaterialReferences(ctx, input, 0); err != nil {
		return err
	}

	if err := validateMaterialAttributes(ctx, input.CategoryID, input.Attributes); err != nil {
		return err
	}

	return db.WithTx(ctx, func(txCtx context.Context) error {
		material := &odm_model.Material{
			MaterialCode:         input.MaterialCode,
			MaterialName:         input.MaterialName,
			CategoryID:           input.CategoryID,
			Specification:        input.Specification,
			Unit:                 input.Unit,
			SupplierID:           input.SupplierID,
			SupplierMaterialCode: input.SupplierMaterialCode,
			Brand:                input.Brand,
			ShelfLifeDays:        input.ShelfLifeDays,
			PurchasePrice:        input.PurchasePrice,
			Currency:             input.Currency,
			MinPurchaseQty:       input.MinPurchaseQty,
			StorageCondition:     input.StorageCondition,
			Status:               input.Status,
			Remark:               input.Remark,
		}

		if err := odm_model.CreateMaterial(txCtx, material); err != nil {
			return err
		}

		return saveMaterialAttributeValues(txCtx, material.ID, input.Attributes)
	})
}

func UpdateMaterial(ctx context.Context, id int64, input MaterialInput) error {
	material, err := odm_model.GetMaterialByID(ctx, id)
	if err != nil {
		return err
	}

	input.normalize()

	if err := input.Validate(false); err != nil {
		return err
	}

	if err := validateMaterialReferences(ctx, input, material.SupplierID); err != nil {
		return err
	}

	if err := validateMaterialAttributes(ctx, input.CategoryID, input.Attributes); err != nil {
		return err
	}

	return db.WithTx(ctx, func(txCtx context.Context) error {
		material.MaterialName = input.MaterialName
		material.CategoryID = input.CategoryID
		material.Specification = input.Specification
		material.Unit = input.Unit
		material.SupplierID = input.SupplierID
		material.SupplierMaterialCode = input.SupplierMaterialCode
		material.Brand = input.Brand
		material.ShelfLifeDays = input.ShelfLifeDays
		material.PurchasePrice = input.PurchasePrice
		material.Currency = input.Currency
		material.MinPurchaseQty = input.MinPurchaseQty
		material.StorageCondition = input.StorageCondition
		material.Status = input.Status
		material.Remark = input.Remark

		if err := odm_model.UpdateMaterial(txCtx, material); err != nil {
			return err
		}

		return replaceMaterialAttributeValues(txCtx, id, input.Attributes)
	})
}

func SetMaterialStatus(ctx context.Context, id int64, status string) error {
	if status != "enabled" && status != "disabled" {
		return fmt.Errorf("物料状态不正确")
	}
	return odm_model.UpdateMaterialStatus(ctx, id, status)
}

func RemoveMaterial(ctx context.Context, id int64) error {
	if _, err := odm_model.GetMaterialByID(ctx, id); err != nil {
		return err
	}

	hasBOMTable, err := db.GetEngine(ctx).IsTableExist("odm_bom")
	if err != nil {
		return fmt.Errorf("RemoveMaterial: %w", err)
	}

	if hasBOMTable {
		count, err := db.GetEngine(ctx).
			Table("odm_bom").
			Where("material_id = ?", id).
			Count()
		if err != nil {
			return fmt.Errorf("RemoveMaterial: %w", err)
		}
		if count > 0 {
			return fmt.Errorf("物料已经被BOM引用，不能删除，请停用物料")
		}
	}

	return odm_model.DeleteMaterial(ctx, id)
}

func validateMaterialReferences(
	ctx context.Context,
	input MaterialInput,
	allowedDisabledSupplierID int64,
) error {
	category, err := odm_model.GetCategoryByID(ctx, input.CategoryID)
	if err != nil {
		return fmt.Errorf("物料分类不存在")
	}
	if category.CategoryType != odm_model.CategoryTypeMaterial {
		return fmt.Errorf("请选择物料分类，不能使用产品分类")
	}
	if category.Status != "enabled" {
		return fmt.Errorf("物料分类已停用")
	}

	supplier, err := odm_model.GetSupplierByID(ctx, input.SupplierID)
	if err != nil {
		return fmt.Errorf("供应商不存在")
	}
	if supplier.Status != "enabled" &&
		supplier.ID != allowedDisabledSupplierID {
		return fmt.Errorf("供应商已停用，不能用于新增或修改物料")
	}

	return nil
}

func isMaterialAttributeValueEmpty(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return true
	}

	var values []string
	if err := json.Unmarshal([]byte(value), &values); err == nil {
		for _, item := range values {
			if strings.TrimSpace(item) != "" {
				return false
			}
		}
		return true
	}

	return false
}

func validateMaterialAttributes(
	ctx context.Context,
	categoryID int64,
	values map[int64]string,
) error {
	configs, err := ListCategoryAttributeConfigs(ctx, categoryID)
	if err != nil {
		return err
	}

	allowed := make(map[int64]CategoryAttributeConfig)

	for _, config := range configs {
		if config.ValueScope != "material" {
			continue
		}
		allowed[config.AttributeID] = config
	}

	for id, value := range values {
		config, exists := allowed[id]
		if !exists {
			return fmt.Errorf("提交了未配置的物料属性：%d", id)
		}

		if config.Required && isMaterialAttributeValueEmpty(value) {
			return fmt.Errorf("物料属性 %s 为必填项", config.AttributeName)
		}
	}

	for id, config := range allowed {
		if config.Required && isMaterialAttributeValueEmpty(values[id]) {
			return fmt.Errorf("物料属性 %s 为必填项", config.AttributeName)
		}
	}

	return nil
}

func saveMaterialAttributeValues(
	ctx context.Context,
	materialID int64,
	values map[int64]string,
) error {
	for attributeID, value := range values {
		if isMaterialAttributeValueEmpty(value) {
			continue
		}

		_, err := db.GetEngine(ctx).Insert(&odm_model.AttributeValue{
			MaterialID:  materialID,
			AttributeID: attributeID,
			ValueJSON:   value,
		})
		if err != nil {
			return fmt.Errorf("saveMaterialAttributeValues: %w", err)
		}
	}
	return nil
}

func replaceMaterialAttributeValues(
	ctx context.Context,
	materialID int64,
	values map[int64]string,
) error {
	_, err := db.GetEngine(ctx).
		Where("material_id = ?", materialID).
		Delete(new(odm_model.AttributeValue))
	if err != nil {
		return fmt.Errorf("replaceMaterialAttributeValues: %w", err)
	}

	return saveMaterialAttributeValues(ctx, materialID, values)
}

func (input *MaterialInput) normalize() {
	input.MaterialCode = strings.TrimSpace(input.MaterialCode)
	input.MaterialName = strings.TrimSpace(input.MaterialName)
	input.Specification = strings.TrimSpace(input.Specification)
	input.Unit = strings.TrimSpace(input.Unit)
	input.SupplierMaterialCode = strings.TrimSpace(input.SupplierMaterialCode)
	input.Brand = strings.TrimSpace(input.Brand)
	input.Currency = strings.ToUpper(strings.TrimSpace(input.Currency))
	input.StorageCondition = strings.TrimSpace(input.StorageCondition)
	input.Status = strings.TrimSpace(input.Status)
	input.Remark = strings.TrimSpace(input.Remark)

	if input.Currency == "" {
		input.Currency = "CNY"
	}
	if input.Status == "" {
		input.Status = "enabled"
	}
}

func (input MaterialInput) Validate(requireCode bool) error {
	if requireCode && input.MaterialCode == "" {
		return fmt.Errorf("物料编码不能为空")
	}
	if input.MaterialName == "" {
		return fmt.Errorf("物料名称不能为空")
	}
	if input.CategoryID <= 0 {
		return fmt.Errorf("请选择物料分类")
	}
	if input.Unit == "" {
		return fmt.Errorf("计量单位不能为空")
	}
	if input.SupplierID <= 0 {
		return fmt.Errorf("请选择供应商")
	}
	if input.ShelfLifeDays < 0 || input.PurchasePrice < 0 || input.MinPurchaseQty < 0 {
		return fmt.Errorf("保质期、采购价和最小采购量不能为负数")
	}
	if input.Currency == "" || len(input.Currency) > 10 {
		return fmt.Errorf("币种不正确")
	}
	if input.Status != "enabled" && input.Status != "disabled" {
		return fmt.Errorf("物料状态不正确")
	}
	return nil
}
