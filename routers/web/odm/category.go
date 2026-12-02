package odm

import (
	"net/http"
	"strconv"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/optional"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const (
	tplCategoryList templates.TplName = "odm/category_list"
	tplCategoryEdit templates.TplName = "odm/category_form"
)

// categoryListPath is the front-end category directory. It is not
// /odm/categories because that prefix already routes to product pages.
const categoryListPath = "/odm/material-categories"

// CategoryList renders the category list.
func CategoryList(ctx *context.Context) {
	page := ctx.FormInt("page")
	if page <= 0 {
		page = 1
	}

	categoryType := ctx.FormTrim("category_type")

	pageSize := setting.UI.Admin.UserPagingNum
	if pageSize <= 0 {
		pageSize = 20
	}

	keyword := ctx.FormTrim("q")
	status := ctx.FormTrim("status")

	if status != "" && status != "enabled" && status != "disabled" {
		status = ""
	}

	categories, total, err := odm_service.ListCategories(
		ctx,
		odm_model.CategoryListOptions{
			Keyword:      keyword,
			Status:       status,
			Page:         page,
			PageSize:     pageSize,
			CategoryType: categoryType,
		},
	)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	enabledCount, err := odm_service.CountCategories(ctx, "enabled")
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	disabledCount, err := odm_service.CountCategories(ctx, "disabled")
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "物料与产品分类"
	ctx.Data["Categories"] = categories
	ctx.Data["Keyword"] = keyword
	ctx.Data["Status"] = status
	ctx.Data["Total"] = total
	ctx.Data["EnabledCount"] = enabledCount
	ctx.Data["DisabledCount"] = disabledCount
	ctx.Data["PageIsODMCategories"] = true
	ctx.Data["CategoryType"] = categoryType
	assignListFilterURLs(ctx, categoryListPath)

	ctx.Data["Page"] = context.NewPagerBuilder(ctx).
		TotalCount(total).
		PerPageLimit(pageSize).
		CurPage(page).
		Build()

	ctx.HTML(http.StatusOK, tplCategoryList)
}

// CategoryCreate creates a category.
func CategoryCreate(ctx *context.Context) {
	input := readCategoryInput(ctx)
	// A new category starts enabled; disabling has its own button.
	input.Status = "enabled"

	if err := odm_service.CreateCategory(ctx, input); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(categoryListURL() + "/new")
		return
	}

	ctx.Flash.Success("产品分类创建成功")
	ctx.Redirect(categoryListURL())
}

// CategoryUpdate updates a category.
func CategoryUpdate(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}

	category, err := odm_service.GetCategory(ctx, id)
	if err != nil {
		ctx.NotFound()
		return
	}

	input := readCategoryInput(ctx)
	// Enabling or disabling has its own button; editing keeps the status.
	input.Status = category.Status

	if err := odm_service.UpdateCategory(ctx, id, input); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(categoryListURL() + "/" + strconv.FormatInt(id, 10) + "/edit")
		return
	}

	ctx.Flash.Success("产品分类更新成功")
	ctx.Redirect(categoryListURL())
}

// CategoryUpdateStatus updates category status.
func CategoryUpdateStatus(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}

	status := ctx.FormTrim("status")

	if err := odm_service.SetCategoryStatus(ctx, id, status); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(categoryListURL())
		return
	}

	ctx.Flash.Success("产品分类状态更新成功")
	ctx.Redirect(categoryListURL())
}

func readCategoryInput(ctx *context.Context) odm_service.CategoryInput {
	categoryType := ctx.FormTrim("category_type")

	if categoryType == "" {
		categoryType = odm_model.CategoryTypeProduct
	}

	ownerID, _ := strconv.ParseInt(ctx.FormTrim("material_owner_id"), 10, 64)

	return odm_service.CategoryInput{
		Name:            ctx.FormTrim("name"),
		Code:            ctx.FormTrim("code"),
		CategoryType:    categoryType,
		Description:     ctx.FormTrim("description"),
		Status:          ctx.FormTrim("status"),
		MaterialOwnerID: ownerID,
	}
}

func categoryListURL() string {
	return setting.AppSubURL + categoryListPath
}

// CategoryNew renders the category creation page.
func CategoryNew(ctx *context.Context) {
	if !loadCategoryOwnerUsers(ctx, 0) {
		return
	}
	ctx.Data["Title"] = "新增分类"
	ctx.Data["PageIsODMCategories"] = true
	ctx.HTML(http.StatusOK, tplCategoryEdit)
}

// CategoryEdit renders the category editing page.
func CategoryEdit(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}

	category, err := odm_service.GetCategory(ctx, id)
	if err != nil {
		ctx.NotFound()
		return
	}

	if !loadCategoryOwnerUsers(ctx, category.MaterialOwnerID) {
		return
	}

	ctx.Data["Title"] = "编辑分类"
	ctx.Data["Category"] = category
	ctx.Data["PageIsODMCategories"] = true

	ctx.HTML(http.StatusOK, tplCategoryEdit)
}

func loadCategoryOwnerUsers(ctx *context.Context, selectedOwnerID int64) bool {
	users, _, err := user_model.SearchUsers(ctx, user_model.SearchUserOptions{
		ListOptions:     db.ListOptions{Page: 0},
		Types:           []user_model.UserType{user_model.UserTypeIndividual},
		Actor:           ctx.Doer,
		IsActive:        optional.Some(true),
		IsProhibitLogin: optional.Some(false),
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	ctx.Data["CategoryUsers"] = users
	available := selectedOwnerID == 0
	for _, user := range users {
		available = available || user.ID == selectedOwnerID
	}
	ctx.Data["CategoryOwnerUnavailable"] = !available
	return true
}
