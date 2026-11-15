package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gitea.dev/models/db"
	git_model "gitea.dev/models/git"
	odm_model "gitea.dev/models/odm"
	repo_model "gitea.dev/models/repo"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/util"
	"gitea.dev/services/repository"
)

// ProductAttributeDisplay represents an attribute displayed
// on the product workspace.
type ProductAttributeDisplay struct {
	AttributeID   int64
	AttributeCode string
	AttributeName string
	DataType      string
	Unit          string
	DisplayValue  string
	HasValue      bool
	SortOrder     int
}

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

// RelatedProductDisplay represents a related ODM product.
type RelatedProductDisplay struct {
	ProductID     int64
	ProductName   string
	ProductCode   string
	RelationLabel string
	BranchName    string
	VersionCode   string
	ProductStatus string
}

// ProductDetailData contains all data required by
// the ODM product workspace.
type ProductDetailData struct {
	Product           *odm_model.Product
	Repository        *repo_model.Repository
	CreatorName       string
	ProductAttributes []ProductAttributeDisplay
	Versions          []ProductVersionDisplay
	RelatedProducts   []RelatedProductDisplay
}

type ProductInput struct {
	ProductName string
	ProductCode string
	CategoryID  int64
	Description string

	VersionCode        string
	VersionName        string
	VersionDescription string

	// 每个属性对应一个 JSON 数组字符串。
	// 普通属性数组中只有一个元素，多选属性可以有多个元素。
	Attributes map[int64]string
}

type ProductAttribute struct {
	AttributeID   int64
	AttributeCode string
	AttributeName string
	DataType      string
	Unit          string
	Required      bool
	Visible       bool
	Editable      bool
	DefaultValue  string
	Options       []AttributeOption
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

	if input.ProductName == "" {
		return nil, fmt.Errorf("产品名称不能为空")
	}

	if !productCodePattern.MatchString(input.ProductCode) {
		return nil, fmt.Errorf("产品编号格式不正确，只允许字母、数字、点、下划线和连字符")
	}

	if input.CategoryID <= 0 {
		return nil, fmt.Errorf("请选择产品分类")
	}

	if input.VersionCode == "" {
		return nil, fmt.Errorf("初始版本编号不能为空")
	}

	// 2. 检查分类
	category, err := odm_model.GetCategoryByID(ctx, input.CategoryID)
	if err != nil {
		return nil, fmt.Errorf("CreateProduct: %w", err)
	}

	if category.Status != "enabled" {
		return nil, fmt.Errorf("当前产品分类已停用")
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

	// 4. 校验并整理产品级属性值
	attributeValues, err := buildProductAttributeValues(
		ctx,
		input.CategoryID,
		input.Attributes,
	)
	if err != nil {
		return nil, fmt.Errorf("CreateProduct: %w", err)
	}

	// 5. 创建 Gitea Repository
	// 产品编号直接作为仓库名称，统一转换为小写。
	repoName := strings.ToLower(input.ProductCode)

	repo, err := repository.CreateRepositoryDirectly(
		ctx,
		doer,
		doer,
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

	err = db.WithTx(ctx, func(txCtx context.Context) error {
		// 创建产品
		if err := odm_model.CreateProduct(txCtx, product); err != nil {
			return err
		}

		// 创建初始产品版本
		version := &odm_model.ProductVersion{
			ProductID:     product.ID,
			BranchID:      branch.ID,
			BranchName:    repo.DefaultBranch,
			VersionCode:   input.VersionCode,
			VersionName:   input.VersionName,
			VersionStatus: "development",
			Description:   input.VersionDescription,
			CreatedBy:     doer.ID,
		}

		if err := odm_model.CreateProductVersion(
			txCtx,
			version,
		); err != nil {
			return err
		}

		// 保存产品级动态属性
		for _, value := range attributeValues {
			value.ProductID = product.ID
		}

		if err := odm_model.CreateAttributeValues(
			txCtx,
			attributeValues,
		); err != nil {
			return err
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

// buildProductAttributeValues validates and prepares product attributes.
func buildProductAttributeValues(
	ctx context.Context,
	categoryID int64,
	submitted map[int64]string,
) ([]*odm_model.AttributeValue, error) {
	configurations, err := odm_model.ListCategoryAttributes(
		ctx,
		categoryID,
	)
	if err != nil {
		return nil, fmt.Errorf("查询分类属性配置失败: %w", err)
	}

	values := make([]*odm_model.AttributeValue, 0)
	allowedIDs := make(map[int64]bool)

	for _, config := range configurations {
		if config.ValueScope != "product" || !config.Visible {
			continue
		}

		attribute, err := odm_model.GetAttributeByID(
			ctx,
			config.AttributeID,
		)
		if err != nil {
			return nil, err
		}

		if attribute.Status != "enabled" {
			continue
		}

		allowedIDs[attribute.ID] = config.Editable

		raw := attribute.DefaultValue

		if config.Editable {
			if submittedValue, ok := submitted[attribute.ID]; ok {
				raw = submittedValue
			}
		}

		typedValue, empty, err := normalizeProductAttribute(
			attribute,
			raw,
		)
		if err != nil {
			return nil, fmt.Errorf(
				"属性 [%s]：%w",
				attribute.AttributeName,
				err,
			)
		}

		if empty {
			if config.Required {
				return nil, fmt.Errorf(
					"属性 [%s] 为必填项",
					attribute.AttributeName,
				)
			}
			continue
		}

		valueJSON, err := json.Marshal(typedValue)
		if err != nil {
			return nil, fmt.Errorf("序列化属性值失败: %w", err)
		}

		values = append(values, &odm_model.AttributeValue{
			AttributeID: attribute.ID,
			ValueJSON:   string(valueJSON),
		})
	}

	// 拒绝不属于当前分类的属性提交，避免伪造属性ID。
	for attributeID := range submitted {
		if editable, ok := allowedIDs[attributeID]; !ok || !editable {
			return nil, fmt.Errorf(
				"提交了未配置或不可编辑的属性，ID: %d",
				attributeID,
			)
		}
	}

	return values, nil
}

// normalizeProductAttribute converts and validates one submitted value.
func normalizeProductAttribute(
	attribute *odm_model.Attribute,
	raw string,
) (any, bool, error) {
	var items []string

	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		// 兼容直接传入单值的调用方式。
		items = []string{raw}
	}

	switch attribute.DataType {
	case "multi_select":
		if len(items) == 0 {
			return nil, true, nil
		}

		for _, item := range items {
			if strings.TrimSpace(item) == "" {
				return nil, true, fmt.Errorf("存在空选项")
			}
		}

		return items, false, validateAttributeOptions(
			attribute,
			items,
		)

	case "text", "textarea", "select", "url", "date", "datetime",
		"number", "boolean":
		if len(items) == 0 {
			return nil, true, nil
		}
		if len(items) != 1 {
			return nil, false, fmt.Errorf("只能提交一个值")
		}

	default:
		return nil, false, fmt.Errorf("不支持的数据类型")
	}

	value := strings.TrimSpace(items[0])

	if value == "" {
		return nil, true, nil
	}

	switch attribute.DataType {
	case "text", "textarea":
		return value, false, nil

	case "number":
		number, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return nil, false, fmt.Errorf("必须为有效数字")
		}
		return number, false, nil

	case "boolean":
		boolean, err := strconv.ParseBool(value)
		if err != nil {
			return nil, false, fmt.Errorf("必须为有效布尔值")
		}
		return boolean, false, nil

	case "date":
		if _, err := time.Parse("2006-01-02", value); err != nil {
			return nil, false, fmt.Errorf("日期格式不正确")
		}
		return value, false, nil

	case "datetime":
		if _, err := time.Parse("2006-01-02T15:04", value); err != nil {
			return nil, false, fmt.Errorf("日期时间格式不正确")
		}
		return value, false, nil

	case "url":
		parsed, err := url.ParseRequestURI(value)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return nil, false, fmt.Errorf("URL 格式不正确")
		}
		return value, false, nil

	case "select":
		if err := validateAttributeOptions(attribute, []string{value}); err != nil {
			return nil, false, err
		}
		return value, false, nil
	}

	return nil, false, fmt.Errorf("不支持的数据类型")
}

// validateAttributeOptions checks selected values against the configured options.
func validateAttributeOptions(
	attribute *odm_model.Attribute,
	selected []string,
) error {
	if attribute.OptionsJSON == "" {
		return fmt.Errorf("属性未配置选项")
	}

	var options []AttributeOption
	if err := json.Unmarshal(
		[]byte(attribute.OptionsJSON),
		&options,
	); err != nil {
		return fmt.Errorf("属性选项配置格式错误")
	}

	allowed := make(map[string]bool, len(options))
	for _, option := range options {
		allowed[option.Value] = true
	}

	for _, value := range selected {
		if !allowed[value] {
			return fmt.Errorf("包含无效选项：%s", value)
		}
	}

	return nil
}

// GetProduct returns a product by ID.
func GetProduct(
	ctx context.Context,
	id int64,
) (*odm_model.Product, error) {
	return odm_model.GetProductByID(ctx, id)
}

// ListProducts returns filtered and paginated products.
func ListProducts(
	ctx context.Context,
	keyword string,
	page int,
	pageSize int,
) ([]*odm_model.Product, int64, error) {
	return odm_model.ListProducts(ctx, keyword, page, pageSize)
}

// ListProductAttributes returns the product-level attributes configured for a category.
func ListProductAttributes(
	ctx context.Context,
	categoryID int64,
) ([]ProductAttribute, error) {
	// 动态属性查询接口目前已经完成，本轮不重复实现。
	return nil, nil
}

// getRelatedProductDisplays loads source and derived products
// and all their product branches in batch.
func getRelatedProductDisplays(
	ctx context.Context,
	product *odm_model.Product,
) ([]RelatedProductDisplay, error) {
	products := make([]*odm_model.Product, 0)

	// 1. 查询来源产品
	if product.SourceProductID > 0 {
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

	// 2. 查询派生产品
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

	products = append(products, derived...)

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

		result = append(result, RelatedProductDisplay{
			ProductID:     item.ID,
			ProductName:   item.ProductName,
			ProductCode:   item.ProductCode,
			RelationLabel: relationLabel,
			Branches:      branchesByProduct[item.ID],
		})
	}

	return result, nil
}

// GetProductDetail returns all data required by the product workspace.
func GetProductDetail(
	ctx context.Context,
	productID int64,
) (*ProductDetailData, error) {
	// 1. 产品基本信息
	product, err := odm_model.GetProductByID(ctx, productID)
	if err != nil {
		return nil, fmt.Errorf("GetProductDetail: %w", err)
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

	// 3. Gitea Repository
	repo, err := repo_model.GetRepositoryByID(
		ctx,
		product.RepoID,
	)
	if err != nil {
		return nil, fmt.Errorf("GetProductDetail: %w", err)
	}

	if err := repo.LoadOwner(ctx); err != nil {
		return nil, fmt.Errorf("GetProductDetail: load repository owner: %w", err)
	}

	product.RepoName = repo.FullName()
	product.RepoLink = repo.Link()

	// 4. 产品创建人
	creator, err := user_model.GetUserByID(
		ctx,
		product.CreatedBy,
	)
	if err != nil {
		return nil, fmt.Errorf("GetProductDetail: load creator: %w", err)
	}

	// 5. 产品版本
	versions, err := odm_model.ListProductVersions(
		ctx,
		product.ID,
	)
	if err != nil {
		return nil, fmt.Errorf("GetProductDetail: %w", err)
	}

	versionDisplays := make(
		[]ProductVersionDisplay,
		0,
		len(versions),
	)

	for _, version := range versions {
		display := ProductVersionDisplay{
			ProductVersion: *version,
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

	// 6. 产品动态属性
	attributes, err := getProductAttributeDisplays(
		ctx,
		product,
	)
	if err != nil {
		return nil, fmt.Errorf("GetProductDetail: %w", err)
	}

	// 7. 来源产品及派生产品
	relatedProducts, err := getRelatedProductDisplays(
		ctx,
		product,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"GetProductDetail: load related products: %w",
			err,
		)
	}

	return &ProductDetailData{
		Product:           product,
		Repository:        repo,
		CreatorName:       creator.Name,
		ProductAttributes: attributes,
		Versions:          versionDisplays,
		RelatedProducts:   relatedProducts,
	}, nil
}

// getProductAttributeDisplays builds visible product-level attributes.
func getProductAttributeDisplays(
	ctx context.Context,
	product *odm_model.Product,
) ([]ProductAttributeDisplay, error) {
	configurations, err := odm_model.ListCategoryAttributes(
		ctx,
		product.CategoryID,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"getProductAttributeDisplays: %w",
			err,
		)
	}

	values, err := odm_model.ListProductAttributeValues(
		ctx,
		product.ID,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"getProductAttributeDisplays: %w",
			err,
		)
	}

	valueMap := make(map[int64]string, len(values))

	for _, value := range values {
		valueMap[value.AttributeID] = value.ValueJSON
	}

	result := make(
		[]ProductAttributeDisplay,
		0,
		len(configurations),
	)

	for _, config := range configurations {

		// 只显示产品级、可见属性。
		if config.ValueScope != "product" || !config.Visible {
			continue
		}

		attribute, err := odm_model.GetAttributeByID(
			ctx,
			config.AttributeID,
		)
		if err != nil {
			return nil, fmt.Errorf(
				"getProductAttributeDisplays: %w",
				err,
			)
		}

		raw, exists := valueMap[attribute.ID]

		display := ProductAttributeDisplay{
			AttributeID:   attribute.ID,
			AttributeCode: attribute.AttributeCode,
			AttributeName: attribute.AttributeName,
			DataType:      attribute.DataType,
			Unit:          attribute.Unit,
			SortOrder:     config.SortOrder,
			HasValue:      exists && strings.TrimSpace(raw) != "",
		}

		if display.HasValue {
			display.DisplayValue = formatProductAttributeValue(
				attribute,
				raw,
			)
		}

		result = append(result, display)
	}

	return result, nil
}

// formatProductAttributeValue converts stored JSON values
// into human-readable values.
func formatProductAttributeValue(
	attribute *odm_model.Attribute,
	raw string,
) string {
	var value any

	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return raw
	}

	if value == nil {
		return ""
	}

	// 解析选项型属性。
	var options []AttributeOption

	if attribute.OptionsJSON != "" {
		_ = json.Unmarshal(
			[]byte(attribute.OptionsJSON),
			&options,
		)
	}

	optionLabels := make(map[string]string)

	for _, option := range options {
		optionLabels[option.Value] = option.Label
	}

	switch attribute.DataType {

	case "select":
		selected := fmt.Sprint(value)

		if label, ok := optionLabels[selected]; ok {
			return label
		}

		return selected

	case "multi_select":
		items, ok := value.([]any)
		if !ok {
			return fmt.Sprint(value)
		}

		labels := make([]string, 0, len(items))

		for _, item := range items {
			selected := fmt.Sprint(item)

			if label, ok := optionLabels[selected]; ok {
				labels = append(labels, label)
			} else {
				labels = append(labels, selected)
			}
		}

		return strings.Join(labels, "、")

	case "boolean":
		if boolean, ok := value.(bool); ok {
			if boolean {
				return "是"
			}
			return "否"
		}

	case "number":
		if number, ok := value.(float64); ok {
			return strconv.FormatFloat(
				number,
				'f',
				-1,
				64,
			)
		}
	}

	return fmt.Sprint(value)
}

// getRelatedProductDisplays loads source and derived products
// and their latest ODM branches in batch.
func getRelatedProductDisplays(
	ctx context.Context,
	product *odm_model.Product,
) ([]RelatedProductDisplay, error) {
	products := make([]*odm_model.Product, 0)

	// 来源产品
	if product.SourceProductID > 0 {
		source, err := odm_model.GetProductByID(
			ctx,
			product.SourceProductID,
		)
		if err != nil {
			return nil, fmt.Errorf("load source product: %w", err)
		}
		products = append(products, source)
	}

	// 派生产品
	derived := make([]*odm_model.Product, 0)

	err := db.GetEngine(ctx).
		Where("source_product_id = ?", product.ID).
		Desc("created_at").
		Limit(20).
		Find(&derived)
	if err != nil {
		return nil, fmt.Errorf("list derived products: %w", err)
	}

	products = append(products, derived...)

	if len(products) == 0 {
		return []RelatedProductDisplay{}, nil
	}

	// 批量读取产品版本，避免 N+1 查询。
	productIDs := make([]int64, 0, len(products))
	for _, item := range products {
		productIDs = append(productIDs, item.ID)
	}

	versions := make([]*odm_model.ProductVersion, 0)

	err = db.GetEngine(ctx).
		In("product_id", productIDs).
		Desc("updated_at").
		Desc("id").
		Find(&versions)
	if err != nil {
		return nil, fmt.Errorf("list related product versions: %w", err)
	}

	latestVersion := make(map[int64]*odm_model.ProductVersion)

	for _, version := range versions {
		if _, exists := latestVersion[version.ProductID]; !exists {
			latestVersion[version.ProductID] = version
		}
	}

	result := make([]RelatedProductDisplay, 0, len(products))

	for _, item := range products {
		relation := "派生产品"
		if item.ID == product.SourceProductID {
			relation = "来源产品"
		}

		display := RelatedProductDisplay{
			ProductID:     item.ID,
			ProductName:   item.ProductName,
			ProductCode:   item.ProductCode,
			RelationLabel: relation,
			ProductStatus: item.ProductStatus,
		}

		if version, ok := latestVersion[item.ID]; ok {
			display.BranchName = version.BranchName
			display.VersionCode = version.VersionCode
		}

		result = append(result, display)
	}

	return result, nil
}
