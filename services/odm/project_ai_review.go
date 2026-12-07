// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	odm_model "gitea.dev/models/odm"
)

// ReviewProjectWithAI reads a fixed, permission-scoped project snapshot.
// The model never generates SQL or changes approval state.
func ReviewProjectWithAI(ctx context.Context, projectID, initiatorID int64) (string, error) {
	return reviewProjectWithAI(ctx, projectID, initiatorID, "project_initial_review")
}

func reviewProjectWithAI(ctx context.Context, projectID, initiatorID int64, scenario string) (answer string, reviewErr error) {
	serviceSettings, err := odm_model.GetAIServiceSettings(ctx)
	if err != nil {
		return "", err
	}
	if !serviceSettings.Enabled {
		return "", fmt.Errorf("AI 服务未启用")
	}
	apiKey := strings.TrimSpace(serviceSettings.APIKey)
	if apiKey == "" {
		return "", fmt.Errorf("尚未配置 TokenHub API Key")
	}
	model := strings.TrimSpace(serviceSettings.Model)
	base := strings.TrimRight(strings.TrimSpace(serviceSettings.BaseURL), "/")
	if model == "" {
		return "", fmt.Errorf("尚未配置 TokenHub 默认模型")
	}
	if base == "" {
		return "", fmt.Errorf("尚未配置 TokenHub API Base URL")
	}
	if !strings.HasPrefix(base, "https://") && !strings.HasPrefix(base, "http://127.0.0.1:") && !strings.HasPrefix(base, "http://localhost:") {
		return "", fmt.Errorf("TokenHub 地址必须使用 HTTPS")
	}
	operation, err := odm_model.GetAIOperationByCode(ctx, "project_initial_review")
	if err != nil {
		return "", err
	}
	if !operation.Enabled {
		return "", fmt.Errorf("机会点 AI 评审已关闭")
	}
	if operation.ModelName != "" {
		model = operation.ModelName
	}
	project, err := odm_model.GetProjectByID(ctx, projectID)
	if err != nil {
		return "", err
	}
	totals, err := odm_model.SumProjectOrders(ctx, []int64{projectID})
	if err != nil {
		return "", err
	}
	milestones, err := odm_model.ListProjectMilestones(ctx, projectID)
	if err != nil {
		return "", err
	}
	// Exclude customer identifiers, contact information, and unrelated projects.
	ms := make([]map[string]any, 0, len(milestones))
	for _, m := range milestones {
		ms = append(ms, map[string]any{"title": m.Title, "status": m.MilestoneStatus, "due_at": m.DueAt})
	}
	t := totals[projectID]
	snapshot := map[string]any{"project_code": project.ProjectCode, "project_name": project.ProjectName, "description": project.Description, "status": project.ProjectStatus, "target_quantity": project.TargetQuantity, "target_amount_fen": project.TargetAmountFen, "order_count": t.Count, "order_quantity": t.Quantity, "order_amount_fen": t.AmountFen, "plan_start": project.PlanStartAt, "plan_end": project.PlanEndAt, "milestones": ms}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return "", err
	}
	if len(raw) > 32000 {
		return "", fmt.Errorf("机会点资料过长，无法进行评审")
	}
	systemPrompt := operation.SystemPrompt
	userPrompt := strings.ReplaceAll(operation.UserPrompt, "{{snapshot}}", string(raw))
	if strings.TrimSpace(userPrompt) == "" {
		userPrompt = string(raw)
	}
	payload := map[string]any{"model": model, "temperature": operation.Temperature, "messages": []map[string]string{{"role": "system", "content": systemPrompt}, {"role": "user", "content": userPrompt}}}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	started := time.Now()
	audit := &odm_model.AIInteraction{BusinessType: "project", BusinessID: projectID, Scenario: scenario, InitiatorID: initiatorID, Provider: "tokenhub", ModelName: model, RoleDefinition: operation.RoleDefinition, SystemPrompt: systemPrompt, UserPrompt: userPrompt, QueryManifest: operation.QueryTemplate, InputSnapshot: string(raw), RequestPayload: string(body), Status: "pending", StartedAt: started}
	if err := odm_model.InsertAIInteraction(ctx, audit); err != nil {
		return "", fmt.Errorf("保存AI发起记录失败: %w", err)
	}
	var responseBody string
	defer func() {
		audit.DurationMS = time.Since(started).Milliseconds()
		audit.CompletedAt = time.Now()
		audit.ResponsePayload = responseBody
		audit.ResultText = answer
		if reviewErr != nil {
			audit.Status = "failed"
			audit.ErrorMessage = reviewErr.Error()
		} else {
			audit.Status = "success"
		}
		if err := odm_model.UpdateAIInteraction(context.Background(), audit); err != nil && reviewErr == nil {
			answer = ""
			reviewErr = fmt.Errorf("保存AI结果失败: %w", err)
		}
	}()
	callCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 35 * time.Second}).Do(req)
	if err != nil {
		return "", fmt.Errorf("AI服务请求失败: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	responseBody = string(data)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("AI服务返回 HTTP %d", resp.StatusCode)
	}
	var result struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return "", fmt.Errorf("AI响应格式无效: %w", err)
	}
	if len(result.Choices) == 0 || strings.TrimSpace(result.Choices[0].Message.Content) == "" {
		return "", fmt.Errorf("AI没有返回评审意见")
	}
	return result.Choices[0].Message.Content, nil
}
