// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"
)

type businessReadSpec struct {
	name, title, description string
	byID bool
}

var businessReads = []businessReadSpec{
	{"search_customers","查询客户","按名称或编号查询有权查看的客户，不返回联系人或联系方式。",false},
	{"get_opportunity","查看机会点","按 ID 查看有权查看的机会点基本信息。",true},
	{"get_opportunity_review","查看机会点自动评审","按机会点 ID 查看有权查看的自动评审结果；不触发并且不会重新计费。",true},
	{"search_leads","查询线索","按名称或编号查询有权查看的线索。",false},
	{"get_lead","查看线索","按 ID 查看有权查看的线索基本信息。",true},
	{"search_work_items","查询工作事项","按名称或编号查询有权查看的工作事项。",false},
	{"get_work_item","查看工作事项","按 ID 查看有权查看的工作事项基本信息。",true},
	{"search_work_tasks","查询工作任务","按关键字查询有权查看的工作任务及状态。",false},
	{"search_orders","查询订单","按关键字查询有权查看的订单摘要；不返回付款、联系人、电话或地址。",false},
}

func ListBusinessTools(ctx context.Context,actor *user_model.User,cfg odm_model.AIAssistantSettings) ([]BusinessTool,error) {
	list,err:=OpportunityBusinessTools(ctx,actor,cfg)
	if err!=nil || actor==nil || !cfg.AllowsAccount(actor.ID) || !cfg.MCPBusinessReads {return list,err}
	for _, spec:=range businessReads {
		props:=map[string]any{
			"query":map[string]any{"type":"string","maxLength":160,"minLength":1},
			"page":map[string]any{"type":"integer","minimum":1,"maximum":1000},
		}
		required:=[]string{"query"}
		if spec.byID {
			props=map[string]any{"id":map[string]any{"type":"integer","minimum":1}}
			required=[]string{"id"}
		}
		list=append(list,BusinessTool{Name:spec.name,Title:spec.title,Description:spec.description,
			InputSchema:map[string]any{"type":"object","properties":props,"required":required,"additionalProperties":false},
			Annotations:map[string]bool{"readOnlyHint":true,"openWorldHint":false}})
	}
	return list,nil
}

func CallBusinessTool(ctx context.Context,actor *user_model.User,name string,args json.RawMessage) (*BusinessToolResult,error) {
	if name==SearchOpportunitiesTool || name==PrepareOpportunityTool {
		return RunOpportunityBusinessTool(ctx,actor,name,args)
	}
	cfg,_,err:=odm_model.GetAIAssistantSettings(ctx)
	if err!=nil{return nil,err}
	if actor==nil || !cfg.AllowsAccount(actor.ID) || !cfg.MCPBusinessReads {return nil,ErrAIAssistantForbidden}
	for _,spec:=range businessReads {
		if spec.name==name {return callBusinessRead(ctx,actor,spec,args)}
	}
	return nil,ErrAIAssistantForbidden
}

func businessReadURL(kind string,id int64) string {
	return fmt.Sprintf("%sodm/%s/%d",setting.AppURL,kind,id)
}

func leadBusinessSummary(row *odm_model.Lead) map[string]any {
	return map[string]any{"id":row.ID,"code":row.LeadCode,"name":row.Name,"customer_id":row.CustomerID,
		"project_id":row.ProjectID,"status":row.Status,"url":businessReadURL("leads",row.ID)}
}

func requirementBusinessSummary(row *odm_model.ProjectRequirement) map[string]any {
	return map[string]any{"id":row.ID,"code":row.RequirementCode,"title":row.Title,"type":row.RequirementType,
		"priority":row.Priority,"status":row.Status,"project_id":row.ProjectID,"url":businessReadURL("work-items",row.ID)}
}

func callBusinessRead(ctx context.Context, actor *user_model.User,spec businessReadSpec,args json.RawMessage) (*BusinessToolResult,error) {
	dec:=json.NewDecoder(strings.NewReader(string(args)))
	dec.DisallowUnknownFields()
	if !strings.HasPrefix(strings.TrimSpace(string(args)),"{") {return nil,businessInvalid()}
	if spec.byID {
		var in struct{ ID int64 `json:"id"` }
		if dec.Decode(&in)!=nil || dec.Decode(new(any))!=io.EOF || in.ID<=0 {return nil,businessInvalid()}
		var row map[string]any
		switch spec.name {
		case "get_opportunity":
			allowed,err:=CanReadProject(ctx,actor,in.ID)
			if err!=nil{return nil,err}
			if allowed {
				item,err:=odm_model.GetProjectByID(ctx,in.ID)
				if err!=nil{return nil,err}
				row=map[string]any{"id":item.ID,"code":item.ProjectCode,"name":item.ProjectName,
					"customer":item.CustomerName,"stage":item.ProjectStage,"status":item.ProjectStatus,"url":businessReadURL("projects",item.ID)}
			}
		case "get_opportunity_review":
			allowed,err:=CanReadProject(ctx,actor,in.ID)
			if err!=nil {return nil,err}
			if allowed {
				result,found,err:=latestProjectAutomationReview(ctx,in.ID)
				if err!=nil {return nil,err}
				if !found {return &BusinessToolResult{Message:"暂无已完成的自动评审。"},nil}
				text:=[]rune(result.ResultText)
				row=map[string]any{"project_id":in.ID,"interaction_id":result.ID,"result":string(text[:min(6000,len(text))]),"completed_at":result.CompletedAt}
			}
		case "get_lead":
			item,err:=GetReadableLead(ctx,actor,in.ID)
			if err==nil && item!=nil {row=leadBusinessSummary(item)}
		case "get_work_item":
			item,err:=odm_model.GetProjectRequirementByID(ctx,in.ID)
			if err==nil && item!=nil && EnsureCanReadRequirement(ctx,actor,item)==nil {row=requirementBusinessSummary(item)}
		}
		if row==nil {return &BusinessToolResult{Message:"记录不存在或当前账号无权查看。"},nil}
		return &BusinessToolResult{Message:"已找到记录。",Items:[]map[string]any{row}},nil
	}
	var in struct {Query string `json:"query"`; Page int `json:"page"`}
	if dec.Decode(&in)!=nil || dec.Decode(new(any))!=io.EOF {return nil,businessInvalid()}
	in.Query=strings.TrimSpace(in.Query)
	if in.Query=="" || len([]rune(in.Query))>160 || in.Page<0 || in.Page>1000 {return nil,businessInvalid()}
	if in.Page==0 {in.Page=1}
	const size=20
	result:=&BusinessToolResult{Page:in.Page,PageSize:size}
	switch spec.name {
	case "search_customers":
		rows,total,err:=ListCustomersForUser(ctx,actor,odm_model.CustomerListOptions{Keyword:in.Query, Page:in.Page,PageSize:size})
		if err!=nil{return nil,err}
		result.Total=total
		for _,r:=range rows {result.Items=append(result.Items,map[string]any{"id":r.ID,"code":r.CustomerCode,"name":r.CustomerName,"status":r.Status,"url":businessReadURL("customers",r.ID)})}
	case "search_leads":
		rows,total,err:=ListLeadsForUser(ctx,actor,odm_model.LeadListOptions{Keyword:in.Query,Page:in.Page,PageSize:size})
		if err!=nil{return nil,err}
		result.Total=total
		for _,r:=range rows {result.Items=append(result.Items,leadBusinessSummary(r))}
	case "search_work_items":
		rows,total,err:=ListProjectRequirementsForUser(ctx,actor,odm_model.RequirementListOptions{Keyword:in.Query,Page:in.Page,PageSize:size})
		if err!=nil{return nil,err}
		result.Total=total
		for _,r:=range rows {result.Items=append(result.Items,requirementBusinessSummary(r))}
	case "search_work_tasks":
		rows,total,err:=ListProjectTasksForUser(ctx,actor,ProjectTaskListOptions{Keyword:in.Query,Page:in.Page,PageSize:size})
		if err!=nil{return nil,err}
		result.Total=total
		for _,r:=range rows {result.Items=append(result.Items,map[string]any{"id":r.ID,"code":r.TaskCode,"title":r.TaskTitle,"status":r.TaskStatus,"work_item_id":r.RequirementID,"url":businessReadURL("tasks",r.ID)})}
	case "search_orders":
		rows,total,err:=ListVisibleOrders(ctx,actor,in.Query,"",in.Page,size)
		if err!=nil{return nil,err}
		result.Total=total
		for _,r:=range rows {result.Items=append(result.Items,map[string]any{"id":r.ID,"code":r.OrderCode,"name":r.OrderName,"status":r.OrderStatus,"lead_id":r.LeadID})}
	default:
		return nil,ErrAIAssistantForbidden
	}
	result.Message=fmt.Sprintf("找到 %d 条可见结果。当前第 %d 页，每页最多 %d 条。",result.Total,in.Page,size)
	return result,nil
}
