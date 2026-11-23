// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"testing"

	"gitea.dev/modelmigration/migrationtest"
	"github.com/stretchr/testify/require"
)

type legacyCustomerV388 struct {
	ID           int64  `xorm:"pk autoincr"`
	CustomerCode string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	CustomerName string `xorm:"VARCHAR(255) NOT NULL"`
}

func (legacyCustomerV388) TableName() string { return "odm_customer" }

func TestAddODMCustomerTeam(t *testing.T) {
	x, cleanup := migrationtest.PrepareTestEnv(t, 0, new(legacyCustomerV388))
	defer cleanup()
	if x == nil || t.Failed() {
		return
	}
	legacy := &legacyCustomerV388{CustomerCode: "LEGACY", CustomerName: "历史客户"}
	_, err := x.Insert(legacy)
	require.NoError(t, err)
	require.NoError(t, AddODMCustomerTeam(t.Context(), x))
	var customer customerV388
	has, err := x.ID(legacy.ID).Get(&customer)
	require.NoError(t, err)
	require.True(t, has)
	require.Zero(t, customer.OwnerID)
	_, err = x.ID(legacy.ID).Cols("owner_id").Update(&customerV388{OwnerID: 42})
	require.NoError(t, err)
	member := &customerTeamMemberV388{CustomerID: legacy.ID, UserID: 43}
	_, err = x.Insert(member)
	require.NoError(t, err)
	require.NoError(t, AddODMCustomerTeam(t.Context(), x), "migration is retryable")
	rows, err := x.Query("SELECT customer_code, customer_name, owner_id FROM odm_customer")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "LEGACY", string(rows[0]["customer_code"]))
	require.Equal(t, "历史客户", string(rows[0]["customer_name"]))
	require.Equal(t, "42", string(rows[0]["owner_id"]))
	count, err := x.Count(new(customerTeamMemberV388))
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	_, err = x.Insert(&customerTeamMemberV388{CustomerID: legacy.ID, UserID: 43})
	require.Error(t, err, "duplicate membership must be rejected by the database")
	_, err = x.Insert(&customerTeamMemberV388{CustomerID: legacy.ID + 1, UserID: 43})
	require.NoError(t, err, "one person may belong to multiple customers")
}
