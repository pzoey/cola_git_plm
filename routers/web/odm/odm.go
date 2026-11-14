package odm

import (
	"net/http"

	"gitea.dev/models/db"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"

	odm_model "gitea.dev/models/odm"

	_ "gitea.dev/models/odm"
)

// Index renders the ODM workspace homepage.
func Index(ctx *context.Context) {
	ctx.HTML(http.StatusOK, "odm/index")
}

type ProductListItem struct {
	Repository *repo_model.Repository
	ProductID  int64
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
	// 根据 Repository ID 查询对应的 ODM 产品记录。
	productIDs := make(map[int64]int64)
	repoIDs := make([]int64, 0, len(repos))

	for _, repo := range repos {
		repoIDs = append(repoIDs, repo.ID)
	}

	if len(repoIDs) > 0 {
		products := make([]*odm_model.Product, 0)

		err := db.GetEngine(ctx).
			In("repo_id", repoIDs).
			Find(&products)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}

		for _, product := range products {
			productIDs[product.RepoID] = product.ID
		}
	}

	items := make([]ProductListItem, 0, len(repos))

	for _, repo := range repos {
		productID, exists := productIDs[repo.ID]
		if !exists {
			continue
		}

		items = append(items, ProductListItem{
			Repository: repo,
			ProductID:  productID,
		})
	}

	ctx.Data["Products"] = items

	ctx.Data["Page"] = context.NewPagerBuilder(ctx).
		TotalCount(count).
		PerPageLimit(pageSize).
		CurPage(page).
		Build()

	ctx.HTML(http.StatusOK, templates.TplName("odm/product_list"))
}
