// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"

	"xorm.io/builder"
)

// Organization share rules (T33 ORG-04). A rule lets the members of the
// target department subtree view the rows owned by the members of the source
// department subtree, for the selected business objects. Rules are view only,
// cannot be granted further, and are read on every query (D10), so disabling
// or deleting a rule takes effect immediately.

// ShareableObject is a business object an organization share rule may select.
type ShareableObject struct {
	Code string
	Name string
}

// ShareableBusinessObjects lists the enabled main objects that declare an
// owner and are not base data (D4).
func ShareableBusinessObjects() []ShareableObject {
	items := make([]ShareableObject, 0)
	for _, def := range ListBusinessObjectDefinitions() {
		if def.ObjectType != odm_model.BusinessObjectTypeMain || def.Ownership == nil || def.Ownership.BaseData || def.Ownership.OwnedBy == nil {
			continue
		}
		items = append(items, ShareableObject{Code: def.Code, Name: def.Name})
	}
	return items
}

func isShareableObject(code string) bool {
	for _, item := range ShareableBusinessObjects() {
		if item.Code == code {
			return true
		}
	}
	return false
}

// OrgShareRuleView is one rule on the admin page.
type OrgShareRuleView struct {
	*odm_model.OrgShareRule
	SourceName  string
	TargetName  string
	ObjectCodes []string
	ObjectNames []string
	UpdatedName string
}

// HasObject reports whether the rule selects an object (used by the edit dialog).
func (v *OrgShareRuleView) HasObject(code string) bool {
	return slices.Contains(v.ObjectCodes, code)
}

// ListOrgShareRules returns every rule with department, object and operator names.
func ListOrgShareRules(ctx context.Context) ([]*OrgShareRuleView, error) {
	var rules []*odm_model.OrgShareRule
	if err := db.GetEngine(ctx).Desc("enabled").Asc("id").Find(&rules); err != nil {
		return nil, err
	}
	items := make([]*OrgShareRuleView, 0, len(rules))
	if len(rules) == 0 {
		return items, nil
	}
	ruleIDs := make([]int64, 0, len(rules))
	deptIDs := make([]int64, 0, len(rules)*2)
	userIDs := make([]int64, 0, len(rules))
	for _, rule := range rules {
		ruleIDs = append(ruleIDs, rule.ID)
		deptIDs = append(deptIDs, rule.SourceDepartmentID, rule.TargetDepartmentID)
		userIDs = append(userIDs, rule.UpdatedBy)
	}
	var objects []*odm_model.OrgShareRuleObject
	if err := db.GetEngine(ctx).In("rule_id", ruleIDs).Asc("id").Find(&objects); err != nil {
		return nil, err
	}
	departments := map[int64]*odm_model.Department{}
	if err := db.GetEngine(ctx).In("id", deptIDs).Find(&departments); err != nil {
		return nil, err
	}
	users := map[int64]*user_model.User{}
	if err := db.GetEngine(ctx).In("id", userIDs).Find(&users); err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, item := range ShareableBusinessObjects() {
		names[item.Code] = item.Name
	}
	byRule := map[int64][]string{}
	for _, object := range objects {
		byRule[object.RuleID] = append(byRule[object.RuleID], object.ObjectCode)
	}
	for _, rule := range rules {
		view := &OrgShareRuleView{OrgShareRule: rule, ObjectCodes: byRule[rule.ID]}
		view.SourceName = orgShareDepartmentName(departments[rule.SourceDepartmentID])
		view.TargetName = orgShareDepartmentName(departments[rule.TargetDepartmentID])
		for _, code := range view.ObjectCodes {
			name := names[code]
			if name == "" {
				name = code + "（已不可共享）"
			}
			view.ObjectNames = append(view.ObjectNames, name)
		}
		if user := users[rule.UpdatedBy]; user != nil {
			view.UpdatedName = user.DisplayName()
		}
		items = append(items, view)
	}
	return items, nil
}

func orgShareDepartmentName(department *odm_model.Department) string {
	switch {
	case department == nil:
		return "（部门已删除）"
	case department.Archived:
		return department.Name + "（已归档）"
	default:
		return department.Name
	}
}

// OrgShareDepartmentOption is one department of the rule dialog.
type OrgShareDepartmentOption struct {
	ID   int64
	Name string
}

// ListOrgShareDepartments lists the non-archived departments for the dialog.
func ListOrgShareDepartments(ctx context.Context) ([]OrgShareDepartmentOption, error) {
	var departments []*odm_model.Department
	if err := db.GetEngine(ctx).Where("archived = ?", false).Asc("sort_order", "id").Find(&departments); err != nil {
		return nil, err
	}
	options := make([]OrgShareDepartmentOption, 0, len(departments))
	for _, department := range departments {
		options = append(options, OrgShareDepartmentOption{ID: department.ID, Name: department.Name})
	}
	return options, nil
}

// OrgShareRuleInput is the submitted dialog.
type OrgShareRuleInput struct {
	Name               string
	SourceDepartmentID int64
	TargetDepartmentID int64
	Enabled            bool
	Description        string
	ObjectCodes        []string
}

// SaveOrgShareRule creates (id 0) or updates a rule and replaces its objects.
func SaveOrgShareRule(ctx context.Context, doer *user_model.User, id int64, input OrgShareRuleInput) error {
	input.Name = strings.TrimSpace(input.Name)
	input.Description = strings.TrimSpace(input.Description)
	if input.Name == "" || utf8.RuneCountInString(input.Name) > 100 || utf8.RuneCountInString(input.Description) > 500 {
		return invalidOrg("请填写规则名称（最多 100 字），说明最多 500 字")
	}
	if input.SourceDepartmentID <= 0 || input.TargetDepartmentID <= 0 {
		return invalidOrg("请选择共享来源部门和目标部门")
	}
	if input.SourceDepartmentID == input.TargetDepartmentID {
		return invalidOrg("来源部门和目标部门不能相同")
	}
	codes := make([]string, 0, len(input.ObjectCodes))
	for _, code := range input.ObjectCodes {
		code = strings.TrimSpace(code)
		if code == "" || slices.Contains(codes, code) {
			continue
		}
		if !isShareableObject(code) {
			return invalidOrg("只能共享已声明归属人的主业务对象，基础资料不可选")
		}
		codes = append(codes, code)
	}
	if len(codes) == 0 {
		return invalidOrg("请至少选择一个共享对象")
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		for _, deptID := range []int64{input.SourceDepartmentID, input.TargetDepartmentID} {
			exists, err := db.GetEngine(ctx).Where("id = ? AND archived = ?", deptID, false).Exist(new(odm_model.Department))
			if err != nil {
				return err
			}
			if !exists {
				return invalidOrg("所选部门不存在或已归档")
			}
		}
		rule := &odm_model.OrgShareRule{
			Name: input.Name, SourceDepartmentID: input.SourceDepartmentID, TargetDepartmentID: input.TargetDepartmentID,
			Enabled: input.Enabled, Description: input.Description, UpdatedBy: doer.ID,
		}
		if id > 0 {
			exists, err := db.GetEngine(ctx).ID(id).Exist(new(odm_model.OrgShareRule))
			if err != nil {
				return err
			}
			if !exists {
				return invalidOrg("共享规则不存在")
			}
			if _, err := db.GetEngine(ctx).ID(id).Cols("name", "source_department_id", "target_department_id", "enabled", "description", "updated_by").Update(rule); err != nil {
				return err
			}
			if _, err := db.GetEngine(ctx).Where("rule_id = ?", id).Delete(new(odm_model.OrgShareRuleObject)); err != nil {
				return err
			}
		} else {
			rule.CreatedBy = doer.ID
			if _, err := db.GetEngine(ctx).Insert(rule); err != nil {
				return err
			}
			id = rule.ID
		}
		objects := make([]*odm_model.OrgShareRuleObject, 0, len(codes))
		for _, code := range codes {
			objects = append(objects, &odm_model.OrgShareRuleObject{RuleID: id, ObjectCode: code})
		}
		_, err := db.GetEngine(ctx).Insert(&objects)
		return err
	})
}

// DeleteOrgShareRule removes a rule and its objects.
func DeleteOrgShareRule(ctx context.Context, id int64) error {
	return db.WithTx(ctx, func(ctx context.Context) error {
		if _, err := db.GetEngine(ctx).Where("rule_id = ?", id).Delete(new(odm_model.OrgShareRuleObject)); err != nil {
			return err
		}
		affected, err := db.GetEngine(ctx).ID(id).Delete(new(odm_model.OrgShareRule))
		if err != nil {
			return err
		}
		if affected == 0 {
			return invalidOrg("共享规则不存在")
		}
		return nil
	})
}

// enabledOrgShareSources returns the source departments of the enabled rules
// on objectCode whose target department is one of targets.
func enabledOrgShareSources(ctx context.Context, objectCode string, targets []int64) ([]int64, error) {
	if len(targets) == 0 {
		return nil, nil
	}
	var sources []int64
	err := db.GetEngine(ctx).Table("odm_org_share_rule").Alias("r").
		Join("INNER", []string{"odm_org_share_rule_object", "o"}, "o.rule_id = r.id").
		Where(builder.Eq{"r.enabled": true, "o.object_code": objectCode}).
		And(builder.In("r.target_department_id", targets)).
		Distinct("r.source_department_id").Find(&sources)
	return sources, err
}

// hasEnabledOrgShare reports whether any enabled rule covers objectCode, so
// the common case without rules costs one query.
func hasEnabledOrgShare(ctx context.Context, objectCode string) (bool, error) {
	return db.GetEngine(ctx).Table("odm_org_share_rule").Alias("r").
		Join("INNER", []string{"odm_org_share_rule_object", "o"}, "o.rule_id = r.id").
		Where(builder.Eq{"r.enabled": true, "o.object_code": objectCode}).Exist()
}
