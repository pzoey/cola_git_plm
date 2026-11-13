package odm

import (
	"context"

	odm_model "gitea.dev/models/odm"
)

type ProductInput struct {
	ProductName string
	ProductCode string
	CategoryID  int64
	Description string

	VersionCode        string
	VersionName        string
	VersionDescription string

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
	Options       []odm_model.AttributeOption
}

// 产品创建
func CreateProduct(
	ctx context.Context,
	createdBy int64,
	input ProductInput,
) (*odm_model.Product, error) {
	// 1. 校验产品编号、名称、分类和初始版本。
	// 2. 校验分类属性及用户提交的属性值。
	// 3. 根据产品编号生成内部 Repository 名称。
	// 4. 使用 Gitea 原生 repo_service.CreateRepository 创建 Repository。
	//    AutoInit=true，确保初始分支真实存在。
	// 5. 创建 odm_product。
	// 6. 创建 odm_product_version，关联 Repository 和 DefaultBranch。
	// 7. 保存产品级属性值。
	// 8. 业务数据库写入使用 db.WithTx。
	// 9. 如果数据库写入失败，补偿删除刚创建的 Repository。

	return nil, nil
}

// 获取产品
func GetProduct(
	ctx context.Context,
	id int64,
) (*odm_model.Product, error) {
	return odm_model.GetProductByID(ctx, id)
}

// 产品列表
func ListProducts(
	ctx context.Context,
	keyword string,
	page int,
	pageSize int,
) ([]*odm_model.Product, int64, error) {
	return odm_model.ListProducts(ctx, keyword, page, pageSize)
}

// 查询分类对应的产品级属性
func ListProductAttributes(
	ctx context.Context,
	categoryID int64,
) ([]ProductAttribute, error) {
	// 读取分类属性配置。
	// 只返回 value_scope=product 的属性。
	// 过滤 disabled 属性。
	// 按 sort_order 排序。
	// 解析 OptionsJSON 和 ValidationJSON。
	return nil, nil
}
