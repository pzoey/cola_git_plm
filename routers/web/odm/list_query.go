// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/url"
	"strings"

	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
)

// Cookies remember the last list filter so a detail breadcrumb can return
// to the same keyword, status, scope and page. They are not permission data.
const (
	listReturnCookieCustomers = "odm_list_customers"
	listReturnCookieMaterials = "odm_list_materials"
	listReturnCookieProjects  = "odm_list_projects"
	listReturnCookieLeads     = "odm_list_leads"
	listReturnCookieWorkItems = "odm_list_work_items"
	listReturnCookieTasks     = "odm_list_tasks"
	listReturnCookieBrands    = "odm_list_brands"
	listReturnCookieOrders    = "odm_list_orders"
	listReturnCookieSuppliers = "odm_list_suppliers"
	listReturnCookieCategory  = "odm_list_categories"
	listReturnCookieAttribute = "odm_list_attributes"
	listReturnCookieProducts  = "odm_list_products"
	listReturnCookieMaxAge    = 7 * 24 * 60 * 60
	listReturnCookieMaxBytes  = 2048
)

var allowedListQueryKeys = map[string]bool{
	"q":              true,
	"page":           true,
	"limit":          true,
	"status":         true,
	"stage":          true,
	"scope":          true,
	"inquiry_status": true,
	"sort":           true,
	"customer_id":    true,
}

func rememberListQuery(ctx *context.Context, path, cookieName string) {
	if ctx == nil || cookieName == "" {
		return
	}
	assignListFilterURLs(ctx, path)
	raw := encodeListQuery(ctx.Req.URL.Query())
	if raw == "" {
		ctx.DeleteSiteCookie(cookieName)
		return
	}
	ctx.SetSiteCookie(cookieName, raw, listReturnCookieMaxAge)
}

// assignListFilterURLs sets ListClearURL (no filters) and ListFirstPageURL
// (current filters without page) for empty-state links. path is unused when
// ctx.Link already points at the list; pass an explicit path if needed.
func assignListFilterURLs(ctx *context.Context, path string) {
	if ctx == nil {
		return
	}
	base := setting.AppSubURL + path
	if path == "" {
		base = ctx.Link
	}
	ctx.Data["ListClearURL"] = base
	values := url.Values{}
	if ctx.Req != nil && ctx.Req.URL != nil {
		values = ctx.Req.URL.Query()
	}
	values.Del("page")
	raw := encodeListQuery(values)
	if raw == "" {
		ctx.Data["ListFirstPageURL"] = base
	} else {
		ctx.Data["ListFirstPageURL"] = base + "?" + raw
	}
	values.Del("q")
	withoutKeyword := encodeListQuery(values)
	if withoutKeyword == "" {
		ctx.Data["ListKeywordClearURL"] = base
	} else {
		ctx.Data["ListKeywordClearURL"] = base + "?" + withoutKeyword
	}
}

func assignListReturnURL(ctx *context.Context, path, cookieName string) {
	if ctx == nil {
		return
	}
	ctx.Data["ListReturnURL"] = listReturnURL(ctx, path, cookieName)
}

func listReturnURL(ctx *context.Context, path, cookieName string) string {
	href := setting.AppSubURL + path
	if ctx == nil || cookieName == "" {
		return href
	}
	raw := sanitizeListQuery(ctx.GetSiteCookie(cookieName))
	if raw == "" {
		return href
	}
	return href + "?" + raw
}

func encodeListQuery(values url.Values) string {
	kept := url.Values{}
	for key, vs := range values {
		if !allowedListQueryKeys[key] && !isListGridParam(key) {
			continue
		}
		for _, v := range vs {
			v = strings.TrimSpace(v)
			if v != "" {
				kept.Add(key, v)
			}
		}
	}
	raw := kept.Encode()
	if len(raw) > listReturnCookieMaxBytes {
		return ""
	}
	return raw
}

func sanitizeListQuery(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, "\r\n") {
		return ""
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return ""
	}
	return encodeListQuery(values)
}
