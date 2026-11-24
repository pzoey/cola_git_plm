package v29

import (
	"context"
	"gitea.dev/modelmigration/base"
	"time"
	"xorm.io/builder"
	"xorm.io/xorm"
	"xorm.io/xorm/schemas"
)

// Frozen schemas preserve old indexes and all existing material/workspace data.
type materialV394 struct {
	ID              int64   `xorm:"pk autoincr"`
	Model           string  `xorm:"VARCHAR(255)"`
	Manufacturer    string  `xorm:"VARCHAR(255)"`
	InquiryStatus   string  `xorm:"VARCHAR(20) NOT NULL DEFAULT 'pending' INDEX(material_rfq_state)"`
	SourceDraftUUID *string `xorm:"VARCHAR(36) UNIQUE"`
}

func (materialV394) TableName() string { return "odm_material" }

type workspaceV394 struct {
	ID                  int64  `xorm:"pk autoincr"`
	TaskID              int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	TaskTitle           string `xorm:"VARCHAR(255)"`
	MaterialChangesJSON string `xorm:"LONGTEXT"`
}

func (workspaceV394) TableName() string { return "odm_commit_workspace" }

type MaterialInquiryV394 struct {
	ID                int64     `xorm:"pk autoincr"`
	InquiryCode       string    `xorm:"VARCHAR(64) NOT NULL UNIQUE"`
	MaterialID        int64     `xorm:"NOT NULL INDEX"`
	Subject           string    `xorm:"VARCHAR(255) NOT NULL"`
	Description       string    `xorm:"TEXT"`
	ExpectedQuoteDate string    `xorm:"VARCHAR(10)"`
	Remark            string    `xorm:"TEXT"`
	Status            string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'processing' INDEX"`
	CreatedBy         int64     `xorm:"NOT NULL INDEX"`
	CreatedAt         time.Time `xorm:"created"`
	UpdatedAt         time.Time `xorm:"updated"`
}

func (MaterialInquiryV394) TableName() string { return "odm_material_inquiry" }

type MaterialInquirySupplierV394 struct {
	ID           int64     `xorm:"pk autoincr"`
	InquiryID    int64     `xorm:"NOT NULL INDEX UNIQUE(inquiry_supplier_revision)"`
	SupplierID   int64     `xorm:"NOT NULL INDEX UNIQUE(inquiry_supplier_revision)"`
	Revision     int       `xorm:"NOT NULL DEFAULT 0 UNIQUE(inquiry_supplier_revision)"`
	SupplierName string    `xorm:"VARCHAR(255) NOT NULL"`
	Price        string    `xorm:"DECIMAL(18,6)"`
	Currency     string    `xorm:"VARCHAR(10)"`
	QuoteDate    string    `xorm:"VARCHAR(10)"`
	ValidUntil   string    `xorm:"VARCHAR(10)"`
	Remark       string    `xorm:"TEXT"`
	CreatedBy    int64     `xorm:"NOT NULL"`
	CreatedAt    time.Time `xorm:"created"`
}

func (MaterialInquirySupplierV394) TableName() string { return "odm_material_inquiry_supplier" }

type MaterialAttachmentV394 struct {
	ID          int64     `xorm:"pk autoincr"`
	MaterialID  int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	InquiryID   int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	QuoteID     int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	WorkspaceID int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	DraftUUID   string    `xorm:"VARCHAR(36)"`
	Kind        string    `xorm:"VARCHAR(10)"`
	MIME        string    `xorm:"VARCHAR(128)"`
	SHA256      string    `xorm:"'sha256' VARCHAR(64)"`
	UUID        string    `xorm:"VARCHAR(36) NOT NULL UNIQUE"`
	Name        string    `xorm:"VARCHAR(255) NOT NULL"`
	Size        int64     `xorm:"NOT NULL"`
	UploaderID  int64     `xorm:"NOT NULL"`
	CreatedAt   time.Time `xorm:"created"`
}

func (MaterialAttachmentV394) TableName() string { return "odm_material_attachment" }

func AddMaterialInquiryWorkbench(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true, IgnoreConstrains: true}, new(materialV394), new(workspaceV394)); err != nil {
		return err
	}
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(MaterialInquiryV394), new(MaterialInquirySupplierV394), new(MaterialAttachmentV394)); err != nil {
		return err
	}
	// Preserve every old material unique index while adding just this new key.
	tables, err := x.DBMetas()
	if err != nil {
		return err
	}
	hasDraftKey := false
	for _, table := range tables {
		if table.Name == x.TableName(new(materialV394)) {
			for _, index := range table.Indexes {
				if index.Type == schemas.UniqueType && len(index.Cols) == 1 && index.Cols[0] == "source_draft_uuid" {
					hasDraftKey = true
				}
			}
		}
	}
	if !hasDraftKey {
		session := x.NewSession()
		defer session.Close()
		if err := session.CreateUniques(new(materialV394)); err != nil {
			return err
		}
	}
	_, err = x.Where(builder.Or(builder.Eq{"inquiry_status": ""}, builder.IsNull{"inquiry_status"})).Cols("inquiry_status").Update(&materialV394{InquiryStatus: "pending"})
	return err
}
