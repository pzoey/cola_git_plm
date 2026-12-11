// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"

	"gitea.dev/modules/log"
)

// dingTalkWorkNotificationLimit is the documented cap of userid_list per call.
const dingTalkWorkNotificationLimit = 100

// workNotificationPath is the enterprise application work notification endpoint.
// It is called with the cached application token; the token never appears in an
// error message or a log line.
const workNotificationPath = "/topapi/message/corpconversation/asyncsend_v2"

// sendWorkNotification posts one text work notification to a set of DingTalk
// userids. Callers pass userids, never PLM ids: the mapping lives in the
// directory table.
func (c *dingTalkClient) sendWorkNotification(ctx context.Context, agentID string, userIDs []string, content string) error {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return errors.New("钉钉应用未配置 AgentId，无法发送工作通知")
	}
	userIDs = compactStrings(userIDs)
	if len(userIDs) == 0 {
		return errors.New("钉钉工作通知缺少接收人")
	}
	if len(userIDs) > dingTalkWorkNotificationLimit {
		userIDs = userIDs[:dingTalkWorkNotificationLimit]
	}
	payload := map[string]any{
		"agent_id":    agentID,
		"userid_list": strings.Join(userIDs, ","),
		"msg": map[string]any{
			"msgtype": "text",
			"text":    map[string]string{"content": content},
		},
	}

	for attempt := 0; attempt < 2; attempt++ {
		token, err := c.accessToken(ctx)
		if err != nil {
			return err
		}
		endpoint := "https://oapi.dingtalk.com" + workNotificationPath + "?access_token=" + url.QueryEscape(token)
		var result struct {
			ErrCode int   `json:"errcode"`
			TaskID  int64 `json:"task_id"`
		}
		if err := dingTalkRequest(ctx, http.MethodPost, endpoint, payload, &result); err != nil {
			return err
		}
		switch result.ErrCode {
		case 0:
			return nil
		case 40014, 42001, 40001, 33012:
			if attempt == 0 {
				dingTalkTokenCache.Lock()
				if dingTalkTokenCache.Token == token {
					dingTalkTokenCache.Expires = time.Time{}
				}
				dingTalkTokenCache.Unlock()
				continue
			}
		}
		// The remote message is deliberately dropped: it can echo request data.
		return fmt.Errorf("钉钉工作通知发送失败（错误码 %d），请检查应用权限范围", result.ErrCode)
	}
	return errors.New("钉钉工作通知发送失败，应用凭证刷新后仍不可用")
}

func compactStrings(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

// dingTalkUserIDsOf maps PLM accounts to DingTalk userids through the directory
// table. Accounts without a directory entry are simply not notified.
func dingTalkUserIDsOf(ctx context.Context, userIDs []int64) (map[int64]string, error) {
	result := make(map[int64]string, len(userIDs))
	if len(userIDs) == 0 {
		return result, nil
	}
	rows := make([]struct {
		PLMUserID      int64  `xorm:"plm_user_id"`
		ExternalUserID string `xorm:"external_user_id"`
	}, 0, len(userIDs))
	if err := db.GetEngine(ctx).
		Table("odm_org_employee").
		In("plm_user_id", userIDs).
		Cols("plm_user_id", "external_user_id").
		Find(&rows); err != nil {
		return nil, fmt.Errorf("查询钉钉账号映射失败: %w", err)
	}
	for _, row := range rows {
		if row.PLMUserID > 0 && row.ExternalUserID != "" {
			result[row.PLMUserID] = row.ExternalUserID
		}
	}
	return result, nil
}

// notifyApprovalPending tells the approvers of the running step that a task is
// waiting. It runs after the transaction; a failure is recorded and logged but
// never rolls back the approval.
func notifyApprovalPending(ctx context.Context, instanceID int64) {
	instance, err := odm_model.GetApprovalInstanceByID(ctx, instanceID)
	if err != nil {
		log.Warn("Load approval %d for notification failed: %v", instanceID, err)
		return
	}
	if instance.Status != odm_model.ApprovalInstanceStatusPending {
		return
	}
	tasks, err := odm_model.ListApprovalTasksByInstance(ctx, instance.ID)
	if err != nil {
		log.Warn("Load approval %d tasks for notification failed: %v", instance.ID, err)
		return
	}
	assigneeIDs := make([]int64, 0, len(tasks))
	stepName := ""
	stepKind := ""
	for _, task := range tasks {
		if task.StepIndex != instance.CurrentStep || task.Status != odm_model.ApprovalTaskStatusPending {
			continue
		}
		assigneeIDs = append(assigneeIDs, task.AssigneeID)
		stepName = task.StepName
		stepKind = task.StepKind
	}
	if len(assigneeIDs) == 0 {
		return
	}
	content := fmt.Sprintf("【ColaFlow】审批待办：%s「%s」等待你在第 %d 级（%s）审批。%s",
		approvalObjectDisplayName(instance.BusinessType), approvalDisplayTitle(instance), instance.CurrentStep, stepName,
		approvalInstanceLink(instance.ID))
	// T34: the lead review steps are worded by their step kind.
	switch {
	case stepKind == odm_model.ApprovalStepKindAcknowledge:
		content = fmt.Sprintf("【ColaFlow】线索评审待确认：线索「%s」已提交评审，请你查看送审内容并「知悉并确认」（第 %d 级 %s）。%s",
			approvalDisplayTitle(instance), instance.CurrentStep, stepName, approvalInstanceLink(instance.ID))
	case instance.FlowKind == odm_model.ApprovalFlowKindLeadReview:
		content = fmt.Sprintf("【ColaFlow】线索评审待审批：线索「%s」团队已全部确认，等待你作为机会点负责人同意或退回（第 %d 级 %s）。%s",
			approvalDisplayTitle(instance), instance.CurrentStep, stepName, approvalInstanceLink(instance.ID))
	}
	sendApprovalNotification(ctx, instance, assigneeIDs, content)
}

// notifyApprovalAddSign tells the add-sign person that an opinion is asked.
func notifyApprovalAddSign(ctx context.Context, instance *odm_model.ApprovalInstance, userID int64) {
	if instance == nil || userID <= 0 {
		return
	}
	content := fmt.Sprintf("【ColaFlow】审批加签：%s「%s」第 %d 级请你给出加签意见。%s",
		approvalObjectDisplayName(instance.BusinessType), approvalDisplayTitle(instance), instance.CurrentStep,
		approvalInstanceLink(instance.ID))
	sendApprovalNotification(ctx, instance, []int64{userID}, content)
}

// notifyApprovalAddSignAnswered tells the approver that the add-sign opinion
// is back and the task waits for the decision again.
func notifyApprovalAddSignAnswered(ctx context.Context, instance *odm_model.ApprovalInstance, userID int64) {
	if instance == nil || userID <= 0 {
		return
	}
	content := fmt.Sprintf("【ColaFlow】加签意见已返回：%s「%s」第 %d 级等待你继续审批。%s",
		approvalObjectDisplayName(instance.BusinessType), approvalDisplayTitle(instance), instance.CurrentStep,
		approvalInstanceLink(instance.ID))
	sendApprovalNotification(ctx, instance, []int64{userID}, content)
}

// notifyApprovalResult tells the initiator how the approval ended.
func notifyApprovalResult(ctx context.Context, instance *odm_model.ApprovalInstance) {
	if instance == nil || instance.InitiatedBy <= 0 {
		return
	}
	verdict := "已通过"
	if instance.Status == odm_model.ApprovalInstanceStatusReturned {
		verdict = "被退回"
	}
	content := fmt.Sprintf("【ColaFlow】审批%s：%s「%s」。%s",
		verdict, approvalObjectDisplayName(instance.BusinessType), approvalDisplayTitle(instance),
		approvalInstanceLink(instance.ID))
	if instance.FlowKind == odm_model.ApprovalFlowKindLeadReview {
		detail := "线索和首批工作事项已生效"
		if instance.Status == odm_model.ApprovalInstanceStatusReturned {
			detail = "本轮生成的首批工作事项已释放，草稿保留，可修改后重新提交"
		}
		content = fmt.Sprintf("【ColaFlow】线索评审%s：线索「%s」，%s。%s", verdict, approvalDisplayTitle(instance), detail, approvalInstanceLink(instance.ID))
	}
	sendApprovalNotification(ctx, instance, []int64{instance.InitiatedBy}, content)
}

func sendApprovalNotification(ctx context.Context, instance *odm_model.ApprovalInstance, plmUserIDs []int64, content string) {
	if instance == nil {
		return
	}
	settings, err := dingTalkSettings(ctx)
	if err != nil {
		log.Warn("Approval %d notification skipped: settings unavailable", instance.ID)
		return
	}
	if !settings.Enabled || settings.AgentID == "" || settings.SecretCipher == "" {
		return
	}
	config, err := loadDingTalkConfig(ctx)
	if err != nil {
		log.Warn("Approval %d notification skipped: %v", instance.ID, err)
		return
	}
	config.AgentID = settings.AgentID
	mapping, err := dingTalkUserIDsOf(ctx, plmUserIDs)
	if err != nil {
		recordApprovalNotifyFailure(ctx, instance, "查询钉钉账号映射失败")
		return
	}
	dingIDs := make([]string, 0, len(plmUserIDs))
	for _, id := range plmUserIDs {
		if external, ok := mapping[id]; ok {
			dingIDs = append(dingIDs, external)
		}
	}
	if len(dingIDs) == 0 {
		// Nobody in this step has a directory entry; that is not an error.
		return
	}
	client := &dingTalkClient{settings: config}
	if err := client.sendWorkNotification(ctx, config.AgentID, dingIDs, content); err != nil {
		log.Warn("Approval %d notification failed: %v", instance.ID, err)
		recordApprovalNotifyFailure(ctx, instance, err.Error())
	}
}

func recordApprovalNotifyFailure(ctx context.Context, instance *odm_model.ApprovalInstance, detail string) {
	detail = strings.TrimSpace(detail)
	if len([]rune(detail)) > 500 {
		detail = string([]rune(detail)[:500])
	}
	if err := odm_model.CreateApprovalRecord(ctx, &odm_model.ApprovalRecord{
		InstanceID: instance.ID,
		StepIndex:  instance.CurrentStep,
		Action:     odm_model.ApprovalActionNotifyFailed,
		Detail:     detail,
	}); err != nil {
		log.Warn("Approval %d notify failure could not be recorded: %v", instance.ID, err)
	}
}

func approvalObjectDisplayName(code string) string {
	if def, ok := BusinessObjectDefinitionByCode(code); ok {
		return def.Name
	}
	return code
}

func approvalDisplayTitle(instance *odm_model.ApprovalInstance) string {
	title := strings.TrimSpace(instance.BusinessTitle)
	if title == "" {
		return fmt.Sprintf("#%d", instance.BusinessID)
	}
	return title
}

func approvalInstanceLink(instanceID int64) string {
	if setting.AppURL == "" {
		return ""
	}
	return strings.TrimSuffix(setting.AppURL, "/") + fmt.Sprintf("/-/approvals/%d", instanceID)
}
