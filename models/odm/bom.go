// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"
)

// BOM represents one material line in a product version's BOM.
type BOM struct {
	ID int64 `xorm:"pk autoincr"`

	ProductVersionID int64 `xorm:"NOT NULL INDEX UNIQUE(bom_version_material)"`
	MaterialID       int64 `xorm:"NOT NULL INDEX UNIQUE(bom_version_material)"`

	Quantity string `xorm:"DECIMAL(18,6) NOT NULL"`
	Unit     string `xorm:"VARCHAR(30) NOT NULL"`
	Remark   string `xorm:"TEXT"`
	EstimatedUnitPrice string `xorm:"VARCHAR(24) NOT NULL DEFAULT ''"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`

	MaterialCode string `xorm:"-"`
	MaterialName string `xorm:"-"`
}

func (BOM) TableName() string {
	return "odm_bom"
}

// ListBOMByMaterialID returns formal BOM lines that use this material.
func ListBOMByMaterialID(ctx context.Context, materialID int64) ([]*BOM, error) {
	if materialID <= 0 {
		return []*BOM{}, nil
	}
	items := make([]*BOM, 0)
	err := db.GetEngine(ctx).
		Where("material_id = ?", materialID).
		Asc("product_version_id").
		Asc("id").
		Find(&items)
	if err != nil {
		return nil, fmt.Errorf("ListBOMByMaterialID: %w", err)
	}
	return items, nil
}

// BOMUpdateRecord stores a pending or committed BOM change.
type BOMUpdateRecord struct {
	ID int64 `xorm:"pk autoincr"`

	ProductVersionID int64 `xorm:"NOT NULL INDEX"`
	// Nullable only for historical records that cannot be safely attributed.
	WorkspaceUUID string `xorm:"VARCHAR(36) INDEX"`
	BOMID            int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`

	Operation string `xorm:"VARCHAR(20) NOT NULL INDEX"`

	BeforeData string `xorm:"TEXT"`
	AfterData  string `xorm:"TEXT"`

	UpdateStatus string `xorm:"VARCHAR(20) NOT NULL INDEX"`

	CommitSHA string `xorm:"VARCHAR(64)"`

	CreatedBy int64     `xorm:"NOT NULL"`
	CreatedAt time.Time `xorm:"created"`
}

func (BOMUpdateRecord) TableName() string {
	return "odm_bom_update_record"
}

func init() {
	db.RegisterModel(new(BOM))
	db.RegisterModel(new(BOMUpdateRecord))
}

const (
	BOMOperationCreate = "create"
	BOMOperationUpdate = "update"
	BOMOperationDelete = "delete"

	BOMUpdatePending    = "pending"
	BOMUpdateCommitting = "committing"
	BOMUpdateCommitted  = "committed"
	BOMUpdateCancelled  = "cancelled"
)

// ListBOM returns the formal BOM of one product version.
func ListBOM(
	ctx context.Context,
	productVersionID int64,
) ([]*BOM, error) {
	if productVersionID <= 0 {
		return nil, fmt.Errorf("ListBOM: invalid product version ID")
	}

	items := make([]*BOM, 0)

	err := db.GetEngine(ctx).
		Where("product_version_id = ?", productVersionID).
		Asc("id").
		Find(&items)
	if err != nil {
		return nil, fmt.Errorf("ListBOM: %w", err)
	}

	return items, nil
}

// GetBOMByID returns one formal BOM line.
func GetBOMByID(
	ctx context.Context,
	id int64,
) (*BOM, error) {
	if id <= 0 {
		return nil, fmt.Errorf("GetBOMByID: invalid ID")
	}

	item := new(BOM)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, fmt.Errorf("GetBOMByID: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("BOM记录不存在")
	}

	return item, nil
}

// CreateBOMUpdateRecord creates a pending engineering change.
// It never modifies the formal BOM.
func CreateBOMUpdateRecord(
	ctx context.Context,
	record *BOMUpdateRecord,
) error {
	if record == nil {
		return fmt.Errorf("CreateBOMUpdateRecord: record cannot be nil")
	}

	if record.ProductVersionID <= 0 {
		return fmt.Errorf("产品版本不能为空")
	}

	if strings.TrimSpace(record.WorkspaceUUID) == "" {
		return fmt.Errorf("BOM变更必须归属明确的工程工作区")
	}
	if record.CreatedBy <= 0 {
		return fmt.Errorf("创建人不能为空")
	}

	switch record.Operation {
	case BOMOperationCreate:
		if record.BOMID != 0 || record.AfterData == "" {
			return fmt.Errorf("新增变更记录参数不正确")
		}

	case BOMOperationUpdate:
		if record.BOMID <= 0 ||
			record.BeforeData == "" ||
			record.AfterData == "" {
			return fmt.Errorf("修改变更记录参数不正确")
		}

	case BOMOperationDelete:
		if record.BOMID <= 0 || record.BeforeData == "" {
			return fmt.Errorf("删除变更记录参数不正确")
		}

	default:
		return fmt.Errorf("不支持的BOM变更类型")
	}

	if record.UpdateStatus == "" {
		record.UpdateStatus = BOMUpdatePending
	}
	if record.UpdateStatus != BOMUpdatePending {
		return fmt.Errorf("新建变更记录状态必须为pending")
	}

	record.CommitSHA = ""

	_, err := db.GetEngine(ctx).Insert(record)
	if err != nil {
		return fmt.Errorf("CreateBOMUpdateRecord: %w", err)
	}

	return nil
}

// GetBOMUpdateRecordByID returns one engineering change record.
func GetBOMUpdateRecordByID(
	ctx context.Context,
	id int64,
) (*BOMUpdateRecord, error) {
	if id <= 0 {
		return nil, fmt.Errorf("GetBOMUpdateRecordByID: invalid ID")
	}

	record := new(BOMUpdateRecord)
	has, err := db.GetEngine(ctx).ID(id).Get(record)
	if err != nil {
		return nil, fmt.Errorf("GetBOMUpdateRecordByID: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("BOM变更记录不存在")
	}

	return record, nil
}

// ListBOMUpdateRecords returns change records for one product version.
func ListBOMUpdateRecords(
	ctx context.Context,
	productVersionID int64,
	status string,
) ([]*BOMUpdateRecord, error) {
	if productVersionID <= 0 {
		return nil, fmt.Errorf("ListBOMUpdateRecords: invalid product version ID")
	}

	query := db.GetEngine(ctx).
		Where("product_version_id = ?", productVersionID)

	if status != "" {
		query = query.And("update_status = ?", status)
	}

	records := make([]*BOMUpdateRecord, 0)

	err := query.
		Desc("created_at").
		Desc("id").
		Find(&records)
	if err != nil {
		return nil, fmt.Errorf("ListBOMUpdateRecords: %w", err)
	}

	return records, nil
}

// ListPendingBOMUpdateRecords returns pending changes for one version.
func ListPendingBOMUpdateRecords(
	ctx context.Context,
	productVersionID int64,
	workspaceUUID string,
) ([]*BOMUpdateRecord, error) {
	workspaceUUID = strings.TrimSpace(workspaceUUID)
	if productVersionID <= 0 || workspaceUUID == "" {
		return nil, fmt.Errorf("产品版本或工作区UUID无效")
	}
	records := make([]*BOMUpdateRecord, 0)
	err := db.GetEngine(ctx).
		Where("product_version_id = ?", productVersionID).
		And("workspace_uuid = ?", workspaceUUID).
		And("update_status = ?", BOMUpdatePending).
		Desc("created_at").Desc("id").Find(&records)
	if err != nil {
		return nil, fmt.Errorf("ListPendingBOMUpdateRecords: %w", err)
	}
	return records, nil
}

// CountPendingBOMUpdateRecords counts every pending/committing BOM change for a version.
// Release eligibility is version-wide and must see records from every workspace.
func CountPendingBOMUpdateRecords(ctx context.Context, productVersionID int64) (int64, error) {
	if productVersionID <= 0 {
		return 0, fmt.Errorf("产品版本ID无效")
	}
	return db.GetEngine(ctx).
		Where("product_version_id = ?", productVersionID).
		And("update_status IN (?, ?)", BOMUpdatePending, BOMUpdateCommitting).
		Count(new(BOMUpdateRecord))
}

// CountUnassignedPendingBOMUpdateRecords counts legacy pending/committing records
// whose original workspace cannot be proven. They are retained and never auto-bound.
func CountUnassignedPendingBOMUpdateRecords(ctx context.Context, productVersionID int64) (int64, error) {
	if productVersionID <= 0 {
		return 0, fmt.Errorf("产品版本ID无效")
	}
	return db.GetEngine(ctx).
		Where("product_version_id = ?", productVersionID).
		And("update_status IN (?, ?)", BOMUpdatePending, BOMUpdateCommitting).
		And("(workspace_uuid IS NULL OR workspace_uuid = '')").
		Count(new(BOMUpdateRecord))
}

// ListBOMUpdateRecordsByCommitSHA returns BOM changes persisted for one Git commit.
func ListBOMUpdateRecordsByCommitSHA(ctx context.Context, productVersionID int64, commitSHA string) ([]*BOMUpdateRecord, error) {
	commitSHA = strings.TrimSpace(commitSHA)
	if productVersionID <= 0 || commitSHA == "" {
		return []*BOMUpdateRecord{}, nil
	}
	records := make([]*BOMUpdateRecord, 0)
	err := db.GetEngine(ctx).
		Where("product_version_id = ?", productVersionID).
		And("commit_sha = ?", commitSHA).
		In("update_status", []string{BOMUpdateCommitted, BOMUpdateCommitting}).
		Asc("id").
		Find(&records)
	if err != nil {
		return nil, fmt.Errorf("ListBOMUpdateRecordsByCommitSHA: %w", err)
	}
	return records, nil
}

// CountBOMUpdateRecordsByCommitSHAs counts BOM changes for the given commit SHAs.
func CountBOMUpdateRecordsByCommitSHAs(ctx context.Context, productVersionID int64, commitSHAs []string) (map[string]int, error) {
	counts := make(map[string]int, len(commitSHAs))
	if productVersionID <= 0 || len(commitSHAs) == 0 {
		return counts, nil
	}
	type shaCount struct {
		CommitSHA string `xorm:"commit_sha"`
		Cnt       int    `xorm:"cnt"`
	}
	rows := make([]*shaCount, 0)
	err := db.GetEngine(ctx).
		Table("odm_bom_update_record").
		Select("commit_sha, COUNT(*) AS cnt").
		Where("product_version_id = ?", productVersionID).
		In("commit_sha", commitSHAs).
		In("update_status", []string{BOMUpdateCommitted, BOMUpdateCommitting}).
		GroupBy("commit_sha").
		Find(&rows)
	if err != nil {
		return nil, fmt.Errorf("CountBOMUpdateRecordsByCommitSHAs: %w", err)
	}
	for _, row := range rows {
		counts[row.CommitSHA] = row.Cnt
	}
	return counts, nil
}

// UpdateBOMUpdateRecordStatus changes the lifecycle status.
// Only explicitly permitted transitions are accepted.

func UpdateBOMUpdateRecordStatus(
	ctx context.Context,
	id int64,
	status string,
	commitSHA string,
) error {
	if id <= 0 {
		return fmt.Errorf("UpdateBOMUpdateRecordStatus: invalid ID")
	}

	record, err := GetBOMUpdateRecordByID(ctx, id)
	if err != nil {
		return err
	}

	commitSHA = strings.TrimSpace(commitSHA)

	// 校验允许的状态迁移。
	switch record.UpdateStatus {
	case BOMUpdatePending:
		if status != BOMUpdateCommitting &&
			status != BOMUpdateCancelled {
			return fmt.Errorf("pending状态不允许变更为%s", status)
		}

	case BOMUpdateCommitting:
		if status != BOMUpdatePending &&
			status != BOMUpdateCommitted {
			return fmt.Errorf("committing状态不允许变更为%s", status)
		}

		// Git 已经成功的记录不允许退回 pending。
		if status == BOMUpdatePending && record.CommitSHA != "" {
			return fmt.Errorf("Git Commit 已成功，不能恢复为pending")
		}

	case BOMUpdateCommitted:
		if status == BOMUpdateCommitted &&
			commitSHA != "" &&
			commitSHA == record.CommitSHA {
			return nil
		}
		return fmt.Errorf("已提交的BOM变更记录不可修改")

	case BOMUpdateCancelled:
		return fmt.Errorf("已撤销的BOM变更记录不可修改")

	default:
		return fmt.Errorf("未知的BOM变更状态")
	}

	if status == BOMUpdateCommitted && commitSHA == "" {
		return fmt.Errorf("提交成功必须提供Git Commit SHA")
	}

	if status != BOMUpdateCommitted && commitSHA != "" {
		return fmt.Errorf("只有committed状态允许设置Commit SHA")
	}

	// 使用原状态作为更新条件，防止并发覆盖。
	affected, err := db.GetEngine(ctx).
		Where(
			"id = ? AND update_status = ?",
			id,
			record.UpdateStatus,
		).
		Cols("update_status", "commit_sha").
		Update(&BOMUpdateRecord{
			UpdateStatus: status,
			CommitSHA:    commitSHA,
		})
	if err != nil {
		return fmt.Errorf("UpdateBOMUpdateRecordStatus: %w", err)
	}

	if affected == 0 {
		return fmt.Errorf("BOM变更记录已被其他请求修改，请重新读取")
	}

	return nil
}

// PersistCommittingBOMCommitSHA persists the Git commit SHA
// before applying formal BOM changes.
func PersistCommittingBOMCommitSHA(
	ctx context.Context,
	productVersionID int64,
	workspaceUUID string,
	commitSHA string,
) error {
	workspaceUUID = strings.TrimSpace(workspaceUUID)
	if productVersionID <= 0 || workspaceUUID == "" || strings.TrimSpace(commitSHA) == "" {
		return fmt.Errorf("产品版本或Commit SHA无效")
	}

	commitSHA = strings.TrimSpace(commitSHA)

	return db.WithTx(ctx, func(txCtx context.Context) error {
		records := make([]*BOMUpdateRecord, 0)

		err := db.GetEngine(txCtx).
			Where("product_version_id = ?", productVersionID).
			And("workspace_uuid = ?", workspaceUUID).
			And("update_status = ?", BOMUpdateCommitting).
			Asc("id").
			Find(&records)
		if err != nil {
			return fmt.Errorf("读取BOM变更记录失败: %w", err)
		}

		for _, record := range records {
			if record.CommitSHA != "" {
				if record.CommitSHA != commitSHA {
					return fmt.Errorf(
						"BOM变更记录已有不同的Commit SHA，记录ID=%d",
						record.ID,
					)
				}
				continue
			}

			affected, err := db.GetEngine(txCtx).
				Where(
					"id = ? AND update_status = ? AND (commit_sha = '' OR commit_sha IS NULL)",
					record.ID,
					BOMUpdateCommitting,
				).
				Cols("commit_sha").
				Update(&BOMUpdateRecord{
					CommitSHA: commitSHA,
				})
			if err != nil {
				return fmt.Errorf(
					"保存BOM Commit SHA失败，记录ID=%d: %w",
					record.ID,
					err,
				)
			}

			if affected == 0 {
				return fmt.Errorf(
					"BOM变更记录状态发生变化，记录ID=%d",
					record.ID,
				)
			}
		}

		return nil
	})
}

// CancelBOMUpdateRecord cancels a pending change.
func CancelBOMUpdateRecord(
	ctx context.Context,
	id int64,
) error {
	return UpdateBOMUpdateRecordStatus(
		ctx,
		id,
		BOMUpdateCancelled,
		"",
	)
}
