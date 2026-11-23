package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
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
	material, err := odm_model.GetMaterialByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := enrichMaterial(ctx, material); err != nil {
		return nil, err
	}
	return material, nil
}

func enrichMaterial(ctx context.Context, material *odm_model.Material) error {
	if material == nil {
		return nil
	}
	if material.CategoryID > 0 {
		if category, err := odm_model.GetCategoryByID(ctx, material.CategoryID); err == nil && category != nil {
			material.CategoryName = category.Name
		}
	}
	if material.SupplierID > 0 {
		if supplier, err := odm_model.GetSupplierByID(ctx, material.SupplierID); err == nil && supplier != nil {
			material.SupplierName = supplier.SupplierName
		}
	}
	return nil
}

// MaterialProductParticipation is one product version (branch) that uses a material.
type MaterialProductParticipation struct {
	ProductID        int64
	ProductName      string
	ProductCode      string
	ProductVersionID int64
	BranchName       string
	VersionCode      string
	VersionName      string
	VersionStatus    string
	ReleaseTags      []string
}

// ListMaterialProductParticipations returns readable product branches and published versions for a material.
func ListMaterialProductParticipations(ctx context.Context, doer *user_model.User, materialID int64) ([]*MaterialProductParticipation, error) {
	lines, err := odm_model.ListBOMByMaterialID(ctx, materialID)
	if err != nil {
		return nil, err
	}
	items := make([]*MaterialProductParticipation, 0, len(lines))
	for _, line := range lines {
		version, err := odm_model.GetProductVersionByID(ctx, line.ProductVersionID)
		if err != nil {
			continue
		}
		product, err := odm_model.GetProductByID(ctx, version.ProductID)
		if err != nil {
			continue
		}
		canRead, err := CanUserReadProduct(ctx, doer, product.ID)
		if err != nil {
			return nil, err
		}
		if !canRead {
			continue
		}
		releases, err := ListProductReleases(ctx, version.ID)
		if err != nil {
			return nil, err
		}
		tags := make([]string, 0)
		for _, release := range releases {
			if release.ReleaseStatus == odm_model.ProductReleaseReleased {
				tag := strings.TrimSpace(release.GitTag)
				if tag == "" {
					tag = strings.TrimSpace(release.ReleaseVersion)
				}
				if tag != "" {
					tags = append(tags, tag)
				}
			}
		}
		items = append(items, &MaterialProductParticipation{
			ProductID:        product.ID,
			ProductName:      product.ProductName,
			ProductCode:      product.ProductCode,
			ProductVersionID: version.ID,
			BranchName:       version.BranchName,
			VersionCode:      version.VersionCode,
			VersionName:      version.VersionName,
			VersionStatus:    version.VersionStatus,
			ReleaseTags:      tags,
		})
	}
	return items, nil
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

	return db.WithTx(ctx, func(txCtx context.Context) error {
		// 读取当前分类的属性配置。
		configs, err := ListCategoryAttributeConfigs(txCtx, input.CategoryID)
		if err != nil {
			return err
		}

		// 读取数据库中已经保存的属性值。
		existingValues, err := odm_model.ListMaterialAttributeValues(txCtx, id)
		if err != nil {
			return err
		}

		existingValueMap := make(map[int64]string)
		for _, value := range existingValues {
			existingValueMap[value.AttributeID] = value.ValueJSON
		}

		// 复制用户提交的属性值。
		attributeValues := make(map[int64]string)
		for attributeID, value := range input.Attributes {
			attributeValues[attributeID] = value
		}

		// 不可编辑或不可见的属性：
		// 忽略客户端提交，始终保留数据库中的原值。
		for _, config := range configs {
			if config.ValueScope != "material" {
				continue
			}

			if !config.Editable || !config.Visible {
				delete(attributeValues, config.AttributeID)

				if oldValue, exists := existingValueMap[config.AttributeID]; exists {
					attributeValues[config.AttributeID] = oldValue
				}
			}
		}

		input.Attributes = attributeValues

		// 校验属性配置和必填规则。
		if err := validateMaterialAttributes(
			txCtx,
			input.CategoryID,
			input.Attributes,
		); err != nil {
			return err
		}

		// 更新物料主数据。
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

		// 替换属性值，保留不可编辑及隐藏属性的历史值。
		return replaceMaterialAttributeValues(
			txCtx,
			id,
			input.Attributes,
		)
	})
}

func SetMaterialStatus(ctx context.Context, id int64, status string) error {
	if status != "enabled" && status != "disabled" {
		return fmt.Errorf("物料状态不正确")
	}
	return odm_model.UpdateMaterialStatus(ctx, id, status)
}

func RemoveMaterial(ctx context.Context, id int64) error {
	if id <= 0 {
		return fmt.Errorf("RemoveMaterial: invalid material ID")
	}

	return db.WithTx(ctx, func(txCtx context.Context) error {
		if _, err := odm_model.GetMaterialByID(txCtx, id); err != nil {
			return fmt.Errorf("RemoveMaterial: %w", err)
		}

		// 已被 BOM 引用的物料禁止物理删除。
		hasBOMTable, err := db.GetEngine(txCtx).IsTableExist("odm_bom")
		if err != nil {
			return fmt.Errorf("RemoveMaterial: %w", err)
		}

		if hasBOMTable {
			count, err := db.GetEngine(txCtx).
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

		// 同步清理物料扩展属性值。
		_, err = db.GetEngine(txCtx).
			Where("material_id = ?", id).
			Delete(new(odm_model.AttributeValue))
		if err != nil {
			return fmt.Errorf("RemoveMaterial: delete attribute values: %w", err)
		}

		return odm_model.DeleteMaterial(txCtx, id)
	})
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

		if config.Visible && config.Required &&
			isMaterialAttributeValueEmpty(value) {
			return fmt.Errorf("物料属性 %s 为必填项", config.AttributeName)
		}
	}

	for id, config := range allowed {
		if config.Visible && config.Required &&
			isMaterialAttributeValueEmpty(values[id]) {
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

 // MaterialAttributeDisplays returns material-scoped visible attributes and
 // their persisted values for the business-facing material detail page.
 func MaterialAttributeDisplays(ctx context.Context, material *odm_model.Material) ([]ProductAttributeDisplay, error) {
 	if material == nil || material.CategoryID <= 0 {
 		return []ProductAttributeDisplay{}, nil
 	}
 	configs, err := odm_model.ListCategoryAttributes(ctx, material.CategoryID)
 	if err != nil {
 		return nil, fmt.Errorf("读取物料分类属性失败: %w", err)
 	}
 	values, err := odm_model.ListMaterialAttributeValues(ctx, material.ID)
 	if err != nil {
 		return nil, fmt.Errorf("读取物料属性值失败: %w", err)
 	}
 	valueMap := make(map[int64]string, len(values))
 	for _, value := range values {
 		valueMap[value.AttributeID] = value.ValueJSON
 	}
 	result := make([]ProductAttributeDisplay, 0, len(configs))
 	for _, config := range configs {
 		if config.ValueScope != "material" || !config.Visible {
 			continue
 		}
 		attribute, err := odm_model.GetAttributeByID(ctx, config.AttributeID)
 		if err != nil {
 			return nil, fmt.Errorf("读取物料属性定义失败: %w", err)
 		}
 		raw, exists := valueMap[attribute.ID]
 		item := ProductAttributeDisplay{
 			AttributeID: attribute.ID,
 			AttributeCode: attribute.AttributeCode,
 			AttributeName: attribute.AttributeName,
 			DataType: attribute.DataType,
 			Unit: attribute.Unit,
 			SortOrder: config.SortOrder,
 			HasValue: exists && strings.TrimSpace(raw) != "",
 		}
 		if item.HasValue {
 			item.DisplayValue = formatMaterialAttributeValue(attribute, raw)
 			item.HasValue = strings.TrimSpace(item.DisplayValue) != ""
 		}
 		result = append(result, item)
 	}
 	return result, nil
 }

 // The admin material form stores an array of strings even for single values;
 // older records may instead contain typed JSON values.
 func formatMaterialAttributeValue(attribute *odm_model.Attribute, raw string) string {
 	var value any
 	if err := json.Unmarshal([]byte(raw), &value); err != nil {
 		return raw
 	}
 	items, ok := value.([]any)
 	if !ok {
 		return formatProductAttributeValue(attribute, raw)
 	}
 	labels := make(map[string]string)
 	if attribute.OptionsJSON != "" {
 		var options []AttributeOption
 		if json.Unmarshal([]byte(attribute.OptionsJSON), &options) == nil {
 			for _, option := range options {
 				labels[option.Value] = option.Label
 			}
 		}
 	}
 	display := make([]string, 0, len(items))
 	for _, v := range items {
 		part := strings.TrimSpace(fmt.Sprint(v))
 		if part == "" {
 			continue
 		}
 		if label, exists := labels[part]; exists {
 			part = label
 		}
 		if attribute.DataType == "boolean" {
 			switch part {
 			case "true": part = "是"
 			case "false": part = "否"
 			}
 		}
 		display = append(display, part)
 	}
 	return strings.Join(display, "、")
 }
