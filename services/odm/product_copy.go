// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

type ProductCopyOptions struct {
	ProductFields bool
	SchemeFields  bool
	BOM           bool
	Estimates     bool
}

func (o ProductCopyOptions) Validate() error {
	if o.Estimates && !o.BOM {
		return fmt.Errorf("要复制预估单价，请同时勾选物料清单")
	}
	if !o.ProductFields && !o.SchemeFields && !o.BOM {
		return fmt.Errorf("请至少选择一项复制内容")
	}
	return nil
}

type ProductCopySelection struct {
	ProductID  int64
	SchemeID   int64
	SnapshotID int64
	ReleaseID  int64
}

type ProductCopySource struct {
	Product    *odm_model.Product
	Scheme     *odm_model.ProductVersion
	Snapshot   *SchemeSnapshotView
	Release    *odm_model.ProductRelease
	SchemeName string
	SchemeNote string
	SchemeExt  string
	BOM        []*odm_model.BOM
}

func GetProductCopySource(ctx context.Context, doer *user_model.User, selection ProductCopySelection, includeBOM bool) (*ProductCopySource, error) {
	if selection.ProductID <= 0 || selection.SchemeID <= 0 || selection.SnapshotID < 0 ||
		selection.ReleaseID < 0 || (selection.SnapshotID > 0 && selection.ReleaseID > 0) {
		return nil, ErrProductNotExist
	}
	product, err := GetProduct(ctx, doer, selection.ProductID)
	if err != nil {
		return nil, err
	}
	if err := EnsureUserCanReadProductVersion(ctx, doer, selection.SchemeID); err != nil {
		return nil, err
	}
	scheme, err := odm_model.GetProductVersionByID(ctx, selection.SchemeID)
	if err != nil {
		return nil, err
	}
	if scheme.ProductID != product.ID {
		return nil, ErrProductNotExist
	}
	source := &ProductCopySource{
		Product: product, Scheme: scheme,
		SchemeName: scheme.VersionName, SchemeNote: scheme.Description, SchemeExt: scheme.ExtJSON,
	}

	switch {
	case selection.SnapshotID > 0:
		snapshot, err := GetSchemeSnapshot(ctx, doer, scheme.ID, selection.SnapshotID)
		if err != nil {
			return nil, err
		}
		state := snapshot.After
		if state == nil || state.ProductID != product.ID || state.ProductVersionID != scheme.ID {
			return nil, ErrProductNotExist
		}
		source.Snapshot = snapshot
		source.SchemeName, source.SchemeNote, source.SchemeExt = state.VersionName, state.Description, state.ExtJSON
		if includeBOM {
			for _, line := range state.BOM {
				source.BOM = append(source.BOM, &odm_model.BOM{
					MaterialID: line.MaterialID, Quantity: line.Quantity, Unit: line.Unit,
					Remark: line.Remark, EstimatedUnitPrice: line.EstimatedUnitPrice,
				})
			}
		}
	case selection.ReleaseID > 0:
		if err := EnsureCanReadData(ctx, doer, "product_release", selection.ReleaseID); err != nil {
			return nil, ErrProductNotExist
		}
		release, err := GetProductReleaseByID(ctx, selection.ReleaseID)
		if err != nil {
			return nil, err
		}
		if release == nil || !product.HasRepository() || release.ProductVersionID != scheme.ID || release.ReleaseStatus != odm_model.ProductReleaseReleased || release.RepoID != product.RepoID {
			return nil, ErrProductNotExist
		}
		source.Release = release
		// Formal versions freeze extension fields and the BOM, not the
		// scheme name/notes. Those common fields still come from the scheme.
		source.SchemeExt = release.ExtJSON
		if includeBOM {
			if err := json.Unmarshal([]byte(release.BOMSnapshot), &source.BOM); err != nil {
				return nil, fmt.Errorf("无法读取该正式版本的物料清单: %w", err)
			}
		}
	default:
		if includeBOM {
			source.BOM, err = odm_model.ListBOM(ctx, scheme.ID)
			if err != nil {
				return nil, err
			}
		}
	}
	return source, nil
}

type productCopySeed struct {
	Selection ProductCopySelection
	Options   ProductCopyOptions
	Source    *ProductCopySource
}

// CopyProduct creates a new planning product from selected business data.
// Permission to read the source does not grant any write on the source.
func CopyProduct(ctx context.Context, doer *user_model.User, input ProductInput, selection ProductCopySelection, options ProductCopyOptions) (*odm_model.Product, error) {
	allowed, err := UserHasPerm(ctx, doer, "odm:product:add")
	if err != nil {
		return nil, err
	}
	if !allowed || doer == nil || !doer.IsActive || doer.ProhibitLogin {
		return nil, ErrProductNotExist
	}
	if err := options.Validate(); err != nil {
		return nil, err
	}
	source, err := GetProductCopySource(ctx, doer, selection, options.BOM)
	if err != nil {
		return nil, err
	}
	return createProduct(ctx, doer, input, 0, &productCopySeed{Selection: selection, Options: options, Source: source})
}

func (seed *productCopySeed) copyBOM(ctx context.Context, versionID int64) error {
	if !seed.Options.BOM || len(seed.Source.BOM) == 0 {
		return nil
	}
	bom := make([]*odm_model.BOM, 0, len(seed.Source.BOM))
	materialIDs := make([]int64, 0, len(seed.Source.BOM))
	for _, old := range seed.Source.BOM {
		if old == nil || old.MaterialID <= 0 {
			return fmt.Errorf("来源物料清单包含无效物料")
		}
		newLine := *old
		if !seed.Options.Estimates {
			newLine.EstimatedUnitPrice = ""
		}
		bom = append(bom, &newLine)
		materialIDs = append(materialIDs, old.MaterialID)
	}
	// Share the material deletion lock used by BOM editing. History can
	// reference a material removed later; don't create a dangling BOM row.
	slices.Sort(materialIDs)
	for _, id := range slices.Compact(materialIDs) {
		if err := lockInquiryMaterial(ctx, id); err != nil {
			return err
		}
		if _, err := odm_model.GetMaterialByID(ctx, id); err != nil {
			return fmt.Errorf("来源物料 #%d 已不可用，可取消复制物料清单后继续: %w", id, err)
		}
	}
	return CopyReleasedBOM(ctx, bom, versionID)
}
