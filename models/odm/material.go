package odm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"

	"xorm.io/builder"
)

type Material struct {
	ID int64 `xorm:"pk autoincr"`

	MaterialCode string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	MaterialName string `xorm:"VARCHAR(255) NOT NULL"`
	CategoryID   int64  `xorm:"NOT NULL INDEX"`

	Model           string  `xorm:"VARCHAR(255)"`
	Manufacturer    string  `xorm:"VARCHAR(255)"`
	InquiryStatus   string  `xorm:"VARCHAR(20) NOT NULL DEFAULT 'pending' INDEX(material_rfq_state)"`
	SourceDraftUUID *string `xorm:"VARCHAR(36) UNIQUE"`

	Specification string `xorm:"VARCHAR(500)"`
	Unit          string `xorm:"VARCHAR(30) NOT NULL"`

	SupplierID           int64  `xorm:"NOT NULL INDEX"`
	SupplierMaterialCode string `xorm:"VARCHAR(100)"`
	Brand                string `xorm:"VARCHAR(255)"`

	ShelfLifeDays    int     `xorm:"NOT NULL DEFAULT 0"`
	PurchasePrice    float64 `xorm:"DECIMAL(18,6) NOT NULL DEFAULT 0"`
	Currency         string  `xorm:"VARCHAR(10) NOT NULL DEFAULT 'CNY'"`
	MinPurchaseQty   float64 `xorm:"DECIMAL(18,6) NOT NULL DEFAULT 0"`
	StorageCondition string  `xorm:"VARCHAR(500)"`

	Status string `xorm:"VARCHAR(20) NOT NULL"`
	Remark string `xorm:"TEXT"`

	IsApproved bool `xorm:"NOT NULL DEFAULT true"`

	SchemaVersion int    `xorm:"NOT NULL DEFAULT 0"`
	ExtJSON       string `xorm:"TEXT"`

	// CoverAttachmentID is the album image chosen as cover; 0 means none.
	CoverAttachmentID int64 `xorm:"NOT NULL DEFAULT 0"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`

	StockSummary string `xorm:"-" json:"-"`
	CategoryName string `xorm:"-"`
	UnitLabel    string `xorm:"-" json:"-"`
	SupplierName string `xorm:"-"`
	// CoverID is the resolved cover image (attachment ID) shown in lists and
	// pickers; 0 when the material has no usable image.
	CoverID int64 `xorm:"-"`
}

func (Material) TableName() string {
	return "odm_material"
}

func init() {
	db.RegisterModel(new(Material))
}

type MaterialListOptions struct {
	InquiryStatus string
	Keyword       string
	Status        string
	CategoryID    int64
	SupplierID    int64
	Page          int
	PageSize      int
	// Scope is the unified data permission condition built by
	// services/odm.DataScopeCond.
	Scope builder.Cond
	// ListSpec is the column header filter and sort of the list page.
	ListSpec
}

func ListMaterials(ctx context.Context, opts MaterialListOptions) ([]*Material, int64, error) {
	if opts.Page <= 0 {
		opts.Page = 1
	}
	if opts.PageSize <= 0 {
		opts.PageSize = 20
	}

	countQuery := db.GetEngine(ctx).Table("odm_material")
	listQuery := db.GetEngine(ctx).Table("odm_material")

	if keyword := strings.TrimSpace(opts.Keyword); keyword != "" {
		like := "%" + strings.ToLower(keyword) + "%"
		condition := "(LOWER(material_code) LIKE ? OR LOWER(material_name) LIKE ? OR LOWER(specification) LIKE ? OR LOWER(supplier_material_code) LIKE ?)"
		args := []any{like, like, like, like}
		countQuery = countQuery.Where(condition, args...)
		listQuery = listQuery.Where(condition, args...)
	}

	if opts.InquiryStatus != "" {
		countQuery = countQuery.And("inquiry_status = ?", opts.InquiryStatus)
		listQuery = listQuery.And("inquiry_status = ?", opts.InquiryStatus)
	}
	if opts.Status != "" {
		countQuery = countQuery.And("status = ?", opts.Status)
		listQuery = listQuery.And("status = ?", opts.Status)
	}

	if opts.CategoryID > 0 {
		countQuery = countQuery.And("category_id = ?", opts.CategoryID)
		listQuery = listQuery.And("category_id = ?", opts.CategoryID)
	}

	if opts.SupplierID > 0 {
		countQuery = countQuery.And("supplier_id = ?", opts.SupplierID)
		listQuery = listQuery.And("supplier_id = ?", opts.SupplierID)
	}
	if opts.Scope != nil {
		countQuery = countQuery.Where(opts.Scope)
		listQuery = listQuery.Where(opts.Scope)
	}

	countQuery = opts.ListSpec.Where(countQuery)
	listQuery = opts.ListSpec.Where(listQuery)
	total, err := countQuery.Count(new(Material))
	if err != nil {
		return nil, 0, fmt.Errorf("ListMaterials: count: %w", err)
	}

	materials := make([]*Material, 0)
	err = opts.ListSpec.Order(listQuery, "updated_at", "id").
		Limit(opts.PageSize, (opts.Page-1)*opts.PageSize).
		Find(&materials)
	if err != nil {
		return nil, 0, fmt.Errorf("ListMaterials: query: %w", err)
	}

	return materials, total, nil
}

func GetMaterialByID(ctx context.Context, id int64) (*Material, error) {
	if id <= 0 {
		return nil, fmt.Errorf("GetMaterialByID: invalid ID")
	}

	material := new(Material)
	has, err := db.GetEngine(ctx).ID(id).Get(material)
	if err != nil {
		return nil, fmt.Errorf("GetMaterialByID: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("物料不存在")
	}

	return material, nil
}

func CreateMaterial(ctx context.Context, material *Material) error {
	if material == nil {
		return fmt.Errorf("CreateMaterial: material cannot be nil")
	}

	if material.InquiryStatus == "" {
		material.InquiryStatus = MaterialInquiryPending
	}
	_, err := db.GetEngine(ctx).Insert(material)
	if err != nil {
		return fmt.Errorf("CreateMaterial: %w", err)
	}
	return nil
}

func UpdateMaterial(ctx context.Context, material *Material) error {
	if material == nil || material.ID <= 0 {
		return fmt.Errorf("UpdateMaterial: invalid material")
	}

	affected, err := db.GetEngine(ctx).
		ID(material.ID).
		Cols(
			"material_name", "model", "manufacturer",
			"category_id",
			"specification",
			"unit",
			"supplier_id",
			"supplier_material_code",
			"brand",
			"shelf_life_days",
			"purchase_price",
			"currency",
			"min_purchase_qty",
			"storage_condition",
			"status",
			"remark",
			"schema_version",
			"ext_json",
		).
		Update(material)
	if err != nil {
		return fmt.Errorf("UpdateMaterial: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("物料不存在")
	}
	return nil
}

func UpdateMaterialStatus(ctx context.Context, id int64, status string) error {
	if id <= 0 || (status != "enabled" && status != "disabled") {
		return fmt.Errorf("UpdateMaterialStatus: invalid parameters")
	}

	affected, err := db.GetEngine(ctx).
		ID(id).
		Cols("status").
		Update(&Material{Status: status})
	if err != nil {
		return fmt.Errorf("UpdateMaterialStatus: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("物料不存在")
	}
	return nil
}

func DeleteMaterial(ctx context.Context, id int64) error {
	if id <= 0 {
		return fmt.Errorf("DeleteMaterial: invalid ID")
	}

	affected, err := db.GetEngine(ctx).ID(id).Delete(new(Material))
	if err != nil {
		return fmt.Errorf("DeleteMaterial: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("物料不存在")
	}
	return nil
}
