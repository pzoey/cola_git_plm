// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package product

import (
	"encoding/csv"
	"strings"
	"testing"

	"gitea.dev/models/biz"
	"gitea.dev/models/db"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"
	"gitea.dev/services/biz/access"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"
)

func TestInitializationReservation(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	owner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
	scope, err := access.New(ctx, owner, 3)
	require.NoError(t, err)
	options := InitializeOptions{Fields: Fields{Name: "test", OwnerID: 2}, Code: "TEST", RequestID: uuid.NewString()}
	op, err := reserveInitialization(ctx, scope, options)
	require.NoError(t, err)
	_, err = reserveInitialization(ctx, scope, options)
	require.NoError(t, err)
	unittest.AssertCount(t, &biz.ProductInitialization{}, 1)
	options.Name = "changed"
	_, err = reserveInitialization(ctx, scope, options)
	require.ErrorIs(t, err, ErrInitializationChanged)
	options.RequestID = uuid.NewString()
	_, err = reserveInitialization(ctx, scope, options)
	require.ErrorIs(t, err, ErrDuplicate)
	_, err = Register(ctx, scope, 3, "TEST", Fields{Name: "steal", OwnerID: 2}, uuid.NewString())
	require.ErrorIs(t, err, ErrDuplicate)
	pending, err := PendingInitializations(ctx, scope)
	require.NoError(t, err)
	require.Len(t, pending, 1)
	assert.Equal(t, op.RequestID, pending[0].RequestID)
	member := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 4})
	memberScope, err := access.New(ctx, member, 3)
	require.NoError(t, err)
	_, err = PendingInitializations(ctx, memberScope)
	require.ErrorIs(t, err, access.ErrDenied)
	_, err = RetryInitialization(ctx, memberScope, op.RequestID)
	require.ErrorIs(t, err, access.ErrDenied)
	otherOwner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 5})
	other, err := access.New(ctx, otherOwner, 6)
	require.NoError(t, err)
	_, err = RetryInitialization(ctx, other, op.RequestID)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = Initialize(ctx, scope, InitializeOptions{Fields: Fields{Name: "x", OwnerID: 2}, Code: "BAD", RequestID: "not-a-uuid"})
	require.ErrorIs(t, err, ErrInvalid)
	_, err = db.GetEngine(ctx).Where("id = ?", op.ID).Cols("repo_id").Update(&biz.ProductInitialization{RepoID: 3})
	require.NoError(t, err)
	candidates, err := Candidates(ctx, scope)
	require.NoError(t, err)
	for _, repo := range candidates {
		assert.NotEqualValues(t, 3, repo.ID, "unfinished initialization cannot be registered through the existing-repository form")
	}
}

func TestInitializationTemplate(t *testing.T) {
	op := &biz.ProductInitialization{RequestID: uuid.NewString(), Code: "LIP-001", Name: "产品: \"样品\""}
	files, err := initializationFiles(op)
	require.NoError(t, err)
	require.Len(t, files, 5)
	var metadata struct {
		SchemaVersion int `yaml:"schemaVersion"`
		Product       struct {
			Code string `yaml:"code"`
			Name string `yaml:"name"`
		} `yaml:"product"`
		BOMSchemaVersion int `yaml:"bomSchemaVersion"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(files["product.yaml"]), &metadata))
	assert.Equal(t, op.Code, metadata.Product.Code)
	assert.Equal(t, op.Name, metadata.Product.Name)
	assert.Equal(t, 1, metadata.SchemaVersion)
	assert.Equal(t, 1, metadata.BOMSchemaVersion)
	rows, err := csv.NewReader(strings.NewReader(files["bom.csv"])).ReadAll()
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Len(t, rows[0], 7)
	assert.Equal(t, "", files["docs/.gitkeep"])
	assert.Equal(t, op.RequestID+"\n", files[".cola/initialization"])
}
