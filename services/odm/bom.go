package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
)

type BOMLineInput struct {
	MaterialID int64  `json:"material_id"`
	Quantity   string `json:"quantity"`
	Unit       string `json:"unit"`
	Remark     string `json:"remark"`
}

type BOMLineView struct {
	BOMID            int64  `json:"bom_id"`
	MaterialID       int64  `json:"material_id"`
	MaterialCode     string `json:"material_code"`
	MaterialName     string `json:"material_name"`
	Quantity         string `json:"quantity"`
	Unit             string `json:"unit"`
	Remark           string `json:"remark"`
	PendingOperation string `json:"pending_operation"`
	RecordID         int64  `json:"record_id"`
}

type BOMChangePreview struct {
	ProductVersionID int64                        `json:"product_version_id"`
	Lines            []BOMLineView                `json:"lines"`
	Changes          []*odm_model.BOMUpdateRecord `json:"changes"`
}

// ListBOMLines returns the formal BOM with pending changes applied in memory.
func ListBOMLines(
	ctx context.Context,
	productVersionID int64,
) ([]BOMLineView, error) {
	if err := validateBOMProductVersion(ctx, productVersionID); err != nil {
		return nil, err
	}

	formal, err := odm_model.ListBOM(ctx, productVersionID)
	if err != nil {
		return nil, err
	}

	pending, err := odm_model.ListPendingBOMUpdateRecords(ctx, productVersionID)
	if err != nil {
		return nil, err
	}

	lines := make(map[int64]BOMLineView)

	for _, item := range formal {
		lines[item.ID] = BOMLineView{
			BOMID:      item.ID,
			MaterialID: item.MaterialID,
			Quantity:   item.Quantity,
			Unit:       item.Unit,
			Remark:     item.Remark,
		}
	}

	// 临时 ID 使用负数，避免与正式 BOM ID 冲突。
	tempID := int64(-1)

	for _, record := range pending {
		switch record.Operation {
		case odm_model.BOMOperationCreate:
			var input BOMLineInput
			if err := json.Unmarshal([]byte(record.AfterData), &input); err != nil {
				return nil, fmt.Errorf("解析新增BOM变更失败: %w", err)
			}

			lines[tempID] = BOMLineView{
				BOMID:            tempID,
				MaterialID:       input.MaterialID,
				Quantity:         input.Quantity,
				Unit:             input.Unit,
				Remark:           input.Remark,
				PendingOperation: record.Operation,
				RecordID:         record.ID,
			}
			tempID--

		case odm_model.BOMOperationUpdate:
			var input BOMLineInput
			if err := json.Unmarshal([]byte(record.AfterData), &input); err != nil {
				return nil, fmt.Errorf("解析修改BOM变更失败: %w", err)
			}

			line, exists := lines[record.BOMID]
			if !exists {
				return nil, fmt.Errorf("待修改的BOM明细不存在: %d", record.BOMID)
			}

			line.Quantity = input.Quantity
			line.Unit = input.Unit
			line.Remark = input.Remark
			line.PendingOperation = record.Operation
			line.RecordID = record.ID
			lines[record.BOMID] = line

		case odm_model.BOMOperationDelete:
			line, exists := lines[record.BOMID]
			if !exists {
				return nil, fmt.Errorf("待删除的BOM明细不存在: %d", record.BOMID)
			}
			line.PendingOperation = record.Operation
			line.RecordID = record.ID
			lines[record.BOMID] = line
		}
	}

	result := make([]BOMLineView, 0, len(lines))

	for _, line := range lines {
		if line.PendingOperation == odm_model.BOMOperationDelete {
			continue
		}

		material, err := odm_model.GetMaterialByID(ctx, line.MaterialID)
		if err != nil {
			return nil, err
		}

		line.MaterialCode = material.MaterialCode
		line.MaterialName = material.MaterialName
		result = append(result, line)
	}

	return result, nil
}

// CreateBOMLineChange stages a new BOM line.
func CreateBOMLineChange(
	ctx context.Context,
	productVersionID int64,
	userID int64,
	input BOMLineInput,
) error {
	if err := validateBOMProductVersion(ctx, productVersionID); err != nil {
		return err
	}

	if userID <= 0 {
		return fmt.Errorf("创建人无效")
	}

	if err := normalizeBOMLineInput(&input); err != nil {
		return err
	}

	material, err := odm_model.GetMaterialByID(ctx, input.MaterialID)
	if err != nil {
		return err
	}

	if material.Status != "enabled" {
		return fmt.Errorf("停用物料不能用于新增BOM")
	}

	// 新增时使用物料主数据中的计量单位。
	input.Unit = material.Unit

	lines, err := ListBOMLines(ctx, productVersionID)
	if err != nil {
		return err
	}

	for _, line := range lines {
		if line.MaterialID == input.MaterialID {
			return fmt.Errorf("该物料已经存在于当前BOM中")
		}
	}

	after, err := json.Marshal(input)
	if err != nil {
		return err
	}

	return odm_model.CreateBOMUpdateRecord(ctx, &odm_model.BOMUpdateRecord{
		ProductVersionID: productVersionID,
		Operation:        odm_model.BOMOperationCreate,
		AfterData:        string(after),
		UpdateStatus:     odm_model.BOMUpdatePending,
		CreatedBy:        userID,
	})
}

// UpdateBOMLineChange stages an update to an existing BOM line.
func UpdateBOMLineChange(
	ctx context.Context,
	productVersionID int64,
	bomID int64,
	userID int64,
	input BOMLineInput,
) error {
	if err := validateBOMProductVersion(ctx, productVersionID); err != nil {
		return err
	}

	if userID <= 0 || bomID <= 0 {
		return fmt.Errorf("参数无效")
	}

	formal, err := odm_model.GetBOMByID(ctx, bomID)
	if err != nil {
		return err
	}

	if formal.ProductVersionID != productVersionID {
		return fmt.Errorf("BOM明细不属于当前产品版本")
	}

	if err := ensureNoPendingBOMChange(ctx, productVersionID, bomID); err != nil {
		return err
	}

	if err := normalizeBOMLineInput(&input); err != nil {
		return err
	}

	// BOM 明细不允许直接更换物料。
	input.MaterialID = formal.MaterialID

	before, err := json.Marshal(BOMLineInput{
		MaterialID: formal.MaterialID,
		Quantity:   formal.Quantity,
		Unit:       formal.Unit,
		Remark:     formal.Remark,
	})
	if err != nil {
		return err
	}

	after, err := json.Marshal(input)
	if err != nil {
		return err
	}

	return odm_model.CreateBOMUpdateRecord(ctx, &odm_model.BOMUpdateRecord{
		ProductVersionID: productVersionID,
		BOMID:            bomID,
		Operation:        odm_model.BOMOperationUpdate,
		BeforeData:       string(before),
		AfterData:        string(after),
		UpdateStatus:     odm_model.BOMUpdatePending,
		CreatedBy:        userID,
	})
}

// DeleteBOMLineChange stages deletion of an existing BOM line.
func DeleteBOMLineChange(
	ctx context.Context,
	productVersionID int64,
	bomID int64,
	userID int64,
) error {
	if err := validateBOMProductVersion(ctx, productVersionID); err != nil {
		return err
	}

	if userID <= 0 || bomID <= 0 {
		return fmt.Errorf("参数无效")
	}

	formal, err := odm_model.GetBOMByID(ctx, bomID)
	if err != nil {
		return err
	}

	if formal.ProductVersionID != productVersionID {
		return fmt.Errorf("BOM明细不属于当前产品版本")
	}

	if err := ensureNoPendingBOMChange(ctx, productVersionID, bomID); err != nil {
		return err
	}

	before, err := json.Marshal(BOMLineInput{
		MaterialID: formal.MaterialID,
		Quantity:   formal.Quantity,
		Unit:       formal.Unit,
		Remark:     formal.Remark,
	})
	if err != nil {
		return err
	}

	return odm_model.CreateBOMUpdateRecord(ctx, &odm_model.BOMUpdateRecord{
		ProductVersionID: productVersionID,
		BOMID:            bomID,
		Operation:        odm_model.BOMOperationDelete,
		BeforeData:       string(before),
		UpdateStatus:     odm_model.BOMUpdatePending,
		CreatedBy:        userID,
	})
}

// PreviewBOMChanges returns the current BOM and all pending changes.
func PreviewBOMChanges(
	ctx context.Context,
	productVersionID int64,
) (*BOMChangePreview, error) {
	lines, err := ListBOMLines(ctx, productVersionID)
	if err != nil {
		return nil, err
	}

	changes, err := odm_model.ListPendingBOMUpdateRecords(
		ctx,
		productVersionID,
	)
	if err != nil {
		return nil, err
	}

	return &BOMChangePreview{
		ProductVersionID: productVersionID,
		Lines:            lines,
		Changes:          changes,
	}, nil
}

// CancelBOMLineChange cancels a pending change created by the current user.
func CancelBOMLineChange(
	ctx context.Context,
	recordID int64,
	userID int64,
) error {
	if recordID <= 0 || userID <= 0 {
		return fmt.Errorf("参数无效")
	}

	record, err := odm_model.GetBOMUpdateRecordByID(ctx, recordID)
	if err != nil {
		return err
	}

	if record.CreatedBy != userID {
		return fmt.Errorf("只能撤销自己创建的待提交变更")
	}

	if record.UpdateStatus != odm_model.BOMUpdatePending {
		return fmt.Errorf("只有待提交状态的变更可以撤销")
	}

	return odm_model.CancelBOMUpdateRecord(ctx, recordID)
}

func validateBOMProductVersion(
	ctx context.Context,
	productVersionID int64,
) error {
	if productVersionID <= 0 {
		return fmt.Errorf("产品版本ID无效")
	}

	version := new(odm_model.ProductVersion)
	has, err := db.GetEngine(ctx).ID(productVersionID).Get(version)
	if err != nil {
		return fmt.Errorf("查询产品版本失败: %w", err)
	}
	if !has {
		return fmt.Errorf("产品版本不存在")
	}

	return nil
}

func ensureNoPendingBOMChange(
	ctx context.Context,
	productVersionID int64,
	bomID int64,
) error {
	records, err := odm_model.ListPendingBOMUpdateRecords(
		ctx,
		productVersionID,
	)
	if err != nil {
		return err
	}

	for _, record := range records {
		if record.BOMID == bomID {
			return fmt.Errorf("该BOM明细已有待提交变更，请先提交或撤销")
		}
	}

	return nil
}

var bomQuantityPattern = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,6})?$`)

func normalizeBOMLineInput(input *BOMLineInput) error {
	if input == nil {
		return fmt.Errorf("BOM明细不能为空")
	}

	input.Quantity = strings.TrimSpace(input.Quantity)
	input.Unit = strings.TrimSpace(input.Unit)
	input.Remark = strings.TrimSpace(input.Remark)

	if input.MaterialID <= 0 {
		return fmt.Errorf("请选择物料")
	}

	if !bomQuantityPattern.MatchString(input.Quantity) {
		return fmt.Errorf("用量必须为正数，最多保留6位小数")
	}

	quantity, ok := new(big.Rat).SetString(input.Quantity)
	if !ok || quantity.Sign() <= 0 {
		return fmt.Errorf("用量必须大于0")
	}

	if input.Unit == "" {
		return fmt.Errorf("计量单位不能为空")
	}

	return nil
}

// LockPendingBOMChanges changes all pending BOM records to committing.
func LockPendingBOMChanges(
	ctx context.Context,
	productVersionID int64,
) ([]*odm_model.BOMUpdateRecord, error) {
	records, err := odm_model.ListPendingBOMUpdateRecords(ctx, productVersionID)
	if err != nil {
		return nil, err
	}

	locked := make([]*odm_model.BOMUpdateRecord, 0, len(records))

	for _, record := range records {
		if err := odm_model.UpdateBOMUpdateRecordStatus(
			ctx,
			record.ID,
			odm_model.BOMUpdateCommitting,
			"",
		); err != nil {
			for _, item := range locked {
				_ = odm_model.UpdateBOMUpdateRecordStatus(
					ctx, item.ID, odm_model.BOMUpdatePending, "",
				)
			}
			return nil, fmt.Errorf("锁定BOM变更失败: %w", err)
		}
		locked = append(locked, record)
	}

	return locked, nil
}

// ResetCommittingBOMChanges restores BOM records after Git commit failure.
func ResetCommittingBOMChanges(
	ctx context.Context,
	records []*odm_model.BOMUpdateRecord,
) error {
	for _, record := range records {
		if err := odm_model.UpdateBOMUpdateRecordStatus(
			ctx,
			record.ID,
			odm_model.BOMUpdatePending,
			"",
		); err != nil {
			return fmt.Errorf("恢复BOM变更状态失败，记录ID=%d: %w", record.ID, err)
		}
	}
	return nil
}

// ApplyCommittedBOMChanges applies BOM changes after Git commit succeeds.
// All BOM operations and record status updates are executed in one DB transaction.
func ApplyCommittedBOMChanges(
	ctx context.Context,
	productVersionID int64,
	commitSHA string,
) error {
	if productVersionID <= 0 || strings.TrimSpace(commitSHA) == "" {
		return fmt.Errorf("产品版本或Commit SHA无效")
	}

	return db.WithTx(ctx, func(txCtx context.Context) error {
		records := make([]*odm_model.BOMUpdateRecord, 0)

		err := db.GetEngine(txCtx).
			Where("product_version_id = ?", productVersionID).
			And("update_status = ?", odm_model.BOMUpdateCommitting).
			Asc("id").
			Find(&records)
		if err != nil {
			return fmt.Errorf("读取待生效BOM变更失败: %w", err)
		}

		for _, record := range records {
			var input BOMLineInput

			data := record.AfterData
			if record.Operation == odm_model.BOMOperationDelete {
				data = record.BeforeData
			}

			if err := json.Unmarshal([]byte(data), &input); err != nil {
				return fmt.Errorf("解析BOM变更记录%d失败: %w", record.ID, err)
			}

			switch record.Operation {
			case odm_model.BOMOperationCreate:
				_, err := db.GetEngine(txCtx).Insert(&odm_model.BOM{
					ProductVersionID: productVersionID,
					MaterialID:       input.MaterialID,
					Quantity:         input.Quantity,
					Unit:             input.Unit,
					Remark:           input.Remark,
				})
				if err != nil {
					return fmt.Errorf("应用BOM新增失败，记录ID=%d: %w", record.ID, err)
				}

			case odm_model.BOMOperationUpdate:
				affected, err := db.GetEngine(txCtx).
					Where("id = ? AND product_version_id = ?", record.BOMID, productVersionID).
					Cols("quantity", "unit", "remark").
					Update(&odm_model.BOM{
						Quantity: input.Quantity,
						Unit:     input.Unit,
						Remark:   input.Remark,
					})
				if err != nil {
					return fmt.Errorf("应用BOM修改失败，记录ID=%d: %w", record.ID, err)
				}
				if affected == 0 {
					return fmt.Errorf("待修改BOM不存在，ID=%d", record.BOMID)
				}

			case odm_model.BOMOperationDelete:
				affected, err := db.GetEngine(txCtx).
					Where("id = ? AND product_version_id = ?", record.BOMID, productVersionID).
					Delete(new(odm_model.BOM))
				if err != nil {
					return fmt.Errorf("应用BOM删除失败，记录ID=%d: %w", record.ID, err)
				}
				if affected == 0 {
					return fmt.Errorf("待删除BOM不存在，ID=%d", record.BOMID)
				}

			default:
				return fmt.Errorf("不支持的BOM操作: %s", record.Operation)
			}

			affected, err := db.GetEngine(txCtx).
				Where("id = ? AND update_status = ?", record.ID, odm_model.BOMUpdateCommitting).
				Cols("update_status", "commit_sha").
				Update(&odm_model.BOMUpdateRecord{
					UpdateStatus: odm_model.BOMUpdateCommitted,
					CommitSHA:    commitSHA,
				})
			if err != nil {
				return fmt.Errorf("更新BOM变更状态失败: %w", err)
			}
			if affected == 0 {
				return fmt.Errorf("BOM变更记录状态已发生变化，ID=%d", record.ID)
			}
		}

		return nil
	})
}
