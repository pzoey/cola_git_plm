// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"testing"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/models/unittest"

	"github.com/stretchr/testify/require"
)

func TestPackingTraceability(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	require.NoError(t, InitializePackingSettings(ctx))
	require.NoError(t, InitializePackingSettings(ctx))
	_, err := OpenPackingContainer(ctx, PackingInner, "INNER-A", 0)
	require.ErrorContains(t, err, "容量")
	require.NoError(t, SavePackingSettings(ctx, 2, 1, 1))

	inner, err := OpenPackingContainer(ctx, PackingInner, "INNER-A", 0)
	require.NoError(t, err)
	reopened, err := OpenPackingContainer(ctx, PackingInner, "INNER-A", 0)
	require.NoError(t, err)
	require.Equal(t, inner.ID, reopened.ID)
	_, err = OpenPackingContainer(ctx, PackingPallet, "INNER-A", 0)
	require.ErrorContains(t, err, "内箱")

	require.NoError(t, AddPackingChild(ctx, inner.ID, 1, "product-1"))
	require.ErrorContains(t, AddPackingChild(ctx, inner.ID, 1, "product-1"), "已装入")
	require.NoError(t, AddPackingChild(ctx, inner.ID, 1, "product-2"))
	require.ErrorContains(t, AddPackingChild(ctx, inner.ID, 1, "product-3"), "已装满")
	require.ErrorContains(t, ResizePackingContainer(ctx, inner.ID, 1), "已装数量")

	order := &odm_model.PackingOrder{Number: "PO-PACK", ValidFrom: "2026-12-03", ValidTo: "2028-12-03", Enabled: true}
	require.NoError(t, SavePackingOrder(ctx, order))
	orders, err := PackingOrders(ctx, true)
	require.NoError(t, err)
	require.Contains(t, orders, *order)
	outer, err := OpenPackingContainer(ctx, PackingOuter, "OUTER-A", order.ID)
	require.NoError(t, err)
	require.NoError(t, AddPackingChild(ctx, outer.ID, 1, "INNER-A"))
	pallet, err := OpenPackingContainer(ctx, PackingPallet, "PALLET-A", 0)
	require.NoError(t, err)
	require.NoError(t, AddPackingChild(ctx, pallet.ID, 1, "OUTER-A"))

	order.ValidTo = "2029-12-03"
	require.NoError(t, SavePackingOrder(ctx, order))
	require.NoError(t, ReturnPackingProduct(ctx, inner.ID, 2, "product-1"))
	require.ErrorContains(t, AddPackingChild(ctx, inner.ID, 1, "product-1"), "已退货")
	require.NoError(t, AddPackingChild(ctx, inner.ID, 1, "product-3"))
	require.ErrorContains(t, DeleteEmptyPackingContainer(ctx, inner.ID), "不能删除")
	require.ErrorContains(t, DeletePackingOrder(ctx, order.ID), "已有外箱")

	product, err := LookupPackingUnit(ctx, "product-1")
	require.NoError(t, err)
	require.True(t, product.Returned)
	require.EqualValues(t, 2, product.ReturnedBy)

	row, err := PackingDetail(ctx, product.ID)
	require.NoError(t, err)
	require.Equal(t, "PALLET-A", row.PalletCode)
	require.Equal(t, "OUTER-A", row.OuterCode)
	require.Equal(t, "INNER-A", row.InnerCode)
	require.Equal(t, "product-1", row.ProductCode)
	require.Equal(t, "PO-PACK", row.OrderNumber)
	require.Equal(t, "2028-12-03", row.ValidTo)
	require.Equal(t, "已退货", row.Status())

	row, err = PackingDetail(ctx, inner.ID)
	require.NoError(t, err)
	require.EqualValues(t, 2, row.Loaded)
	require.EqualValues(t, 3, row.History)
	children, err := PackingChildren(ctx, inner.ID, 2, 2)
	require.NoError(t, err)
	require.Len(t, children, 1)

	rows, total, err := ListPackingRows(ctx, order.ID, "pallet-a", 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 6, total)
	require.Len(t, rows, 6)
	rows, total, err = ListPackingRows(ctx, order.ID, "product-1", 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.True(t, rows[0].Returned)
}

func TestPackingConcurrentFinalSlot(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	require.NoError(t, InitializePackingSettings(ctx))
	require.NoError(t, SavePackingSettings(ctx, 1, 1, 1))
	inner, err := OpenPackingContainer(ctx, PackingInner, "FINAL-INNER", 0)
	require.NoError(t, err)

	start := make(chan struct{})
	result := make(chan error, 2)
	for _, code := range []string{"FINAL-1", "FINAL-2"} {
		go func() {
			<-start
			result <- AddPackingChild(ctx, inner.ID, 1, code)
		}()
	}
	close(start)
	first, second := <-result, <-result
	require.True(t, (first == nil) != (second == nil), "exactly one scan should succeed, got %v and %v", first, second)
	view, err := PackingDetail(ctx, inner.ID)
	require.NoError(t, err)
	require.EqualValues(t, 1, view.Loaded)
}
