// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

var ErrBrandPermission = errors.New("无权维护品牌资料")

// BrandInput is the form payload of a brand. The customer scope is always
// resolved on the server; a brand never belongs to several customers.
type BrandInput struct {
	CustomerID  int64
	BrandName   string
	Description string
	LogoURL     string
	Positioning string
	Status      string
	// SubmitToken is the rendered form token; it makes a double submit a single
	// approval instance.
	SubmitToken string
}

func (input *BrandInput) normalize() {
	input.BrandName = strings.TrimSpace(input.BrandName)
	input.Description = strings.TrimSpace(input.Description)
	input.LogoURL = strings.TrimSpace(input.LogoURL)
	input.Positioning = strings.TrimSpace(input.Positioning)
	input.Status = strings.TrimSpace(input.Status)
	if input.Status == "" {
		input.Status = odm_model.BrandStatusEnabled
	}
}

func (input BrandInput) Validate() error {
	if input.CustomerID <= 0 {
		return fmt.Errorf("请选择所属客户")
	}
	if input.BrandName == "" {
		return fmt.Errorf("品牌名称不能为空")
	}
	if utf8.RuneCountInString(input.BrandName) > 255 {
		return fmt.Errorf("品牌名称不能超过 255 个字符")
	}
	if utf8.RuneCountInString(input.Description) > 2000 {
		return fmt.Errorf("品牌描述不能超过 2000 个字符")
	}
	if !odm_model.IsValidBrandStatus(input.Status) {
		return fmt.Errorf("品牌状态不正确")
	}
	if !odm_model.IsValidBrandPositioning(input.Positioning) {
		return fmt.Errorf("品牌定位不正确")
	}
	if input.LogoURL != "" {
		if utf8.RuneCountInString(input.LogoURL) > 500 {
			return fmt.Errorf("品牌 Logo 地址不能超过 500 个字符")
		}
		if !strings.HasPrefix(input.LogoURL, "/") {
			parsed, err := url.Parse(input.LogoURL)
			if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
				return fmt.Errorf("品牌 Logo 请填写 http(s) 图片地址")
			}
		}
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

// ListProjectBrandOptions keeps a disabled brand selectable only as the brand
// already stored on the edited opportunity, so saving an unrelated field does
// not silently drop the historical brand.
func ListProjectBrandOptions(ctx context.Context, project *odm_model.Project) ([]*odm_model.Brand, error) {
	brands, err := odm_model.ListSelectableBrands(ctx)
	if err != nil {
		return nil, err
	}
	if project == nil || project.BrandID <= 0 {
		return brands, nil
	}
	for _, brand := range brands {
		if brand.ID == project.BrandID {
			return brands, nil
		}
	}
	current, err := odm_model.GetBrandByID(ctx, project.BrandID)
	if err != nil {
		// The brand was removed outside this flow; the selector simply drops it.
		return brands, nil
	}
	return append(brands, current), nil
}

// BrandCustomerNames exposes customer names for brand lists.
func BrandCustomerNames(ctx context.Context, brands []*odm_model.Brand) (map[int64]string, error) {
	return odm_model.BrandCustomerNames(ctx, brands)
}

// CreateBrand stores a brand for an existing, enabled customer.
func CreateBrand(ctx context.Context, actor *user_model.User, input BrandInput) (*odm_model.Brand, error) {
	if err := ensureCanCreateBrand(ctx, actor); err != nil {
		return nil, err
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
			brand := &odm_model.Brand{
				CustomerID:  input.CustomerID,
				BrandName:   input.BrandName,
				Description: input.Description,
				LogoURL:     input.LogoURL,
				Positioning: input.Positioning,
				Status:      input.Status,
				IsApproved:  !pending,
				CreatedBy:   actor.ID,
			}
			if err := odm_model.CreateBrand(ctx, brand); err != nil {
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

// UpdateBrand changes brand fields. The owning customer may only change while
// the brand is not referenced by any opportunity.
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
	if input.CustomerID <= 0 {
		input.CustomerID = brand.CustomerID
	}
	input.normalize()
	if err := input.Validate(); err != nil {
		return err
	}

	if input.CustomerID != brand.CustomerID {
		references, err := odm_model.CountProjectsByBrand(ctx, brand.ID)
		if err != nil {
			return err
		}
		if references > 0 {
			return fmt.Errorf("该品牌已被机会点引用，不能更换所属客户")
		}
		customer, err := odm_model.GetCustomerByID(ctx, input.CustomerID)
		if err != nil {
			return fmt.Errorf("所属客户不存在")
		}
		if customer.Status != "enabled" {
			return fmt.Errorf("目标客户已停用，不能迁入品牌")
		}
	}

	return db.WithTx(ctx, func(ctx context.Context) error {
		exists, err := odm_model.BrandNameExists(ctx, input.CustomerID, input.BrandName, brand.ID)
		if err != nil {
			return err
		}
		if exists {
			return fmt.Errorf("该客户下已存在同名品牌")
		}
		brand.CustomerID = input.CustomerID
		brand.BrandName = input.BrandName
		brand.Description = input.Description
		brand.LogoURL = input.LogoURL
		brand.Positioning = input.Positioning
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
		return odm_model.DeleteBrand(ctx, brand.ID)
	})
}

// ResolveProjectBrand validates the brand / opportunity customer consistency.
// previousBrandID is the brand already stored on the opportunity: keeping a
// once enabled brand that has since been disabled stays allowed, while choosing
// a disabled brand or another customer's brand is rejected.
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
	if brand.CustomerID != customerID {
		return nil, fmt.Errorf("所选品牌不属于该机会点的客户")
	}
	if brand.Status != odm_model.BrandStatusEnabled && brand.ID != previousBrandID {
		return nil, fmt.Errorf("品牌已停用，请选择其他品牌")
	}
	return brand, nil
}
