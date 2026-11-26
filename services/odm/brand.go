// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

var ErrBrandPermission = errors.New("无权维护品牌资料")

// BrandInput is the form payload of a brand. CustomerID is only used when the
// brand is created: the initial owner customer which gets an "owner" relation.
// Later customer relations are managed through the customer brand relation UI,
// so editing a brand never silently moves it to another customer.
type BrandInput struct {
	CustomerID  int64
	BrandCode   string
	Positioning string
	BrandName   string
	BrandNameEn string
	LogoURL     string
	Website     string
	Country     string

	BrandPositioning  string
	BrandLevel        string
	BrandType         string
	ProductCategories string
	TargetConsumers   string
	TargetMarkets     string
	SalesChannels     string

	Description string
	Status      string
	// SubmitToken is the rendered form token; it makes a double submit a single
	// approval instance.
	SubmitToken string
}

func (input *BrandInput) normalize() {
	input.BrandCode = strings.TrimSpace(input.BrandCode)
	input.Positioning = strings.TrimSpace(input.Positioning)
	input.BrandName = strings.TrimSpace(input.BrandName)
	input.BrandNameEn = strings.TrimSpace(input.BrandNameEn)
	input.LogoURL = strings.TrimSpace(input.LogoURL)
	input.Website = strings.TrimSpace(input.Website)
	input.Country = strings.TrimSpace(input.Country)
	input.BrandPositioning = strings.TrimSpace(input.BrandPositioning)
	input.BrandLevel = strings.TrimSpace(input.BrandLevel)
	input.BrandType = strings.TrimSpace(input.BrandType)
	input.ProductCategories = odm_model.NormalizeMultiValue(input.ProductCategories)
	input.TargetConsumers = odm_model.NormalizeMultiValue(input.TargetConsumers)
	input.TargetMarkets = odm_model.NormalizeMultiValue(input.TargetMarkets)
	input.SalesChannels = odm_model.NormalizeMultiValue(input.SalesChannels)
	input.Description = strings.TrimSpace(input.Description)
	input.Status = strings.TrimSpace(input.Status)
	if input.Status == "" {
		input.Status = odm_model.BrandStatusEnabled
	}
}

func (input BrandInput) Validate() error {
	if input.BrandName == "" {
		return fmt.Errorf("品牌名称不能为空")
	}
	if utf8.RuneCountInString(input.BrandName) > 255 {
		return fmt.Errorf("品牌名称不能超过 255 个字符")
	}
	if utf8.RuneCountInString(input.BrandCode) > 100 {
		return fmt.Errorf("品牌编号不能超过 100 个字符")
	}
	if utf8.RuneCountInString(input.BrandNameEn) > 255 {
		return fmt.Errorf("品牌英文名称不能超过 255 个字符")
	}
	if utf8.RuneCountInString(input.Description) > 2000 {
		return fmt.Errorf("品牌描述不能超过 2000 个字符")
	}
	if utf8.RuneCountInString(input.TargetConsumers) > 500 || utf8.RuneCountInString(input.TargetMarkets) > 500 {
		return fmt.Errorf("目标消费群体和目标市场不能超过 500 个字符")
	}
	if !odm_model.IsValidBrandStatus(input.Status) {
		return fmt.Errorf("品牌状态不正确")
	}
	if err := validateImageURL(input.LogoURL, "品牌 Logo"); err != nil {
		return err
	}
	if err := validateWebURL(input.Website, "品牌官网"); err != nil {
		return err
	}
	return nil
}

func validateImageURL(raw, label string) error {
	if raw == "" {
		return nil
	}
	if utf8.RuneCountInString(raw) > 500 {
		return fmt.Errorf("%s地址不能超过 500 个字符", label)
	}
	if strings.HasPrefix(raw, "/") {
		return nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("%s请填写 http(s) 图片地址", label)
	}
	return nil
}

func validateWebURL(raw, label string) error {
	if raw == "" {
		return nil
	}
	if utf8.RuneCountInString(raw) > 255 {
		return fmt.Errorf("%s不能超过 255 个字符", label)
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("%s请填写 http(s) 网址", label)
	}
	return nil
}

// CanManageBrand follows the customer master-data boundary: brand data is part
// of customer master data, so the same administrators maintain it.
func CanManageBrand(actor *user_model.User) bool {
	return CanManageCustomerTeam(actor)
}

// CanCreateBrand keeps the opportunity form usable for sales users: choosing a
// customer and creating its first brand must not require leaving the page.
func CanCreateBrand(actor *user_model.User) bool {
	return actor != nil && actor.IsIndividual() && actor.IsActive && !actor.ProhibitLogin
}

func ensureCanCreateBrand(ctx context.Context, actor *user_model.User) error {
	if actor == nil || actor.ID <= 0 {
		return ErrBrandPermission
	}
	current, err := user_model.GetUserByID(ctx, actor.ID)
	if err != nil {
		if user_model.IsErrUserNotExist(err) {
			return ErrBrandPermission
		}
		return err
	}
	if !CanCreateBrand(current) {
		return ErrBrandPermission
	}
	return nil
}

func ListBrands(ctx context.Context, opts odm_model.BrandListOptions) ([]*odm_model.Brand, int64, error) {
	if opts.Status != "" && !odm_model.IsValidBrandStatus(opts.Status) {
		opts.Status = ""
	}
	return odm_model.ListBrands(ctx, opts)
}

// ListBrandsForUser lists brands inside the caller's data scope.
func ListBrandsForUser(ctx context.Context, doer *user_model.User, opts odm_model.BrandListOptions) ([]*odm_model.Brand, int64, error) {
	if opts.Status != "" && !odm_model.IsValidBrandStatus(opts.Status) {
		opts.Status = ""
	}
	scope, err := DataScopeCond(ctx, doer, "brand")
	if err != nil {
		return nil, 0, err
	}
	opts.Scope = scope
	return odm_model.ListBrands(ctx, opts)
}

func GetBrand(ctx context.Context, id int64) (*odm_model.Brand, error) {
	return odm_model.GetBrandByID(ctx, id)
}

// GetBrandForUser loads a brand and enforces the caller's data scope.
func GetBrandForUser(ctx context.Context, doer *user_model.User, id int64) (*odm_model.Brand, error) {
	brand, err := odm_model.GetBrandByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := EnsureCanReadData(ctx, doer, "brand", id); err != nil {
		return nil, err
	}
	return brand, nil
}

func ListCustomerBrands(ctx context.Context, customerID int64) ([]*odm_model.Brand, error) {
	return odm_model.ListBrandsByCustomer(ctx, customerID)
}

// ListBrandOptions is the payload for the opportunity brand selector. Disabled
// brands stay out of new selections but remain visible in historical records.
func ListBrandOptions(ctx context.Context) ([]*odm_model.Brand, error) {
	return odm_model.ListSelectableBrands(ctx)
}

// ListProjectBrandOptions returns the brands an opportunity may select: the
// enabled brands that have an enabled relation with the opportunity's customer.
// The brand already stored on the edited opportunity stays in the list even when
// its relation has been disabled, so editing another field keeps history intact.
func ListProjectBrandOptions(ctx context.Context, project *odm_model.Project) ([]*odm_model.Brand, error) {
	if project == nil || project.CustomerID <= 0 {
		return []*odm_model.Brand{}, nil
	}
	relations, err := odm_model.ListCustomerBrandViews(ctx, project.CustomerID)
	if err != nil {
		return nil, err
	}
	brands := make([]*odm_model.Brand, 0, len(relations))
	seen := make(map[int64]bool, len(relations))
	for _, view := range relations {
		brand := view.Brand
		if brand == nil || seen[brand.ID] {
			continue
		}
		if brand.Status != odm_model.BrandStatusEnabled {
			continue
		}
		if view.Relation.Status != odm_model.CustomerBrandStatusEnabled {
			continue
		}
		seen[brand.ID] = true
		brands = append(brands, brand)
	}
	if project.BrandID > 0 && !seen[project.BrandID] {
		current, err := odm_model.GetBrandByID(ctx, project.BrandID)
		if err == nil {
			brands = append(brands, current)
		}
	}
	return brands, nil
}

// BrandCustomerOptions exposes brand options annotated with the customers that
// have an enabled relation with the brand, so a brand picker can stay in sync
// with the selected customer in the form.
func BrandCustomerOptions(ctx context.Context) (map[int64]string, error) {
	byBrand, err := odm_model.BrandCustomerIDsByBrand(ctx)
	if err != nil {
		return nil, err
	}
	result := make(map[int64]string, len(byBrand))
	for brandID, customerIDs := range byBrand {
		parts := make([]string, 0, len(customerIDs))
		for _, id := range customerIDs {
			parts = append(parts, strconv.FormatInt(id, 10))
		}
		result[brandID] = strings.Join(parts, ",")
	}
	return result, nil
}

// BrandCustomerNames exposes customer names for brand lists.
func BrandCustomerNames(ctx context.Context, brands []*odm_model.Brand) (map[int64]string, error) {
	return odm_model.BrandCustomerNames(ctx, brands)
}

// CreateBrand stores a brand for an existing, enabled customer and links it with
// an "owner" relation, so the brand is immediately visible to that customer.
func CreateBrand(ctx context.Context, actor *user_model.User, input BrandInput) (*odm_model.Brand, error) {
	if err := ensureCanCreateBrand(ctx, actor); err != nil {
		return nil, err
	}
	if input.CustomerID <= 0 {
		return nil, fmt.Errorf("请选择所属客户")
	}
	input.normalize()
	if err := input.Validate(); err != nil {
		return nil, err
	}
	customer, err := odm_model.GetCustomerByID(ctx, input.CustomerID)
	if err != nil {
		return nil, fmt.Errorf("所属客户不存在")
	}
	if customer.Status != "enabled" {
		return nil, fmt.Errorf("所属客户已停用，不能新增品牌")
	}

	created := new(odm_model.Brand)
	result, err := CreateBusinessWithApproval(ctx, ApprovalCreateRequest{
		BusinessType: "brand",
		Title:        input.BrandName,
		Initiator:    actor,
		SubmitToken:  input.SubmitToken,
		Store: func(ctx context.Context, pending bool) (int64, string, error) {
			exists, err := odm_model.BrandNameExists(ctx, input.CustomerID, input.BrandName, 0)
			if err != nil {
				return 0, "", err
			}
			if exists {
				return 0, "", fmt.Errorf("该客户下已存在同名品牌")
			}
			codeExists, err := odm_model.BrandCodeExists(ctx, input.BrandCode, 0)
			if err != nil {
				return 0, "", err
			}
			if codeExists {
				return 0, "", fmt.Errorf("品牌编号已经存在")
			}
			brand := &odm_model.Brand{
				CustomerID:        input.CustomerID,
				BrandCode:         input.BrandCode,
				Positioning:       input.Positioning,
				BrandName:         input.BrandName,
				BrandNameEn:       input.BrandNameEn,
				LogoURL:           input.LogoURL,
				Website:           input.Website,
				Country:           input.Country,
				BrandPositioning:  input.BrandPositioning,
				BrandLevel:        input.BrandLevel,
				BrandType:         input.BrandType,
				ProductCategories: input.ProductCategories,
				TargetConsumers:   input.TargetConsumers,
				TargetMarkets:     input.TargetMarkets,
				SalesChannels:     input.SalesChannels,
				Description:       input.Description,
				Status:            input.Status,
				IsApproved:        !pending,
				CreatedBy:         actor.ID,
			}
			if err := odm_model.CreateBrand(ctx, brand); err != nil {
				return 0, "", err
			}
			if err := odm_model.EnsureOwnerRelation(ctx, input.CustomerID, brand.ID, actor.ID); err != nil {
				return 0, "", err
			}
			*created = *brand
			return brand.ID, brand.BrandName, nil
		},
	})
	if err != nil {
		return nil, err
	}
	if created.ID == 0 && result != nil && result.BusinessID > 0 {
		if loaded, loadErr := odm_model.GetBrandByID(ctx, result.BusinessID); loadErr == nil {
			created = loaded
		}
	}
	return created, nil
}

// UpdateBrand changes the brand profile. The owner customer is not editable
// here: customer relations are maintained on the customer / brand relation
// panel, so an edit can never silently move a brand away from a customer.
func UpdateBrand(ctx context.Context, actor *user_model.User, id int64, input BrandInput) error {
	if !CanManageBrand(actor) {
		return ErrBrandPermission
	}
	if err := EnsureBusinessWritable(ctx, "brand", id); err != nil {
		return err
	}
	brand, err := odm_model.GetBrandByID(ctx, id)
	if err != nil {
		return err
	}
	if input.CustomerID > 0 && input.CustomerID != brand.CustomerID {
		return fmt.Errorf("所属客户请在客户品牌关系中调整")
	}
	input.normalize()
	if err := input.Validate(); err != nil {
		return err
	}

	return db.WithTx(ctx, func(ctx context.Context) error {
		exists, err := odm_model.BrandNameExists(ctx, brand.CustomerID, input.BrandName, brand.ID)
		if err != nil {
			return err
		}
		if exists {
			return fmt.Errorf("该客户下已存在同名品牌")
		}
		codeExists, err := odm_model.BrandCodeExists(ctx, input.BrandCode, brand.ID)
		if err != nil {
			return err
		}
		if codeExists {
			return fmt.Errorf("品牌编号已经存在")
		}
		brand.BrandCode = input.BrandCode
		brand.Positioning = input.Positioning
		brand.BrandName = input.BrandName
		brand.BrandNameEn = input.BrandNameEn
		brand.LogoURL = input.LogoURL
		brand.Website = input.Website
		brand.Country = input.Country
		brand.BrandPositioning = input.BrandPositioning
		brand.BrandLevel = input.BrandLevel
		brand.BrandType = input.BrandType
		brand.ProductCategories = input.ProductCategories
		brand.TargetConsumers = input.TargetConsumers
		brand.TargetMarkets = input.TargetMarkets
		brand.SalesChannels = input.SalesChannels
		brand.Description = input.Description
		brand.Status = input.Status
		return odm_model.UpdateBrand(ctx, brand)
	})
}

func SetBrandStatus(ctx context.Context, actor *user_model.User, id int64, status string) error {
	if !CanManageBrand(actor) {
		return ErrBrandPermission
	}
	if !odm_model.IsValidBrandStatus(status) {
		return fmt.Errorf("品牌状态不正确")
	}
	if err := EnsureBusinessWritable(ctx, "brand", id); err != nil {
		return err
	}
	if _, err := odm_model.GetBrandByID(ctx, id); err != nil {
		return err
	}
	return odm_model.UpdateBrandStatus(ctx, id, status)
}

// RemoveBrand physically deletes only unreferenced brands. Referenced brands
// must be disabled so historical opportunities keep their brand information.
func RemoveBrand(ctx context.Context, actor *user_model.User, id int64) error {
	if !CanManageBrand(actor) {
		return ErrBrandPermission
	}
	if err := EnsureBusinessWritable(ctx, "brand", id); err != nil {
		return err
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		brand, err := odm_model.GetBrandByID(ctx, id)
		if err != nil {
			return err
		}
		references, err := odm_model.CountProjectsByBrand(ctx, brand.ID)
		if err != nil {
			return err
		}
		if references > 0 {
			return fmt.Errorf("该品牌已被 %d 个机会点引用，不能删除，请停用品牌", references)
		}
		_, err = db.GetEngine(ctx).Where("brand_id = ?", brand.ID).Delete(new(odm_model.CustomerBrand))
		if err != nil {
			return err
		}
		return odm_model.DeleteBrand(ctx, brand.ID)
	})
}

// ResolveProjectBrand validates the brand of an opportunity.
//
// A new selection needs an enabled relation between the opportunity's customer
// and the brand. Editing keeps a previously stored brand even when its relation
// or the brand itself has since been disabled, so history is never rewritten;
// switching to a different disabled brand is rejected.
func ResolveProjectBrand(ctx context.Context, customerID, brandID, previousBrandID int64) (*odm_model.Brand, error) {
	if brandID < 0 {
		return nil, fmt.Errorf("品牌参数不正确")
	}
	if brandID == 0 {
		return nil, nil
	}
	brand, err := odm_model.GetBrandByID(ctx, brandID)
	if err != nil {
		return nil, fmt.Errorf("品牌不存在")
	}
	if customerID <= 0 {
		return nil, fmt.Errorf("请先选择客户")
	}
	if brand.Status != odm_model.BrandStatusEnabled && brand.ID != previousBrandID {
		return nil, fmt.Errorf("品牌已停用，请选择其他品牌")
	}

	active, err := odm_model.HasActiveCustomerBrandRelation(ctx, customerID, brandID)
	if err != nil {
		return nil, err
	}
	if active {
		return brand, nil
	}
	if brand.ID == previousBrandID {
		return brand, nil
	}
	return nil, fmt.Errorf("所选品牌与该客户没有有效的合作关系，请先在客户品牌关系中建立关联")
}
