package odm

import (
	"net/http"
	"strconv"
	"time"

	odm_model "gitea.dev/models/odm"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"

	_ "gitea.dev/models/odm"
)

// reportApprovalResult turns the create outcome into a page message: a pending
// record is not visible yet, and a duplicate submit created nothing new.
func reportApprovalResult(ctx *context.Context, success string, result *odm_service.ApprovalCreateResult) {
	switch {
	case result == nil:
		ctx.Flash.Success(success)
	case result.Duplicate:
		ctx.Flash.Info("该表单已提交过，未重复创建（审批编号 " + strconv.FormatInt(result.InstanceID, 10) + "）")
	case result.Pending:
		ctx.Flash.Info("已提交审批，审批编号 " + strconv.FormatInt(result.InstanceID, 10) + "，审批通过后生效")
	default:
		ctx.Flash.Success(success)
	}
}

// reportApprovalStatus reports the create outcome of a business object whose
// service returns the stored row instead of an ApprovalCreateResult. A pending
// row stays invisible to other users until the approval passes, so the two
// cases must not show the same message.
func reportApprovalStatus(ctx *context.Context, success string, approved bool) {
	if approved {
		ctx.Flash.Success(success)
		return
	}
	ctx.Flash.Info("已提交审批，审批通过后正式生效，审批期间不能修改或删除")
}

// Index renders the ODM workspace homepage.
func Index(ctx *context.Context) {
	data, err := odm_service.GetWorkbenchData(ctx, ctx.Doer)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	year, month := odm_service.ParseCalendarMonth(ctx.FormTrim("cal"), time.Now())
	calendar, calErr := odm_service.LoadWorkbenchCalendar(ctx, ctx.Doer, year, month)
	if calErr != nil {
		ctx.ServerErrorAuto(calErr)
		return
	}

	ctx.Data["Title"] = "ODM 工作台"
	ctx.Data["PageIsODMWorkbench"] = true
	ctx.Data["Workbench"] = data
	ctx.Data["WorkbenchTodos"] = odm_service.TodoItemsFromTasks(data.Todos, time.Now())
	ctx.Data["WorkbenchCalendar"] = calendar
	ctx.Data["CalendarNavBase"] = setting.AppSubURL + "/odm?"
	ctx.HTML(http.StatusOK, "odm/index")
}

type ProductListItem struct {
	Product    *odm_model.Product
	Repository *repo_model.Repository
	ProductID  int64
}

// ProductList renders the ODM product list.
func ProductList(ctx *context.Context) {
	page := listPageNum(ctx, "page")

	keyword := ctx.FormTrim("q")
	pageSize := resolveListPageSize(ctx, "product")
	// 排序改为列头单列排序（sort=<列> / sort=-<列>）；旧的 recentupdate /
	// newest / alphabetically 不是列名，按默认的最近更新排序。
	grid := productGrid(ctx)

	products, count, err := odm_service.ListProductsWithSpec(ctx, ctx.Doer, keyword, grid.Spec(), page, pageSize)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	repoIDs := make([]int64, 0, len(products))
	for _, product := range products {
		if product.RepoID > 0 {
			repoIDs = append(repoIDs, product.RepoID)
		}
	}

	repos := map[int64]*repo_model.Repository{}
	if len(repoIDs) > 0 {
		repos, err = repo_model.GetRepositoriesMapByIDs(ctx, repoIDs)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
	}

	items := make([]ProductListItem, 0, len(products))
	for _, product := range products {
		items = append(items, ProductListItem{
			Product:    product,
			Repository: repos[product.RepoID],
			ProductID:  product.ID,
		})
	}

	ctx.Data["Title"] = "产品库"
	ctx.Data["Keyword"] = keyword
	ctx.Data["Total"] = count
	ctx.Data["Products"] = items
	publishListPager(ctx, "product", count, page, pageSize)
	batch := publishListBatch(ctx, "product", "/odm/products")
	publishListToolbar(ctx, productToolbar, grid, batch)
	rememberListQuery(ctx, "/odm/products", listReturnCookieProducts)

	ctx.HTML(http.StatusOK, templates.TplName("odm/product_list"))
}
