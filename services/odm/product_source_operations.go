package odm

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	repo_model "gitea.dev/models/repo"
	user_model "gitea.dev/models/user"
	git_module "gitea.dev/modules/git"
	"gitea.dev/modules/globallock"
	"gitea.dev/services/repository"
)

type ProductVersionFromReleaseInput struct {
	ProductID       int64
	SourceType      string
	ReleaseID       int64
	CommitSHA       string
	VersionCode     string
	VersionName     string
	Description     string
	SourceVersionID int64
	Attributes      map[int64]string
	ExtForm         url.Values
	ExtValues       map[string]any
	SchemaVersion   int
	ExtJSON         string
}

type DeriveProductInput struct {
	SourceProductID      int64
	SourceReleaseID      int64
	SourceVersionID      int64
	Attributes           map[int64]string
	VersionAttributes    map[int64]string
	ExtForm              url.Values
	ExtValues            map[string]any
	SchemaVersion        int
	ExtJSON              string
	VersionExtForm       url.Values
	VersionExtValues     map[string]any
	VersionSchemaVersion int
	VersionExtJSON       string

	ProductCode string
	ProductName string
	Description string

	VersionCode        string
	VersionName        string
	VersionDescription string
}

// CreateProductVersionFromRelease creates a new development version
// from a published release, a readable configuration branch, or a
// verified commit SHA in the same product repository.
func CreateProductVersionFromRelease(
	ctx context.Context,
	doer *user_model.User,
	input ProductVersionFromReleaseInput,
) (*odm_model.ProductVersion, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, fmt.Errorf("创建人无效")
	}

	input.VersionCode = strings.TrimSpace(input.VersionCode)
	input.VersionName = strings.TrimSpace(input.VersionName)
	input.Description = strings.TrimSpace(input.Description)

	if len([]rune(input.VersionCode)) > 100 || len([]rune(input.VersionName)) > 255 {
		return nil, fmt.Errorf("版本编号最多 100 个字符，版本名称最多 255 个字符")
	}
	if input.VersionCode == "" {
		return nil, fmt.Errorf("版本编号不能为空")
	}

	if err := EnsureUserInProductTeam(ctx, doer, input.ProductID); err != nil {
		return nil, err
	}
	releaseLock, err := globallock.Lock(ctx, fmt.Sprintf("odm-product-upgrade-%d", input.ProductID))
	if err != nil {
		return nil, err
	}
	defer releaseLock()
	source, err := ResolveProductConfigSource(
		ctx,
		doer,
		input.ProductID,
		input.SourceType,
		input.ReleaseID,
		input.SourceVersionID,
		input.CommitSHA,
	)
	if err != nil {
		return nil, err
	}

	if err := EnsureReleaseVersionUnique(
		ctx,
		input.ProductID,
		input.VersionCode,
	); err != nil {
		return nil, err
	}

	savedAttributes, err := ListVersionAttributeValues(ctx, source.Version.ID)
	if err != nil {
		return nil, err
	}
	inheritedJSON := ""
	inheritedAttrs := savedAttributes
	if source.Version.SchemaVersion > 0 {
		inheritedJSON = source.Version.ExtJSON
		inheritedAttrs = nil
	}
	versionExt, err := resolveCatalogExtension(ctx, odm_model.SchemaObjectProductVersion, source.Product.CategoryID, catalogPostedExt{
		Form: input.ExtForm, Values: input.ExtValues, Attributes: input.Attributes,
		FrozenVersion: input.SchemaVersion, FrozenJSON: input.ExtJSON,
	}, catalogPreviousExt{}, inheritedJSON, inheritedAttrs, "version")
	if err != nil {
		return nil, err
	}

	branchName := "odm/" + input.VersionCode

	branch, err := createProductBranchFromCommit(
		ctx,
		doer,
		source.Repository,
		source.CommitSHA,
		branchName,
	)
	if err != nil {
		return nil, err
	}

	version := &odm_model.ProductVersion{
		ProductID:       source.Product.ID,
		BranchID:        branch.ID,
		BranchName:      branchName,
		VersionCode:     input.VersionCode,
		VersionName:     input.VersionName,
		VersionStatus:   "development",
		Description:     input.Description,
		CreatedBy:       doer.ID,
		SourceReleaseID: source.SourceReleaseID,
		SourceVersionID: source.SourceVersionID,
		SourceCommitSHA: source.CommitSHA,
	}
	applyExtensionToVersion(version, source.Product.CategoryID, versionExt)

	err = db.WithTx(ctx, func(txCtx context.Context) error {
		if err := odm_model.CreateProductVersion(
			txCtx,
			version,
		); err != nil {
			return err
		}

		// 新研发分支建立独立团队。
		if err := odm_model.CreateProductTeam(
			txCtx,
			version.ID,
			doer.ID,
		); err != nil {
			return err
		}

		if err := CopyReleasedBOM(
			txCtx,
			source.BOM,
			version.ID,
		); err != nil {
			return err
		}

		return createAttributeValuesIfLegacy(txCtx, versionExt, func(value *odm_model.AttributeValue) {
			value.ProductVersionID = version.ID
		})
	})
	if err != nil {
		return nil, cleanupCreatedProductBranch(ctx, doer, source.Repository, branchName, err)
	}

	if syncErr := SyncProductTeamByVersionID(ctx, version.ID); syncErr != nil {
		return version, fmt.Errorf("研发版本 %s（ID=%d）已创建，但团队权限同步失败，请联系管理员修复团队权限同步，勿重复创建: %w", version.VersionCode, version.ID, syncErr)
	}

	return version, nil
}

// DeriveProductFromRelease creates an independent product repository
// based on a published release.
func DeriveProductFromRelease(
	ctx context.Context,
	doer *user_model.User,
	input DeriveProductInput,
) (*odm_model.Product, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, fmt.Errorf("创建人无效")
	}

	input.ProductCode = strings.TrimSpace(input.ProductCode)
	input.ProductName = strings.TrimSpace(input.ProductName)
	input.Description = strings.TrimSpace(input.Description)
	input.VersionCode = strings.TrimSpace(input.VersionCode)
	input.VersionName = strings.TrimSpace(input.VersionName)
	input.VersionDescription = strings.TrimSpace(input.VersionDescription)

	if input.ProductCode == "" || !productCodePattern.MatchString(input.ProductCode) {
		return nil, fmt.Errorf("产品编号格式不正确")
	}
	if len([]rune(input.ProductName)) > 255 {
		return nil, fmt.Errorf("产品名称最多 255 个字符")
	}
	if input.ProductName == "" {
		return nil, fmt.Errorf("产品名称不能为空")
	}
	if input.VersionCode == "" {
		return nil, fmt.Errorf("初始版本编号不能为空")
	}

	if err := EnsureUserCanReadProduct(ctx, doer, input.SourceProductID); err != nil {
		return nil, err
	}
	releaseLock, err := globallock.Lock(ctx, "odm-product-code-"+strings.ToLower(input.ProductCode))
	if err != nil {
		return nil, err
	}
	defer releaseLock()
	source, err := GetProductReleaseSource(ctx, input.SourceProductID, input.SourceReleaseID)
	if err != nil {
		return nil, err
	}

	if err := ensureWizardSourcePermission(ctx, doer, source, input.SourceVersionID); err != nil {
		return nil, err
	}

	exists, err := db.GetEngine(ctx).
		Where(
			"LOWER(product_code) = LOWER(?)",
			input.ProductCode,
		).
		Exist(new(odm_model.Product))
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, fmt.Errorf("产品编号已经存在")
	}

	repoName := strings.ToLower(input.ProductCode)

	// 读取来源产品级属性。
	sourceAttributes, err := odm_model.ListProductAttributeValues(
		ctx,
		source.Product.ID,
	)
	if err != nil {
		return nil, fmt.Errorf("读取来源产品属性失败: %w", err)
	}
	savedVersionAttributes, err := ListVersionAttributeValues(ctx, source.Version.ID)
	if err != nil {
		return nil, err
	}
	productInheritedJSON, productInheritedAttrs := "", sourceAttributes
	if source.Product.SchemaVersion > 0 {
		productInheritedJSON, productInheritedAttrs = source.Product.ExtJSON, nil
	}
	versionInheritedJSON, versionInheritedAttrs := "", savedVersionAttributes
	if source.Version.SchemaVersion > 0 {
		versionInheritedJSON, versionInheritedAttrs = source.Version.ExtJSON, nil
	}
	productExt, err := resolveCatalogExtension(ctx, odm_model.SchemaObjectProduct, source.Product.CategoryID, catalogPostedExt{
		Form: input.ExtForm, Values: input.ExtValues, Attributes: input.Attributes,
		FrozenVersion: input.SchemaVersion, FrozenJSON: input.ExtJSON,
	}, catalogPreviousExt{}, productInheritedJSON, productInheritedAttrs, "product")
	if err != nil {
		return nil, err
	}
	versionExt, err := resolveCatalogExtension(ctx, odm_model.SchemaObjectProductVersion, source.Product.CategoryID, catalogPostedExt{
		Form: input.VersionExtForm, Values: input.VersionExtValues, Attributes: input.VersionAttributes,
		FrozenVersion: input.VersionSchemaVersion, FrozenJSON: input.VersionExtJSON,
	}, catalogPreviousExt{}, versionInheritedJSON, versionInheritedAttrs, "version")
	if err != nil {
		return nil, err
	}

	org, err := GetSystemOrg(ctx)
	if err != nil {
		return nil, fmt.Errorf("派生工程仓库失败: %w", err)
	}

	// 只复制所选发布基线及其祖先历史，不带入后续未发布分支。
	// 不登记为 Gitea Fork，避免同一组织下只能从同一来源派生一次。
	forkRepo, err := repository.ForkRepository(
		ctx,
		doer,
		org.AsUser(),
		repository.ForkRepoOptions{
			BaseRepo:        source.Repository,
			Name:            repoName,
			Description:     input.Description,
			IndependentCopy: true,
			SingleTag:       source.Release.GitTag,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("派生工程仓库失败: %w", err)
	}

	if err := HardenProductRepositoryAccess(ctx, forkRepo); err != nil {
		if cleanupErr := repository.DeleteRepositoryDirectly(
			context.WithoutCancel(ctx),
			forkRepo.ID,
		); cleanupErr != nil {
			return nil, fmt.Errorf(
				"收口派生产品仓库权限失败: %w；清理派生仓库失败，Repository ID=%d：%v",
				err,
				forkRepo.ID,
				cleanupErr,
			)
		}
		return nil, fmt.Errorf("收口派生产品仓库权限失败: %w", err)
	}

	cleanup := func(cause error) error {
		if cleanupErr := repository.DeleteRepositoryDirectly(
			context.WithoutCancel(ctx),
			forkRepo.ID,
		); cleanupErr != nil {
			return fmt.Errorf(
				"%w；清理派生仓库失败，Repository ID=%d：%v",
				cause,
				forkRepo.ID,
				cleanupErr,
			)
		}
		return cause
	}

	// 在派生仓库中，从指定发布 Commit 创建独立研发分支。
	branchName := "odm/" + input.VersionCode

	branch, err := CreateBranchFromRelease(
		ctx,
		doer,
		source,
		forkRepo,
		branchName,
	)
	if err != nil {
		return nil, cleanup(err)
	}

	// 将派生版本设置为仓库默认分支。
	if err := git_module.SetDefaultBranch(
		ctx,
		forkRepo,
		branchName,
	); err != nil {
		return nil, cleanup(fmt.Errorf("设置派生仓库默认分支失败: %w", err))
	}

	forkRepo.DefaultBranch = branchName

	if err := repo_model.UpdateRepositoryColsWithAutoTime(
		ctx,
		forkRepo,
		"default_branch",
	); err != nil {
		return nil, cleanup(fmt.Errorf("保存派生仓库默认分支失败: %w", err))
	}

	product := &odm_model.Product{
		RepoID:          forkRepo.ID,
		ProductCode:     input.ProductCode,
		ProductName:     input.ProductName,
		CategoryID:      source.Product.CategoryID,
		Description:     input.Description,
		ProductStatus:   "development",
		CreatedBy:       doer.ID,
		SourceProductID: source.Product.ID,
		SourceReleaseID: source.Release.ID,
		SourceCommitSHA: source.Release.CommitSHA,
		SourceGitTag:    source.Release.GitTag,
	}
	applyExtensionToProduct(product, productExt)

	version := &odm_model.ProductVersion{
		ProductID:       0,
		BranchID:        branch.ID,
		BranchName:      branchName,
		VersionCode:     input.VersionCode,
		VersionName:     input.VersionName,
		VersionStatus:   "development",
		Description:     input.VersionDescription,
		CreatedBy:       doer.ID,
		SourceReleaseID: source.Release.ID,
	}
	applyExtensionToVersion(version, source.Product.CategoryID, versionExt)

	err = db.WithTx(ctx, func(txCtx context.Context) error {
		if err := odm_model.CreateProduct(txCtx, product); err != nil {
			return err
		}

		version.ProductID = product.ID

		if err := odm_model.CreateProductVersion(
			txCtx,
			version,
		); err != nil {
			return err
		}

		// 新研发分支建立独立团队。
		if err := odm_model.CreateProductTeam(
			txCtx,
			version.ID,
			doer.ID,
		); err != nil {
			return err
		}

		if err := createAttributeValuesIfLegacy(txCtx, productExt, func(value *odm_model.AttributeValue) {
			value.ProductID = product.ID
		}); err != nil {
			return err
		}
		if err := createAttributeValuesIfLegacy(txCtx, versionExt, func(value *odm_model.AttributeValue) {
			value.ProductVersionID = version.ID
		}); err != nil {
			return err
		}

		if err := CopyReleasedBOM(
			txCtx,
			source.BOM,
			version.ID,
		); err != nil {
			return err
		}

		return nil
	})
	if err != nil {
		return nil, cleanup(fmt.Errorf("保存派生产品数据失败: %w", err))
	}

	if syncErr := SyncProductTeamByVersionID(ctx, version.ID); syncErr != nil {
		return product, fmt.Errorf("派生产品 %s（ID=%d）已创建，但团队权限同步失败，请联系管理员修复团队权限同步，勿重复创建: %w", product.ProductCode, product.ID, syncErr)
	}

	return product, nil
}
