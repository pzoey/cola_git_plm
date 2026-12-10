// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	audit_model "gitea.dev/models/audit"
	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
	"gitea.dev/modules/optional"
	"gitea.dev/modules/util"
	"gitea.dev/services/audit"
	user_service "gitea.dev/services/user"
)

// Transfer and resignation handover (T33 ORG-06, D7).
//
// Transfer (调动): the person moves to another main department. Every
// ownership category either follows the person (随人走, default) or stays
// with the original organization (留原组织) and goes to one receiver of the
// original department. Department leadership is tied to the original
// department: it always stays and goes to the receiver. On completion the
// main department changes and the matching 「调动待处理」 record is confirmed.
//
// Resignation (离职): every category goes to one successor; then the
// account is marked resigned and can no longer sign in, and the matching
// 「人员状态待处理」 record is confirmed.
//
// Everything runs in one transaction under the organization write lock. A
// failure rolls everything back, is written to odm_handover_record with status
// failed and can be retried; the pending record stays open.

// HandoverPreview is the data of the handover page.
type HandoverPreview struct {
	Kind               string
	UserID             int64
	Name               string
	FullName           string
	DepartmentID       int64
	DepartmentName     string
	TargetDepartmentID int64
	TargetDepartment   string
	PendingChangeID    int64
	Resigned           bool
	Candidates         []*StaffSearchItem
	Categories         []*HandoverCategory
	PendingApprovals   []*OffboardingApproval
	// BatchID identifies the submission of this preview.
	BatchID string
}

// HandoverInput is the confirmed handover form.
type HandoverInput struct {
	Kind               string
	PendingChangeID    int64
	ReceiverID         int64
	TargetDepartmentID int64
	CrossDepartment    bool
	Reason             string
	// Modes holds follow or stay per category code (transfer only).
	Modes map[string]string
	// Expected holds the preview counts per category code; may be nil.
	Expected map[string]int64
	// ApprovalTaskIDs are the open approval tasks to reassign to the
	// receiver (ORG-07, enterprise administrator only).
	ApprovalTaskIDs []int64
	BatchID         string
}

// HandoverResult reports a finished handover.
type HandoverResult struct {
	RecordID         int64
	Moved            map[string]int64
	PendingApprovals []*OffboardingApproval
}

// MovedTotal is the number of records moved.
func (r *HandoverResult) MovedTotal() int64 {
	total := int64(0)
	for _, n := range r.Moved {
		total += n
	}
	return total
}

func handoverKindLabel(kind string) string {
	if kind == odm_model.HandoverKindTransfer {
		return "调动"
	}
	return "离职"
}

// handoverPending loads the open pending record of the person that the
// handover confirms: 「调动待处理」 for a transfer, 「人员状态待处理」 to
// resigned for a resignation.
func handoverPending(ctx context.Context, kind string, userID, pendingID int64) (*odm_model.OrgPendingChange, error) {
	if pendingID <= 0 {
		return nil, nil
	}
	row, found, err := db.GetByID[odm_model.OrgPendingChange](ctx, pendingID)
	if err != nil {
		return nil, err
	}
	ok := found && row.UserID == userID && row.Status == odm_model.OrgPendingOpen
	if kind == odm_model.HandoverKindTransfer {
		ok = ok && row.Kind == odm_model.OrgPendingDepartmentChange
	} else {
		ok = ok && row.Kind == odm_model.OrgPendingEmploymentChange && row.ToStatus == orgResigned
	}
	if !ok {
		return nil, invalidOrg("待处理记录不存在或已处理，请返回待处理列表刷新")
	}
	return row, nil
}

func validHandoverKind(kind string) bool {
	return kind == odm_model.HandoverKindTransfer || kind == odm_model.HandoverKindResign
}

// PreviewHandover returns the handover page data of one person.
func PreviewHandover(ctx context.Context, kind string, userID, pendingID, targetDepartmentID int64) (*HandoverPreview, error) {
	if !validHandoverKind(kind) {
		return nil, invalidOrg("交接类型无效")
	}
	user, err := organizationUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	row, err := getUserOrg(ctx, userID)
	if err != nil {
		return nil, err
	}
	pending, err := handoverPending(ctx, kind, userID, pendingID)
	if err != nil {
		return nil, err
	}
	preview := &HandoverPreview{Kind: kind, UserID: user.ID, Name: user.Name, FullName: user.FullName,
		DepartmentID: row.DepartmentID, Resigned: row.EmploymentStatus == orgResigned,
		TargetDepartmentID: targetDepartmentID, BatchID: util.CryptoRandomString(24)}
	if pending != nil {
		preview.PendingChangeID = pending.ID
		if kind == odm_model.HandoverKindTransfer {
			preview.TargetDepartmentID = pending.ToDepartmentID
		}
	}
	if row.DepartmentID > 0 {
		if department, err := GetDepartment(ctx, row.DepartmentID); err == nil {
			preview.DepartmentName = department.Name
		}
	}
	if preview.TargetDepartmentID > 0 {
		if department, err := GetDepartment(ctx, preview.TargetDepartmentID); err == nil {
			preview.TargetDepartment = department.Name
		}
	}
	if preview.Candidates, err = sameDepartmentCandidates(ctx, userID, row.DepartmentID); err != nil {
		return nil, err
	}
	if preview.Categories, err = previewOwnership(ctx, userID); err != nil {
		return nil, err
	}
	if preview.PendingApprovals, err = listPendingApprovals(ctx, userID); err != nil {
		return nil, err
	}
	return preview, nil
}

// ExecuteHandover performs one transfer or resignation handover. The route
// checks odm:admin_users:transfer or odm:admin_users:resign.
func ExecuteHandover(ctx context.Context, actor *user_model.User, userID int64, input HandoverInput) (*HandoverResult, error) {
	if actor == nil || actor.ID <= 0 {
		return nil, invalidOffboarding("请先登录")
	}
	if !validHandoverKind(input.Kind) {
		return nil, invalidOffboarding("交接类型无效")
	}
	resign := input.Kind == odm_model.HandoverKindResign
	label := handoverKindLabel(input.Kind)
	if userID == actor.ID {
		return nil, invalidOffboarding("不能为自己办理%s", label)
	}
	if input.ReceiverID == userID {
		return nil, invalidOffboarding("接收人不能是%s人员本人", label)
	}
	input.Reason = strings.TrimSpace(input.Reason)
	if utf8.RuneCountInString(input.Reason) > offboardingReasonMax {
		return nil, invalidOffboarding("原因不超过 %d 字", offboardingReasonMax)
	}
	user, err := organizationUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if user.IsAdmin && !actor.IsAdmin {
		return nil, invalidOffboarding("系统管理员只能由系统管理员办理%s", label)
	}
	leaving, err := getUserOrg(ctx, userID)
	if err != nil {
		return nil, err
	}
	if leaving.EmploymentStatus == orgResigned {
		return nil, invalidOffboarding("该人员已办理离职")
	}

	// Modes: a resignation hands everything over; a transfer defaults to
	// follow, department leadership always stays.
	modes := map[string]string{}
	for _, def := range ownershipCategories() {
		mode := input.Modes[def.Code]
		switch {
		case resign || def.ForceStay:
			mode = HandoverModeStay
		case mode == "":
			mode = HandoverModeFollow
		case mode != HandoverModeFollow && mode != HandoverModeStay:
			return nil, invalidOffboarding("「%s」的处置方式无效", def.Label)
		}
		modes[def.Code] = mode
	}

	var receiver *user_model.User
	if input.ReceiverID > 0 || resign {
		if receiver, err = RequireActiveStaff(ctx, input.ReceiverID, "接收人"); err != nil {
			return nil, invalidOffboarding("%s", err.Error())
		}
		if input.CrossDepartment {
			if input.Reason == "" {
				return nil, invalidOffboarding("改选其他部门的接收人时须填写原因")
			}
		} else {
			candidates, err := sameDepartmentCandidates(ctx, userID, leaving.DepartmentID)
			if err != nil {
				return nil, err
			}
			found := false
			for _, candidate := range candidates {
				found = found || candidate.ID == receiver.ID
			}
			if !found {
				return nil, invalidOffboarding("接收人须为原主部门的在职人员；如需选择其他部门人员，请勾选「改选其他部门」并填写原因")
			}
		}
	}
	if !resign {
		if input.TargetDepartmentID <= 0 {
			return nil, invalidOffboarding("请选择调入部门")
		}
		if input.TargetDepartmentID == leaving.DepartmentID {
			return nil, invalidOffboarding("调入部门与当前主部门相同")
		}
	}
	if resign && user.IsAdmin && user.IsActive && !user.ProhibitLogin {
		available, err := db.GetEngine(ctx).Where("id <> ? AND type = ? AND is_admin = ? AND is_active = ? AND prohibit_login = ?",
			userID, user_model.UserTypeIndividual, true, true, false).Exist(new(user_model.User))
		if err != nil {
			return nil, err
		}
		if !available {
			return nil, invalidOffboarding("不能为最后一名可登录的系统管理员办理离职")
		}
	}
	if input.BatchID != "" {
		done, err := db.GetEngine(ctx).Where("batch_id = ? AND status = ?", input.BatchID, odm_model.HandoverStatusDone).Exist(new(odm_model.HandoverRecord))
		if err != nil {
			return nil, err
		}
		if done {
			return nil, invalidOffboarding("本次%s已办理完成，请勿重复提交", label)
		}
	}

	op := &ownershipTransfer{FromID: userID, To: receiver, Leaving: leaving, Moved: map[string]int64{}, Projects: map[int64]bool{}}
	record := &odm_model.HandoverRecord{
		Kind: input.Kind, UserID: userID, FromDepartmentID: leaving.DepartmentID, ToDepartmentID: input.TargetDepartmentID,
		CrossDepartment: input.CrossDepartment, Reason: input.Reason, BatchID: input.BatchID,
		PendingChangeID: input.PendingChangeID, OperatorID: actor.ID,
	}
	if receiver != nil {
		record.ReceiverID = receiver.ID
	}
	modesJSON, _ := json.Marshal(modes)
	record.Modes = string(modesJSON)
	result := &HandoverResult{}
	var transferredInstances []int64

	err = withOrganizationWrite(ctx, func(ctx context.Context) error {
		pending, err := handoverPending(ctx, input.Kind, userID, input.PendingChangeID)
		if err != nil {
			return err
		}
		if result.PendingApprovals, err = listPendingApprovals(ctx, userID); err != nil {
			return err
		}
		if err := runOwnershipTransfer(ctx, op, modes, input.Expected); err != nil {
			return err
		}
		if transferredInstances, err = transferApprovalTasks(ctx, actor, userID, receiver, input.ApprovalTaskIDs, label); err != nil {
			return err
		}
		selected := map[int64]bool{}
		for _, id := range input.ApprovalTaskIDs {
			selected[id] = true
		}
		for _, approval := range result.PendingApprovals {
			approval.Transferred = selected[approval.TaskID]
		}
		if resign {
			resigned := orgResigned
			if err := savePersonOrganization(ctx, userID, OrganizationPersonInput{EmploymentStatus: &resigned}); err != nil {
				return err
			}
			if !user.ProhibitLogin {
				if err := user_service.UpdateAuth(ctx, user, &user_service.UpdateAuthOptions{ProhibitLogin: optional.Some(true)}); err != nil {
					return organizationAccountError(err)
				}
			}
		} else {
			target := input.TargetDepartmentID
			if err := savePersonOrganization(ctx, userID, OrganizationPersonInput{DepartmentID: &target}); err != nil {
				return err
			}
		}
		if pending != nil {
			// The change came from DingTalk and now holds: DingTalk stays the
			// reference source of this field (no local override).
			column := "department_override"
			if resign {
				column = "employment_override"
			}
			if _, err := db.GetEngine(ctx).Table(new(odm_model.UserOrg)).Where("user_id = ?", userID).
				Update(map[string]any{column: false}); err != nil {
				return err
			}
			now := time.Now()
			affected, err := db.GetEngine(ctx).Table(new(odm_model.OrgPendingChange)).
				Where("id = ? AND status = ?", pending.ID, odm_model.OrgPendingOpen).
				Update(map[string]any{"status": odm_model.OrgPendingConfirmed, "resolved_by": actor.ID, "resolved_at": now})
			if err != nil {
				return err
			}
			if affected != 1 {
				return invalidOrg("待处理记录已被其他操作处理，本次交接已整体回滚")
			}
		}
		summaryJSON, err := json.Marshal(op.Moved)
		if err != nil {
			return err
		}
		approvalJSON, err := json.Marshal(result.PendingApprovals)
		if err != nil {
			return err
		}
		record.Summary, record.Approvals, record.Status = string(summaryJSON), string(approvalJSON), odm_model.HandoverStatusDone
		if err := db.Insert(ctx, record); err != nil {
			return err
		}
		audit.RecordAs(ctx, actor, audit_model.ODMHandoverExecute, nil, "user_id", userID, "kind", input.Kind,
			"receiver_id", record.ReceiverID, "to_department_id", input.TargetDepartmentID, "moved", op.Moved, "record_id", record.ID)
		result.RecordID, result.Moved = record.ID, op.Moved
		return nil
	})
	if err != nil {
		recordHandoverFailure(ctx, record, err)
		return nil, err
	}

	// After commit: notices and the Gitea team sync never undo the handover.
	reason := TaskAssignReasonOffboarded
	if !resign {
		reason = TaskAssignReasonTransferred
	}
	for _, change := range op.Tasks {
		notifyReassignedProjectTask(ctx, actor, change.Task, change.PreviousID, change.PreviousStatus, reason)
	}
	for projectID := range op.Projects {
		SyncOpportunityProductGitAccess(ctx, projectID)
	}
	if receiver != nil {
		notifyApprovalTransferred(ctx, transferredInstances, receiver.ID)
	}
	return result, nil
}

// recordHandoverFailure writes the failed attempt outside the rolled back
// transaction so the administrator can see it and retry.
func recordHandoverFailure(ctx context.Context, record *odm_model.HandoverRecord, cause error) {
	message := cause.Error()
	if !errors.Is(cause, util.ErrInvalidArgument) {
		message = "系统错误：" + message
	}
	failed := *record
	failed.ID, failed.Status, failed.Summary, failed.ErrorMessage = 0, odm_model.HandoverStatusFailed, "{}", message
	if utf8.RuneCountInString(failed.ErrorMessage) > 1000 {
		failed.ErrorMessage = string([]rune(failed.ErrorMessage)[:1000])
	}
	if err := db.Insert(ctx, &failed); err != nil {
		log.Error("Record failed %s handover of user %d: %v (cause: %v)", failed.Kind, failed.UserID, err, cause)
	}
}

// HandoverRecordView is one row of the handover history of a person.
type HandoverRecordView struct {
	*odm_model.HandoverRecord
	KindLabel    string
	ReceiverName string
	OperatorName string
	MovedTotal   int64
}

// ListHandoverRecords returns the latest handover attempts of one person.
func ListHandoverRecords(ctx context.Context, userID int64) ([]*HandoverRecordView, error) {
	rows := make([]*odm_model.HandoverRecord, 0, 10)
	if err := db.GetEngine(ctx).Where("user_id = ?", userID).Desc("id").Limit(10).Find(&rows); err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows)*2)
	for _, row := range rows {
		ids = append(ids, row.ReceiverID, row.OperatorID)
	}
	users := map[int64]*user_model.User{}
	if len(ids) > 0 {
		if err := db.GetEngine(ctx).In("id", ids).Find(&users); err != nil {
			return nil, err
		}
	}
	views := make([]*HandoverRecordView, 0, len(rows))
	for _, row := range rows {
		view := &HandoverRecordView{HandoverRecord: row, KindLabel: handoverKindLabel(row.Kind)}
		if u := users[row.ReceiverID]; u != nil {
			view.ReceiverName = u.DisplayName()
		}
		if u := users[row.OperatorID]; u != nil {
			view.OperatorName = u.DisplayName()
		}
		moved := map[string]int64{}
		if err := json.Unmarshal([]byte(row.Summary), &moved); err == nil {
			for _, n := range moved {
				view.MovedTotal += n
			}
		}
		views = append(views, view)
	}
	return views, nil
}

// handoverItems turns the moved counts into the legacy offboarding items.
func handoverItems(moved map[string]int64) []*OffboardingItem {
	defs := ownershipCategories()
	items := make([]*OffboardingItem, 0, len(defs))
	for _, def := range defs {
		items = append(items, &OffboardingItem{Code: def.Code, Label: def.Label, Count: moved[def.Code]})
	}
	return items
}

// HandoverSuccessMessage is the success message of a handover.
func HandoverSuccessMessage(kind string, result *HandoverResult) string {
	message := fmt.Sprintf("已办理%s，%d 条业务数据已转交接收人", handoverKindLabel(kind), result.MovedTotal())
	transferred, kept := 0, 0
	for _, approval := range result.PendingApprovals {
		if approval.Transferred {
			transferred++
		} else {
			kept++
		}
	}
	if transferred > 0 {
		message += fmt.Sprintf("；%d 条待处理审批已转办接收人", transferred)
	}
	if kept > 0 {
		message += fmt.Sprintf("；%d 条待处理审批保留原处理人，请到审批管理处理", kept)
	}
	return message
}
