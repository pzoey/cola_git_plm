// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"math/big"
	"testing"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"

	"github.com/stretchr/testify/require"
)

func TestMaterialMeasurementDictionaryInputs(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	installed := setting.InstallLock
	t.Cleanup(func() { setting.InstallLock = installed })
	setting.InstallLock = true
	require.NoError(t, InitializeDictionaries(ctx))

	input := MaterialInput{Unit: "公斤", Currency: "美元"}
	require.NoError(t, input.validateMeasurementDictionaries(ctx, nil))
	require.Equal(t, "kilogram", input.Unit)
	require.Equal(t, "USD", input.Currency)

	lists, err := MaterialMeasurementOptions(ctx, "旧单位", "")
	require.NoError(t, err)
	require.Equal(t, "kilogram", lists.UnitCodes["kg"])
	require.Contains(t, lists.Units, SchemaOption{Value: "旧单位", Label: "旧单位（当前值）"})
	_, err = validateBOMUnit(ctx, "未登记单位", "")
	require.ErrorContains(t, err, "请选择启用的字典选项")
	unit, err := validateBOMUnit(ctx, "旧单位", "旧单位")
	require.NoError(t, err)
	require.Equal(t, "旧单位", unit)
}

func TestVersionCostUsesExplicitQuoteUnit(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	installed := setting.InstallLock
	t.Cleanup(func() { setting.InstallLock = installed })
	setting.InstallLock = true
	require.NoError(t, InitializeDictionaries(ctx))
	engine := db.GetEngine(ctx)
	version := &odm_model.ProductVersion{ProductID: 1, VersionCode: "UNIT-COST", BranchName: "unit-cost", BranchID: 901, VersionStatus: "development", CreatedBy: 1}
	_, err := engine.Insert(version)
	require.NoError(t, err)
	material := &odm_model.Material{MaterialCode: "UNIT-COST-M", MaterialName: "粉料", CategoryID: 1, Unit: "克", Status: "enabled", Currency: "CNY", IsApproved: true}
	_, err = engine.Insert(material)
	require.NoError(t, err)
	inquiry := &odm_model.MaterialInquiry{MaterialID: material.ID, InquiryCode: "UNIT-COST-INQ", Subject: "询价", Status: odm_model.MaterialInquiryCompleted, CreatedBy: 1}
	_, err = engine.Insert(inquiry)
	require.NoError(t, err)
	quote := &odm_model.MaterialInquirySupplier{InquiryID: inquiry.ID, SupplierID: 1, SupplierName: "供应商", Revision: 1, Price: "100", Currency: "CNY", PriceUnit: "kilogram", CreatedBy: 1}
	_, err = engine.Insert(quote)
	require.NoError(t, err)
	inquiry.EffectiveQuoteID = quote.ID
	_, err = engine.ID(inquiry.ID).Cols("effective_quote_id").Update(inquiry)
	require.NoError(t, err)
	_, err = engine.Insert(&odm_model.BOM{ProductVersionID: version.ID, MaterialID: material.ID, Quantity: "2", Unit: "克"})
	require.NoError(t, err)
	_, err = engine.Insert(&odm_model.ProductPriceTier{ProductVersionID: version.ID, MOQ: 1000, TargetMarginPercent: "20", CreatedBy: 1})
	require.NoError(t, err)

	cost, err := calculateVersionCost(ctx, version.ID)
	require.NoError(t, err)
	require.True(t, cost.Complete)
	require.Equal(t, "0.2", cost.TotalCost)
	require.Equal(t, "0.25", cost.Tiers[0].SalePrice)
	_, valid := quantityInPriceUnit(big.NewRat(1, 1), "piece", "carton")
	require.False(t, valid)
	_, snapshot, _, err := buildReleaseCost(ctx, version.ID)
	require.NoError(t, err)
	require.Contains(t, snapshot, `"price_unit":"kilogram"`)

	for value, message := range map[string]string{
		"": "缺少计价单位", "litre": "无法换算",
	} {
		_, err = engine.Table(quote.TableName()).Where("id = ?", quote.ID).Update(map[string]any{"price_unit": value})
		require.NoError(t, err)
		cost, err = calculateVersionCost(ctx, version.ID)
		require.NoError(t, err)
		require.False(t, cost.Complete)
		require.Empty(t, cost.TotalCost)
		require.Contains(t, cost.Blocking[0].Problem, message)
	}

	doer := &user_model.User{ID: 1, IsAdmin: true}
	require.NoError(t, ChangeInquiryStatus(ctx, doer, inquiry.ID, odm_model.MaterialInquiryProcessing))
	require.NoError(t, RecordMaterialQuote(ctx, doer, inquiry.ID, quote.SupplierID, MaterialQuoteInput{
		Price: "100", Currency: "CNY", PriceUnit: "kilogram", QuoteDate: time.Now().Format("2006-01-02"),
	}, nil))
	inquiry, err = GetMaterialInquiry(ctx, doer, inquiry.ID)
	require.NoError(t, err)
	require.Zero(t, inquiry.EffectiveQuoteID)
	require.Len(t, inquiry.Latest, 1)
	require.Equal(t, "kilogram", inquiry.Latest[0].PriceUnit)
	require.NoError(t, SetInquiryEffectiveQuote(ctx, doer, inquiry.ID, inquiry.Latest[0].ID))
	require.NoError(t, ChangeInquiryStatus(ctx, doer, inquiry.ID, odm_model.MaterialInquiryCompleted))

}
