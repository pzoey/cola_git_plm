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

func PackingSettings(ctx context.Context) (*odm_model.PackingSettings, error) {
	settings := new(odm_model.PackingSettings)
	found, err := db.GetEngine(ctx).ID(1).Get(settings)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("packing settings row is missing")
	}
	return settings, nil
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

func SavePackingSettings(ctx context.Context, inner, outer, pallet int) error {
	for _, capacity := range []int{inner, outer, pallet} {
		if capacity < 1 || capacity > PackingCapacityMax {
			return packingError("容量须为 1 至 100000 的整数")
		}
	}
	return packingWrite(ctx, func(ctx context.Context) error {
		_, err := db.GetEngine(ctx).ID(1).Cols("inner_capacity", "outer_capacity", "pallet_capacity").
			Update(&odm_model.PackingSettings{InnerCapacity: inner, OuterCapacity: outer, PalletCapacity: pallet})
		return err
	})
}

func PackingOrders(ctx context.Context, activeOnly bool) ([]odm_model.PackingOrder, error) {
	var orders []odm_model.PackingOrder
	query := db.GetEngine(ctx).Asc("number")
	if activeOnly {
		query.Where("enabled = ?", true)
	}
	err := query.Find(&orders)
	return orders, err
}

func getPackingOrder(ctx context.Context, id int64) (*odm_model.PackingOrder, error) {
	if id <= 0 {
		return nil, packingError("请先选择订单")
	}
	order := new(odm_model.PackingOrder)
	found, err := db.GetEngine(ctx).ID(id).Get(order)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, &PackingError{Message: "订单不存在", NotFound: true}
	}
	return order, nil
}

func SavePackingOrder(ctx context.Context, order *odm_model.PackingOrder) error {
	order.Number = strings.TrimSpace(order.Number)
	if order.Number == "" || utf8.RuneCountInString(order.Number) > 128 || strings.ContainsFunc(order.Number, unicode.IsControl) {
		return packingError("请填写有效订单号，最多 128 个字符")
	}
	from, fromErr := time.Parse(time.DateOnly, order.ValidFrom)
	to, toErr := time.Parse(time.DateOnly, order.ValidTo)
	if fromErr != nil || toErr != nil || to.Before(from) {
		return packingError("请填写有效的保质期，结束日期不能早于起始日期")
	}
	return packingWrite(ctx, func(ctx context.Context) error {
		engine := db.GetEngine(ctx)
		var existing odm_model.PackingOrder
		found, err := engine.Where("LOWER(number) = LOWER(?) AND id <> ?", order.Number, order.ID).Get(&existing)
		if err != nil {
			return err
		}
		if found {
			return packingError("订单号已存在")
		}
		if order.ID == 0 {
			_, err = engine.Insert(order)
			return err
		}
		if _, err := getPackingOrder(ctx, order.ID); err != nil {
			return err
		}
		_, err = engine.ID(order.ID).Cols("number", "valid_from", "valid_to", "enabled").Update(order)
		return err
	})
}

func DeletePackingOrder(ctx context.Context, id int64) error {
	return packingWrite(ctx, func(ctx context.Context) error {
		engine := db.GetEngine(ctx)
		if _, err := getPackingOrder(ctx, id); err != nil {
			return err
		}
		used, err := engine.Where("order_id = ?", id).Exist(new(odm_model.PackingUnit))
		if err != nil {
			return err
		}
		if used {
			return packingError("已有外箱引用此订单，请停用订单")
		}
		_, err = engine.ID(id).Delete(new(odm_model.PackingOrder))
		return err
	})
}

func packingCode(input string) (code, hash string, err error) {
	code = strings.TrimSpace(input)
	if code == "" || !utf8.ValidString(code) || utf8.RuneCountInString(code) > 512 || strings.ContainsFunc(code, unicode.IsControl) {
		return "", "", packingError("请扫描有效编码，最多 512 个字符")
	}
	// The scan payload is case sensitive on every database collation.
	return code, fmt.Sprintf("%x", sha256.Sum256([]byte(code))), nil
}

func packingUnitByHash(ctx context.Context, hash string) (*odm_model.PackingUnit, error) {
	unit := new(odm_model.PackingUnit)
	found, err := db.GetEngine(ctx).Where("code_hash = ?", hash).Get(unit)
	if err != nil || !found {
		return nil, err
	}
	return unit, nil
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

func LookupPackingUnit(ctx context.Context, input string) (*odm_model.PackingUnit, error) {
	_, hash, err := packingCode(input)
	if err != nil {
		return nil, err
	}
	unit, err := packingUnitByHash(ctx, hash)
	if err != nil {
		return nil, err
	}
	if unit == nil {
		return nil, &PackingError{Message: "查无此编码", NotFound: true}
	}
	return unit, nil
}

// OpenPackingContainer retrieves a scanned container or creates it with the
// configured capacity and, for an outer box, a snapshot of the selected order.
func OpenPackingContainer(ctx context.Context, kind, input string, orderID int64) (*odm_model.PackingUnit, error) {
	if packingChildKind(kind) == "" {
		return nil, packingError("请选择容器类型")
	}
	code, hash, err := packingCode(input)
	if err != nil {
		return nil, err
	}
	var container *odm_model.PackingUnit
	err = packingWrite(ctx, func(ctx context.Context) error {
		var err error
		container, err = packingUnitByHash(ctx, hash)
		if err != nil {
			return err
		}
		if container != nil {
			if container.Kind != kind {
				return packingError("请扫描" + PackingKindLabel(kind) + "码，此编码属于" + PackingKindLabel(container.Kind))
			}
			if kind == PackingOuter && container.OrderID != orderID {
				return packingError("此外箱已关联其他订单")
			}
			return nil
		}

		settings, err := PackingSettings(ctx)
		if err != nil {
			return err
		}
		capacity := settings.InnerCapacity
		if kind == PackingOuter {
			capacity = settings.OuterCapacity
		}
		if kind == PackingPallet {
			capacity = settings.PalletCapacity
		}
		if capacity <= 0 {
			return packingError("请先在 Web 装箱管理设置" + PackingKindLabel(kind) + "容量")
		}
		container = &odm_model.PackingUnit{Code: code, CodeHash: hash, Kind: kind, Capacity: capacity, CreatedAt: time.Now()}
		if kind == PackingOuter {
			order, err := getPackingOrder(ctx, orderID)
			if err != nil {
				return err
			}
			if !order.Enabled {
				return packingError("该订单已停用，请选择启用的订单")
			}
			container.OrderID, container.OrderNumber = order.ID, order.Number
			container.ValidFrom, container.ValidTo = order.ValidFrom, order.ValidTo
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

func AddPackingChild(ctx context.Context, parentID, actorID int64, input string) error {
	code, hash, err := packingCode(input)
	if err != nil {
		return err
	}
	return packingWrite(ctx, func(ctx context.Context) error {
		parent, err := packingUnitByID(ctx, parentID)
		if err != nil {
			return err
		}
		kind := packingChildKind(parent.Kind)
		if kind == "" {
			return packingError("产品码不能作为容器")
		}
		child, err := packingUnitByHash(ctx, hash)
		if err != nil {
			return err
		}
		switch {
		case child != nil && child.Kind != kind:
			return packingError("请扫描" + PackingKindLabel(kind) + "码")
		case child != nil && child.Returned:
			return packingError("该产品已退货，不能重新装入")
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
				Code: code, CodeHash: hash, Kind: kind, ParentID: parentID, CreatedAt: now, PackedAt: now, PackedBy: actorID,
			})
		} else {
			_, err = engine.ID(child.ID).Cols("parent_id", "packed_at", "packed_by").
				Update(&odm_model.PackingUnit{ParentID: parentID, PackedAt: now, PackedBy: actorID})
		}
		return err
	})
}

func ReturnPackingProduct(ctx context.Context, innerID, actorID int64, input string) error {
	return packingWrite(ctx, func(ctx context.Context) error {
		inner, err := packingUnitByID(ctx, innerID)
		if err != nil {
			return err
		}
		if inner.Kind != PackingInner {
			return packingError("退货时请先扫描内箱码")
		}
		unit, err := LookupPackingUnit(ctx, input)
		if err != nil {
			return err
		}
		if unit.Kind != PackingProduct || unit.ParentID != inner.ID {
			return packingError("该产品不在当前内箱")
		}
		if unit.Returned {
			return packingError("该产品已退货")
		}
		_, err = db.GetEngine(ctx).ID(unit.ID).Cols("returned", "returned_at", "returned_by").
			Update(&odm_model.PackingUnit{Returned: true, ReturnedAt: time.Now(), ReturnedBy: actorID})
		return err
	})
}

func ResizePackingContainer(ctx context.Context, id int64, capacity int) error {
	if capacity < 1 || capacity > PackingCapacityMax {
		return packingError("容量须为 1 至 100000 的整数")
	}
	return packingWrite(ctx, func(ctx context.Context) error {
		unit, err := packingUnitByID(ctx, id)
		if err != nil {
			return err
		}
		if packingChildKind(unit.Kind) == "" {
			return packingError("产品码没有容量设置")
		}
		count, err := packingChildCount(ctx, id, true)
		if err != nil {
			return err
		}
		if count > int64(capacity) {
			return packingError("容量不能小于已装数量")
		}
		_, err = db.GetEngine(ctx).ID(id).Cols("capacity").Update(&odm_model.PackingUnit{Capacity: capacity})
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
