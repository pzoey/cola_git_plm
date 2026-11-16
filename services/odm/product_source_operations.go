package odm

import (
	"context"
	"fmt"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	repo_model "gitea.dev/models/repo"
	user_model "gitea.dev/models/user"
	git_module "gitea.dev/modules/git"
	"gitea.dev/modules/log"
	"gitea.dev/services/repository"
)

type ProductVersionFromReleaseInput struct {
	ProductID   int64
	ReleaseID   int64
	VersionCode string
	VersionName string
	Description string
}

type DeriveProductInput struct {
	SourceProductID int64
	SourceReleaseID int64

	ProductCode string
	ProductName string
	Description string

	VersionCode        string
	VersionName        string
	VersionDescription string
}

// CreateProductVersionFromRelease creates a new development version
// from an immutable published release.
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

	if input.VersionCode == "" {
		return nil, fmt.Errorf("版本编号不能为空")
	}

	source, err := GetProductReleaseSource(
		ctx,
		input.ProductID,
		input.ReleaseID,
	)
	if err != nil {
		return nil, err
	}

	if err := EnsureSourceHasNoActiveRelease(ctx, source.Version); err != nil {
		return nil, err
	}

	if err := EnsureReleaseVersionUnique(
		ctx,
		input.ProductID,
		input.VersionCode,
	); err != nil {
		return nil, err
	}

	branchName := "odm/" + input.VersionCode

	branch, err := CreateBranchFromRelease(
		ctx,
		doer,
		source,
		source.Repository,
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
		SourceReleaseID: source.Release.ID,
	}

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

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf(
			"保存升级版本失败，已创建研发分支 %s，请检查后恢复: %w",
			branchName,
			err,
		)
	}

	if syncErr := SyncProductTeamByVersionID(ctx, version.ID); syncErr != nil {
		log.Error("Sync product team after creating version %d: %v", version.ID, syncErr)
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
	if input.ProductName == "" {
		return nil, fmt.Errorf("产品名称不能为空")
	}
	if input.VersionCode == "" {
		return nil, fmt.Errorf("初始版本编号不能为空")
	}

	source, err := GetProductReleaseSource(
		ctx,
		input.SourceProductID,
		input.SourceReleaseID,
	)
	if err != nil {
		return nil, err
	}

	if err := EnsureSourceHasNoActiveRelease(ctx, source.Version); err != nil {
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

	org, err := GetSystemOrg(ctx)
	if err != nil {
		return nil, fmt.Errorf("派生工程仓库失败: %w", err)
	}

	// 在默认组织下完整复制仓库，保留全部 Git 历史和 Tag。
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
		},
	)
	if err != nil {
		return nil, fmt.Errorf("派生工程仓库失败: %w", err)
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

		// 复制产品级动态属性，保留原属性定义。
		copiedAttributes := make(
			[]*odm_model.AttributeValue,
			0,
			len(sourceAttributes),
		)

		for _, item := range sourceAttributes {
			copiedAttributes = append(
				copiedAttributes,
				&odm_model.AttributeValue{
					ProductID:   product.ID,
					AttributeID: item.AttributeID,
					ValueJSON:   item.ValueJSON,
				},
			)
		}

		if err := odm_model.CreateAttributeValues(
			txCtx,
			copiedAttributes,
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

		return nil
	})
	if err != nil {
		return nil, cleanup(fmt.Errorf("保存派生产品数据失败: %w", err))
	}

	if syncErr := SyncProductTeamByVersionID(ctx, version.ID); syncErr != nil {
		log.Error("Sync product team after deriving product %d: %v", product.ID, syncErr)
	}

	return product, nil
}
