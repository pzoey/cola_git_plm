// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
)

const (
	PackingInner       = "inner"
	PackingOuter       = "outer"
	PackingPallet      = "pallet"
	PackingProduct     = "product"
	PackingCapacityMax = 100000
)

type PackingError struct {
	Message  string
	NotFound bool
}

func (e *PackingError) Error() string { return e.Message }

func packingError(message string) error { return &PackingError{Message: message} }

func PackingKindLabel(kind string) string {
	switch kind {
	case PackingInner:
		return "内箱"
	case PackingOuter:
		return "外箱"
	case PackingPallet:
		return "卡板"
	case PackingProduct:
		return "产品"
	}
	return ""
}

func packingChildKind(kind string) string {
	switch kind {
	case PackingInner:
		return PackingProduct
	case PackingOuter:
		return PackingInner
	case PackingPallet:
		return PackingOuter
	}
	return ""
}

// InitializePackingSettings runs after model initialization both on upgrades and
// fresh installations, where Gitea can skip the migration bodies.
func InitializePackingSettings(ctx context.Context) error {
	if err := ensurePackingCodeIndex(ctx); err != nil {
		return err
	}
	engine := db.GetEngine(ctx)
	settings := odm_model.PackingSettings{ID: 1}
	found, err := engine.ID(1).Get(&settings)
	if err != nil || found {
		return err
	}
	if _, err := engine.Insert(&settings); err != nil {
		// Another instance may have initialized the singleton concurrently.
		if exists, _ := engine.ID(1).Exist(new(odm_model.PackingSettings)); !exists {
			return err
		}
	}
	return nil
}

func packingWrite(ctx context.Context, write func(context.Context) error) error {
	return db.WithTx(ctx, func(ctx context.Context) error {
		// Take a database write lock before any read. It protects both ends of
		// an attachment, capacity counts and order snapshots in one transaction.
		result, err := db.GetEngine(ctx).Exec("UPDATE odm_packing_settings SET revision = revision + 1 WHERE id = 1")
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return fmt.Errorf("packing write lock row is missing")
		}
		return write(ctx)
	})
}

func PackingTasks(ctx context.Context) ([]odm_model.PackingTask, error) {
	var tasks []odm_model.PackingTask
	err := db.GetEngine(ctx).Asc("order_number", "product_name", "batch").Find(&tasks)
	return tasks, err
}

func PackingTaskDetail(ctx context.Context, id int64) (*odm_model.PackingTask, error) {
	if id <= 0 {
		return nil, packingError("请先选择装箱任务")
	}
	task := new(odm_model.PackingTask)
	found, err := db.GetEngine(ctx).ID(id).Get(task)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, &PackingError{Message: "装箱任务不存在", NotFound: true}
	}
	return task, nil
}

func SavePackingTask(ctx context.Context, task *odm_model.PackingTask) error {
	for _, value := range []*string{&task.OrderNumber, &task.ProductName, &task.Batch} {
		*value = strings.TrimSpace(*value)
		if *value == "" || !utf8.ValidString(*value) || utf8.RuneCountInString(*value) > 128 || strings.ContainsFunc(*value, unicode.IsControl) {
			return packingError("订单号、产品名和装箱批次必填，每项最多 128 个字符")
		}
	}
	from, fromErr := time.Parse(time.DateOnly, task.ValidFrom)
	to, toErr := time.Parse(time.DateOnly, task.ValidTo)
	if fromErr != nil || toErr != nil || to.Before(from) {
		return packingError("请填写有效期，结束日期不能早于起始日期")
	}
	if task.Quantity <= 0 {
		return packingError("需装箱数量须为正整数")
	}
	for _, capacity := range []int{task.InnerCapacity, task.OuterCapacity, task.PalletCapacity} {
		if capacity < 1 || capacity > PackingCapacityMax {
			return packingError("内箱、外箱和卡板容量须为 1 至 100000 的整数")
		}
	}
	return packingWrite(ctx, func(ctx context.Context) error {
		engine := db.GetEngine(ctx)
		found, err := engine.Where(`LOWER(order_number) = LOWER(?) AND LOWER(product_name) = LOWER(?)
			AND LOWER(batch) = LOWER(?) AND id <> ?`, task.OrderNumber, task.ProductName, task.Batch, task.ID).
			Exist(new(odm_model.PackingTask))
		if err != nil {
			return err
		}
		if found {
			return packingError("同一订单号、产品名和装箱批次的任务已存在")
		}
		if task.ID == 0 {
			_, err = engine.Insert(task)
			return err
		}
		previous, err := PackingTaskDetail(ctx, task.ID)
		if err != nil {
			return err
		}
		for _, kind := range []string{PackingInner, PackingOuter, PackingPallet} {
			capacity := packingTaskCapacity(task, kind)
			oldCapacity := packingTaskCapacity(previous, kind)
			if capacity == oldCapacity {
				continue
			}
			if capacity < oldCapacity {
				var existing struct{ ID int64 }
				found, err := engine.SQL(`SELECT u.id FROM odm_packing_unit u
					WHERE u.task_id = ? AND u.kind = ? AND
					(SELECT COUNT(1) FROM odm_packing_unit c WHERE c.parent_id = u.id AND c.returned = FALSE) > ? LIMIT 1`,
					task.ID, kind, capacity).Get(&existing)
				if err != nil {
					return err
				}
				if found {
					return packingError(PackingKindLabel(kind) + "容量不能小于该任务下已有容器的已装数量")
				}
			}
			if _, err := engine.Where("task_id = ? AND kind = ?", task.ID, kind).Cols("capacity").
				Update(&odm_model.PackingUnit{Capacity: capacity}); err != nil {
				return err
			}
		}
		_, err = engine.ID(task.ID).Cols("order_number", "product_name", "batch", "quantity", "valid_from", "valid_to",
			"inner_capacity", "outer_capacity", "pallet_capacity").Update(task)
		return err
	})
}

func packingTaskCapacity(task *odm_model.PackingTask, kind string) int {
	switch kind {
	case PackingInner:
		return task.InnerCapacity
	case PackingOuter:
		return task.OuterCapacity
	case PackingPallet:
		return task.PalletCapacity
	}
	return 0
}

func DeletePackingTask(ctx context.Context, id int64) error {
	return packingWrite(ctx, func(ctx context.Context) error {
		engine := db.GetEngine(ctx)
		if _, err := PackingTaskDetail(ctx, id); err != nil {
			return err
		}
		used, err := engine.Where("task_id = ?", id).Exist(new(odm_model.PackingUnit))
		if err != nil {
			return err
		}
		if used {
			return packingError("装箱任务已有包装记录，不能删除")
		}
		_, err = engine.ID(id).Delete(new(odm_model.PackingTask))
		return err
	})
}

// Keep the scanner-decoded text exactly as received. No trimming or normalization.
func packingCode(input string) (string, error) {
	if !utf8.ValidString(input) {
		return "", packingError("扫码内容不是有效的 UTF-8 文本")
	}
	if input == "" {
		return "", packingError("没有读到编码，请重新扫码")
	}
	if utf8.RuneCountInString(input) > 512 {
		return "", packingError("扫码内容超过 512 个字符")
	}
	return input, nil
}

// The indexed SQL comparison finds candidates. Compare the original text
// byte-for-byte because a database collation can ignore case, spaces or separators.
func packingUnitByCode(ctx context.Context, code string) (*odm_model.PackingUnit, error) {
	var units []odm_model.PackingUnit
	if err := db.GetEngine(ctx).Where("code = ? AND returned = ?", code, false).Find(&units); err != nil {
		return nil, err
	}
	var match *odm_model.PackingUnit
	for i := range units {
		if units[i].Code != code {
			continue
		}
		if match != nil {
			return nil, packingError("该编码有多条装箱记录，请在电脑端核对后再操作")
		}
		match = &units[i]
	}
	return match, nil
}

func ensureUniquePackingUnit(ctx context.Context, unit *odm_model.PackingUnit) error {
	resolved, err := packingUnitByCode(ctx, unit.Code)
	if err != nil {
		return err
	}
	if resolved == nil || resolved.ID != unit.ID {
		return packingError("该记录不是有效的装箱记录，请联系管理员")
	}
	return nil
}

func packingUnitByID(ctx context.Context, id int64) (*odm_model.PackingUnit, error) {
	unit := new(odm_model.PackingUnit)
	found, err := db.GetEngine(ctx).ID(id).Get(unit)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, &PackingError{Message: "查无此编码", NotFound: true}
	}
	return unit, nil
}

func LookupPackingUnit(ctx context.Context, taskID int64, input string) (*odm_model.PackingUnit, error) {
	code, err := packingCode(input)
	if err != nil {
		return nil, err
	}
	unit, err := packingUnitByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	if unit != nil && (taskID == 0 || taskID == unit.TaskID) {
		return unit, nil
	}
	query := db.GetEngine(ctx).Where("code = ?", code)
	if taskID > 0 {
		query.And("task_id = ?", taskID)
	}
	var historyRows []odm_model.PackingReturn
	if err := query.Desc("id").Find(&historyRows); err != nil {
		return nil, err
	}
	for _, history := range historyRows {
		if history.Code != code {
			continue
		}
		return &odm_model.PackingUnit{
			ID: history.ID, Code: history.Code, Kind: PackingProduct,
			TaskID: history.TaskID, ParentID: history.ParentID, CreatedAt: history.CreatedAt,
			PackedAt: history.PackedAt, PackedBy: history.PackedBy, Returned: true,
			ReturnedAt: history.ReturnedAt, ReturnedBy: history.ReturnedBy,
		}, nil
	}
	return nil, &PackingError{Message: "当前装箱任务查无此编码", NotFound: true}
}

// OpenPackingContainer retrieves or registers a container within the selected task.
func OpenPackingContainer(ctx context.Context, kind, input string, taskID int64) (*odm_model.PackingUnit, error) {
	if packingChildKind(kind) == "" {
		return nil, packingError("请选择容器类型")
	}
	code, err := packingCode(input)
	if err != nil {
		return nil, err
	}
	var container *odm_model.PackingUnit
	err = packingWrite(ctx, func(ctx context.Context) error {
		task, err := PackingTaskDetail(ctx, taskID)
		if err != nil {
			return err
		}
		container, err = packingUnitByCode(ctx, code)
		if err != nil {
			return err
		}
		if container != nil {
			if container.TaskID != task.ID {
				return packingError("该编码不属于当前装箱任务")
			}
			if container.Kind != kind {
				return packingError(fmt.Sprintf("请扫描%s码，此编码属于%s（记录 #%d）", PackingKindLabel(kind), PackingKindLabel(container.Kind), container.ID))
			}
			return nil
		}
		container = &odm_model.PackingUnit{
			Code: code, Kind: kind, Capacity: packingTaskCapacity(task, kind),
			TaskID: task.ID, CreatedAt: time.Now(),
		}
		_, err = db.GetEngine(ctx).Insert(container)
		return err
	})
	return container, err
}

func packingChildCount(ctx context.Context, parentID int64, activeOnly bool) (int64, error) {
	query := db.GetEngine(ctx).Where("parent_id = ?", parentID)
	if activeOnly {
		query.And("returned = ?", false)
	}
	return query.Count(new(odm_model.PackingUnit))
}

func AddPackingChild(ctx context.Context, taskID, parentID, actorID int64, input string) error {
	return packingWrite(ctx, func(ctx context.Context) error {
		parent, err := packingUnitByID(ctx, parentID)
		if err != nil {
			return err
		}
		if err := ensureUniquePackingUnit(ctx, parent); err != nil {
			return err
		}
		if parent.TaskID != taskID {
			return packingError("该容器不属于当前装箱任务")
		}
		kind := packingChildKind(parent.Kind)
		if kind == "" {
			return packingError("产品码不能作为容器")
		}
		code, err := packingCode(input)
		if err != nil {
			return err
		}
		child, err := packingUnitByCode(ctx, code)
		if err != nil {
			return err
		}
		switch {
		case child != nil && child.Kind != kind:
			return packingError("请扫描" + PackingKindLabel(kind) + "码")
		case child != nil && child.TaskID != parent.TaskID:
			return packingError("该编码不属于当前装箱任务")
		case child != nil && child.ParentID != 0:
			return packingError("该编码已装入容器")
		case child == nil && kind != PackingProduct:
			return &PackingError{Message: "未找到该" + PackingKindLabel(kind) + "，请先扫码建档", NotFound: true}
		}
		count, err := packingChildCount(ctx, parentID, true)
		if err != nil {
			return err
		}
		if count >= int64(parent.Capacity) {
			return packingError(PackingKindLabel(parent.Kind) + "已装满")
		}
		engine := db.GetEngine(ctx)
		now := time.Now()
		if child == nil {
			_, err = engine.Insert(&odm_model.PackingUnit{
				Code: code, Kind: kind,
				ParentID: parentID, TaskID: parent.TaskID, CreatedAt: now, PackedAt: now, PackedBy: actorID,
			})
		} else {
			_, err = engine.ID(child.ID).Cols("parent_id", "packed_at", "packed_by").
				Update(&odm_model.PackingUnit{ParentID: parentID, PackedAt: now, PackedBy: actorID})
		}
		return err
	})
}

func ReturnPackingProduct(ctx context.Context, taskID, innerID, actorID, productID int64, input string) error {
	return packingWrite(ctx, func(ctx context.Context) error {
		inner, err := packingUnitByID(ctx, innerID)
		if err != nil {
			return err
		}
		if inner.TaskID != taskID {
			return packingError("该内箱不属于当前装箱任务")
		}
		if inner.Kind != PackingInner {
			return packingError("退货时请先扫描内箱码")
		}
		var unit *odm_model.PackingUnit
		if productID > 0 {
			// PC operators may select a verified row explicitly to resolve a legacy conflict.
			unit, err = packingUnitByID(ctx, productID)
			if problem, ok := err.(*PackingError); ok && problem.NotFound {
				return packingError("当前内箱没有该产品的有效装箱记录")
			}
		} else {
			if err := ensureUniquePackingUnit(ctx, inner); err != nil {
				return err
			}
			code, codeErr := packingCode(input)
			if codeErr != nil {
				return codeErr
			}
			unit, err = packingUnitByCode(ctx, code)
		}
		if err != nil {
			return err
		}
		if unit == nil || unit.Kind != PackingProduct || unit.ParentID != inner.ID || unit.Returned {
			return packingError("当前内箱没有该产品的有效装箱记录")
		}
		engine := db.GetEngine(ctx)
		if _, err := engine.Insert(&odm_model.PackingReturn{
			ID: unit.ID, Code: unit.Code, TaskID: unit.TaskID, ParentID: unit.ParentID,
			CreatedAt: unit.CreatedAt, PackedAt: unit.PackedAt, PackedBy: unit.PackedBy,
			ReturnedAt: time.Now(), ReturnedBy: actorID,
		}); err != nil {
			return err
		}
		affected, err := engine.ID(unit.ID).Delete(new(odm_model.PackingUnit))
		if err == nil && affected != 1 {
			return packingError("当前内箱没有该产品的有效装箱记录")
		}
		return err
	})
}

func DeleteEmptyPackingContainer(ctx context.Context, id int64) error {
	return packingWrite(ctx, func(ctx context.Context) error {
		unit, err := packingUnitByID(ctx, id)
		if err != nil {
			return err
		}
		if unit.ParentID != 0 || packingChildKind(unit.Kind) == "" {
			return packingError("已有装货记录，不能删除")
		}
		count, err := packingChildCount(ctx, id, false)
		if err != nil {
			return err
		}
		if count != 0 {
			return packingError("已有装货记录，不能删除")
		}
		hasReturns, err := db.GetEngine(ctx).Where("parent_id = ?", id).Exist(new(odm_model.PackingReturn))
		if err != nil {
			return err
		}
		if hasReturns {
			return packingError("已有退货记录，不能删除")
		}
		_, err = db.GetEngine(ctx).ID(id).Delete(new(odm_model.PackingUnit))
		return err
	})
}
