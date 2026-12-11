// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

type RequirementInput struct {
	CustomerID         int64
	ProjectID          int64
	ProductVersionID   int64
	Title              string
	Description        string
	DescriptionFormat  string
	ExpectedResult     string
	AcceptanceCriteria string
	// RequirementType is the category name used by mail conversion and the
	// API; the web form sends RequirementTypeID. Either one picks the category
	// of a new requirement; an existing requirement keeps its category.
	RequirementType   string
	RequirementTypeID int64
	// Priority is low/normal/high/urgent; empty keeps the current value
	// (normal for a new requirement).
	Priority string
	// ExpectedCompletionDate is YYYY-MM-DD or empty.
	ExpectedCompletionDate string
	// ExtForm is the posted web form; extension fields are read with
	// RequirementExtPrefix. ExtValues is the extension data of API callers.
	// When both are nil an edit keeps the stored extension data.
	ExtForm             url.Values
	ExtValues           map[string]any
	OwnerID             int64
	CreatedBy           int64
	SourceType          string
	SourceMailMessageID int64
	SourceNote          string
	// SubmitToken is the rendered form token; it makes a double submit a single
	// approval instance.
	SubmitToken string
	// Process is the confirmed action item list of a new requirement (T07);
	// nil keeps the existing flow (API, mail conversion, no template).
	Process *RequirementProcessSelection
	// Nature is new or change; empty is treated as new (PRD §26.7).
	Nature string
	// SourceRequirementID is the original requirement of a change; it must
	// stay 0 for a new requirement.
	SourceRequirementID int64
	// LeadID is the one lead a new requirement belongs to (PRD/SDD §24.7).
	// Every create entry (web form, API, mail conversion) must pass a lead
	// the creator can read; customer and opportunity are taken from it. The
	// link is written in the same transaction, after the requirement and its
	// approval instance exist, and before action items are generated.
	LeadID int64
	// BOMIDs are the BOM lines to quote (T09), chosen on the create page of
	// a lead. Each must belong to a configuration version of the product
	// bound to the lead and be readable by the creator. They are saved in
	// odm_work_item_bom before action items are generated; a task
	// category with a requirement.bom auto-fill path gets one task per line.
	BOMIDs []int64
}

func CreateRequirement(ctx context.Context, input RequirementInput) (*odm_model.ProjectRequirement, error) {
	if err := normalizeRequirementDescription(&input); err != nil {
		return nil, err
	}
	if err := applyLeadToNewRequirement(ctx, &input); err != nil {
		return nil, err
	}
	initiator, err := approvalInitiatorOf(ctx, input.CreatedBy)
	if err != nil {
		return nil, err
	}
	source, err := applyNewRequirementNature(ctx, initiator, &input)
	if err != nil {
		return nil, err
	}
	var category *odm_model.RequirementType
	var inherited *inheritedProcess
	if source != nil {
		// The category is taken from the original requirement, even if that
		// category has since been disabled.
		category, err = odm_model.GetRequirementTypeByID(ctx, source.RequirementTypeID)
		if err != nil {
			return nil, fmt.Errorf("请选择有效的工作事项分类")
		}
		input.RequirementTypeID, input.RequirementType = category.ID, category.Name
		if inherited, err = loadInheritedProcess(ctx, source); err != nil {
			return nil, err
		}
		if input.Process == nil {
			return nil, fmt.Errorf("变更工作事项请确认行动项后再保存")
		}
	} else if category, err = resolveNewRequirementCategory(ctx, &input); err != nil {
		return nil, err
	}
	// T01/T03: the lead's business stage limits the categories it may start,
	// for new and change requirements alike (not for editing).
	stageLead, err := odm_model.GetLeadByID(ctx, input.LeadID)
	if err != nil {
		return nil, fmt.Errorf("所选线索无效：%w", err)
	}
	if err := ensureLeadStageAllowsCategory(ctx, stageLead, category); err != nil {
		return nil, err
	}
	if err := validateRequirementInput(ctx, input, 0, 0); err != nil {
		return nil, err
	}
	priority, expectedAt, err := normalizeRequirementCommon(input, "")
	if err != nil {
		return nil, err
	}
	// New requirements use the category's active schema version; a change
	// uses the version saved on the original requirement.
	var schemaDoc *SchemaDocument
	var schemaVersion int
	if source != nil {
		schemaDoc, schemaVersion, err = changeRequirementSchema(ctx, source)
	} else {
		schemaDoc, schemaVersion, err = activeRequirementSchema(ctx, input.RequirementTypeID)
	}
	if err != nil {
		return nil, err
	}
	fill := &SchemaFillContext{Doer: initiator, Requirement: &odm_model.ProjectRequirement{
		CustomerID: input.CustomerID, ProjectID: input.ProjectID, ProductVersionID: input.ProductVersionID,
		Title: strings.TrimSpace(input.Title), OwnerID: input.OwnerID, CreatedBy: input.CreatedBy,
	}}
	if input.LeadID > 0 {
		lead, leadErr := GetReadableLead(ctx, initiator, input.LeadID)
		if leadErr != nil {
			return nil, leadErr
		}
		fill.Lead = lead
	}
	inquiryBOMs, err := resolveRequirementInquiryBOMs(ctx, initiator, fill.Lead, input.BOMIDs)
	if err != nil {
		return nil, err
	}
	for _, line := range inquiryBOMs {
		fill.BOMIDs = append(fill.BOMIDs, line.ID)
	}
	// V2.18: when the template this requirement uses (the active one for a
	// new requirement, the original's first-round template for a change)
	// fixes the registration fields, only those are written.
	var usedTemplate *odm_model.RequirementProcessTemplate
	if inherited != nil {
		usedTemplate = inherited.Template
	} else if usedTemplate, err = odm_model.GetActiveRequirementProcessTemplate(ctx, input.RequirementTypeID); err != nil {
		return nil, err
	}
	initiation, err := requirementTemplateInitiation(usedTemplate, schemaVersion)
	if err != nil {
		return nil, err
	}
	var extJSON string
	if initiation != nil {
		if inherited == nil && input.Process != nil && input.Process.TemplateID > 0 && input.Process.TemplateID != usedTemplate.ID {
			return nil, fmt.Errorf("该工作事项分类的行动项模板已更新，请刷新页面后重试")
		}
		extJSON, err = buildRequirementInitiationExt(ctx, fill, schemaDoc, initiation, input.RequirementTypeID, input)
	} else {
		extJSON, err = buildRequirementExt(ctx, fill, schemaDoc, input.RequirementTypeID, input)
	}
	if err != nil {
		return nil, err
	}
	input.Title = strings.TrimSpace(input.Title)
	input.Description = strings.TrimSpace(input.Description)
	input.ExpectedResult = strings.TrimSpace(input.ExpectedResult)
	input.AcceptanceCriteria = strings.TrimSpace(input.AcceptanceCriteria)
	input.RequirementType = strings.TrimSpace(input.RequirementType)
	if input.CustomerID <= 0 {
		return nil, fmt.Errorf("请选择客户")
	}
	if input.Title == "" {
		return nil, fmt.Errorf("工作事项标题不能为空")
	}
	if input.OwnerID <= 0 || input.CreatedBy <= 0 {
		return nil, fmt.Errorf("工作事项负责人不正确")
	}
	if _, err := odm_model.GetCustomerByID(ctx, input.CustomerID); err != nil {
		return nil, fmt.Errorf("客户无效：%w", err)
	}
	if input.ProjectID > 0 {
		if _, err := odm_model.GetProjectByID(ctx, input.ProjectID); err != nil {
			return nil, fmt.Errorf("机会点无效：%w", err)
		}
	}
	sourceType := strings.TrimSpace(input.SourceType)
	if sourceType == "" {
		sourceType = odm_model.RequirementSourceManual
	}
	if !odm_model.IsValidRequirementSource(sourceType) {
		return nil, fmt.Errorf("工作事项来源不正确")
	}
	if sourceType != odm_model.RequirementSourceMail {
		input.SourceMailMessageID = 0
	} else if input.SourceMailMessageID <= 0 {
		return nil, fmt.Errorf("邮件来源缺少原始邮件")
	}

	item := new(odm_model.ProjectRequirement)
	result, err := CreateBusinessWithApproval(ctx, ApprovalCreateRequest{
		BusinessType: "requirement",
		Title:        input.Title,
		Initiator:    initiator,
		SubmitToken:  input.SubmitToken,
		// New and change requirements both go through the basic requirement
		// review; without an enabled flow nothing is stored (PRD §26.7).
		RequireFlow: true,
		Store: func(ctx context.Context, pending bool) (int64, string, error) {
			requirement := &odm_model.ProjectRequirement{
				RequirementCode: fmt.Sprintf("REQ-%d", time.Now().UnixNano()),
				CustomerID:      input.CustomerID, ProjectID: input.ProjectID, ProductVersionID: input.ProductVersionID,
				Title: input.Title, Description: input.Description, DescriptionFormat: input.DescriptionFormat, ExpectedResult: input.ExpectedResult,
				AcceptanceCriteria: input.AcceptanceCriteria, RequirementType: input.RequirementType,
				RequirementTypeID: input.RequirementTypeID, SchemaVersion: schemaVersion, ExtJSON: extJSON,
				Nature: input.Nature, SourceRequirementID: input.SourceRequirementID,
				Priority: priority, ExpectedCompletionAt: expectedAt,
				OwnerID: input.OwnerID, Status: odm_model.RequirementStatusOpen,
				InternalReviewStatus: "not_started", CustomerConfirmStatus: "unconfirmed",
				SourceType: sourceType, SourceMailMessageID: input.SourceMailMessageID, SourceNote: strings.TrimSpace(input.SourceNote),
				IsApproved: !pending,
				CreatedBy:  input.CreatedBy,
			}
			if _, err := db.GetEngine(ctx).Insert(requirement); err != nil {
				return 0, "", fmt.Errorf("创建工作事项失败：%w", err)
			}
			// Without an approval flow the requirement is effective at once;
			// the T05 event is written in the same transaction.
			if !pending {
				if err := emitRequirementEffective(ctx, requirement.ID, input.CreatedBy, ""); err != nil {
					return 0, "", err
				}
			}
			*item = *requirement
			return requirement.ID, requirement.Title, nil
		},
		// T07 / T02 / §24.7 / T09: after the requirement and its approval
		// instance exist, link its one owning lead and save the chosen BOM
		// lines, then generate planned action items (with schema defaults)
		// in the same transaction.
		AfterCreate: func(ctx context.Context, businessID int64, pending bool) error {
			if err := attachRequirementLeadOnCreate(ctx, initiator, item, input.LeadID); err != nil {
				return err
			}
			if err := attachRequirementBOMsOnCreate(ctx, initiator, item, inquiryBOMs); err != nil {
				return err
			}
			if input.Process == nil {
				return nil
			}
			return generateRequirementProcess(ctx, initiator, item, input.Process)
		},
	})
	if err != nil {
		return nil, err
	}
	if item.ID == 0 && result != nil && result.BusinessID > 0 {
		if loaded, loadErr := odm_model.GetProjectRequirementByID(ctx, result.BusinessID); loadErr == nil {
			item = loaded
		}
	}
	KickBusinessEventDispatch()
	return item, nil
}

func AddRequirementFollowup(ctx context.Context, requirementID, actorID, followupTypeID int64, contactedAt, contactPerson, content, nextStep, statusAfter string) error {
	return addRequirementFollowup(ctx, requirementID, actorID, followupTypeID, contactedAt, contactPerson, content, nextStep, statusAfter, 0)
}

func addRequirementFollowup(ctx context.Context, requirementID, actorID, followupTypeID int64, contactedAt, contactPerson, content, nextStep, statusAfter string, sourceMailMessageID int64) error {
	content = strings.TrimSpace(content)
	if content == "" {
		return fmt.Errorf("跟进内容不能为空")
	}
	if actorID <= 0 {
		return fmt.Errorf("当前用户无效")
	}
	if statusAfter != odm_model.RequirementStatusOpen && statusAfter != odm_model.RequirementStatusActive && statusAfter != odm_model.RequirementStatusClosed {
		return fmt.Errorf("跟进后状态不正确")
	}
	at := time.Now()
	if strings.TrimSpace(contactedAt) != "" {
		parsed, err := time.ParseInLocation("2006-01-02T15:04", contactedAt, time.Local)
		if err != nil {
			return fmt.Errorf("沟通时间格式不正确")
		}
		at = parsed
	}

	return db.WithTx(ctx, func(ctx context.Context) error {
		item, err := odm_model.GetProjectRequirementByID(ctx, requirementID)
		if err != nil {
			return err
		}
		if item.Status == odm_model.RequirementStatusClosed && statusAfter != odm_model.RequirementStatusClosed {
			return fmt.Errorf("已关闭需求不提供常规重新打开操作")
		}
		followupType, err := odm_model.GetRequirementFollowupTypeByID(ctx, followupTypeID)
		if err != nil {
			return err
		}
		if followupType.Status != "enabled" {
			return fmt.Errorf("该工作事项跟进类型已停用，请选择启用的类型")
		}
		record := &odm_model.RequirementFollowup{
			RequirementID: requirementID, ContactedAt: at, ContactPerson: strings.TrimSpace(contactPerson),
			Content: content, NextStep: strings.TrimSpace(nextStep), FollowupTypeID: followupType.ID,
			FollowupTypeName: followupType.Name, StatusBefore: item.Status, StatusAfter: statusAfter,
			SourceMailMessageID: sourceMailMessageID, CreatedBy: actorID,
		}
		if _, err := db.GetEngine(ctx).Insert(record); err != nil {
			return fmt.Errorf("保存工作事项跟进失败：%w", err)
		}
		affected, err := db.GetEngine(ctx).ID(requirementID).Where("status = ?", item.Status).
			Cols("status", "updated_by", "updated_at").Update(&odm_model.ProjectRequirement{Status: statusAfter, UpdatedBy: actorID, UpdatedAt: time.Now()})
		if err != nil {
			return fmt.Errorf("更新工作事项状态失败：%w", err)
		}
		if affected != 1 {
			return fmt.Errorf("工作事项状态已被其他跟进更新，请刷新页面后重试")
		}
		return nil
	})
}

// applyLeadToNewRequirement enforces the single lead ownership of a new
// requirement (PRD/SDD §24.7): the lead is required and must be readable by
// the creator. Customer and opportunity always come from the lead; a posted
// customer or opportunity that differs from the lead is rejected. The legacy
// product version of the lead is still copied when the caller did not pick one.
func applyLeadToNewRequirement(ctx context.Context, input *RequirementInput) error {
	if input == nil {
		return fmt.Errorf("工作事项参数无效")
	}
	if input.LeadID <= 0 {
		return fmt.Errorf("新需求必须归属一条线索，请从线索登记工作事项或选择所属线索")
	}
	if input.CreatedBy <= 0 {
		return fmt.Errorf("请先登录")
	}
	doer, err := approvalInitiatorOf(ctx, input.CreatedBy)
	if err != nil {
		return err
	}
	lead, err := GetReadableLead(ctx, doer, input.LeadID)
	if err != nil {
		if isFillPermissionError(err) {
			return fmt.Errorf("无权访问所选线索")
		}
		return fmt.Errorf("所选线索无效：%w", err)
	}
	// T34: an unapproved lead under lead review gets its initial work items
	// from its draft only.
	if err := ensureLeadReviewSettled(ctx, lead); err != nil {
		return err
	}
	if lead.CustomerID <= 0 {
		return fmt.Errorf("所选线索没有客户，不能登记工作事项")
	}
	if input.CustomerID > 0 && input.CustomerID != lead.CustomerID {
		return fmt.Errorf("需求和线索必须属于同一客户")
	}
	input.CustomerID = lead.CustomerID
	if input.ProjectID > 0 && lead.ProjectID > 0 && input.ProjectID != lead.ProjectID {
		return fmt.Errorf("需求所属机会点必须与线索一致")
	}
	input.ProjectID = lead.ProjectID
	return ensureLeadScheme(ctx, doer, lead, input.ProductVersionID)
}

func ensureLeadScheme(ctx context.Context, doer *user_model.User, lead *odm_model.Lead, schemeID int64) error {
	if schemeID <= 0 {
		return nil
	}
	if lead.ProductID <= 0 {
		return fmt.Errorf("所属线索尚未绑定产品仓库，不能选择方案")
	}
	scheme, err := odm_model.GetProductVersionByID(ctx, schemeID)
	if err != nil {
		return fmt.Errorf("所选产品方案无效：%w", err)
	}
	if scheme.ProductID != lead.ProductID || strings.TrimSpace(scheme.BranchName) == "" {
		return fmt.Errorf("所选方案不属于线索绑定的产品仓库")
	}
	return EnsureUserCanReadProductVersion(ctx, doer, scheme.ID)
}

// attachRequirementLeadOnCreate writes odm_work_item_lead inside the
// requirement create transaction, after the approval instance exists and
// before action items are generated. It does not go through the regular
// link entry, which would reject a still-pending requirement as unwritable.
// The new requirement gets exactly this one lead.
func attachRequirementLeadOnCreate(ctx context.Context, doer *user_model.User, requirement *odm_model.ProjectRequirement, leadID int64) error {
	if requirement == nil || requirement.ID <= 0 || leadID <= 0 {
		return fmt.Errorf("需求或线索参数无效")
	}
	lead, err := GetReadableLead(ctx, doer, leadID)
	if err != nil {
		if isFillPermissionError(err) {
			return fmt.Errorf("无权访问所选线索")
		}
		return fmt.Errorf("所选线索无效：%w", err)
	}
	if requirement.CustomerID != lead.CustomerID {
		return fmt.Errorf("需求和线索必须属于同一客户")
	}
	linked, err := odm_model.ListLeadIDsByRequirement(ctx, requirement.ID)
	if err != nil {
		return err
	}
	for _, id := range linked {
		if id != leadID {
			return fmt.Errorf("每条新需求只能归属一条线索")
		}
	}
	if len(linked) > 0 {
		return nil
	}
	if _, err := odm_model.InsertRequirementLead(ctx, requirement.ID, leadID, doer.ID); err != nil {
		return err
	}
	return nil
}
