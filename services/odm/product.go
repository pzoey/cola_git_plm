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
	"gitea.dev/modules/setting"
	"gitea.dev/modules/util"

	"xorm.io/builder"
)

// ProductVersionDisplay represents a product version
// and its associated Git branch.
type ProductVersionDisplay struct {
	odm_model.ProductVersion

	StatusLabel  string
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

// CreateProduct saves a product and its first scheme before engineering begins.
func CreateProduct(
	ctx context.Context,
	doer *user_model.User,
	input ProductInput,
) (*odm_model.Product, error) {
	return createProduct(ctx, doer, input, 0, nil)
}

func CreateProductForLead(ctx context.Context, doer *user_model.User, input ProductInput, leadID int64) (*odm_model.Product, error) {
	if _, err := GetLeadForProductMatch(ctx, doer, leadID); err != nil {
		return nil, err
	}
	return createProduct(ctx, doer, input, leadID, nil)
}

func createProduct(ctx context.Context, doer *user_model.User, input ProductInput, leadID int64, seed *productCopySeed) (*odm_model.Product, error) {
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

	// Keep the previously enforced naming rules so the code can later be
	// used as the repository name, without creating or looking up a repository.
	if err := repo_model.IsUsableRepoName(strings.ToLower(input.ProductCode)); err != nil {
		return nil, fmt.Errorf("这个产品编号不可用，请换一个")
	}
	if input.CategoryID <= 0 {
		return nil, fmt.Errorf("请选择产品分类")
	}
	if setting.Database.Type.IsMSSQL() {
		return nil, fmt.Errorf("当前数据库不支持新建规划中的产品，请联系管理员")
	}

	if len([]rune(input.VersionCode)) > 100 || len([]rune(input.VersionName)) > 255 {
		return nil, fmt.Errorf("方案编号最多 100 个字符，方案名称最多 255 个字符")
	}
	if input.VersionCode == "" {
		return nil, fmt.Errorf("初始方案编号不能为空")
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

	// 4. Validate extension data. In a copy form, the submitted fields are authoritative,
	// including fields the user cleared. Only a copy without a form inherits here.
	productInherited, schemeInherited := "", ""
	if seed != nil {
		if seed.Options.ProductFields && input.ExtForm == nil {
			productInherited = seed.Source.Product.ExtJSON
		}
		if seed.Options.SchemeFields && input.VersionExtForm == nil {
			schemeInherited = seed.Source.SchemeExt
		}
	}
	productExt, err := resolveCatalogExtension(ctx, odm_model.SchemaObjectProduct, input.CategoryID, catalogPostedExt{
		Form: input.ExtForm, Values: input.ExtValues,
		FrozenVersion: input.SchemaVersion, FrozenJSON: input.ExtJSON,
	}, catalogPreviousExt{}, productInherited)
	if err != nil {
		return nil, fmt.Errorf("CreateProduct: %w", err)
	}
	versionExt, err := resolveCatalogExtension(ctx, odm_model.SchemaObjectProductVersion, input.CategoryID, catalogPostedExt{
		Form: input.VersionExtForm, Values: input.VersionExtValues,
		FrozenVersion: input.VersionSchemaVersion, FrozenJSON: input.VersionExtJSON,
	}, catalogPreviousExt{}, schemeInherited)
	if err != nil {
		return nil, err
	}

	// No engineering resources are provisioned here. The model persists an
	// unbound RepoID as SQL NULL; the scheme has a zero branch ID and empty name.
	product := &odm_model.Product{
		ProductCode:   input.ProductCode,
		ProductName:   input.ProductName,
		CategoryID:    input.CategoryID,
		Description:   input.Description,
		ProductStatus: odm_model.ProductStatusPlanning,
		CreatedBy:     doer.ID,
	}
	if seed != nil {
		product.SourceProductID = seed.Selection.ProductID
		product.SourceSchemeID = seed.Selection.SchemeID
		product.SourceSchemeSnapshotID = seed.Selection.SnapshotID
		if release := seed.Source.Release; release != nil {
			product.SourceReleaseID, product.SourceCommitSHA, product.SourceGitTag = release.ID, release.CommitSHA, release.GitTag
		}
	}
	applyExtensionToProduct(product, productExt)

	if err := db.WithTx(ctx, func(txCtx context.Context) error {
		if err := odm_model.CreateProduct(txCtx, product); err != nil {
			return err
		}
		scheme := &odm_model.ProductVersion{
			ProductID:     product.ID,
			VersionCode:   input.VersionCode,
			VersionName:   input.VersionName,
			VersionStatus: odm_model.ProductVersionStatusDraft,
			Description:   input.VersionDescription,
			CreatedBy:     doer.ID,
		}
		applyExtensionToVersion(scheme, input.CategoryID, versionExt)
		if err := odm_model.CreateProductVersion(txCtx, scheme); err != nil {
			return err
		}
		reason := "创建初始草稿方案"
		if seed != nil {
			if err := seed.copyBOM(txCtx, scheme.ID); err != nil {
				return err
			}
			reason = "从已有方案复制并创建初始草稿方案"
		}
		if err := recordSchemeSnapshot(txCtx, scheme, doer.ID, "create_scheme", reason, nil); err != nil {
			return err
		}
		if leadID > 0 {
			return bindLeadProductInTx(txCtx, doer, leadID, product.ID)
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("保存产品及初始方案失败: %w", err)
	}
	return product, nil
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

// ListProductsWithRepository excludes planning-only records from the existing
// engineering upgrade/derive source picker before pagination.
func ListProductsWithRepository(ctx context.Context, doer *user_model.User, keyword string, page, pageSize int) ([]*odm_model.Product, int64, error) {
	if doer == nil || doer.ID <= 0 {
		return []*odm_model.Product{}, 0, nil
	}
	scope, err := DataScopeCond(ctx, doer, "product")
	if err != nil {
		return nil, 0, err
	}
	hasRepository := builder.Gt{"repo_id": 0}
	if scope != nil {
		scope = scope.And(hasRepository)
	} else {
		scope = hasRepository
	}
	return odm_model.ListProductsScoped(ctx, scope, keyword, page, pageSize, "alphabetically")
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
		relationLabel := "复制出的产品"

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
			StatusLabel:    ProductStatusLabel(version.VersionStatus),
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
	unlock, err := lockProductEngineering(ctx, productID)
	if err != nil {
		return err
	}
	defer unlock()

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
	if !product.HasRepository() {
		// Editing master data is allowed but cannot bypass the later
		// engineering transition by changing a planning product's status.
		if status != product.ProductStatus {
			return fmt.Errorf("产品处于规划阶段，请在详情页使用「产品开始开发」推进状态")
		}
	} else {
		switch status {
		case "development", "published", "discontinued":
		default:
			return fmt.Errorf("产品状态不正确")
		}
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
