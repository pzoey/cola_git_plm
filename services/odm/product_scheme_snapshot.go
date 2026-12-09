// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"fmt"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// The payload stores all editable scheme fields and BOM line values, not a
// truncated audit diff. Material code/name aid historical display if the
// master record is renamed; the ID remains the actual business reference.
type SchemeState struct {
	ProductID        int64            `json:"product_id"`
	ProductVersionID int64            `json:"product_version_id"`
	VersionCode      string           `json:"version_code"`
	VersionName      string           `json:"version_name"`
	Status           string           `json:"status"`
	Description      string           `json:"description"`
	SchemaCategoryID int64            `json:"schema_category_id"`
	SchemaVersion    int              `json:"schema_version"`
	ExtJSON          string           `json:"ext_json"`
	SourceVersionID  int64            `json:"source_version_id"`
	SourceReleaseID  int64            `json:"source_release_id"`
	SourceCommitSHA  string           `json:"source_commit_sha"`
	BOM              []SchemeStateBOM `json:"bom"`
}

type SchemeStateBOM struct {
	BOMLineInput
	ID           int64  `json:"id"`
	MaterialCode string `json:"material_code"`
	MaterialName string `json:"material_name"`
}

func schemeState(ctx context.Context, scheme *odm_model.ProductVersion) (*SchemeState, error) {
	lines, err := odm_model.ListBOM(ctx, scheme.ID)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(lines))
	for _, b := range lines {
		ids = append(ids, b.MaterialID)
	}
	materials, err := odm_model.GetMaterialsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	state := &SchemeState{
		ProductID: scheme.ProductID, ProductVersionID: scheme.ID,
		VersionCode: scheme.VersionCode, VersionName: scheme.VersionName, Status: scheme.VersionStatus,
		Description: scheme.Description, SchemaCategoryID: scheme.SchemaCategoryID,
		SchemaVersion: scheme.SchemaVersion, ExtJSON: scheme.ExtJSON,
		SourceVersionID: scheme.SourceVersionID, SourceReleaseID: scheme.SourceReleaseID, SourceCommitSHA: scheme.SourceCommitSHA,
		BOM: make([]SchemeStateBOM, 0, len(lines)),
	}
	for _, b := range lines {
		line := SchemeStateBOM{
			ID: b.ID, BOMLineInput: BOMLineInput{MaterialID: b.MaterialID, Quantity: b.Quantity,
				Unit: b.Unit, Remark: b.Remark, EstimatedUnitPrice: b.EstimatedUnitPrice},
		}
		if material := materials[b.MaterialID]; material != nil {
			line.MaterialCode, line.MaterialName = material.MaterialCode, material.MaterialName
		}
		state.BOM = append(state.BOM, line)
	}
	return state, nil
}

func recordSchemeSnapshot(ctx context.Context, scheme *odm_model.ProductVersion, userID int64, operation, description string, before *SchemeState) error {
	if !db.InTransaction(ctx) || userID <= 0 {
		return fmt.Errorf("方案快照必须与业务变更一起保存")
	}
	after, err := schemeState(ctx, scheme)
	if err != nil {
		return err
	}
	beforeJSON, err := json.Marshal(before)
	if err != nil {
		return err
	}
	afterJSON, err := json.Marshal(after)
	if err != nil {
		return err
	}
	_, err = db.GetEngine(ctx).Insert(&odm_model.ProductSchemeSnapshot{
		ProductVersionID: scheme.ID, Operation: operation, Description: description,
		BeforeData: string(beforeJSON), AfterData: string(afterJSON), CreatedBy: userID,
	})
	return err
}

// CountSchemeSnapshots and ListSchemeSnapshots intentionally omit the payload
// on the history list. Load it only when the user opens an individual row.
func CountSchemeSnapshots(ctx context.Context, doer *user_model.User, versionID int64) (int64, error) {
	if err := EnsureUserCanReadProductVersion(ctx, doer, versionID); err != nil {
		return 0, err
	}
	return db.GetEngine(ctx).Where("product_version_id = ?", versionID).Count(new(odm_model.ProductSchemeSnapshot))
}

type SchemeSnapshotSummary struct {
	*odm_model.ProductSchemeSnapshot
	Author string
}

func ListSchemeSnapshots(ctx context.Context, doer *user_model.User, versionID int64, limit, start int) ([]SchemeSnapshotSummary, error) {
	if err := EnsureUserCanReadProductVersion(ctx, doer, versionID); err != nil {
		return nil, err
	}
	var rows []*odm_model.ProductSchemeSnapshot
	err := db.GetEngine(ctx).Where("product_version_id = ?", versionID).
		Cols("id", "product_version_id", "operation", "description", "created_by", "created_at").
		Desc("id").Limit(limit, start).Find(&rows)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.CreatedBy)
	}
	users, err := user_model.GetUsersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	names := make(map[int64]string, len(users))
	for _, user := range users {
		names[user.ID] = user.DisplayName()
	}
	items := make([]SchemeSnapshotSummary, 0, len(rows))
	for _, row := range rows {
		name := names[row.CreatedBy]
		if name == "" {
			name = fmt.Sprintf("用户 #%d", row.CreatedBy)
		}
		items = append(items, SchemeSnapshotSummary{ProductSchemeSnapshot: row, Author: name})
	}
	return items, nil
}

type SchemeSnapshotView struct {
	*odm_model.ProductSchemeSnapshot
	Before, After *SchemeState
	Author        string
}

func GetSchemeSnapshot(ctx context.Context, doer *user_model.User, versionID, id int64) (*SchemeSnapshotView, error) {
	if err := EnsureUserCanReadProductVersion(ctx, doer, versionID); err != nil {
		return nil, err
	}
	row := new(odm_model.ProductSchemeSnapshot)
	has, err := db.GetEngine(ctx).ID(id).Where("product_version_id = ?", versionID).Get(row)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, ErrProductNotExist
	}
	view := &SchemeSnapshotView{ProductSchemeSnapshot: row, Author: fmt.Sprintf("用户 #%d", row.CreatedBy)}
	if author, err := user_model.GetUserByID(ctx, row.CreatedBy); err == nil {
		view.Author = author.DisplayName()
	}
	if err := json.Unmarshal([]byte(row.BeforeData), &view.Before); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(row.AfterData), &view.After); err != nil {
		return nil, err
	}
	return view, nil
}
