// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/util"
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

func packingCode(input string, product bool) (code, hash string, err error) {
	code = input
	if !product {
		code = strings.TrimSpace(code)
		if strings.ContainsFunc(code, unicode.IsControl) {
			return "", "", packingError("容器编码不能包含控制字符")
		}
	}
	if code == "" {
		return "", "", packingError("没有读到编码，请重新扫码")
	}
	if !utf8.ValidString(code) {
		return "", "", packingError("扫码内容不是有效的 UTF-8 文本")
	}
	if utf8.RuneCountInString(code) > 512 {
		return "", "", packingError("扫码内容超过 512 个字符")
	}
	// Preserve the exact payload and its hash; product identity is checked separately.
	return code, fmt.Sprintf("%x", sha256.Sum256([]byte(code))), nil
}

// A task-scoped lookup can show history, preferring the current record.
// Writes pass zero to check for a current record across all tasks.
func packingUnitByHash(ctx context.Context, hash string, taskID int64) (*odm_model.PackingUnit, error) {
	unit := new(odm_model.PackingUnit)
	query := db.GetEngine(ctx).Where("code_hash = ?", hash)
	if taskID > 0 {
		query.And("task_id = ?", taskID).Asc("returned").Desc("id")
	} else {
		query.And("return_key = 0")
	}
	found, err := query.Get(unit)
	if err != nil || !found {
		return nil, err
	}
	return unit, nil
}

// packingProductsByCode finds both unpadded and padded product records.
func packingProductsByCode(ctx context.Context, input string, taskID, parentID int64, activeOnly bool, limit int) ([]odm_model.PackingUnit, error) {
	_, hash := util.PackingProductCodeKey(input)
	if hash == "" {
		return nil, nil
	}
	query := db.GetEngine(ctx).Where("kind = ? AND (code_hash = ? OR canonical_hash = ?)", PackingProduct, hash, hash)
	if taskID > 0 {
		query.And("task_id = ?", taskID)
	}
	if parentID > 0 {
		query.And("parent_id = ?", parentID)
	}
	if activeOnly {
		query.And("returned = ?", false)
	}
	var units []odm_model.PackingUnit
	err := query.Asc("returned").Desc("id").Limit(limit).Find(&units)
	return units, err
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
	_, rawHash, codeErr := packingCode(input, true)
	if codeErr != nil {
		return nil, codeErr
	}
	unit, err := packingUnitByHash(ctx, rawHash, taskID)
	if err != nil || (unit != nil && unit.Kind != PackingProduct) {
		return unit, err
	}
	if matches, err := packingProductsByCode(ctx, input, taskID, 0, taskID == 0, 1); err != nil {
		return nil, err
	} else if len(matches) > 0 {
		return &matches[0], nil
	}
	if unit != nil {
		return unit, nil
	}
	if strings.TrimSpace(input) != input {
		if _, hash, err := packingCode(input, false); err == nil {
			unit, err := packingUnitByHash(ctx, hash, taskID)
			if err != nil || (unit != nil && unit.Kind != PackingProduct) {
				return unit, err
			}
		}
	}
	return nil, &PackingError{Message: "查无此编码", NotFound: true}
}

// OpenPackingContainer retrieves or registers a container within the selected task.
func OpenPackingContainer(ctx context.Context, kind, input string, taskID int64) (*odm_model.PackingUnit, error) {
	if packingChildKind(kind) == "" {
		return nil, packingError("请选择容器类型")
	}
	code, hash, err := packingCode(input, false)
	if err != nil {
		return nil, err
	}
	var container *odm_model.PackingUnit
	err = packingWrite(ctx, func(ctx context.Context) error {
		task, err := PackingTaskDetail(ctx, taskID)
		if err != nil {
			return err
		}
		container, err = packingUnitByHash(ctx, hash, 0)
		if err != nil {
			return err
		}
		if container != nil {
			if container.TaskID != task.ID {
				return packingError("该编码不属于当前装箱任务")
			}
			if container.Kind != kind {
				return packingError("请扫描" + PackingKindLabel(kind) + "码，此编码属于" + PackingKindLabel(container.Kind))
			}
			return nil
		}
		container = &odm_model.PackingUnit{
			Code: code, CodeHash: hash, Kind: kind, Capacity: packingTaskCapacity(task, kind),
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
		if parent.TaskID != taskID {
			return packingError("该容器不属于当前装箱任务")
		}
		kind := packingChildKind(parent.Kind)
		if kind == "" {
			return packingError("产品码不能作为容器")
		}
		code, hash, err := packingCode(input, kind == PackingProduct)
		if err != nil {
			return err
		}
		canonicalHash := ""
		if kind == PackingProduct {
			_, canonicalHash = util.PackingProductCodeKey(code)
			if canonicalHash == "" {
				return packingError("没有读到编码，请重新扫码")
			}
			matches, err := packingProductsByCode(ctx, code, 0, 0, true, 1)
			if err != nil {
				return err
			}
			if len(matches) != 0 {
				if matches[0].TaskID != parent.TaskID {
					return packingError("该编码已装入其他任务的容器，不属于当前装箱任务")
				}
				return packingError("该编码已装入容器")
			}
			if canonicalHash == hash {
				canonicalHash = ""
			}
		}
		child, err := packingUnitByHash(ctx, hash, 0)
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
				Code: code, CodeHash: hash, CanonicalHash: canonicalHash, Kind: kind,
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
			unit, err = packingUnitByID(ctx, productID)
		} else {
			if _, _, err := packingCode(input, true); err != nil {
				return err
			}
			matches, err := packingProductsByCode(ctx, input, taskID, inner.ID, true, 2)
			if err != nil {
				return err
			}
			if len(matches) > 1 {
				return packingError("当前内箱有多条同码有效记录，请在电脑端核对后指定记录退货")
			}
			if len(matches) == 1 {
				unit = &matches[0]
			}
		}
		if err != nil {
			return err
		}
		if unit == nil || unit.Kind != PackingProduct || unit.ParentID != inner.ID || unit.Returned {
			return packingError("当前内箱没有该产品的有效装箱记录")
		}
		_, err = db.GetEngine(ctx).ID(unit.ID).Cols("return_key", "returned", "returned_at", "returned_by").
			Update(&odm_model.PackingUnit{ReturnKey: unit.ID, Returned: true, ReturnedAt: time.Now(), ReturnedBy: actorID})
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
		_, err = db.GetEngine(ctx).ID(id).Delete(new(odm_model.PackingUnit))
		return err
	})
}
