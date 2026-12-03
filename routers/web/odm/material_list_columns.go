// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const materialSchemaColumnsKey = "ODM_MaterialListSchemaColumns"

func prepareMaterialListColumns(ctx *context.Context) bool {
	cols, err := odm_service.MaterialSchemaListColumns(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	ctx.Data[materialSchemaColumnsKey] = cols
	return true
}

func listSchemaColumns(ctx *context.Context, code string) []*odm_service.ListColumn {
	if code != "material" {
		return nil
	}
	cols, _ := ctx.Data[materialSchemaColumnsKey].([]*odm_service.ListColumn)
	return cols
}
