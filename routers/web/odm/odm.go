package odm

import (
	"net/http"

	"gitea.dev/models/db"
	_ "gitea.dev/models/odm"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
)

// Index renders the ODM workspace homepage.
func Index(ctx *context.Context) {
	ctx.HTML(http.StatusOK, "odm/index")
}

// ProductList renders the ODM product list.
func ProductList(ctx *context.Context) {
	page := ctx.FormInt("page")
	if page <= 0 {
		page = 1
	}

	keyword := ctx.FormTrim("q")
	sortOrder := ctx.FormString("sort")
	if sortOrder == "" {
		sortOrder = "recentupdate"
	}

	orderBy, ok := repo_model.OrderByFlatMap[sortOrder]
	if !ok {
		sortOrder = "recentupdate"
		orderBy = db.SearchOrderByRecentUpdated
	}

	pageSize := setting.UI.ExplorePagingNum

	repos, count, err := repo_model.SearchRepository(ctx, repo_model.SearchRepoOptions{
		ListOptions: db.ListOptions{
			Page:     page,
			PageSize: pageSize,
		},
		Actor:              ctx.Doer,
		OrderBy:            orderBy,
		Keyword:            keyword,
		AllPublic:          true,
		AllLimited:         true,
		Private:            true,
		IncludeDescription: true,
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "产品库"
	ctx.Data["Keyword"] = keyword
	ctx.Data["SortType"] = sortOrder
	ctx.Data["Total"] = count
	ctx.Data["Repos"] = repos

	ctx.Data["Page"] = context.NewPagerBuilder(ctx).
		TotalCount(count).
		PerPageLimit(pageSize).
		CurPage(page).
		Build()

	ctx.HTML(http.StatusOK, templates.TplName("odm/product_list"))
}
