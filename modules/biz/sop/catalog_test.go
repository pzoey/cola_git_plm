// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package sop

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCatalogIntegrity(t *testing.T) {
	templates := Templates()
	require.Len(t, templates, 2)
	for _, template := range templates {
		stages := map[string]bool{}
		items := map[string]bool{}
		for _, stage := range template.Stages {
			assert.False(t, stages[stage.Code], "duplicate stage: %s", stage.Code)
			stages[stage.Code] = true
			for _, item := range stage.Items {
				assert.False(t, items[item.Code], "duplicate item: %s", item.Code)
				items[item.Code] = true
				assert.True(t, IsType(item.TypeCode), "unknown type: %s", item.TypeCode)
				assert.NotEmpty(t, item.Title)
				assert.NotEmpty(t, item.Acceptance)
			}
		}
		assert.True(t, items["FORMAL_RELEASE"])
	}
}
