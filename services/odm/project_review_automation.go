// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strconv"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

const (
	projectReviewExecutorKey = "ai.project_review"
	projectReviewAutoScenario = "project_initial_review_auto"
)

func enqueueProjectReview(ctx context.Context, id int64, traceID string) error {
	if !BusinessEventExecutorEnabled(projectReviewExecutorKey) {return nil}
	cfg, enabled, err := odm_model.GetAIAssistantSettings(ctx)
	if err!=nil {return err}
	if !enabled {return nil}
	tasks,err:=odm_model.GetAutomationTasks(ctx)
	if err!=nil{return err}
	if !tasks.ProjectReview {return nil}
	project,err:=odm_model.GetProjectByID(ctx,id)
	if err!=nil {return err}
	if !project.IsApproved || !cfg.AllowsAccount(project.CreatedBy) {return nil}
	_,err=EnqueueBusinessEvent(ctx,BusinessEventInput{
		EventKey:fmt.Sprintf("project:%d:effective:review",id),EventType:odm_model.BusinessEventProjectEffective,
		OperatorID:project.CreatedBy,TraceID:traceID,Payload:map[string]any{"project_id":strconv.FormatInt(id,10)},
	})
	return err
}

type projectReviewExecutor struct{}
func (projectReviewExecutor) Key() string {return projectReviewExecutorKey}
func (projectReviewExecutor) Name() string {return "机会点生效后自动 AI 评审"}
func (projectReviewExecutor) Accepts(eventType string) bool {return eventType==odm_model.BusinessEventProjectEffective}
func (projectReviewExecutor) Handle(ctx context.Context, event *BusinessEventMessage, _ string) (string,error) {
	if !BusinessEventExecutorEnabled(projectReviewExecutorKey) {return "已停用执行器，跳过。",nil}
	cfg,enabled,err:=odm_model.GetAIAssistantSettings(ctx)
	if err!=nil {return "",err}
	tasks,err:=odm_model.GetAutomationTasks(ctx)
	if err!=nil{return "",err}
	if !enabled || !tasks.ProjectReview || !cfg.AllowsAccount(event.OperatorID) {
		return "自动评审已关闭或账号不在开放名单，跳过。",nil
	}
	value,_:=event.Payload["project_id"].(string)
	id,err:=strconv.ParseInt(value,10,64)
	if err!=nil || id<=0 {return "",fmt.Errorf("自动评审事件缺少机会点 ID")}
	actor,err:=user_model.GetUserByID(ctx,event.OperatorID)
	if err!=nil {return "",err}
	if !actor.IsActive || actor.ProhibitLogin {return "创建者账号已停用，跳过。",nil}
	allowed,err:=CanReadProject(ctx,actor,id)
	if err!=nil {return "",err}
	if !allowed {return "创建者已无权查看机会点，跳过。",nil}
	project,err:=odm_model.GetProjectByID(ctx,id)
	if err!=nil {return "",err}
	if !project.IsApproved || project.CreatedBy!=actor.ID {return "机会点未生效或创建者不符，跳过。",nil}
	op,err:=odm_model.GetAIOperationByCode(ctx,"project_initial_review")
	if err!=nil {return "",err}
	if !op.Enabled {return "机会点评审动作已关闭，跳过。",nil}
	if _,found,err:=latestProjectAutomationReview(ctx,id);err!=nil {
		return "",err
	} else if found {return "自动评审已完成，结果见 AI 日志。",nil}
	if _,err:=reviewProjectWithAI(ctx,id,actor.ID,projectReviewAutoScenario);err!=nil {return "",err}
	return "自动评审已完成，结果见 AI 日志。",nil
}

func latestProjectAutomationReview(ctx context.Context,id int64) (odm_model.AIInteraction,bool,error) {
	var result odm_model.AIInteraction
	found,err:=db.GetEngine(ctx).Where("business_type = ? AND business_id = ? AND scenario = ? AND status = ?",
		"project",id,projectReviewAutoScenario,"success").Desc("id").Get(&result)
	return result,found,err
}

func init() { RegisterBusinessEventExecutor(projectReviewExecutor{}) }
