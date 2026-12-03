package odm

import (
	"gitea.dev/models/db"
	repo_model "gitea.dev/models/repo"
	"time"
)

const (
	MaterialInquiryPending    = "pending"
	MaterialInquiryProcessing = "processing"
	MaterialInquiryCompleted  = "completed"
)

func ValidMaterialInquiryStatus(s string) bool {
	return s == MaterialInquiryPending || s == MaterialInquiryProcessing || s == MaterialInquiryCompleted
}
func MaterialInquiryStatusLabel(s string) string {
	switch s {
	case "pending":
		return "未询价"
	case "processing":
		return "询价中"
	case "completed":
		return "已完成"
	default:
		return s
	}
}
func (m *Material) InquiryStatusLabel() string { return MaterialInquiryStatusLabel(m.InquiryStatus) }

type MaterialInquiry struct {
	ID                int64                      `xorm:"pk autoincr"`
	InquiryCode       string                     `xorm:"VARCHAR(64) NOT NULL UNIQUE"`
	MaterialID        int64                      `xorm:"NOT NULL INDEX"`
	Subject           string                     `xorm:"VARCHAR(255) NOT NULL"`
	Description       string                     `xorm:"TEXT"`
	ExpectedQuoteDate string                     `xorm:"VARCHAR(10)"`
	Remark            string                     `xorm:"TEXT"`
	Status            string                     `xorm:"VARCHAR(20) NOT NULL DEFAULT 'processing' INDEX"`
	EffectiveQuoteID  int64                      `xorm:"NOT NULL DEFAULT 0"`
	IsApproved        bool                       `xorm:"NOT NULL DEFAULT true"`
	CreatedBy         int64                      `xorm:"NOT NULL INDEX"`
	CreatedAt         time.Time                  `xorm:"created"`
	UpdatedAt         time.Time                  `xorm:"updated"`
	Quotes            []*MaterialInquirySupplier `xorm:"-"`
	// Latest is the newest quoted revision of each supplier, cheapest first
	// (for comparison); Effective is the chosen effective quote.
	Latest      []*MaterialInquirySupplier `xorm:"-"`
	Effective   *MaterialInquirySupplier   `xorm:"-"`
	Attachments []*MaterialAttachment      `xorm:"-"`
}

func (MaterialInquiry) TableName() string { return "odm_material_inquiry" }
func (m *MaterialInquiry) StatusLabel() string {
	if m.Status == "pending" {
		return "待发起"
	}
	return MaterialInquiryStatusLabel(m.Status)
}

// One immutable supplier participation per inquiry; quote edits add a new
// revision, retaining prior terms and files rather than overwriting history.
type MaterialInquirySupplier struct {
	ID           int64                 `xorm:"pk autoincr"`
	InquiryID    int64                 `xorm:"NOT NULL INDEX UNIQUE(inquiry_supplier_revision)"`
	SupplierID   int64                 `xorm:"NOT NULL INDEX UNIQUE(inquiry_supplier_revision)"`
	Revision     int                   `xorm:"NOT NULL DEFAULT 0 UNIQUE(inquiry_supplier_revision)"`
	SupplierName string                `xorm:"VARCHAR(255) NOT NULL"`
	Price        string                `xorm:"DECIMAL(18,6)"`
	Currency     string                `xorm:"VARCHAR(10)"`
	PriceUnit    string                `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`
	QuoteDate    string                `xorm:"VARCHAR(10)"`
	ValidUntil   string                `xorm:"VARCHAR(10)"`
	Remark       string                `xorm:"TEXT"`
	CreatedBy    int64                 `xorm:"NOT NULL"`
	CreatedAt    time.Time             `xorm:"created"`
	Attachments  []*MaterialAttachment `xorm:"-"`
}

func (MaterialInquirySupplier) TableName() string { return "odm_material_inquiry_supplier" }

type MaterialAttachment struct {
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
	Caption     string    `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	CreatedAt   time.Time `xorm:"created"`
}

func (MaterialAttachment) TableName() string       { return "odm_material_attachment" }
func (a *MaterialAttachment) RelativePath() string { return repo_model.AttachmentRelativePath(a.UUID) }

// Kinds of material attachments. Images and videos of the material itself
// (inquiry_id = 0 AND quote_id = 0) form the material album (T21).
const (
	MaterialMediaImage = "image"
	MaterialMediaVideo = "video"
	MaterialMediaFile  = "file"
)

// IsAlbumMedia reports whether the attachment is an image or video of the
// material album rather than an inquiry/quote/draft file or a plain file.
func (a *MaterialAttachment) IsAlbumMedia() bool {
	return a != nil && a.MaterialID > 0 && a.InquiryID == 0 && a.QuoteID == 0 &&
		(a.Kind == MaterialMediaImage || a.Kind == MaterialMediaVideo)
}

// Nullable key leaves independent and historical material rows unrestricted.
// A committed draft has exactly one material even after interrupted recovery.
func init() {
	db.RegisterModel(new(MaterialInquiry))
	db.RegisterModel(new(MaterialInquirySupplier))
	db.RegisterModel(new(MaterialAttachment))
}
