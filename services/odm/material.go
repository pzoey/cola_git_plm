package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

type MaterialInput struct {
	Model                string
	Manufacturer         string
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
	SchemaVersion        int            `json:"schema_version,omitempty"`
	ExtJSON              string         `json:"ext_json,omitempty"`
	ExtValues            map[string]any `json:"ext_values,omitempty"`
	ExtForm              url.Values     `json:"-"`
	// CreatedBy is the initiator of the create. It starts the approval instance
	// and is filled by every create entry point.
	CreatedBy int64
	// SubmitToken is the rendered form token; it makes a double submit a single
	// approval instance.
	SubmitToken string
}

func ListMaterials(ctx context.Context, opts odm_model.MaterialListOptions) ([]*odm_model.Material, int64, error) {
	return listMaterialsWithScope(ctx, opts)
}

// ListMaterialsForUser lists materials inside the caller's data scope.
func ListMaterialsForUser(ctx context.Context, doer *user_model.User, opts odm_model.MaterialListOptions) ([]*odm_model.Material, int64, error) {
	scope, err := DataScopeCond(ctx, doer, "material")
	if err != nil {
		return nil, 0, err
	}
	opts.Scope = scope
	return listMaterialsWithScope(ctx, opts)
}

// listMaterialsWithScope runs the material list query with whatever scope the
// caller already put into opts and decorates category and supplier names and
// the resolved cover.
func listMaterialsWithScope(ctx context.Context, opts odm_model.MaterialListOptions) ([]*odm_model.Material, int64, error) {
	materials, total, err := odm_model.ListMaterials(ctx, opts)
	if err != nil {
		return nil, 0, err
	}

	var unitLabels map[string]string
	if len(materials) > 0 {
		choices, err := loadDictionaryChoices(ctx, []string{quantityUnitDictionary})
		if err != nil {
			return nil, 0, err
		}
		unitLabels = quantityUnitLabels(choices[quantityUnitDictionary])
	}
	for _, material := range materials {
		material.UnitLabel = unitLabels[quantityUnitKey(material.Unit)]
		category, err := odm_model.GetCategoryByID(ctx, material.CategoryID)
		if err != nil {
			return nil, 0, err
		}
		material.CategoryName = category.Name

		if material.SupplierID > 0 {
			supplier, err := odm_model.GetSupplierByID(ctx, material.SupplierID)
			if err != nil {
				return nil, 0, err
			}
			material.SupplierName = supplier.SupplierName
		}
	}
	// T21: lists and pickers show the shared cover thumbnail.
	if err := ResolveMaterialCovers(ctx, materials); err != nil {
		return nil, 0, err
	}

	return materials, total, nil
}

func GetMaterial(ctx context.Context, id int64) (*odm_model.Material, error) {
	return getMaterialWithScope(ctx, nil, id)
}

// GetMaterialForUser loads a material and enforces the caller's data scope.
func GetMaterialForUser(ctx context.Context, doer *user_model.User, id int64) (*odm_model.Material, error) {
	return getMaterialWithScope(ctx, doer, id)
}

func getMaterialWithScope(ctx context.Context, doer *user_model.User, id int64) (*odm_model.Material, error) {
	material, err := odm_model.GetMaterialByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if doer != nil {
		if err := EnsureCanReadData(ctx, doer, "material", id); err != nil {
			return nil, err
		}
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
	ProductID          int64
	ProductName        string
	ProductCode        string
	ProductVersionID   int64
	BranchName         string
	VersionCode        string
	VersionName        string
	VersionStatus      string
	VersionStatusLabel string
	ReleaseTags        []string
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
		canRead, err := CanReadData(ctx, doer, "bom", line.ID)
		if err != nil {
			return nil, err
		}
		if !canRead {
			continue
		}
		canRead, err = CanReadProductVersionData(ctx, doer, version.ID)
		if err != nil {
			return nil, err
		}
		if !canRead {
			continue
		}
		releases, err := ListReadableProductReleases(ctx, doer, version.ID)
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
			ProductID:          product.ID,
			ProductName:        product.ProductName,
			ProductCode:        product.ProductCode,
			ProductVersionID:   version.ID,
			BranchName:         version.BranchName,
			VersionCode:        version.VersionCode,
			VersionName:        version.VersionName,
			VersionStatus:      version.VersionStatus,
			VersionStatusLabel: ProductStatusLabel(version.VersionStatus),
			ReleaseTags:        tags,
		})
	}
	return items, nil
}

// CreateMaterial stores one material. The returned row carries IsApproved so
// callers can tell a live record from one waiting for approval.
func CreateMaterial(ctx context.Context, input MaterialInput) (*odm_model.Material, error) {
	return createMaterialRecord(ctx, input, nil)
}

func createMaterialRecord(ctx context.Context, input MaterialInput, draftKey *string) (*odm_model.Material, error) {
	var result *odm_model.Material
	input.normalize()

	if err := input.Validate(true); err != nil {
		return nil, err
	}
	if err := input.validateMeasurementDictionaries(ctx, nil); err != nil {
		return nil, err
	}

	exists, err := db.GetEngine(ctx).
		Where("material_code = ?", input.MaterialCode).
		Exist(new(odm_model.Material))
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, fmt.Errorf("物料编码已经存在")
	}

	if err := validateMaterialReferences(ctx, input, 0, 0); err != nil {
		return nil, err
	}

	extension, err := resolveMaterialExtension(ctx, input, nil)
	if err != nil {
		return nil, err
	}

	initiator, err := approvalInitiatorOf(ctx, input.CreatedBy)
	if err != nil {
		return nil, err
	}

	_, err = CreateBusinessWithApproval(ctx, ApprovalCreateRequest{
		BusinessType: "material",
		Title:        input.MaterialName,
		Initiator:    initiator,
		SubmitToken:  input.SubmitToken,
		Store: func(txCtx context.Context, pending bool) (int64, string, error) {
			material := &odm_model.Material{
				Model: input.Model, Manufacturer: input.Manufacturer, SourceDraftUUID: draftKey, InquiryStatus: odm_model.MaterialInquiryPending,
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
				IsApproved:           !pending,
				SchemaVersion:        extension.Version,
				ExtJSON:              extension.ExtJSON,
			}

			if err := odm_model.CreateMaterial(txCtx, material); err != nil {
				return 0, "", err
			}

			result = material
			return material.ID, material.MaterialName, nil
		},
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func UpdateMaterial(ctx context.Context, id int64, input MaterialInput) error {
	if err := EnsureBusinessWritable(ctx, "material", id); err != nil {
		return err
	}
	material, err := odm_model.GetMaterialByID(ctx, id)
	if err != nil {
		return err
	}

	input.normalize()

	if err := input.Validate(false); err != nil {
		return err
	}
	if err := input.validateMeasurementDictionaries(ctx, material); err != nil {
		return err
	}

	if err := validateMaterialReferences(ctx, input, material.SupplierID, material.CategoryID); err != nil {
		return err
	}

	extension, err := resolveMaterialExtension(ctx, input, material)
	if err != nil {
		return err
	}

	return db.WithTx(ctx, func(txCtx context.Context) error {
		// 更新物料主数据。
		material.Model = input.Model
		material.Manufacturer = input.Manufacturer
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
		material.SchemaVersion = extension.Version
		material.ExtJSON = extension.ExtJSON

		if err := odm_model.UpdateMaterial(txCtx, material); err != nil {
			return err
		}

		return nil
	})
}

func SetMaterialStatus(ctx context.Context, id int64, status string) error {
	if err := EnsureBusinessWritable(ctx, "material", id); err != nil {
		return err
	}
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
		if err := lockInquiryMaterial(txCtx, id); err != nil {
			return err
		}
		material, err := odm_model.GetMaterialByID(txCtx, id)
		if err != nil {
			return err
		}
		if material.SourceDraftUUID != nil && *material.SourceDraftUUID != "" {
			return fmt.Errorf("物料已有工程变更建档凭证，请停用物料")
		}
		// A newly registered material may already be referenced by a staged BOM
		// addition even before it appears in formal BOM. Check pending first so
		// there is no gap while a workspace commit moves the reference to formal.
		pending := make([]*odm_model.BOMUpdateRecord, 0)
		if err := db.GetEngine(txCtx).Where("operation = ?", odm_model.BOMOperationCreate).
			In("update_status", odm_model.BOMUpdatePending, odm_model.BOMUpdateCommitting).Find(&pending); err != nil {
			return err
		}
		for _, record := range pending {
			var input BOMLineInput
			if json.Unmarshal([]byte(record.AfterData), &input) == nil && input.MaterialID == id {
				return fmt.Errorf("物料已被待提交的 BOM 明细引用，不能删除")
			}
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

		stocked, err := db.GetEngine(txCtx).Where("material_id = ?", id).Exist(new(odm_model.MaterialStock))
		if err != nil {
			return err
		}
		if stocked {
			return fmt.Errorf("物料有库存记录，不能删除，请停用物料")
		}

		for _, table := range []string{"odm_material_inquiry", "odm_material_attachment"} {
			exists, err := db.GetEngine(txCtx).IsTableExist(table)
			if err != nil {
				return err
			}
			if exists {
				used, err := db.GetEngine(txCtx).Table(table).Where("material_id = ?", id).Exist()
				if err != nil {
					return err
				}
				if used {
					return fmt.Errorf("物料已有询价或附件记录，请停用物料")
				}
			}
		}
		return odm_model.DeleteMaterial(txCtx, id)
	})
}

func validateMaterialReferences(
	ctx context.Context,
	input MaterialInput,
	allowedDisabledSupplierID int64,
	allowedDisabledCategoryID int64,
) error {
	category, err := odm_model.GetCategoryByID(ctx, input.CategoryID)
	if err != nil {
		return fmt.Errorf("物料分类不存在")
	}
	if category.Status != "enabled" && category.ID != allowedDisabledCategoryID {
		return fmt.Errorf("物料分类已停用")
	}

	if input.SupplierID == 0 {
		return nil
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

func (input *MaterialInput) normalize() {
	input.Model = strings.TrimSpace(input.Model)
	input.Manufacturer = strings.TrimSpace(input.Manufacturer)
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
	for name, item := range map[string]struct {
		value string
		max   int
	}{"物料编码": {input.MaterialCode, 100}, "物料名称": {input.MaterialName, 255}, "规格": {input.Specification, 500}, "型号": {input.Model, 255}, "制造商": {input.Manufacturer, 255}, "品牌": {input.Brand, 255}, "单位": {input.Unit, 30}, "供应商物料编码": {input.SupplierMaterialCode, 100}} {
		if len([]rune(item.value)) > item.max {
			return fmt.Errorf("%s长度超过限制", name)
		}
	}

	if len([]rune(input.MaterialCode)) > 100 || len([]rune(input.MaterialName)) > 255 || len([]rune(input.Model)) > 255 || len([]rune(input.Manufacturer)) > 255 || len([]rune(input.Specification)) > 500 || len([]rune(input.Unit)) > 30 || len([]rune(input.Brand)) > 255 {
		return fmt.Errorf("物料字段长度超过限制")
	}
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
	if input.SupplierID < 0 {
		return fmt.Errorf("供应商不正确")
	}
	if math.IsNaN(input.PurchasePrice) || math.IsInf(input.PurchasePrice, 0) || math.IsNaN(input.MinPurchaseQty) || math.IsInf(input.MinPurchaseQty, 0) || input.ShelfLifeDays < 0 || input.PurchasePrice < 0 || input.MinPurchaseQty < 0 {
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
