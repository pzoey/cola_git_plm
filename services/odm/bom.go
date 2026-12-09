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
	user_model "gitea.dev/models/user"
)

type BOMLineInput struct {
	EstimatedUnitPrice string `json:"estimated_unit_price,omitempty"`
	MaterialID int64  `json:"material_id"`
	Quantity   string `json:"quantity"`
	Unit       string `json:"unit"`
	Remark     string `json:"remark"`
}

type BOMLineView struct {
	EstimatedUnitPrice string `json:"estimated_unit_price,omitempty"`
	Cost *BOMCostLine `json:"-"`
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
	workspaceUUID string,
) ([]BOMLineView, error) {
	if err := validateBOMProductVersion(ctx, productVersionID); err != nil {
		return nil, err
	}
	workspaceUUID = strings.TrimSpace(workspaceUUID)
	if workspaceUUID == "" {
		return nil, fmt.Errorf("工程工作区UUID不能为空")
	}

	formal, err := odm_model.ListBOM(ctx, productVersionID)
	if err != nil {
		return nil, err
	}

	pending, err := odm_model.ListPendingBOMUpdateRecords(ctx, productVersionID, workspaceUUID)
	if err != nil {
		return nil, err
	}

	lines := make(map[int64]BOMLineView)

	for _, item := range formal {
		lines[item.ID] = BOMLineView{
			BOMID:      item.ID,
			MaterialID: item.MaterialID,
			Quantity:   item.Quantity,
			EstimatedUnitPrice: item.EstimatedUnitPrice,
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
					EstimatedUnitPrice: input.EstimatedUnitPrice,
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
			line.EstimatedUnitPrice = input.EstimatedUnitPrice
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

// ensureBOMVersionWriter enforces product business permissions independently of Git repository rights.
func ensureBOMVersionWriter(ctx context.Context, productVersionID, userID int64) error {
	if userID <= 0 {
		return fmt.Errorf("当前用户无效")
	}
	ok, err := canReadProductVersionAsUser(ctx, userID, productVersionID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("没有该产品版本的工程权限")
	}
	return nil
}

// CreateBOMLineChange stages a new BOM line.
func createBOMLineChange(
	ctx context.Context,
	workspace *odm_model.CommitWorkspace,
	productVersionID int64,
	userID int64,
	input BOMLineInput,
) error {
	if err := validateBOMProductVersion(ctx, productVersionID); err != nil {
		return err
	}
	if err := ensureBOMVersionWriter(ctx, productVersionID, userID); err != nil {
		return err
	}

	if userID <= 0 {
		return fmt.Errorf("创建人无效")
	}

	if err := normalizeBOMLineInput(&input); err != nil {
		return err
	}

	// Serialize staging with material deletion before attaching the existing material.
	if err := lockInquiryMaterial(ctx, input.MaterialID); err != nil {
		return err
	}
	material, err := odm_model.GetMaterialByID(ctx, input.MaterialID)
	if err != nil {
		return err
	}

	if material.Status != "enabled" {
		return fmt.Errorf("停用物料不能用于新增BOM")
	}

	input.Unit, err = validateBOMUnit(ctx, input.Unit, "")
	if err != nil {
		return err
	}

	lines, err := ListBOMLines(ctx, productVersionID, workspace.WorkspaceUUID)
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
		WorkspaceUUID:    workspace.WorkspaceUUID,
		Operation:        odm_model.BOMOperationCreate,
		AfterData:        string(after),
		UpdateStatus:     odm_model.BOMUpdatePending,
		CreatedBy:        userID,
	})
}

// UpdateBOMLineChange stages an update to an existing BOM line.
func updateBOMLineChange(
	ctx context.Context,
	workspace *odm_model.CommitWorkspace,
	productVersionID int64,
	bomID int64,
	userID int64,
	input BOMLineInput,
) error {
	if err := validateBOMProductVersion(ctx, productVersionID); err != nil {
		return err
	}
	if err := ensureBOMVersionWriter(ctx, productVersionID, userID); err != nil {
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

	if err := ensureNoPendingBOMChange(ctx, productVersionID, workspace.WorkspaceUUID, bomID); err != nil {
		return err
	}

	if err := normalizeBOMLineInput(&input); err != nil {
		return err
	}

	input.Unit, err = validateBOMUnit(ctx, input.Unit, formal.Unit)
	if err != nil {
		return err
	}

	currentQty, currentOK := new(big.Rat).SetString(formal.Quantity)
	newQty, newOK := new(big.Rat).SetString(input.Quantity)
	if currentOK && newOK && currentQty.Cmp(newQty) == 0 && formal.Unit == input.Unit && formal.Remark == input.Remark && formal.EstimatedUnitPrice == input.EstimatedUnitPrice {
		return errWorkspaceUnchanged
	}

	// BOM 明细不允许直接更换物料。
	input.MaterialID = formal.MaterialID

	before, err := json.Marshal(BOMLineInput{
		MaterialID: formal.MaterialID,
		Quantity:   formal.Quantity,
		EstimatedUnitPrice: formal.EstimatedUnitPrice,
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
		WorkspaceUUID:    workspace.WorkspaceUUID,
		BOMID:            bomID,
		Operation:        odm_model.BOMOperationUpdate,
		BeforeData:       string(before),
		AfterData:        string(after),
		UpdateStatus:     odm_model.BOMUpdatePending,
		CreatedBy:        userID,
	})
}

// DeleteBOMLineChange stages deletion of an existing BOM line.
func deleteBOMLineChange(
	ctx context.Context,
	workspace *odm_model.CommitWorkspace,
	productVersionID int64,
	bomID int64,
	userID int64,
) error {
	if err := validateBOMProductVersion(ctx, productVersionID); err != nil {
		return err
	}
	if err := ensureBOMVersionWriter(ctx, productVersionID, userID); err != nil {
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

	if err := ensureNoPendingBOMChange(ctx, productVersionID, workspace.WorkspaceUUID, bomID); err != nil {
		return err
	}

	before, err := json.Marshal(BOMLineInput{
		MaterialID: formal.MaterialID,
		Quantity:   formal.Quantity,
		EstimatedUnitPrice: formal.EstimatedUnitPrice,
		Unit:       formal.Unit,
		Remark:     formal.Remark,
	})
	if err != nil {
		return err
	}

	return odm_model.CreateBOMUpdateRecord(ctx, &odm_model.BOMUpdateRecord{
		ProductVersionID: productVersionID,
		WorkspaceUUID:    workspace.WorkspaceUUID,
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
	workspaceUUID string,
) (*BOMChangePreview, error) {
	if err := ensureNoUnassignedPendingBOMChanges(ctx, productVersionID); err != nil {
		return nil, err
	}
	lines, err := ListBOMLines(ctx, productVersionID, workspaceUUID)
	if err != nil {
		return nil, err
	}

	changes, err := odm_model.ListPendingBOMUpdateRecords(
		ctx,
		productVersionID,
		workspaceUUID,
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
func cancelBOMLineChange(
	ctx context.Context,
	workspace *odm_model.CommitWorkspace,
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

	if err := ensureBOMVersionWriter(ctx, record.ProductVersionID, userID); err != nil {
		return err
	}

	if record.ProductVersionID != workspace.ProductVersionID || record.WorkspaceUUID != workspace.WorkspaceUUID {
		return fmt.Errorf("BOM变更不属于本次工作区")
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
	workspaceUUID string,
	bomID int64,
) error {
	records, err := odm_model.ListPendingBOMUpdateRecords(
		ctx,
		productVersionID,
		workspaceUUID,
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
	if err := normalizeBOMEstimatedPrice(input); err != nil {
		return err
	}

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

// ValidatePendingBOMChanges verifies that every staged BOM change
// still matches the current formal BOM data.
func ensureNoUnassignedPendingBOMChanges(ctx context.Context, productVersionID int64) error {
	count, err := odm_model.CountUnassignedPendingBOMUpdateRecords(ctx, productVersionID)
	if err != nil {
		return fmt.Errorf("检查历史未归属BOM变更失败: %w", err)
	}
	if count > 0 {
		return fmt.Errorf("发现%d条历史待变更BOM记录没有Workspace归属。系统未自动分配这些记录；请先人工核对处理，避免历史变更丢失或串批", count)
	}
	return nil
}

func ValidatePendingBOMChanges(
	ctx context.Context,
	productVersionID int64,
	workspaceUUID string,
) error {
	if err := ensureNoUnassignedPendingBOMChanges(ctx, productVersionID); err != nil {
		return err
	}
	if productVersionID <= 0 || strings.TrimSpace(workspaceUUID) == "" {
		return fmt.Errorf("产品版本ID无效")
	}

	records, err := odm_model.ListPendingBOMUpdateRecords(
		ctx,
		productVersionID,
		workspaceUUID,
	)
	if err != nil {
		return err
	}

	formal, err := odm_model.ListBOM(ctx, productVersionID)
	if err != nil {
		return err
	}

	formalByID := make(map[int64]*odm_model.BOM, len(formal))
	materialIDs := make(map[int64]int64, len(formal))

	for _, item := range formal {
		formalByID[item.ID] = item
		materialIDs[item.MaterialID] = item.ID
	}

	// 防止同一批新增变更出现重复物料。
	pendingCreateMaterials := make(map[int64]int64)

	for _, record := range records {
		switch record.Operation {
		case odm_model.BOMOperationCreate:
			var after BOMLineInput
			if err := json.Unmarshal(
				[]byte(record.AfterData),
				&after,
			); err != nil {
				return fmt.Errorf(
					"解析新增BOM记录%d失败: %w",
					record.ID,
					err,
				)
			}

			if existingID, exists := materialIDs[after.MaterialID]; exists {
				return fmt.Errorf(
					"新增BOM记录%d冲突：物料已存在于正式BOM，BOM ID=%d",
					record.ID,
					existingID,
				)
			}

			if previousID, exists := pendingCreateMaterials[after.MaterialID]; exists {
				return fmt.Errorf(
					"新增BOM记录%d与记录%d使用了相同物料",
					record.ID,
					previousID,
				)
			}

			pendingCreateMaterials[after.MaterialID] = record.ID

		case odm_model.BOMOperationUpdate,
			odm_model.BOMOperationDelete:

			current, exists := formalByID[record.BOMID]
			if !exists {
				return fmt.Errorf(
					"BOM记录%d冲突：正式BOM明细%d已经不存在",
					record.ID,
					record.BOMID,
				)
			}

			var before BOMLineInput
			if err := json.Unmarshal(
				[]byte(record.BeforeData),
				&before,
			); err != nil {
				return fmt.Errorf(
					"解析BOM记录%d的before_data失败: %w",
					record.ID,
					err,
				)
			}

			// 逐字段比较，不依赖JSON字符串的格式。
			if before.MaterialID != current.MaterialID ||
				strings.TrimSpace(before.Quantity) != strings.TrimSpace(current.Quantity) ||
				strings.TrimSpace(before.Unit) != strings.TrimSpace(current.Unit) ||
				strings.TrimSpace(before.Remark) != strings.TrimSpace(current.Remark) ||
				strings.TrimSpace(before.EstimatedUnitPrice) != strings.TrimSpace(current.EstimatedUnitPrice) {

				return fmt.Errorf(
					"BOM记录%d冲突：正式BOM已被其他操作修改，请重新检查变更",
					record.ID,
				)
			}

		default:
			return fmt.Errorf(
				"不支持的BOM操作: %s",
				record.Operation,
			)
		}
	}

	return nil
}

// LockPendingBOMChanges atomically changes all pending BOM records
// to committing within one database transaction.
func LockPendingBOMChanges(
	ctx context.Context,
	productVersionID int64,
	workspaceUUID string,
) ([]*odm_model.BOMUpdateRecord, error) {
	if productVersionID <= 0 || strings.TrimSpace(workspaceUUID) == "" {
		return nil, fmt.Errorf("产品版本ID无效")
	}

	locked := make([]*odm_model.BOMUpdateRecord, 0)

	err := db.WithTx(ctx, func(txCtx context.Context) error {
		// 在事务内读取全部待提交记录。
		records := make([]*odm_model.BOMUpdateRecord, 0)

		err := db.GetEngine(txCtx).
			Where("product_version_id = ?", productVersionID).
			And("workspace_uuid = ?", workspaceUUID).
			And("update_status = ?", odm_model.BOMUpdatePending).
			Asc("id").
			Find(&records)
		if err != nil {
			return fmt.Errorf("读取待锁定BOM变更失败: %w", err)
		}

		// 逐条执行带原状态条件的更新。
		for _, record := range records {
			affected, err := db.GetEngine(txCtx).
				Where(
					"id = ? AND update_status = ?",
					record.ID,
					odm_model.BOMUpdatePending,
				).
				Cols("update_status").
				Update(&odm_model.BOMUpdateRecord{
					UpdateStatus: odm_model.BOMUpdateCommitting,
				})
			if err != nil {
				return fmt.Errorf(
					"锁定BOM变更失败，记录ID=%d: %w",
					record.ID,
					err,
				)
			}

			if affected == 0 {
				return fmt.Errorf(
					"BOM变更记录已被其他请求修改，记录ID=%d",
					record.ID,
				)
			}

			record.UpdateStatus = odm_model.BOMUpdateCommitting
			locked = append(locked, record)
		}

		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("事务锁定BOM变更失败: %w", err)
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
// Repeated calls with the same Commit SHA are idempotent.
func ApplyCommittedBOMChanges(
	ctx context.Context,
	productVersionID int64,
	workspaceUUID string,
	commitSHA string,
) error {
	workspaceUUID = strings.TrimSpace(workspaceUUID)
	commitSHA = strings.TrimSpace(commitSHA)

	if productVersionID <= 0 || workspaceUUID == "" || commitSHA == "" {
		return fmt.Errorf("产品版本或Commit SHA无效")
	}

	return db.WithTx(ctx, func(txCtx context.Context) error {
		batch := make([]*odm_model.BOMUpdateRecord, 0)
		if err := db.GetEngine(txCtx).
			Where("product_version_id = ?", productVersionID).
			And("workspace_uuid = ?", workspaceUUID).
			Asc("id").
			Find(&batch); err != nil {
			return fmt.Errorf("读取原Workspace BOM批次失败: %w", err)
		}
		// A file-only Workspace legitimately has no BOM records. A non-empty
		// batch, however, must be wholly committing or wholly committed for this
		// exact SHA. Never interpret a missing/partial result as successful apply.
		if len(batch) == 0 {
			return nil
		}

		records := make([]*odm_model.BOMUpdateRecord, 0, len(batch))
		allCommitted := true
		for _, record := range batch {
			switch record.UpdateStatus {
			case odm_model.BOMUpdateCommitting:
				allCommitted = false
				if record.CommitSHA != commitSHA {
					return fmt.Errorf("BOM记录%d的Commit SHA不匹配，不能应用", record.ID)
				}
				records = append(records, record)
			case odm_model.BOMUpdateCommitted:
				if record.CommitSHA != commitSHA {
					return fmt.Errorf("已应用BOM记录%d的Commit SHA不匹配，拒绝幂等确认", record.ID)
				}
			default:
				return fmt.Errorf("BOM记录%d处于%s状态，不属于可恢复的原始提交批次", record.ID, record.UpdateStatus)
			}
		}
		if allCommitted {
			// Every record in this UUID batch is already applied to this SHA.
			return nil
		}
		if len(records) != len(batch) {
			return fmt.Errorf("原Workspace BOM批次存在部分已应用状态，拒绝猜测性恢复")
		}

		for _, record := range records {
			var input BOMLineInput

			data := record.AfterData
			if record.Operation == odm_model.BOMOperationDelete {
				data = record.BeforeData
			}

			if err := json.Unmarshal([]byte(data), &input); err != nil {
				return fmt.Errorf(
					"解析BOM变更记录%d失败: %w",
					record.ID,
					err,
				)
			}

			switch record.Operation {
			case odm_model.BOMOperationCreate:

				// 新增操作依靠数据库唯一约束防止重复物料。
				_, err := db.GetEngine(txCtx).Insert(&odm_model.BOM{
					ProductVersionID: productVersionID,
					MaterialID:       input.MaterialID,
					Quantity:         input.Quantity,
					EstimatedUnitPrice: input.EstimatedUnitPrice,
					Unit:             input.Unit,
					Remark:           input.Remark,
				})
				if err != nil {
					return fmt.Errorf(
						"应用BOM新增失败，记录ID=%d: %w",
						record.ID,
						err,
					)
				}

			case odm_model.BOMOperationUpdate,
				odm_model.BOMOperationDelete:

				// 在事务内再次核对 before_data，
				// 防止校验结束至正式应用之间发生并发修改。
				current := new(odm_model.BOM)

				has, err := db.GetEngine(txCtx).
					Where(
						"id = ? AND product_version_id = ?",
						record.BOMID,
						productVersionID,
					).
					Get(current)
				if err != nil {
					return fmt.Errorf(
						"读取正式BOM失败，记录ID=%d: %w",
						record.ID,
						err,
					)
				}

				if !has {
					return fmt.Errorf(
						"正式BOM不存在，记录ID=%d",
						record.ID,
					)
				}

				var before BOMLineInput
				if err := json.Unmarshal(
					[]byte(record.BeforeData),
					&before,
				); err != nil {
					return fmt.Errorf(
						"解析BOM before_data失败，记录ID=%d: %w",
						record.ID,
						err,
					)
				}

				if before.MaterialID != current.MaterialID ||
					strings.TrimSpace(before.Quantity) != strings.TrimSpace(current.Quantity) ||
					strings.TrimSpace(before.Unit) != strings.TrimSpace(current.Unit) ||
					strings.TrimSpace(before.Remark) != strings.TrimSpace(current.Remark) ||
				strings.TrimSpace(before.EstimatedUnitPrice) != strings.TrimSpace(current.EstimatedUnitPrice) {
					return fmt.Errorf(
						"正式BOM已发生变化，记录ID=%d，拒绝应用",
						record.ID,
					)
				}

				if record.Operation == odm_model.BOMOperationUpdate {
					affected, err := db.GetEngine(txCtx).
						Where(
							"id = ? AND product_version_id = ?",
							record.BOMID,
							productVersionID,
						).
						Cols("quantity", "unit", "remark", "estimated_unit_price").
						Update(&odm_model.BOM{
							Quantity: input.Quantity,
							EstimatedUnitPrice: input.EstimatedUnitPrice,
							Unit:     input.Unit,
							Remark:   input.Remark,
						})
					if err != nil {
						return fmt.Errorf(
							"应用BOM修改失败，记录ID=%d: %w",
							record.ID,
							err,
						)
					}
					if affected == 0 {
						return fmt.Errorf(
							"BOM修改未生效，记录ID=%d",
							record.ID,
						)
					}
				} else {
					affected, err := db.GetEngine(txCtx).
						Where(
							"id = ? AND product_version_id = ?",
							record.BOMID,
							productVersionID,
						).
						Delete(new(odm_model.BOM))
					if err != nil {
						return fmt.Errorf(
							"应用BOM删除失败，记录ID=%d: %w",
							record.ID,
							err,
						)
					}
					if affected == 0 {
						return fmt.Errorf(
							"BOM删除未生效，记录ID=%d",
							record.ID,
						)
					}
				}

			default:
				return fmt.Errorf(
					"不支持的BOM操作: %s",
					record.Operation,
				)
			}

			// BOM数据与记录状态在同一个数据库事务中提交。
			affected, err := db.GetEngine(txCtx).
				Where(
					"id = ? AND update_status = ? AND commit_sha = ?",
					record.ID,
					odm_model.BOMUpdateCommitting,
					commitSHA,
				).
				Cols("update_status").
				Update(&odm_model.BOMUpdateRecord{
					UpdateStatus: odm_model.BOMUpdateCommitted,
				})
			if err != nil {
				return fmt.Errorf(
					"更新BOM变更状态失败: %w",
					err,
				)
			}

			if affected == 0 {
				return fmt.Errorf(
					"BOM变更记录状态已发生变化，ID=%d",
					record.ID,
				)
			}
		}

		return nil
	})
}

// BOMChangeHistoryItem is a committed BOM change for the engineering history pages.
type BOMChangeHistoryItem struct {
	BeforeEstimatedUnitPrice, AfterEstimatedUnitPrice string
	Operation      string
	OperationLabel string
	MaterialCode   string
	MaterialName   string
	BeforeQuantity string
	AfterQuantity  string
	BeforeUnit     string
	AfterUnit      string
	BeforeRemark   string
	AfterRemark    string
}

func BOMOperationLabel(operation string) string {
	switch operation {
	case odm_model.BOMOperationCreate:
		return "新增"
	case odm_model.BOMOperationUpdate:
		return "修改"
	case odm_model.BOMOperationDelete:
		return "删除"
	default:
		return operation
	}
}

// CountBOMChangesByCommitSHAs returns how many BOM changes belong to each commit.
func CountBOMChangesByCommitSHAs(ctx context.Context, productVersionID int64, commitSHAs []string) (map[string]int, error) {
	return odm_model.CountBOMUpdateRecordsByCommitSHAs(ctx, productVersionID, commitSHAs)
}

// ListBOMChangesByCommitSHA returns display-ready BOM changes for one commit.
func ListBOMChangesByCommitSHA(ctx context.Context, productVersionID int64, commitSHA string) ([]*BOMChangeHistoryItem, error) {
	records, err := odm_model.ListBOMUpdateRecordsByCommitSHA(ctx, productVersionID, commitSHA)
	if err != nil {
		return nil, err
	}
	items := make([]*BOMChangeHistoryItem, 0, len(records))
	for _, record := range records {
		items = append(items, buildBOMChangeHistoryItem(ctx, record))
	}
	return items, nil
}

func buildBOMChangeHistoryItem(ctx context.Context, record *odm_model.BOMUpdateRecord) *BOMChangeHistoryItem {
	item := &BOMChangeHistoryItem{
		Operation:      record.Operation,
		OperationLabel: BOMOperationLabel(record.Operation),
	}
	var before, after BOMLineInput
	_ = json.Unmarshal([]byte(record.BeforeData), &before)
	_ = json.Unmarshal([]byte(record.AfterData), &after)
	item.BeforeQuantity = strings.TrimSpace(before.Quantity)
	item.AfterQuantity = strings.TrimSpace(after.Quantity)
	item.BeforeEstimatedUnitPrice, item.AfterEstimatedUnitPrice = before.EstimatedUnitPrice, after.EstimatedUnitPrice
	item.BeforeUnit = strings.TrimSpace(before.Unit)
	item.AfterUnit = strings.TrimSpace(after.Unit)
	item.BeforeRemark = strings.TrimSpace(before.Remark)
	item.AfterRemark = strings.TrimSpace(after.Remark)

	materialID := after.MaterialID
	if materialID <= 0 {
		materialID = before.MaterialID
	}
	if materialID > 0 {
		if material, err := odm_model.GetMaterialByID(ctx, materialID); err == nil && material != nil {
			item.MaterialCode = material.MaterialCode
			item.MaterialName = material.MaterialName
		}
	}
	if item.MaterialCode == "" && materialID > 0 {
		item.MaterialCode = fmt.Sprintf("%d", materialID)
	}
	return item
}

// All BOM mutations participate in the same CAS transaction as file mutations.
func withBOMWorkspaceEdit(ctx context.Context, versionID, userID int64, expected WorkspaceExpectation, edit func(context.Context, *odm_model.CommitWorkspace) error) error {
	version, err := odm_model.GetProductVersionByID(ctx, versionID)
	if err != nil {
		return err
	}
	if !version.HasBranch() {
		return fmt.Errorf("方案未绑定工程分支，不能通过工作区修改 BOM")
	}
	doer, err := user_model.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	return withWorkspaceEdit(ctx, doer, version.ProductID, versionID, expected, edit)
}

func CreateBOMLineChange(ctx context.Context, versionID, userID int64, input BOMLineInput, expected WorkspaceExpectation) error {
	return withBOMWorkspaceEdit(ctx, versionID, userID, expected, func(txCtx context.Context, workspace *odm_model.CommitWorkspace) error {
		return createBOMLineChange(txCtx, workspace, versionID, userID, input)
	})
}

func UpdateBOMLineChange(ctx context.Context, versionID, bomID, userID int64, input BOMLineInput, expected WorkspaceExpectation) error {
	return withBOMWorkspaceEdit(ctx, versionID, userID, expected, func(txCtx context.Context, workspace *odm_model.CommitWorkspace) error {
		return updateBOMLineChange(txCtx, workspace, versionID, bomID, userID, input)
	})
}

func DeleteBOMLineChange(ctx context.Context, versionID, bomID, userID int64, expected WorkspaceExpectation) error {
	return withBOMWorkspaceEdit(ctx, versionID, userID, expected, func(txCtx context.Context, workspace *odm_model.CommitWorkspace) error {
		return deleteBOMLineChange(txCtx, workspace, versionID, bomID, userID)
	})
}

func CancelBOMLineChange(ctx context.Context, versionID, recordID, userID int64, expected WorkspaceExpectation) error {
	return withBOMWorkspaceEdit(ctx, versionID, userID, expected, func(txCtx context.Context, workspace *odm_model.CommitWorkspace) error {
		return cancelBOMLineChange(txCtx, workspace, recordID, userID)
	})
}
