// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package sop

import "errors"

const Version = "1"

type IssueType struct {
	Code string
	Name string
}

type Item struct {
	Code        string
	TypeCode    string
	TypeName    string
	Title       string
	Description string
	Acceptance  string
	Required    bool
}

type Stage struct {
	Code  string
	Name  string
	Items []Item
}

type Template struct {
	Code             string
	Name             string
	Version          string
	RequiresBaseline bool
	Stages           []Stage
}

func IssueTypes() []IssueType {
	return []IssueType{
		{Code: "REQUIREMENT", Name: "需求确认"},
		{Code: "SOLUTION_DESIGN", Name: "方案设计"},
		{Code: "FORMULA_SAMPLE", Name: "配方打样"},
		{Code: "PACKAGING", Name: "包材研发"},
		{Code: "VALIDATION", Name: "样品验证"},
		{Code: "CUSTOMER_CONFIRM", Name: "客户确认"},
		{Code: "CHANGE_REVIEW", Name: "变更审核"},
		{Code: "RELEASE", Name: "工程定版与发布"},
	}
}

func Templates() []Template {
	return []Template{
		{Code: "NEW_PRODUCT", Name: "全新产品开发", Version: Version, Stages: []Stage{
			{Code: "REQUIREMENTS", Name: "需求与方案", Items: []Item{
				{Code: "REQUIREMENT_CONFIRM", TypeCode: "REQUIREMENT", Title: "确认客户需求", Acceptance: "需求、责任人及目标交期明确", Required: true},
				{Code: "SOLUTION", TypeCode: "SOLUTION_DESIGN", Title: "完成产品方案", Acceptance: "目标规格、组成与样品要求明确"},
			}},
			{Code: "DEVELOPMENT", Name: "研发与打样", Items: []Item{
				{Code: "FORMULA_SAMPLE", TypeCode: "FORMULA_SAMPLE", Title: "完成配方打样", Acceptance: "样品及试验结果可追溯"},
				{Code: "PACKAGING_SAMPLE", TypeCode: "PACKAGING", Title: "完成包材研发打样", Acceptance: "结构、外观及包材样品验证有记录"},
			}},
			{Code: "VALIDATION", Name: "验证与确认", Items: []Item{
				{Code: "SAMPLE_VALIDATION", TypeCode: "VALIDATION", Title: "完成样品验证", Acceptance: "验证结论及问题处理有依据"},
				{Code: "CUSTOMER_CONFIRM", TypeCode: "CUSTOMER_CONFIRM", Title: "取得客户确认", Acceptance: "客户确认内容及版本明确"},
			}},
			{Code: "RELEASE", Name: "定版与发布", Items: []Item{
				{Code: "FORMAL_RELEASE", TypeCode: "RELEASE", Title: "完成工程定版与发布", Acceptance: "审核通过的组成和工程资料形成正式版本", Required: true},
			}},
		}},
		{Code: "CUSTOMIZE_PRODUCT", Name: "已有产品定制调整", Version: Version, RequiresBaseline: true, Stages: []Stage{
			{Code: "BASELINE", Name: "基线与差异", Items: []Item{
				{Code: "BASELINE_REQUIREMENT", TypeCode: "REQUIREMENT", Title: "确认产品基线与差异需求", Acceptance: "既有产品、指定正式版本和差异需求明确", Required: true},
			}},
			{Code: "ADJUSTMENT", Name: "实施调整", Items: []Item{
				{Code: "IMPLEMENT_CHANGE", TypeCode: "SOLUTION_DESIGN", Title: "在工作分支实施调整", Acceptance: "调整仅进入指定工作分支，原因有记录"},
			}},
			{Code: "VALIDATION", Name: "验证与确认", Items: []Item{
				{Code: "CHANGE_VALIDATION", TypeCode: "VALIDATION", Title: "完成变更验证", Acceptance: "调整结果符合差异需求"},
				{Code: "CUSTOMER_CONFIRM", TypeCode: "CUSTOMER_CONFIRM", Title: "取得客户确认", Acceptance: "客户确认对应具体变更与版本"},
			}},
			{Code: "RELEASE", Name: "审核与发布", Items: []Item{
				{Code: "CHANGE_REVIEW", TypeCode: "CHANGE_REVIEW", Title: "完成变更申请审核", Acceptance: "审核记录与实际变更SHA一致", Required: true},
				{Code: "FORMAL_RELEASE", TypeCode: "RELEASE", Title: "发布定制正式版本", Acceptance: "正式版本固定到批准的提交", Required: true},
			}},
		}},
	}
}

func Get(code string) (Template, error) {
	for _, template := range Templates() {
		if template.Code == code {
			return template, nil
		}
	}
	return Template{}, errors.New("unknown SOP template")
}

func IsType(code string) bool {
	for _, issueType := range IssueTypes() {
		if issueType.Code == code {
			return true
		}
	}
	return false
}
