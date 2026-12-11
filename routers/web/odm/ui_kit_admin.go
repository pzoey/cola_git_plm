// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/http"
	"time"

	odm_model "gitea.dev/models/odm"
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
	ctx.Data["ExampleBusinessExecutionTasks"] = []odm_service.BusinessTaskSideRow{
		{Title: "确认客户目标", Status: "待处理", Assignee: "张三"},
	}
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
	ctx.Data["UIKitApprovalShell"] = uiKitApprovalShell(day(-1).Format("2006-01-02 15:04"))
	ctx.Data["UIKitSteps"] = []map[string]any{
		{"Index": 1, "Title": "基本信息", "State": "done", "Href": "#odm-ui-kit-steps"},
		{"Index": 2, "Title": "客户需求与商务条款", "State": "current"},
		{"Index": 3, "Title": "首批工作事项", "State": "pending"},
	}
	ctx.Data["UIKitCategoryExt"], ctx.Data["UIKitCategoryProcess"], ctx.Data["UIKitPeople"] = uiKitCategoryFields(day(0).Format("2006-01-02"))

	ctx.HTML(http.StatusOK, tplAdminUIKit)
}

// uiKitApprovalShell is the fixed sample of the three-part approval page:
// a header on its second step, a sections_v1 document and the action area
// of a normal approver (approve, return, transfer, add-sign).
func uiKitApprovalShell(submitted string) *approvalShellView {
	return &approvalShellView{
		InstanceID: 1, Eyebrow: "我的审批", BackURL: "#odm-ui-kit-approval",
		Title: "示例机会点立项", StatusText: "审批中", StatusTone: "pending",
		Meta: []approvalShellMeta{
			{Label: "业务对象", Value: "机会点"}, {Label: "发起人", Value: "张三"},
			{Label: "提交时间", Value: submitted}, {Label: "流程版本", Value: "v2"},
		},
		Nodes: []approvalShellNode{
			{Title: "发起", People: "张三", State: "done", StateText: submitted},
			{Title: "部门负责人", People: "李四", State: "done", StateText: "已同意"},
			{Title: "总经理", People: "王五", State: "current", StateText: "审批中"},
		},
		History: []approvalShellHistory{
			{Time: submitted, ActionText: "提交", Operator: "张三"},
			{Time: submitted, ActionText: "同意", Operator: "李四", Comment: "示例意见：同意立项。"},
		},
		HistoryOpen: true,
		Renderer:    odm_service.ApprovalSnapshotRendererSectionsV1,
		Snapshot: &odm_service.ApprovalSnapshot{
			DocumentType: odm_service.ApprovalSnapshotDocumentSections, SchemaVersion: odm_service.ApprovalSnapshotSchemaVersion,
			CapturedAt: submitted,
			Document: odm_service.ApprovalSnapshotDocument{
				Title: "示例机会点立项", Code: "PRJ-0001", Subtitle: "示例客户 A",
				Sections: []*odm_service.ApprovalSnapshotSection{
					{Title: "基本信息", Fields: []*odm_service.ApprovalSnapshotField{
						{Label: "客户", Value: "示例客户 A"}, {Label: "预计金额", Value: "￥120,000.00"},
						{Label: "产品品类", Value: ""}, {Label: "说明", Value: "示例说明：样品阶段，需确认包装。", Wide: true},
					}},
					{Title: "团队", Table: &odm_service.ApprovalSnapshotTable{
						Columns: []string{"成员", "角色"},
						Rows:    [][]string{{"张三", "负责人"}, {"李四", "成员"}},
					}},
				},
			},
			Attachments: []*odm_service.ApprovalSnapshotAttachment{{ID: 1, UUID: "sample", Name: "示例规格书.pdf", Size: 245760}},
		},
		Actions: approvalShellActions{
			Any: true, Approve: true, Return: true, Transfer: true, AddSign: true,
			CurrentNode: "总经理", FormAction: "#odm-ui-kit-approval", TraceID: "sample", RequestID: "sample", Version: 1,
			ApproveLabel: "同意", ReturnLabel: "不同意 · 退回",
			ApproveConfirm: "示例：确认同意？", ReturnConfirm: "示例：确认退回？",
		},
	}
}

// uiKitCategoryFields is the fixed sample of requirement_category_fields:
// two categories, each with one initiation field and one planned action item.
func uiKitCategoryFields(today string) ([]*odm_service.RequirementExtFormSection, []*odm_service.ProcessFormSection, []odm_service.ProjectTeamPerson) {
	ext := []*odm_service.RequirementExtFormSection{
		{CategoryID: 1, CategoryName: "示例分类 A", SchemaVersion: 1, Fields: []*odm_service.SchemaFormField{
			{Key: "sample_note", Name: "ext.1.sample_note", ID: "odm-ui-kit-ext-note", Label: "示例发起字段", Control: "text", MaxLength: 100, Required: true},
		}},
		{CategoryID: 2, CategoryName: "示例分类 B", SchemaVersion: 1, Fields: []*odm_service.SchemaFormField{
			{Key: "sample_date", Name: "ext.2.sample_date", ID: "odm-ui-kit-ext-date", Label: "示例日期字段", Control: "date"},
		}},
	}
	taskTypes := []*odm_model.TaskType{{ID: 1, Name: "示例任务分类"}}
	process := []*odm_service.ProcessFormSection{
		{CategoryID: 1, TemplateID: 1, Version: 1, Name: "示例模板 A", TaskTypes: taskTypes, ManualLimit: 3, NextManualIndex: 1, Today: today,
			Rows: []*odm_service.ProcessFormRow{
				{Key: "sample_a1", Include: true, Title: "确认样品包装方案", TaskTypeName: "示例任务分类", SortOrder: 10, StartDate: today, DueDate: today, Conditions: []string{"示例启动条件"}},
			}},
		{CategoryID: 2, TemplateID: 2, Version: 1, Name: "示例模板 B", TaskTypes: taskTypes, ManualLimit: 3, NextManualIndex: 1, Today: today,
			Rows: []*odm_service.ProcessFormRow{
				{Key: "sample_b1", Include: true, Title: "提交报价单", TaskTypeName: "示例任务分类", SortOrder: 10, StartDate: today, DueDate: today},
			}},
	}
	people := []odm_service.ProjectTeamPerson{
		{ID: 1, Name: "张三", Login: "zhangsan", IsOwner: true, Available: true},
		{ID: 2, Name: "李四", Login: "lisi", Available: true},
	}
	return ext, process, people
}
