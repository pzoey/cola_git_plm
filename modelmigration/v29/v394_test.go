package v29

import (
	"gitea.dev/modelmigration/migrationtest"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestAddMaterialInquiryWorkbench(t *testing.T) {
	x, cleanup := migrationtest.PrepareTestEnv(t, 0)
	defer cleanup()
	if x == nil || t.Failed() {
		return
	}
	err := x.Sync(new(materialBeforeV394))
	require.NoError(t, err)
	_, err = x.Table("odm_material").Insert(&materialBeforeV394{MaterialCode: "old"})
	require.NoError(t, err)
	require.NoError(t, AddMaterialInquiryWorkbench(t.Context(), x))
	m := new(materialV394)
	has, err := x.ID(1).Get(m)
	require.NoError(t, err)
	require.True(t, has)
	require.Equal(t, "pending", m.InquiryStatus)
	_, err = x.ID(1).Cols("inquiry_status").Update(&materialV394{InquiryStatus: "completed"})
	require.NoError(t, err)
	require.NoError(t, AddMaterialInquiryWorkbench(t.Context(), x))
	m = new(materialV394)
	has, err = x.ID(1).Get(m)
	require.NoError(t, err)
	require.True(t, has)
	require.Equal(t, "completed", m.InquiryStatus)
	_, err = x.Insert(&materialBeforeV394{MaterialCode: "old"})
	require.Error(t, err, "original code uniqueness survives partial sync")
	key := "draft-key"
	_, err = x.Insert(&materialV394{SourceDraftUUID: &key})
	require.NoError(t, err)
	_, err = x.Insert(&materialV394{SourceDraftUUID: &key})
	require.Error(t, err, "one formal material per draft")
	_, err = x.Insert(&MaterialInquirySupplierV394{InquiryID: 1, SupplierID: 1, Revision: 0, SupplierName: "供应商", Price: "0"})
	require.NoError(t, err)
	_, err = x.Insert(&MaterialInquirySupplierV394{InquiryID: 1, SupplierID: 1, Revision: 0, SupplierName: "供应商", Price: "0"})
	require.Error(t, err)
	_, err = x.Insert(&MaterialInquirySupplierV394{InquiryID: 1, SupplierID: 1, Revision: 1, SupplierName: "供应商", Price: "1.000001"})
	require.NoError(t, err)
}

type materialBeforeV394 struct {
	ID           int64  `xorm:"pk autoincr"`
	MaterialCode string `xorm:"VARCHAR(100) UNIQUE"`
}

func (materialBeforeV394) TableName() string { return "odm_material" }
