package odm

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"gitea.dev/models/db"
	git_model "gitea.dev/models/git"
	odm_model "gitea.dev/models/odm"
	repo_model "gitea.dev/models/repo"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/globallock"
	"gitea.dev/modules/util"
	"gitea.dev/services/repository"
)

// ProductVersionDisplay represents a product version
// and its associated Git branch.
type ProductVersionDisplay struct {
	odm_model.ProductVersion

	BranchExists bool
	BranchURL    string
	CommitURL    string
	Branch       *git_model.Branch
}

// RelatedBranchDisplay represents a branch of a related product.
type RelatedBranchDisplay struct {
	ProductVersionID int64
	BranchName       string
	VersionCode      string
	VersionName      string
	VersionStatus    string
}

type RelatedProductDisplay struct {
	ProductID     int64
	ProductName   string
	ProductCode   string
	RelationLabel string
	ProductStatus string

	// 兼容原有模板展示
	BranchName  string
	VersionCode string

	// 当前产品关联的全部研发分支
	Branches []RelatedBranchDisplay
}

// ProductDetailData contains all data required by
// the ODM product workspace.
type ProductDetailData struct {
	Product         *odm_model.Product
	Repository      *repo_model.Repository
	CreatorName     string
	Versions        []ProductVersionDisplay
	RelatedProducts []RelatedProductDisplay
}

type ProductInput struct {
	ProductName string
	ProductCode string
	CategoryID  int64
	Description string

	VersionCode        string
	VersionName        string
	VersionDescription string

	ExtForm              url.Values
	ExtValues            map[string]any
	SchemaVersion        int
	ExtJSON              string
	VersionExtForm       url.Values
	VersionExtValues     map[string]any
	VersionSchemaVersion int
	VersionExtJSON       string
}

var productCodePattern = regexp.MustCompile(
	`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`,
)

// CreateProduct creates a product and its initial repository/version.
func CreateProduct(
	ctx context.Context,
	doer *user_model.User,
	input ProductInput,
) (*odm_model.Product, error) {
	return createProduct(ctx, doer, input, 0)
}

func CreateProductForLead(ctx context.Context, doer *user_model.User, input ProductInput, leadID int64) (*odm_model.Product, error) {
	if _, err := GetLeadForProductMatch(ctx, doer, leadID); err != nil {
		return nil, err
	}
	return createProduct(ctx, doer, input, leadID)
}

func createProduct(ctx context.Context, doer *user_model.User, input ProductInput, leadID int64) (*odm_model.Product, error) {
	input.ProductName = strings.TrimSpace(input.ProductName)
	input.ProductCode = strings.TrimSpace(input.ProductCode)
	input.Description = strings.TrimSpace(input.Description)
	input.VersionCode = strings.TrimSpace(input.VersionCode)
	input.VersionName = strings.TrimSpace(input.VersionName)
	input.VersionDescription = strings.TrimSpace(input.VersionDescription)

	// 1. 基础校验
	if doer == nil || doer.ID <= 0 {
		return nil, fmt.Errorf("CreateProduct: invalid creator")
	}

	if len([]rune(input.ProductName)) > 255 {
		return nil, fmt.Errorf("产品名称最多 255 个字符")
	}
	if input.ProductName == "" {
		return nil, fmt.Errorf("产品名称不能为空")
	}

	if !productCodePattern.MatchString(input.ProductCode) {
		return nil, fmt.Errorf("产品编号格式不正确，只允许字母、数字、点、下划线和连字符")
	}

	if input.CategoryID <= 0 {
		return nil, fmt.Errorf("请选择产品分类")
	}

	if len([]rune(input.VersionCode)) > 100 || len([]rune(input.VersionName)) > 255 {
		return nil, fmt.Errorf("版本编号最多 100 个字符，版本名称最多 255 个字符")
	}
	if input.VersionCode == "" {
		return nil, fmt.Errorf("初始版本编号不能为空")
	}

	releaseLock, err := globallock.Lock(ctx, "odm-product-code-"+strings.ToLower(input.ProductCode))
	if err != nil {
		return nil, err
	}
	defer releaseLock()

	// 2. 检查分类
	category, err := odm_model.GetCategoryByID(ctx, input.CategoryID)
	if err != nil {
		return nil, fmt.Errorf("CreateProduct: %w", err)
	}

	if category.Status != "enabled" {
		return nil, fmt.Errorf("当前产品分类不可用")
	}

	// 3. 检查产品编号是否重复
	exists, err := db.GetEngine(ctx).
		Where("LOWER(product_code) = LOWER(?)", input.ProductCode).
		Exist(new(odm_model.Product))
	if err != nil {
		return nil, fmt.Errorf("CreateProduct: check product code: %w", err)
	}

	if exists {
		return nil, fmt.Errorf("产品编号已经存在")
	}

	// 4. 校验并整理产品级与版本级扩展字段
	productExt, err := resolveCatalogExtension(ctx, odm_model.SchemaObjectProduct, input.CategoryID, catalogPostedExt{
		Form: input.ExtForm, Values: input.ExtValues,
		FrozenVersion: input.SchemaVersion, FrozenJSON: input.ExtJSON,
	}, catalogPreviousExt{}, "")
	if err != nil {
		return nil, fmt.Errorf("CreateProduct: %w", err)
	}
	versionExt, err := resolveCatalogExtension(ctx, odm_model.SchemaObjectProductVersion, input.CategoryID, catalogPostedExt{
		Form: input.VersionExtForm, Values: input.VersionExtValues,
		FrozenVersion: input.VersionSchemaVersion, FrozenJSON: input.VersionExtJSON,
	}, catalogPreviousExt{}, "")
	if err != nil {
		return nil, err
	}

	// 5. 创建 Gitea Repository，归属系统默认组织。
	// 产品编号直接作为仓库名称，统一转换为小写。
	repoName := strings.ToLower(input.ProductCode)

	org, err := GetSystemOrg(ctx)
	if err != nil {
		return nil, fmt.Errorf("创建产品工程仓库失败: %w", err)
	}

	repo, err := repository.CreateRepositoryDirectly(
		ctx,
		doer,
		org.AsUser(),
		repository.CreateRepoOptions{
			Name:        repoName,
			Description: input.Description,
			IsPrivate:   true,
			AutoInit:    true,
			Readme:      "Default",
		},
		true,
	)
	if err != nil {
		return nil, fmt.Errorf("创建产品工程仓库失败: %w", err)
	}
	if err := HardenProductRepositoryAccess(ctx, repo); err != nil {
		return nil, cleanupCreatedRepository(
			ctx,
			repo.ID,
			fmt.Errorf("收口产品仓库权限失败: %w", err),
		)
	}

	// 6. 读取 Gitea 自动创建的默认分支
	branch, err := git_model.GetBranchExisting(
		ctx,
		repo.ID,
		repo.DefaultBranch,
	)
	if err != nil {
		return nil, cleanupCreatedRepository(
			ctx,
			repo.ID,
			fmt.Errorf("读取初始研发分支失败: %w", err),
		)
	}

	// 7. ODM 数据库事务
	product := &odm_model.Product{
		RepoID:        repo.ID,
		ProductCode:   input.ProductCode,
		ProductName:   input.ProductName,
		CategoryID:    input.CategoryID,
		Description:   input.Description,
		ProductStatus: "development",
		CreatedBy:     doer.ID,
	}
	applyExtensionToProduct(product, productExt)

	var version *odm_model.ProductVersion
	err = db.WithTx(ctx, func(txCtx context.Context) error {
		// 创建产品
		if err := odm_model.CreateProduct(txCtx, product); err != nil {
			return err
		}

		// 创建初始产品版本
		version = &odm_model.ProductVersion{
			ProductID:     product.ID,
			BranchID:      branch.ID,
			BranchName:    repo.DefaultBranch,
			VersionCode:   input.VersionCode,
			VersionName:   input.VersionName,
			VersionStatus: "development",
			Description:   input.VersionDescription,
			CreatedBy:     doer.ID,
		}
		applyExtensionToVersion(version, input.CategoryID, versionExt)

		if err := odm_model.CreateProductVersion(
			txCtx,
			version,
		); err != nil {
			return err
		}

		// Engineering repositories still need a technical Gitea access mapping.
		if err := odm_model.CreateProductGitAccessMapping(txCtx, version.ID); err != nil {
			return err
		}

		if leadID > 0 {
			return bindLeadProductInTx(txCtx, doer, leadID, product.ID)
		}
		return nil
	})
	if err != nil {
		return nil, cleanupCreatedRepository(
			ctx,
			repo.ID,
			fmt.Errorf("保存 ODM 产品数据失败: %w", err),
		)
	}

	if syncErr := SyncProductTeamByVersionID(ctx, version.ID); syncErr != nil {
		return product, fmt.Errorf("产品 %s（ID=%d）已创建，但Git 工程权限同步失败，请联系管理员重试，勿重复创建: %w", product.ProductCode, product.ID, syncErr)
	}

	return product, nil
}

// cleanupCreatedRepository compensates for a failed ODM creation.
func cleanupCreatedRepository(
	ctx context.Context,
	repoID int64,
	cause error,
) error {
	cleanupErr := repository.DeleteRepositoryDirectly(
		context.WithoutCancel(ctx),
		repoID,
	)

	if cleanupErr != nil {
		return fmt.Errorf(
			"%w；同时清理工程仓库失败（Repository ID: %d）: %v",
			cause,
			repoID,
			cleanupErr,
		)
	}

	return cause
}

// GetProduct returns a product by ID if the user can read it.
func GetProduct(
	ctx context.Context,
	doer *user_model.User,
	id int64,
) (*odm_model.Product, error) {
	if err := EnsureUserCanReadProduct(ctx, doer, id); err != nil {
		return nil, err
	}
	product, err := odm_model.GetProductByID(ctx, id)
	if err != nil {
		return nil, ErrProductNotExist
	}
	return product, nil
}

// ListProducts returns filtered and paginated products inside the caller's data
// scope. The list page, the selectors of other pages and the API all use it, so
// a product configured as team or management never leaks through a picker.
func ListProducts(
	ctx context.Context,
	doer *user_model.User,
	keyword string,
	page int,
	pageSize int,
	sortOrder string,
) ([]*odm_model.Product, int64, error) {
	if doer == nil || doer.ID <= 0 {
		return []*odm_model.Product{}, 0, nil
	}
	scope, err := DataScopeCond(ctx, doer, "product")
	if err != nil {
		return nil, 0, err
	}
	return odm_model.ListProductsScoped(ctx, scope, keyword, page, pageSize, sortOrder)
}

// ListProductsWithSpec is ListProducts for the standalone product list with
// its column header filters and sort.
func ListProductsWithSpec(ctx context.Context, doer *user_model.User, keyword string, spec odm_model.ListSpec, page, pageSize int) ([]*odm_model.Product, int64, error) {
	if doer == nil || doer.ID <= 0 {
		return []*odm_model.Product{}, 0, nil
	}
	scope, err := DataScopeCond(ctx, doer, "product")
	if err != nil {
		return nil, 0, err
	}
	return odm_model.ListProductsWithSpec(ctx, scope, keyword, spec, page, pageSize, "")
}

// ListReadableProductVersions lists the versions of one product inside the
// caller's data scope, so a version picker never shows a version the user may
// not read.
func ListReadableProductVersions(ctx context.Context, doer *user_model.User, productID int64) ([]*odm_model.ProductVersion, error) {
	scope, err := DataScopeCond(ctx, doer, "product_version")
	if err != nil {
		return nil, err
	}
	return odm_model.ListProductVersionsScoped(ctx, scope, productID)
}

// ListReadableProductVersionsByProductIDs is the multi-product variant used by
// cross-product selectors.
func ListReadableProductVersionsByProductIDs(ctx context.Context, doer *user_model.User, productIDs []int64) ([]*odm_model.ProductVersion, error) {
	scope, err := DataScopeCond(ctx, doer, "product_version")
	if err != nil {
		return nil, err
	}
	return odm_model.ListProductVersionsByProductIDsScoped(ctx, scope, productIDs)
}

// getRelatedProductDisplays loads source and derived products
// and all their product branches in batch.
func getRelatedProductDisplays(
	ctx context.Context,
	doer *user_model.User,
	product *odm_model.Product,
) ([]RelatedProductDisplay, error) {
	products := make([]*odm_model.Product, 0)

	// 1. 查询来源产品，无权读取时直接省略，不暴露任何信息。
	if product.SourceProductID > 0 {
		canRead, err := CanReadProductData(ctx, doer, product.SourceProductID)
		if err != nil {
			return nil, fmt.Errorf("load source product: %w", err)
		}
		if canRead {
			source, err := odm_model.GetProductByID(
				ctx,
				product.SourceProductID,
			)
			if err != nil {
				return nil, fmt.Errorf(
					"load source product: %w",
					err,
				)
			}
			products = append(products, source)
		}
	}

	// 2. 查询派生产品，只返回当前用户有权读取的产品。
	derived, err := odm_model.ListDerivedProducts(
		ctx,
		product.ID,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"load derived products: %w",
			err,
		)
	}

	for _, item := range derived {
		canRead, err := CanReadProductData(ctx, doer, item.ID)
		if err != nil {
			return nil, fmt.Errorf("filter derived products: %w", err)
		}
		if canRead {
			products = append(products, item)
		}
	}

	if len(products) == 0 {
		return []RelatedProductDisplay{}, nil
	}

	// 3. 收集产品 ID
	productIDs := make([]int64, 0, len(products))

	for _, item := range products {
		productIDs = append(productIDs, item.ID)
	}

	// 4. 批量查询所有关联产品的 Branch
	versions, err := odm_model.ListProductVersionsByProductIDs(
		ctx,
		productIDs,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"load related product versions: %w",
			err,
		)
	}

	branchesByProduct := make(
		map[int64][]RelatedBranchDisplay,
		len(products),
	)

	for _, version := range versions {
		canReadVersion, err := CanReadProductVersionData(ctx, doer, version.ID)
		if err != nil {
			return nil, fmt.Errorf("filter related product versions: %w", err)
		}
		if !canReadVersion {
			continue
		}

		branchesByProduct[version.ProductID] = append(
			branchesByProduct[version.ProductID],
			RelatedBranchDisplay{
				ProductVersionID: version.ID,
				BranchName:       version.BranchName,
				VersionCode:      version.VersionCode,
				VersionName:      version.VersionName,
				VersionStatus:    version.VersionStatus,
			},
		)
	}

	// 5. 组装展示数据
	result := make(
		[]RelatedProductDisplay,
		0,
		len(products),
	)

	for _, item := range products {
		relationLabel := "派生产品"

		if item.ID == product.SourceProductID {
			relationLabel = "来源产品"
		}

		branches := branchesByProduct[item.ID]

		display := RelatedProductDisplay{
			ProductID:     item.ID,
			ProductName:   item.ProductName,
			ProductCode:   item.ProductCode,
			RelationLabel: relationLabel,
			ProductStatus: item.ProductStatus,
			Branches:      branches,
		}

		// 兼容旧模板：默认展示最新 Branch。
		if len(branches) > 0 {
			display.BranchName = branches[0].BranchName
			display.VersionCode = branches[0].VersionCode
		}

		result = append(result, display)
	}

	return result, nil
}

// GetProductDetail is used by engineering entry points and requires a repository.
func GetProductDetail(ctx context.Context, doer *user_model.User, productID int64) (*ProductDetailData, error) {
	return getProductDetail(ctx, doer, productID, true)
}

// GetProductBusinessDetail does not require Git to be initialized. It is used
// for product and scheme business fields, not engineering file operations.
func GetProductBusinessDetail(ctx context.Context, doer *user_model.User, productID int64) (*ProductDetailData, error) {
	return getProductDetail(ctx, doer, productID, false)
}

func getProductDetail(ctx context.Context, doer *user_model.User, productID int64, requireRepository bool) (*ProductDetailData, error) {
	if err := EnsureUserCanReadProduct(ctx, doer, productID); err != nil {
		return nil, err
	}

	// 1. 产品基本信息
	product, err := odm_model.GetProductByID(ctx, productID)
	if err != nil {
		return nil, ErrProductNotExist
	}

	// 2. 产品分类
	category, err := odm_model.GetCategoryByID(
		ctx,
		product.CategoryID,
	)
	if err != nil {
		return nil, fmt.Errorf("GetProductDetail: %w", err)
	}

	product.CategoryName = category.Name

	var repo *repo_model.Repository
	if product.HasRepository() {
		repo, err = repo_model.GetRepositoryByID(ctx, product.RepoID)
		if err != nil {
			return nil, fmt.Errorf("GetProductDetail: %w", err)
		}
		if err := repo.LoadOwner(ctx); err != nil {
			return nil, fmt.Errorf("GetProductDetail: load repository owner: %w", err)
		}
		product.RepoName = repo.FullName()
		product.RepoLink = repo.Link()
	} else if requireRepository {
		return nil, ErrProductNotExist
	}

	// 4. 产品创建人
	creator, err := user_model.GetUserByID(
		ctx,
		product.CreatedBy,
	)
	if err != nil {
		return nil, fmt.Errorf("GetProductDetail: load creator: %w", err)
	}

	// 5. 产品版本（按调用者的数据可见范围过滤）
	versions, err := ListReadableProductVersions(ctx, doer, product.ID)
	if err != nil {
		return nil, fmt.Errorf("GetProductDetail: %w", err)
	}

	versionDisplays := make(
		[]ProductVersionDisplay,
		0,
		len(versions),
	)

	for _, version := range versions {
		// Each scheme still applies its configured visibility on top of its
		// parent product's opportunity-team boundary.
		canReadVersion, err := CanReadProductVersionData(ctx, doer, version.ID)
		if err != nil {
			return nil, fmt.Errorf("GetProductDetail: check product version access: %w", err)
		}
		if !canReadVersion {
			continue
		}

		display := ProductVersionDisplay{
			ProductVersion: *version,
		}
		if repo == nil || !version.HasBranch() {
			versionDisplays = append(versionDisplays, display)
			continue
		}

		branch, err := git_model.GetBranchExisting(
			ctx,
			repo.ID,
			version.BranchName,
		)
		if err != nil {
			if git_model.IsErrBranchNotExist(err) {
				versionDisplays = append(
					versionDisplays,
					display,
				)
				continue
			}

			return nil, fmt.Errorf(
				"GetProductDetail: load branch %s: %w",
				version.BranchName,
				err,
			)
		}

		// 校验 Branch ID，防止错误关联。
		if branch.ID != version.BranchID {
			return nil, fmt.Errorf(
				"GetProductDetail: branch ID mismatch for version %d",
				version.ID,
			)
		}

		display.BranchExists = true
		display.Branch = branch

		display.BranchURL = fmt.Sprintf(
			"%s/src/branch/%s",
			repo.Link(),
			util.PathEscapeSegments(branch.Name),
		)

		if branch.CommitID != "" {
			display.CommitURL = repo.CommitLink(
				branch.CommitID,
			)
		}

		versionDisplays = append(
			versionDisplays,
			display,
		)
	}

	// 7. 来源产品及派生产品
	relatedProducts, err := getRelatedProductDisplays(
		ctx,
		doer,
		product,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"GetProductDetail: load related products: %w",
			err,
		)
	}

	return &ProductDetailData{
		Product:         product,
		Repository:      repo,
		CreatorName:     creator.Name,
		Versions:        versionDisplays,
		RelatedProducts: relatedProducts,
	}, nil
}

// UpdateProductMainInfo updates a product's name, category, description and status.
func UpdateProductMainInfo(ctx context.Context, doer *user_model.User, productID int64, name string, categoryID int64, description, status string) error {
	return UpdateProductMainInfoWithExt(ctx, doer, productID, name, categoryID, description, status, nil)
}

// UpdateProductMainInfoWithExt also saves the product-master extension fields
// posted with the form.
func UpdateProductMainInfoWithExt(ctx context.Context, doer *user_model.User, productID int64, name string, categoryID int64, description, status string, extForm url.Values) error {
	if doer == nil {
		return fmt.Errorf("未登录")
	}
	if err := EnsureUserCanWriteProduct(ctx, doer, productID); err != nil {
		return err
	}
	product, err := odm_model.GetProductByID(ctx, productID)
	if err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	description = strings.TrimSpace(description)
	status = strings.TrimSpace(status)
	if name == "" {
		return fmt.Errorf("产品名称不能为空")
	}
	if categoryID <= 0 {
		return fmt.Errorf("请选择产品分类")
	}
	if status == "" {
		status = product.ProductStatus
	}
	switch status {
	case "development", "published", "discontinued":
	default:
		return fmt.Errorf("产品状态不正确")
	}
	category, err := odm_model.GetCategoryByID(ctx, categoryID)
	if err != nil {
		return fmt.Errorf("产品分类不存在")
	}
	if category.Status != "enabled" && category.ID != product.CategoryID {
		return fmt.Errorf("当前产品分类不可用")
	}
	extension, err := resolveCatalogExtension(ctx, odm_model.SchemaObjectProduct, categoryID, catalogPostedExt{
		Form: extForm,
	}, catalogPreviousExt{
		Exists: true, CategoryID: product.CategoryID, SchemaVersion: product.SchemaVersion, ExtJSON: product.ExtJSON,
	}, product.ExtJSON)
	if err != nil {
		return err
	}
	product.ProductName = name
	product.CategoryID = categoryID
	product.Description = description
	product.ProductStatus = status
	applyExtensionToProduct(product, extension)
	return odm_model.UpdateProduct(ctx, product)
}
