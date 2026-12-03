package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"
)

const (
	ProductReleasePendingApproval = "pending_approval"
	ProductReleaseReleased        = "released"
	ProductReleaseRejected        = "rejected"
)

// ProductRelease stores an immutable product release candidate
// and its final Git tag.
type ProductRelease struct {
	ID int64 `xorm:"pk autoincr"`

	ProductVersionID int64 `xorm:"NOT NULL INDEX"`
	RepoID           int64 `xorm:"NOT NULL UNIQUE(product_release_repo_tag)"`

	ReleaseVersion string `xorm:"VARCHAR(100) NOT NULL"`
	GitTag         string `xorm:"VARCHAR(255) NOT NULL UNIQUE(product_release_repo_tag)"`

	CommitSHA string `xorm:"VARCHAR(64) NOT NULL"`

	// Immutable BOM snapshot captured when the release task is created.
	BOMSnapshot string `xorm:"TEXT NOT NULL"`

	ReleaseStatus string `xorm:"VARCHAR(30) NOT NULL INDEX"`

	CreatedBy  int64 `xorm:"NOT NULL"`
	ReleasedBy int64 `xorm:"NOT NULL"`
	ReleasedAt time.Time

	IsApproved bool `xorm:"NOT NULL DEFAULT true"`

	// Immutable cost snapshot (T11) captured with the BOM snapshot: unit cost
	// in CNY and the JSON of ReleaseCostSnapshot.
	UnitCost     string `xorm:"DECIMAL(18,6) NOT NULL DEFAULT 0"`
	CostSnapshot string `xorm:"TEXT"`

	// Immutable extension snapshot of the product version, captured with the
	// BOM snapshot: the Schema category, the Schema version and ext_json the
	// version carried. SchemaVersion 0 means the version had common fields only.
	SchemaCategoryID int64  `xorm:"NOT NULL DEFAULT 0"`
	SchemaVersion    int    `xorm:"NOT NULL DEFAULT 0"`
	ExtJSON          string `xorm:"TEXT"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`

	PriceTiers []*ProductReleasePriceTier `xorm:"-"`
	CostLines  []*ReleaseCostLine         `xorm:"-"`
}

// ReleaseCostSnapshot is the cost calculation frozen into a release.
type ReleaseCostSnapshot struct {
	Currency   string             `json:"currency"`
	Formula    string             `json:"formula"`
	CapturedAt string             `json:"captured_at"`
	UnitCost   string             `json:"unit_cost"`
	Lines      []*ReleaseCostLine `json:"lines"`
}

// ReleaseCostLine is one BOM line with its unit price source at release time.
type ReleaseCostLine struct {
	BOMID        int64  `json:"bom_id"`
	MaterialID   int64  `json:"material_id"`
	MaterialCode string `json:"material_code"`
	MaterialName string `json:"material_name"`
	Quantity     string `json:"quantity"`
	Unit         string `json:"unit"`
	UnitPrice    string `json:"unit_price"`
	PriceUnit    string `json:"price_unit,omitempty"`
	LineCost     string `json:"line_cost"`
	InquiryID    int64  `json:"inquiry_id"`
	InquiryCode  string `json:"inquiry_code"`
	QuoteID      int64  `json:"quote_id"`
	SupplierName string `json:"supplier_name"`
	QuoteDate    string `json:"quote_date"`
	ValidUntil   string `json:"valid_until"`
}

// ProductReleasePriceTier is an immutable MOQ price tier of a release (T11).
// Orders reference these rows, never the editable version tiers.
type ProductReleasePriceTier struct {
	ID                  int64     `xorm:"pk autoincr"`
	ReleaseID           int64     `xorm:"NOT NULL INDEX UNIQUE(release_price_tier_moq)"`
	MOQ                 int64     `xorm:"'moq' NOT NULL UNIQUE(release_price_tier_moq)"`
	TargetMarginPercent string    `xorm:"DECIMAL(9,4) NOT NULL"`
	UnitCost            string    `xorm:"DECIMAL(18,6) NOT NULL"`
	SalePrice           string    `xorm:"DECIMAL(18,6) NOT NULL"`
	Currency            string    `xorm:"VARCHAR(10) NOT NULL"`
	CreatedAt           time.Time `xorm:"created"`
}

func (ProductReleasePriceTier) TableName() string { return "odm_product_release_price_tier" }

func (ProductRelease) TableName() string {
	return "odm_product_release"
}

func init() {
	db.RegisterModel(new(ProductRelease))
	db.RegisterModel(new(ProductReleasePriceTier))
}

// GetProductReleasePriceTierByID returns one frozen release price tier (T12).
func GetProductReleasePriceTierByID(ctx context.Context, id int64) (*ProductReleasePriceTier, error) {
	if id <= 0 {
		return nil, fmt.Errorf("发布价格档无效")
	}
	item := new(ProductReleasePriceTier)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, fmt.Errorf("发布价格档不存在")
	}
	return item, nil
}
