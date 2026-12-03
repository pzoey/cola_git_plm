// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/http"
	"time"

	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const tplAdminUIKit templates.TplName = "admin/odm/ui_kit"

// uiKitAttachment mirrors the fields the attachment_list component reads.
type uiKitAttachment struct {
	ID           int64
	Name         string
	Size         int64
	UploaderName string
	CreatedAt    time.Time
}

// uiKitRow is one fixed row of the sample compact list.
type uiKitRow struct {
	Name    string
	Code    string
	Country string
	Contact string
}

// AdminUIKit renders every ODM front-end component with fixed sample data so
// administrators can check them in light and dark themes. It reads nothing
// from the database and writes nothing.
func AdminUIKit(ctx *context.Context) {
	now := time.Now()
	day := func(offset int) time.Time {
		return time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, time.Local).AddDate(0, 0, offset)
	}

	ctx.Data["Title"] = "ODM 组件样板"
	ctx.Data["PageIsAdminODMUIKit"] = true

	ctx.Data["UIKitRows"] = []*uiKitRow{
		{Name: "示例客户 A", Code: "CUS-0001", Country: "中国", Contact: "张三"},
		{Name: "示例客户 B", Code: "CUS-0002", Country: "越南", Contact: "李四"},
		{Name: "示例客户 C", Code: "CUS-0003", Country: "美国", Contact: ""},
	}
	listURL := setting.AppSubURL + "/-/admin/odm/ui-kit"
	ctx.Data["ListGrid"] = odm_service.BuildListGrid(ctx, odm_service.ListGridOptions{
		Code: "ui_kit", Action: listURL, Query: ctx.Req.URL.Query(),
	})
	ctx.Data["ListToolbar"] = &listToolbar{
		Placeholder: "搜索示例名称或编码",
		SearchSelect: &listToolbarSelect{
			Name: "status", Label: "筛选状态", AllLabel: "全部状态", Value: ctx.FormString("status"),
			Options: []odm_service.SchemaOption{{Value: "enabled", Label: "启用"}},
		},
		ModalActions: []listToolbarModal{{Target: "#odm-ui-kit-list-dialog", Label: "示例弹窗", Icon: "octicon-plus"}},
	}
	page := max(ctx.FormInt("page"), 1)
	ctx.Data["ListPager"] = newListPager(ctx, "ui_kit", "page", 45, page, resolveListPageSize(ctx, "ui_kit"))

	ctx.Data["UIKitTodos"] = []*odm_service.TodoItemView{
		{Title: "确认样品包装方案", Href: "/-/admin/odm/ui-kit#odm-ui-kit-todo", Meta: "示例线索 · 示例客户 A", Status: "进行中", DueText: "截止 " + day(-2).Format("2006-01-02"), Overdue: true},
		{Title: "提交报价单", Href: "/-/admin/odm/ui-kit#odm-ui-kit-todo", Meta: "示例工作事项", Status: "待处理", DueText: "截止 " + day(3).Format("2006-01-02")},
		{Title: "整理客户反馈", Href: "/-/admin/odm/ui-kit#odm-ui-kit-todo", Status: "待处理"},
	}

	year, month := odm_service.ParseCalendarMonth(ctx.FormTrim("cal"), now)
	events := []*odm_service.CalendarEvent{
		{Date: day(-2), Title: "确认样品包装方案", Href: "/-/admin/odm/ui-kit#odm-ui-kit-calendar", Kind: "task", KindLabel: "任务截止"},
		{Date: day(3), Title: "提交报价单", Href: "/-/admin/odm/ui-kit#odm-ui-kit-calendar", Kind: "requirement", KindLabel: "预计完成"},
		{Date: day(3), Title: "示例线索预计成交", Href: "/-/admin/odm/ui-kit#odm-ui-kit-calendar", Kind: "lead", KindLabel: "预计成交"},
	}
	ctx.Data["UIKitCalendar"] = odm_service.BuildCalendarView(year, month, events, now)
	ctx.Data["UIKitCalendarNavBase"] = setting.AppSubURL + "/-/admin/odm/ui-kit?"

	ctx.Data["UIKitAttachments"] = []*uiKitAttachment{
		{ID: 1, Name: "示例规格书.pdf", Size: 245760, UploaderName: "张三", CreatedAt: day(-5)},
		{ID: 2, Name: "示例包装图.png", Size: 1048576, UploaderName: "李四", CreatedAt: day(-1)},
	}
	ctx.Data["UIKitFollowupTime"] = day(-1)
	ctx.Data["UIKitFormError"] = "示例错误：请填写进展内容。"

	ctx.HTML(http.StatusOK, tplAdminUIKit)
}
