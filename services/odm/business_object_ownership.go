// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"

	odm_model "gitea.dev/models/odm"

	"xorm.io/builder"
)

// BusinessObjectOwnership declares who owns the rows of a main business object
// (T33 ORG-03). It is the single source the department scope, and later the
// superior inheritance (ORG-05) and organization sharing (ORG-04), use to find
// "the rows owned by these users". Sub objects follow their main object.
type BusinessObjectOwnership struct {
	// OwnerColumn is the owner column on the object's own table; empty when
	// ownership is derived from a related object.
	OwnerColumn string
	Description string
	// OwnedBy returns the condition on the object's own table that selects the
	// rows owned by any user of the sub-select users (SELECT user_id ...).
	OwnedBy func(users *builder.Builder) builder.Cond
	// BaseData marks owner-less master data (T33 D4): always visible to every
	// user, never part of inheritance or sharing, and not configurable on the
	// data right page.
	BaseData bool
}

func ownerColumnOwnership(column, description string) BusinessObjectOwnership {
	return BusinessObjectOwnership{OwnerColumn: column, Description: description, OwnedBy: func(users *builder.Builder) builder.Cond {
		return builder.In(column, users)
	}}
}

func baseDataOwnership(description string) BusinessObjectOwnership {
	return BusinessObjectOwnership{BaseData: true, Description: description}
}

// productOwnedBy selects products whose opportunity owner is one of users;
// a product without an approved lead belongs to its creator (T33 D4).
func productOwnedBy(users *builder.Builder) builder.Cond {
	return odm_model.ProductsForOpportunityOwners(users)
}

func productVersionOwnedBy(users *builder.Builder) builder.Cond {
	return builder.In("product_id", builder.Select("id").From("odm_product").Where(productOwnedBy(users)))
}

func productVersionChildOwnedBy(users *builder.Builder) builder.Cond {
	return builder.In("product_version_id", builder.Select("id").From("odm_product_version").Where(productVersionOwnedBy(users)))
}

// declareBusinessObjectOwnerships runs after every object is registered.
// Every object with a team or department data scope rule must declare an
// owner (checked by ValidateBusinessObjectRegistry).
func declareBusinessObjectOwnerships() {
	SetBusinessObjectOwnership("customer", ownerColumnOwnership("owner_id", "客户负责人"))
	SetBusinessObjectOwnership("brand", BusinessObjectOwnership{Description: "所属客户的负责人", OwnedBy: func(users *builder.Builder) builder.Cond {
		return builder.In("customer_id", builder.Select("id").From("odm_customer").Where(builder.In("owner_id", users)))
	}})
	SetBusinessObjectOwnership("lead", ownerColumnOwnership("owner_id", "线索负责人"))
	SetBusinessObjectOwnership("project", ownerColumnOwnership("owner_id", "机会点负责人"))
	SetBusinessObjectOwnership("requirement", ownerColumnOwnership("owner_id", "工作事项负责人"))
	SetBusinessObjectOwnership("project_task", ownerColumnOwnership("assignee_id", "工作任务处理人"))
	SetBusinessObjectOwnership("product", BusinessObjectOwnership{Description: "所属机会点的负责人；尚无已审批线索时为产品创建人", OwnedBy: productOwnedBy})
	SetBusinessObjectOwnership("product_version", BusinessObjectOwnership{Description: "随所属产品（机会点负责人）", OwnedBy: productVersionOwnedBy})
	SetBusinessObjectOwnership("bom", BusinessObjectOwnership{Description: "随所属方案的产品（机会点负责人）", OwnedBy: productVersionChildOwnedBy})
	SetBusinessObjectOwnership("product_release", BusinessObjectOwnership{Description: "随所属方案的产品（机会点负责人）", OwnedBy: productVersionChildOwnedBy})
	SetBusinessObjectOwnership("commit_workspace", ownerColumnOwnership("owner_user_id", "工作区所有者"))
	SetBusinessObjectOwnership("material_inquiry", ownerColumnOwnership("created_by", "询价发起人"))
	// Registration and ownership only; the mailbox read path joins the unified
	// scope in ORG-05 (superiors browse a subordinate's mailbox read-only).
	SetBusinessObjectOwnership("mail_message", ownerColumnOwnership("user_id", "邮箱所有者"))

	SetBusinessObjectOwnership("material", baseDataOwnership("物料主数据，无归属人"))
	SetBusinessObjectOwnership("supplier", baseDataOwnership("供应商主数据，无归属人"))
	SetBusinessObjectOwnership("category", baseDataOwnership("物料与产品分类，无归属人"))
}

// SetBusinessObjectOwnership attaches the ownership declaration to one
// registered main object. An unknown code or an inconsistent declaration is a
// source error and fails the startup sync.
func SetBusinessObjectOwnership(code string, ownership BusinessObjectOwnership) {
	code = strings.TrimSpace(code)
	switch {
	case ownership.BaseData && (ownership.OwnedBy != nil || ownership.OwnerColumn != ""):
		registryErrors = append(registryErrors, fmt.Errorf("业务对象 %s 声明为基础资料时不能再声明归属人", code))
		return
	case !ownership.BaseData && ownership.OwnedBy == nil:
		registryErrors = append(registryErrors, fmt.Errorf("业务对象 %s 的归属声明缺少条件", code))
		return
	}
	for i := range businessObjectDefinitions {
		if businessObjectDefinitions[i].Code != code {
			continue
		}
		if businessObjectDefinitions[i].ObjectType != odm_model.BusinessObjectTypeMain {
			registryErrors = append(registryErrors, fmt.Errorf("子业务对象 %s 随所属主对象归属，不能单独声明", code))
			return
		}
		declared := ownership
		businessObjectDefinitions[i].Ownership = &declared
		return
	}
	registryErrors = append(registryErrors, fmt.Errorf("业务对象 %s 尚未注册，无法声明归属", code))
}

// BusinessObjectOwnershipOf returns the ownership of an object; sub objects
// resolve to their main object.
func BusinessObjectOwnershipOf(code string) (BusinessObjectOwnership, bool) {
	def, ok := BusinessObjectDefinitionByCode(code)
	if !ok {
		return BusinessObjectOwnership{}, false
	}
	if def.ObjectType == odm_model.BusinessObjectTypeSub {
		if def, ok = BusinessObjectDefinitionByCode(def.ParentObjectCode); !ok {
			return BusinessObjectOwnership{}, false
		}
	}
	if def.Ownership == nil {
		return BusinessObjectOwnership{}, false
	}
	return *def.Ownership, true
}

// IsBaseDataObject reports owner-less master data (material, supplier,
// category) and their sub objects.
func IsBaseDataObject(code string) bool {
	ownership, ok := BusinessObjectOwnershipOf(code)
	return ok && ownership.BaseData
}

// OwnedRowsCond is the condition, on the main object's own table, of the rows
// owned by users. ok is false for base data and undeclared objects.
func OwnedRowsCond(code string, users *builder.Builder) (builder.Cond, bool) {
	ownership, ok := BusinessObjectOwnershipOf(code)
	if !ok || ownership.BaseData || ownership.OwnedBy == nil {
		return nil, false
	}
	return ownership.OwnedBy(users), true
}

// ownerDepartmentRule derives the department scope from the declared owner
// column: unowned rows (0) or rows owned by a user of the viewer's department
// subtree. Behaviour is unchanged from the former per-object column rules.
func ownerDepartmentRule(code string) func(ctx context.Context, env *dataScopeEnv) (builder.Cond, error) {
	return func(ctx context.Context, env *dataScopeEnv) (builder.Cond, error) {
		ownership, ok := BusinessObjectOwnershipOf(code)
		if !ok || ownership.OwnerColumn == "" {
			return nil, fmt.Errorf("业务对象 %s 未声明归属字段", code)
		}
		return unassignedOrDepartmentUsers(ctx, env, ownership.OwnerColumn)
	}
}

// validateBusinessObjectOwnerships keeps the data scope rules and the
// ownership declarations consistent.
func validateBusinessObjectOwnerships(byCode map[string]BusinessObjectDefinition) []error {
	var errs []error
	for code := range dataScopeRules {
		def, ok := byCode[code]
		if !ok || !def.Enabled {
			continue
		}
		if def.Ownership == nil || def.Ownership.BaseData {
			errs = append(errs, fmt.Errorf("业务对象 %s 有数据范围规则，但未声明归属人", code))
		}
	}
	return errs
}
