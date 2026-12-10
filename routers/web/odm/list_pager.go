// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/url"
	"strconv"
	"strings"

	user_model "gitea.dev/models/user"
	"gitea.dev/modules/paginator"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
)

// listPageSizeDefault is the page size of every ODM grid until the user
// picks another one.
const listPageSizeDefault = 20

// listPageSizeOptions are the page sizes offered by the bottom pager.
var listPageSizeOptions = []int{10, 20, 50, 100}

// listPageCodes names every grid that stores a personal page size under the
// user_setting key odm.list.<code>.page_size. A list page uses its own code;
// all tables of one detail page share the detail page's code.
var listPageCodes = map[string]bool{
	// stand-alone lists
	"customer": true, "material": true, "lead": true, "task": true, "order": true, "packing": true,
	"project": true, "requirement": true, "brand": true, "supplier": true,
	"category": true, "product": true, "print_template": true,
	"schema": true, "process_template": true, "approval_flow": true,
	"my_approval": true, "workspace_history": true,
	"product_wizard": true, "dictionary_item": true, "org_pending": true, "org_exception": true, "org_share": true,
	// detail pages: every table of the page shares one size
	"customer_detail": true, "lead_detail": true, "requirement_detail": true,
	"project_detail": true, "product_detail": true, "material_detail": true,
	"order_detail": true, "workspace_detail": true, "commit_workspace": true,
	"task_detail": true, "approval_detail": true, "product_change_detail": true,
	// component sample page
	"ui_kit": true,
}

// listPageSizeKey is the user_setting key of a grid's page size. It is a
// personal display preference, not a permission.
func listPageSizeKey(code string) string {
	return "odm.list." + code + ".page_size"
}

func validListPageSize(n int) bool {
	for _, size := range listPageSizeOptions {
		if size == n {
			return true
		}
	}
	return false
}

// resolveListPageSize returns the page size of a grid: a valid URL limit wins
// over the saved personal value, which wins over the default of 20.
func resolveListPageSize(ctx *context.Context, code string) int {
	if n := ctx.FormInt("limit"); validListPageSize(n) {
		return n
	}
	if ctx.Doer != nil {
		if raw, err := user_model.GetUserSetting(ctx, ctx.Doer.ID, listPageSizeKey(code)); err == nil && raw != "" {
			if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && validListPageSize(n) {
				return n
			}
		}
	}
	return listPageSizeDefault
}

// listPageNum reads the page number of the named query parameter.
func listPageNum(ctx *context.Context, param string) int {
	if n := ctx.FormInt(param); n > 0 {
		return n
	}
	return 1
}

// ListPageLink is one entry of the page number strip.
type ListPageLink struct {
	Num     int
	URL     string
	Current bool
	Gap     bool
}

// ListPager is published for odm/components/list_pagination. Param is the
// query parameter that carries the page number ("page", or a table specific
// name when one page holds several grids).
type ListPager struct {
	Code       string
	Param      string
	Size       int
	Sizes      []int
	Total      int64
	Current    int
	TotalPages int
	HasPrev    bool
	HasNext    bool
	FirstURL   string
	PrevURL    string
	NextURL    string
	LastURL    string
	Links      []ListPageLink
	// RedirectTo is where the page size form returns to; the handler drops
	// every page parameter and adds the new limit.
	RedirectTo string

	query url.Values
	path  string
}

func (p *ListPager) pageURL(n int) string {
	q := url.Values{}
	for key, values := range p.query {
		q[key] = append([]string(nil), values...)
	}
	if n <= 1 {
		q.Del(p.Param)
	} else {
		q.Set(p.Param, strconv.Itoa(n))
	}
	if encoded := q.Encode(); encoded != "" {
		return p.path + "?" + encoded
	}
	return p.path
}

// newListPager builds the bottom pager of one grid. total is the row count of
// the whole result, page the requested page number.
func newListPager(ctx *context.Context, code, param string, total int64, page, size int) *ListPager {
	if !validListPageSize(size) {
		size = listPageSizeDefault
	}
	if param == "" {
		param = "page"
	}
	p := &ListPager{
		Code:       code,
		Param:      param,
		Size:       size,
		Sizes:      listPageSizeOptions,
		Total:      total,
		RedirectTo: setting.AppSubURL + ctx.Req.URL.RequestURI(),
		query:      ctx.Req.URL.Query(),
		path:       setting.AppSubURL + ctx.Req.URL.EscapedPath(),
	}
	pg := paginator.New(int(min(total, int64(1<<30))), size, page, 5)
	p.Current = pg.Current()
	p.TotalPages = max(pg.TotalPages(), 1)
	p.HasPrev = p.Current > 1
	p.HasNext = p.Current < p.TotalPages
	p.FirstURL = p.pageURL(1)
	p.PrevURL = p.pageURL(p.Current - 1)
	p.NextURL = p.pageURL(p.Current + 1)
	p.LastURL = p.pageURL(p.TotalPages)
	if p.TotalPages > 1 {
		for _, item := range pg.Pages() {
			if item.Num() < 0 {
				p.Links = append(p.Links, ListPageLink{Gap: true})
				continue
			}
			p.Links = append(p.Links, ListPageLink{Num: item.Num(), URL: p.pageURL(item.Num()), Current: item.IsCurrent()})
		}
	}
	return p
}

// publishListPager stores the pager of a stand-alone list page as ListPager.
func publishListPager(ctx *context.Context, code string, total int64, page, size int) *ListPager {
	p := newListPager(ctx, code, "page", total, page, size)
	ctx.Data["ListPager"] = p
	return p
}

// paginateList cuts one page out of an already loaded slice and builds its
// pager. The page comes from the named query parameter and is clamped into
// range, so a stale link never shows an empty page.
func paginateList[T any](ctx *context.Context, code, param string, items []T) ([]T, *ListPager) {
	size := resolveListPageSize(ctx, code)
	pager := newListPager(ctx, code, param, int64(len(items)), listPageNum(ctx, param), size)
	start := min((pager.Current-1)*size, len(items))
	end := min(start+size, len(items))
	return items[start:end], pager
}

// ListPageSizeSave stores the personal page size of one grid and returns to
// the first page of the list that asked for it. It is a display preference of
// the signed-in user, not a button permission.
func ListPageSizeSave(ctx *context.Context) {
	code := ctx.PathParam("code")
	fallback := setting.AppSubURL + "/odm"
	if !listPageCodes[code] {
		ctx.NotFound()
		return
	}
	redirectTo := ctx.FormString("redirect_to")
	size, _ := strconv.Atoi(strings.TrimSpace(ctx.FormString("limit")))
	if !validListPageSize(size) {
		ctx.Flash.Error("每页条数只能选 10、20、50 或 100")
		ctx.RedirectToCurrentSite(redirectTo, fallback)
		return
	}
	if err := user_model.SetUserSetting(ctx, ctx.Doer.ID, listPageSizeKey(code), strconv.Itoa(size)); err != nil {
		ctx.Flash.Error("每页条数保存失败，请稍后重试")
		ctx.RedirectToCurrentSite(redirectTo, fallback)
		return
	}
	target := redirectTo
	if u, err := url.Parse(redirectTo); err == nil && redirectTo != "" {
		q := u.Query()
		for key := range q {
			if key == "page" || strings.HasSuffix(key, "_page") {
				q.Del(key)
			}
		}
		q.Set("limit", strconv.Itoa(size))
		u.RawQuery = q.Encode()
		target = u.String()
	}
	ctx.RedirectToCurrentSite(target, fallback)
}
