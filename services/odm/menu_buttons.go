// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	odm_model "gitea.dev/models/odm"
)

// menuButtonSortBase keeps button rows after every group and page in the
// flat sort order; inside one page the buttons keep their declared order.
const menuButtonSortBase = 1000

// menuButton is one operation of a page: action becomes the last part of the
// permission identifier odm:<page>:<action>.
type menuButton struct {
	Action string
	Name   string
}

// registerMenuButtons adds the buttons of one page. The code of a button row
// is its permission identifier, so the unique code also keeps the identifier
// unique.
func registerMenuButtons(pageCode string, buttons ...menuButton) {
	for i, button := range buttons {
		perms := "odm:" + pageCode + ":" + button.Action
		RegisterMenuResource(MenuResourceDefinition{
			Code:         perms,
			Name:         button.Name,
			ParentCode:   pageCode,
			ComponentKey: odm_model.MenuComponentButton,
			SortOrder:    menuButtonSortBase + i,
			MenuType:     odm_model.MenuTypeButton,
			Perms:        perms,
		})
	}
}

func init() {
	// Only operations with a real route are registered. Viewing and
	// downloading stay governed by the page grant and the data permission.
	// The approval page is left out on purpose: approving is authorized by the
	// approval task assignment.
	registerMenuButtons("project",
		menuButton{"add", "新增机会点"},
		menuButton{"edit", "编辑机会点资料"},
		menuButton{"advance", "推进机会点阶段"},
		menuButton{"order-add", "添加订单"},
		menuButton{"order-edit", "编辑订单"},
		menuButton{"order-delivery", "登记实际发货"},
		menuButton{"order-payment", "登记收款"},
		menuButton{"order-print", "打印订单确认单"},
		menuButton{"attachment-upload", "上传机会点附件"},
		menuButton{"log-add", "新增跟进记录"},
		menuButton{"milestone-add", "新增里程碑"},
		menuButton{"milestone-complete", "标记里程碑完成"},
		menuButton{"product-remove", "取消产品关联"},
		menuButton{"owner-change", "变更机会点负责人"},
		menuButton{"export", "导出机会点"},
	)
	registerMenuButtons("mail",
		menuButton{"contact-match", "确认邮件匹配的客户联系人"},
		menuButton{"lead-link", "关联或解除邮件线索"},
		menuButton{"lead-capture", "将所选邮件内容归入线索"},
		menuButton{"demand-extract", "用 AI 提取邮件需求"},
		menuButton{"ai-read", "用 AI 翻译和摘要邮件"},
		menuButton{"lead-recommend", "用 AI 推荐邮件关联线索"},
		menuButton{"draft", "保存和丢弃邮件草稿"},
		menuButton{"ai-reply", "用 AI 拟写邮件回复"},
		menuButton{"organize", "标记和整理本地邮件"},
	)
	registerMenuButtons("lead",
		menuButton{"add", "新建线索"},
		menuButton{"edit", "编辑线索"},
		menuButton{"delete", "删除线索"},
		menuButton{"followup-add", "新增线索跟进"},
		menuButton{"requirement-link", "关联或移出工作事项"},
		menuButton{"export", "导出线索"},
		menuButton{"owner-change", "变更线索负责人"},
	)
	registerMenuButtons("requirement",
		menuButton{"add", "登记工作事项"},
		menuButton{"edit", "编辑工作事项"},
		menuButton{"followup-add", "新增工作事项跟进"},
		menuButton{"lead-link", "归属或移出线索"},
		menuButton{"export", "导出工作事项"},
	)
	registerMenuButtons("task",
		menuButton{"add", "新建任务"},
		menuButton{"edit", "编辑任务"},
		menuButton{"assign", "指派任务"},
		menuButton{"complete", "完成任务"},
		menuButton{"cancel", "取消任务"},
		menuButton{"release", "正式下达任务"},
		menuButton{"issue-create", "创建关联 Issue"},
		menuButton{"export", "导出任务"},
	)
	// Organization user page: maintaining departments, people and accounts,
	// and the resignation handover. Token, digital employee and DingTalk
	// provisioning stay limited to site administrators.
	registerMenuButtons("admin_users",
		menuButton{"manage", "维护部门、人员与账户"},
		menuButton{"resign", "办理离职"},
		menuButton{"transfer", "办理调动"},
		menuButton{"confirm-department", "确认钉钉主部门与负责人"},
	)
	// T33 ORG-04: create, edit, enable, disable and delete organization share rules.
	registerMenuButtons("admin_org_share",
		menuButton{"manage", "维护组织共享规则"},
	)
	registerMenuButtons("customer",
		menuButton{"add", "新增客户"},
		menuButton{"edit", "编辑客户资料"},
		menuButton{"status", "启用或停用客户"},
		menuButton{"delete", "删除客户"},
		menuButton{"owner-change", "变更客户负责人"},
		menuButton{"team-manage", "管理客户团队"},
		menuButton{"export", "导出客户"},
		menuButton{"import", "导入客户"},
		menuButton{"contact-manage", "维护客户联系人"},
	)
	registerMenuButtons("brand",
		menuButton{"add", "新增品牌"},
		menuButton{"edit", "编辑品牌"},
		menuButton{"status", "启用或停用品牌"},
		menuButton{"delete", "删除品牌"},
		menuButton{"export", "导出品牌"},
	)
	registerMenuButtons("product",
		menuButton{"add", "新建、升级或复制产品"},
		menuButton{"edit", "编辑产品信息"},
		menuButton{"version-edit", "编辑版本信息"},
		menuButton{"start-development", "产品开始开发（建立工程仓库）"},
		menuButton{"confirm-scheme", "确认方案"},
		menuButton{"start-scheme-development", "方案开始开发（绑定工程分支）"},
		menuButton{"price-tier", "维护价格档"},
		menuButton{"workspace-edit", "编辑工程资料"},
		menuButton{"bom-edit", "编辑 BOM"},
		menuButton{"commit", "提交工程变更"},
		menuButton{"release-create", "发起正式发布"},
		menuButton{"release-approve", "审批正式发布"},
		menuButton{"material-add", "产品页添加物料"},
		menuButton{"inquiry-add", "产品页发起询价"},
		menuButton{"export", "导出产品"},
	)
	registerMenuButtons("material",
		menuButton{"add", "新增物料"},
		menuButton{"edit", "编辑物料"},
		menuButton{"purchase-price", "查看和维护采购价、保质期、最小采购量、贮存条件"},
		menuButton{"status", "启用或停用物料"},
		menuButton{"delete", "删除物料"},
		menuButton{"album-edit", "上传和维护相册"},
		menuButton{"album-delete", "删除相册图片或视频"},
		menuButton{"inquiry-add", "发起询价"},
		menuButton{"inquiry-quote", "维护询价供应商与报价"},
		menuButton{"inquiry-close", "完成或重新开启询价"},
		menuButton{"export", "导出物料"},
		menuButton{"import", "导入物料"},
	)
	registerMenuButtons("supplier",
		menuButton{"add", "新增供应商"},
		menuButton{"edit", "编辑供应商"},
		menuButton{"status", "启用或停用供应商"},
		menuButton{"delete", "删除供应商"},
		menuButton{"import", "导入供应商"},
		menuButton{"export", "导出供应商"},
	)
	registerMenuButtons("order",
		menuButton{"export", "导出订单"},
	)
	registerMenuButtons("print_template",
		menuButton{"add", "新建打印模板"},
		menuButton{"edit", "编辑打印模板"},
		menuButton{"status", "启用或停用打印模板"},
		menuButton{"delete", "删除打印模板"},
	)
	registerMenuButtons("category",
		menuButton{"add", "新增分类"},
		menuButton{"edit", "编辑分类"},
		menuButton{"status", "启用或停用分类"},
		menuButton{"export", "导出分类"},
	)
	// Configuration pages in the system group.
	registerMenuButtons("requirement_type",
		menuButton{"save", "新增或保存工作事项类型"},
		menuButton{"init", "安装或补齐美源工作事项配置"},
	)
	registerMenuButtons("requirement_followup_type",
		menuButton{"save", "新增或保存跟进类型"},
	)
	registerMenuButtons("task_type",
		menuButton{"save", "新增或保存任务分类"},
	)
	registerMenuButtons("schema",
		menuButton{"initialize", "补齐标准初始化版本"},
		menuButton{"edit", "新建、保存、预览或删除 Schema 草稿"},
		menuButton{"publish", "发布、启停或切换 Schema 版本"},
	)
	registerMenuButtons("process_template",
		menuButton{"edit", "新建、保存或删除行动项模板草稿"},
		menuButton{"publish", "发布或启停行动项模板版本"},
	)
	registerMenuButtons("lead_stage",
		menuButton{"save", "新增或保存线索阶段"},
	)
	registerMenuButtons("project_type",
		menuButton{"save", "新增或保存机会点类型"},
	)
	registerMenuButtons("project_stage",
		menuButton{"edit", "维护机会点阶段、条件与推进填写项"},
	)
	registerMenuButtons("approval_flow",
		menuButton{"add", "新增审批流程版本"},
		menuButton{"status", "启用或停用审批流程"},
	)
}
