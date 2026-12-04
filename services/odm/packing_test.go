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

func TestPackingProductCodeScannerPadding(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	require.NoError(t, InitializePackingSettings(ctx))
	task := &odm_model.PackingTask{
		OrderNumber: "PO-PADDING", ProductName: "Sample", Batch: "B1", Quantity: 8,
		ValidFrom: "2026-12-03", ValidTo: "2028-12-03", InnerCapacity: 8, OuterCapacity: 1, PalletCapacity: 1,
	}
	require.NoError(t, SavePackingTask(ctx, task))
	first, err := OpenPackingContainer(ctx, PackingInner, "PADDED-INNER-A", task.ID)
	require.NoError(t, err)
	second, err := OpenPackingContainer(ctx, PackingInner, "PADDED-INNER-B", task.ID)
	require.NoError(t, err)

	raw := "\ufeff PRODUCT-01\x1dLOT-A\r\n"
	plain := "PRODUCT-01\x1dLOT-A"
	require.NoError(t, AddPackingChild(ctx, task.ID, first.ID, 1, raw))
	require.ErrorContains(t, AddPackingChild(ctx, task.ID, first.ID, 1, plain), "已装入")
	require.ErrorContains(t, AddPackingChild(ctx, task.ID, second.ID, 1, "\t"+plain), "已装入")
	require.NoError(t, AddPackingChild(ctx, task.ID, second.ID, 1, "PRODUCT-01LOT-A"))
	row, err := LookupPackingUnit(ctx, task.ID, plain)
	require.NoError(t, err)
	require.Equal(t, raw, row.Code)
	require.NoError(t, ReturnPackingProduct(ctx, task.ID, first.ID, 1, 0, plain))
	require.NoError(t, AddPackingChild(ctx, task.ID, second.ID, 1, plain))
	require.ErrorContains(t, AddPackingChild(ctx, task.ID, first.ID, 1, raw), "已装入")
	row, err = LookupPackingUnit(ctx, task.ID, raw)
	require.NoError(t, err)
	require.Equal(t, second.ID, row.ParentID)
	require.False(t, row.Returned)
}

func TestPackingContainerIdentity(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	require.NoError(t, InitializePackingSettings(ctx))
	task := &odm_model.PackingTask{
		OrderNumber: "PO-DUP-BOX", ProductName: "Sample", Batch: "B1", Quantity: 2,
		ValidFrom: "2026-12-03", ValidTo: "2028-12-03", InnerCapacity: 1, OuterCapacity: 1, PalletCapacity: 1,
	}
	require.NoError(t, SavePackingTask(ctx, task))
	rawInner := "\ufeff001\u200b46\r\n"
	inner, err := OpenPackingContainer(ctx, PackingInner, rawInner, task.ID)
	require.NoError(t, err)
	require.NoError(t, AddPackingChild(ctx, task.ID, inner.ID, 1, "PRODUCT-A"))
	same, err := OpenPackingContainer(ctx, PackingInner, "00146", task.ID)
	require.NoError(t, err)
	require.Equal(t, inner.ID, same.ID)
	require.Equal(t, rawInner, same.Code)
	structured := "OUTER\x1d批次01"
	outer, err := OpenPackingContainer(ctx, PackingOuter, structured, task.ID)
	require.NoError(t, err)
	row, err := PackingDetail(ctx, outer.ID)
	require.NoError(t, err)
	require.Equal(t, structured, row.OuterCode)
	require.ErrorContains(t, AddPackingChild(ctx, task.ID, same.ID, 1, "PRODUCT-B"), "已装满")
	_, err = OpenPackingContainer(ctx, PackingOuter, "00146", task.ID)
	require.ErrorContains(t, err, "内箱")

	// A production database may contain pre-migration rows with distinct raw hashes.
	legacyCopy := *inner
	legacyCopy.ID = 0
	legacyCopy.CodeHash = "legacy-hash"
	_, err = db.GetEngine(ctx).Insert(&legacyCopy)
	require.NoError(t, err)
	_, err = OpenPackingContainer(ctx, PackingInner, "00146", task.ID)
	require.ErrorContains(t, err, "多条装箱记录")
	require.ErrorContains(t, AddPackingChild(ctx, task.ID, legacyCopy.ID, 1, "PRODUCT-B"), "多条装箱记录")
}
