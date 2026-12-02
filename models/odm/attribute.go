package odm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"

	"xorm.io/xorm"
)

// Attribute represents an ODM reusable attribute definition.
type Attribute struct {
	ID int64 `xorm:"pk autoincr"`

	AttributeCode string `xorm:"VARCHAR(100) UNIQUE NOT NULL"`
	AttributeName string `xorm:"VARCHAR(255) NOT NULL"`
	DataType      string `xorm:"VARCHAR(30) NOT NULL"`

	Description    string `xorm:"TEXT"`
	Unit           string `xorm:"VARCHAR(50)"`
	OptionsJSON    string `xorm:"TEXT"`
	DefaultValue   string `xorm:"TEXT"`
	ValidationJSON string `xorm:"TEXT"`

	Status    string    `xorm:"VARCHAR(20) NOT NULL"`
	CreatedBy int64     `xorm:"NOT NULL"`
	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (Attribute) TableName() string {
	return "odm_attribute"
}

func init() {
	db.RegisterModel(new(Attribute))
}

// AttributeListOptions defines attribute list filters.
type AttributeListOptions struct {
	Keyword  string
	DataType string
	Status   string
	Page     int
	PageSize int
	// ListSpec carries the column header filters and sort.
	ListSpec
}

// ListAttributes returns filtered and paginated attributes.
func ListAttributes(ctx context.Context, opts AttributeListOptions) ([]*Attribute, int64, error) {
	if opts.Page <= 0 {
		opts.Page = 1
	}
	if opts.PageSize <= 0 {
		opts.PageSize = 20
	}

	// The count and the page query each get their own session: a session
	// resets its conditions after Count.
	query := func() *xorm.Session {
		engine := db.GetEngine(ctx).Table("odm_attribute")
		if keyword := strings.TrimSpace(opts.Keyword); keyword != "" {
			like := "%" + strings.ToLower(keyword) + "%"
			engine = engine.Where(
				"(LOWER(attribute_name) LIKE ? OR LOWER(attribute_code) LIKE ?)",
				like, like,
			)
		}
		if opts.DataType != "" {
			engine = engine.And("data_type = ?", opts.DataType)
		}
		if opts.Status != "" {
			engine = engine.And("status = ?", opts.Status)
		}
		return opts.ListSpec.Where(engine)
	}

	total, err := query().Count(new(Attribute))
	if err != nil {
		return nil, 0, fmt.Errorf("count ODM attributes: %w", err)
	}

	attributes := make([]*Attribute, 0)
	err = opts.ListSpec.OrderBy(query(), "id ASC", "id").
		Limit(opts.PageSize, (opts.Page-1)*opts.PageSize).
		Find(&attributes)
	if err != nil {
		return nil, 0, fmt.Errorf("list ODM attributes: %w", err)
	}

	return attributes, total, nil
}

// GetAttributeByID returns an attribute by ID.
func GetAttributeByID(ctx context.Context, id int64) (*Attribute, error) {
	attribute := new(Attribute)

	has, err := db.GetEngine(ctx).ID(id).Get(attribute)
	if err != nil {
		return nil, fmt.Errorf("get ODM attribute: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("ODM attribute %d not found", id)
	}

	return attribute, nil
}

// CreateAttribute inserts a new attribute.
func CreateAttribute(ctx context.Context, attribute *Attribute) error {
	if attribute == nil {
		return fmt.Errorf("attribute cannot be nil")
	}

	_, err := db.GetEngine(ctx).Insert(attribute)
	if err != nil {
		return fmt.Errorf("create ODM attribute: %w", err)
	}

	return nil
}

// UpdateAttribute updates editable attribute fields.
// AttributeCode and DataType are intentionally immutable.
func UpdateAttribute(ctx context.Context, attribute *Attribute) error {
	if attribute == nil || attribute.ID <= 0 {
		return fmt.Errorf("invalid ODM attribute")
	}

	affected, err := db.GetEngine(ctx).
		ID(attribute.ID).
		Cols(
			"attribute_name",
			"description",
			"unit",
			"options_json",
			"default_value",
			"validation_json",
			"status",
		).
		Update(attribute)
	if err != nil {
		return fmt.Errorf("update ODM attribute: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("ODM attribute %d not found", attribute.ID)
	}

	return nil
}

// UpdateAttributeStatus enables or disables an attribute.
func UpdateAttributeStatus(ctx context.Context, id int64, status string) error {
	if id <= 0 {
		return fmt.Errorf("invalid ODM attribute ID")
	}

	if status != "enabled" && status != "disabled" {
		return fmt.Errorf("invalid ODM attribute status")
	}

	affected, err := db.GetEngine(ctx).
		ID(id).
		Cols("status").
		Update(&Attribute{Status: status})
	if err != nil {
		return fmt.Errorf("update ODM attribute status: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("ODM attribute %d not found", id)
	}

	return nil
}

// CountAttributesByStatus returns the number of attributes in a status.
func CountAttributesByStatus(ctx context.Context, status string) (int64, error) {
	return db.GetEngine(ctx).
		Where("status = ?", status).
		Count(new(Attribute))
}
