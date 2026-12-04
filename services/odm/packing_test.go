// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"testing"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/models/unittest"

	"github.com/stretchr/testify/require"
)

func TestPackingTraceability(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	require.NoError(t, InitializePackingSettings(ctx))
	require.NoError(t, InitializePackingSettings(ctx))
	task := &odm_model.PackingTask{
		OrderNumber: "PO-PACK", ProductName: "Sample", Batch: "B1", Quantity: 2,
		ValidFrom: "2026-12-03", ValidTo: "2028-12-03", InnerCapacity: 2, OuterCapacity: 1, PalletCapacity: 1,
	}
	require.NoError(t, SavePackingTask(ctx, task))
	duplicate := *task
	duplicate.ID, duplicate.OrderNumber = 0, " po-pack "
	require.ErrorContains(t, SavePackingTask(ctx, &duplicate), "已存在")
	other := *task
	other.ID, other.Batch = 0, "B2"
	require.NoError(t, SavePackingTask(ctx, &other))
	inner, err := OpenPackingContainer(ctx, PackingInner, "INNER-A", task.ID)
	require.NoError(t, err)
	_, err = OpenPackingContainer(ctx, PackingInner, "INNER-A", other.ID)
	require.ErrorContains(t, err, "不属于当前装箱任务")
	reopened, err := OpenPackingContainer(ctx, PackingInner, "INNER-A", task.ID)
	require.NoError(t, err)
	require.Equal(t, inner.ID, reopened.ID)
	_, err = OpenPackingContainer(ctx, PackingPallet, "INNER-A", task.ID)
	require.ErrorContains(t, err, "内箱")

	require.NoError(t, AddPackingChild(ctx, task.ID, inner.ID, 1, "product-1"))
	require.ErrorContains(t, AddPackingChild(ctx, task.ID, inner.ID, 1, "product-1"), "已装入")
	require.NoError(t, AddPackingChild(ctx, task.ID, inner.ID, 1, "product-2"))
	require.ErrorContains(t, AddPackingChild(ctx, task.ID, inner.ID, 1, "product-3"), "已装满")
	task.InnerCapacity = 1
	require.ErrorContains(t, SavePackingTask(ctx, task), "已装数量")
	task.InnerCapacity = 2
	tasks, err := PackingTasks(ctx)
	require.NoError(t, err)
	require.Contains(t, tasks, *task)
	outer, err := OpenPackingContainer(ctx, PackingOuter, "OUTER-A", task.ID)
	require.NoError(t, err)
	otherInner, err := OpenPackingContainer(ctx, PackingInner, "INNER-B", other.ID)
	require.NoError(t, err)
	require.Equal(t, other.ID, otherInner.TaskID)
	require.ErrorContains(t, AddPackingChild(ctx, task.ID, outer.ID, 1, "INNER-B"), "不属于当前装箱任务")
	require.NoError(t, AddPackingChild(ctx, task.ID, outer.ID, 1, "INNER-A"))
	pallet, err := OpenPackingContainer(ctx, PackingPallet, "PALLET-A", task.ID)
	require.NoError(t, err)
	require.NoError(t, AddPackingChild(ctx, task.ID, pallet.ID, 1, "OUTER-A"))

	task.ValidTo = "2029-12-03"
	require.NoError(t, SavePackingTask(ctx, task))
	require.ErrorContains(t, AddPackingChild(ctx, other.ID, otherInner.ID, 1, "product-1"), "不属于当前装箱任务")
	require.NoError(t, ReturnPackingProduct(ctx, task.ID, inner.ID, 2, 0, "product-1"))
	require.ErrorContains(t, ReturnPackingProduct(ctx, task.ID, inner.ID, 2, 0, "product-1"), "有效装箱记录")
	require.NoError(t, AddPackingChild(ctx, task.ID, inner.ID, 1, "product-3"))
	require.ErrorContains(t, DeleteEmptyPackingContainer(ctx, inner.ID), "不能删除")
	require.ErrorContains(t, DeletePackingTask(ctx, task.ID), "已有包装记录")

	product, err := LookupPackingUnit(ctx, task.ID, "product-1")
	require.NoError(t, err)
	require.True(t, product.Returned)
	require.EqualValues(t, 2, product.ReturnedBy)
	inMain, err := db.GetEngine(ctx).ID(product.ID).Exist(new(odm_model.PackingUnit))
	require.NoError(t, err)
	require.False(t, inMain)

	row, err := PackingDetail(ctx, product.ID)
	require.NoError(t, err)
	require.Equal(t, "PALLET-A", row.PalletCode)
	require.Equal(t, "OUTER-A", row.OuterCode)
	require.Equal(t, "INNER-A", row.InnerCode)
	require.Equal(t, "product-1", row.ProductCode)
	require.Equal(t, "PO-PACK", row.OrderNumber)
	require.Equal(t, "2029-12-03", row.ValidTo)
	require.Equal(t, task.ID, row.TaskID)
	require.Equal(t, "已退货", row.Status())

	row, err = PackingDetail(ctx, inner.ID)
	require.NoError(t, err)
	require.EqualValues(t, 2, row.Loaded)
	require.EqualValues(t, 3, row.History)
	children, err := PackingChildren(ctx, inner.ID, 2, 2)
	require.NoError(t, err)
	require.Len(t, children, 1)

	rows, total, err := ListPackingRows(ctx, task.OrderNumber, "pallet-a", 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 6, total)
	require.Len(t, rows, 6)
	rows, total, err = ListPackingRows(ctx, task.OrderNumber, "product-1", 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.True(t, rows[0].Returned)

	exportRows, exportTotal, err := ListPackingExportRows(ctx, task.OrderNumber, "product-1", 1)
	require.NoError(t, err)
	require.Zero(t, exportTotal)
	require.Empty(t, exportRows)

	require.NoError(t, AddPackingChild(ctx, other.ID, otherInner.ID, 3, "product-1"))
	repacked, err := LookupPackingUnit(ctx, other.ID, "product-1")
	require.NoError(t, err)
	require.NotEqual(t, product.ID, repacked.ID)
	require.False(t, repacked.Returned)
	history, err := LookupPackingUnit(ctx, task.ID, "product-1")
	require.NoError(t, err)
	require.Equal(t, product.ID, history.ID)
	require.ErrorContains(t, ReturnPackingProduct(ctx, task.ID, inner.ID, 2, 0, "product-1"), "有效装箱记录")
	require.NoError(t, ReturnPackingProduct(ctx, other.ID, otherInner.ID, 4, repacked.ID, ""))
	require.NoError(t, AddPackingChild(ctx, other.ID, otherInner.ID, 3, "product-1"))
	require.ErrorContains(t, ReturnPackingProduct(ctx, other.ID, otherInner.ID, 4, repacked.ID, ""), "有效装箱记录")
	current, err := LookupPackingUnit(ctx, other.ID, "product-1")
	require.NoError(t, err)
	require.NotEqual(t, repacked.ID, current.ID)
	require.False(t, current.Returned)

	rows, total, err = ListPackingRows(ctx, task.OrderNumber, "product-1", 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 3, total)
	require.Len(t, rows, 3)
	require.True(t, rows[1].Returned)
	require.True(t, rows[2].Returned)
	exportRows, exportTotal, err = ListPackingExportRows(ctx, task.OrderNumber, "product-1", 1)
	require.NoError(t, err)
	require.EqualValues(t, 1, exportTotal)
	require.Len(t, exportRows, 1)
	require.Equal(t, current.ID, exportRows[0].ID)
}

func TestPackingConcurrentFinalSlot(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	require.NoError(t, InitializePackingSettings(ctx))
	task := &odm_model.PackingTask{
		OrderNumber: "PO-FINAL", ProductName: "Sample", Batch: "B1", Quantity: 1,
		ValidFrom: "2026-12-03", ValidTo: "2028-12-03", InnerCapacity: 1, OuterCapacity: 1, PalletCapacity: 1,
	}
	require.NoError(t, SavePackingTask(ctx, task))
	inner, err := OpenPackingContainer(ctx, PackingInner, "FINAL-INNER", task.ID)
	require.NoError(t, err)

	start := make(chan struct{})
	result := make(chan error, 2)
	for _, code := range []string{"FINAL-1", "FINAL-2"} {
		go func() {
			<-start
			result <- AddPackingChild(ctx, task.ID, inner.ID, 1, code)
		}()
	}
	close(start)
	first, second := <-result, <-result
	require.True(t, (first == nil) != (second == nil), "exactly one scan should succeed, got %v and %v", first, second)
	view, err := PackingDetail(ctx, inner.ID)
	require.NoError(t, err)
	require.EqualValues(t, 1, view.Loaded)
}

func TestPackingOriginalCodeIdentity(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	require.NoError(t, InitializePackingSettings(ctx))
	task := &odm_model.PackingTask{
		OrderNumber: "PO-RAW-CODE", ProductName: "Sample", Batch: "B1", Quantity: 8,
		ValidFrom: "2026-12-03", ValidTo: "2028-12-03", InnerCapacity: 8, OuterCapacity: 1, PalletCapacity: 1,
	}
	require.NoError(t, SavePackingTask(ctx, task))
	first, err := OpenPackingContainer(ctx, PackingInner, "BOX-1", task.ID)
	require.NoError(t, err)
	second, err := OpenPackingContainer(ctx, PackingInner, "BOX-2", task.ID)
	require.NoError(t, err)

	raw := "PRODUCT-01\x1dLOT-A"
	for _, code := range []string{raw, raw + " ", "product-01\x1dLOT-A", "PRODUCT-01LOT-A"} {
		require.NoError(t, AddPackingChild(ctx, task.ID, first.ID, 1, code))
	}
	require.ErrorContains(t, AddPackingChild(ctx, task.ID, second.ID, 1, raw), "已装入")
	require.NoError(t, ReturnPackingProduct(ctx, task.ID, first.ID, 1, 0, raw))
	require.NoError(t, AddPackingChild(ctx, task.ID, second.ID, 1, raw))
	row, err := LookupPackingUnit(ctx, task.ID, raw)
	require.NoError(t, err)
	require.Equal(t, second.ID, row.ParentID)

	// Changing the stored original code must immediately change lookup identity,
	// even when legacy hashes have not been updated.
	_, err = db.GetEngine(ctx).ID(first.ID).Cols("code", "canonical_hash", "code_hash").
		Update(&odm_model.PackingUnit{Code: "BOX-NEW", CanonicalHash: "old-value", CodeHash: "old-value"})
	require.NoError(t, err)
	_, err = LookupPackingUnit(ctx, task.ID, "BOX-1")
	require.ErrorContains(t, err, "查无此编码")
	corrected, err := LookupPackingUnit(ctx, task.ID, "BOX-NEW")
	require.NoError(t, err)
	require.Equal(t, first.ID, corrected.ID)
	pallet, err := OpenPackingContainer(ctx, PackingPallet, "BOX-1", task.ID)
	require.NoError(t, err)
	require.NotEqual(t, first.ID, pallet.ID)
	_, err = OpenPackingContainer(ctx, PackingPallet, "BOX-NEW", task.ID)
	require.ErrorContains(t, err, "此编码属于内箱")
}
