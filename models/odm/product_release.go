package odm

import (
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

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (ProductRelease) TableName() string {
	return "odm_product_release"
}

func init() {
	db.RegisterModel(new(ProductRelease))
}
