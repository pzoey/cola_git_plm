// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"

	"github.com/google/uuid"
)

const (
	SearchOpportunitiesTool = "search_opportunities"
	PrepareOpportunityTool = "prepare_opportunity"
)

type BusinessTool struct {
	Name string `json:"name"`
	Title string `json:"title"`
	Description string `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]bool `json:"annotations"`
}

type OpportunityToolInput struct {
	Name string `json:"name"`
	Customer string `json:"customer"`
	CustomerID int64 `json:"customer_id"`
	Brand string `json:"brand"`
	BrandID int64 `json:"brand_id"`
	Type string `json:"type"`
	TypeID int64 `json:"type_id"`
	Description string `json:"description"`
}

type BusinessToolResult struct {
	Total int64 `json:"total,omitempty"`
	Page int `json:"page,omitempty"`
	PageSize int `json:"page_size,omitempty"`
	Message string `json:"message"`
	Items []map[string]any `json:"items,omitempty"`
	Choices map[string][]map[string]any `json:"choices,omitempty"`
	Missing []string `json:"missing,omitempty"`
	Fields map[string]string `json:"fields,omitempty"`
	ConfirmToken string `json:"confirm_token,omitempty"`
	ReviewURL string `json:"review_url,omitempty"`
}

func OpportunityBusinessTools(ctx context.Context, actor *user_model.User, cfg odm_model.AIAssistantSettings) ([]BusinessTool,error) {
	tools := make([]BusinessTool,0,2)
	if actor == nil || !cfg.AllowsAccount(actor.ID) || !cfg.OpportunityTools {
		return tools,nil
	}
	str := func(description string, length int) map[string]any {
		return map[string]any{"type":"string","description":description,"maxLength":length}
	}
	id := func(description string) map[string]any {
		return map[string]any{"type":"integer","minimum":1,"description":description}
	}
	schema := func(props map[string]any, required ...string) map[string]any {
		out := map[string]any{"type":"object","properties":props,"additionalProperties":false}
		if len(required)>0 {out["required"]=required}
		return out
	}
	tools = append(tools,BusinessTool{
		Name:SearchOpportunitiesTool,Title:"查询机会点",
		Description:"根据用户给出的名称或编号查找已有机会点，只返回当前用户有权查看的记录。不能用于创建，也不能把查询理解为新建。",
		InputSchema:schema(map[string]any{"query":str("已有机会点的名称或编号",160)},"query"),
		Annotations:map[string]bool{"readOnlyHint":true,"openWorldHint":false},
	})
	canCreate, err := UserHasPerm(ctx,actor,"odm:project:add")
	if err != nil {return nil,err}
	if canCreate {
		tools = append(tools,BusinessTool{
			Name:PrepareOpportunityTool,Title:"新建机会点",
			Description:"从任何页面准备新建机会点的草稿。只传用户提供的字段；不全时也可调用，返回缺项和可选值。只准备预览，不写入。",
			InputSchema:schema(map[string]any{
				"name":str("机会点名称",160),"customer":str("客户完整名称",160),"customer_id":id("用户明确选择的客户 ID"),
				"brand":str("品牌完整名称",160),"brand_id":id("用户明确选择的品牌 ID"),
				"type":str("机会点类型名称",100),"type_id":id("用户明确选择的机会点类型 ID"),
				"description":str("可选描述，只使用用户提供的事实",1600),
			}),
			Annotations:map[string]bool{"readOnlyHint":true,"openWorldHint":false},
		})
	}
	return tools,nil
}

func RunOpportunityBusinessTool(ctx context.Context, actor *user_model.User, name string, args json.RawMessage) (*BusinessToolResult,error) {
	cfg, _, err := odm_model.GetAIAssistantSettings(ctx)
	if err != nil {return nil,err}
	tools,err := OpportunityBusinessTools(ctx,actor,cfg)
	if err != nil {return nil,err}
	allowed := false
	for _,tool := range tools {if tool.Name==name {allowed=true;break}}
	if !allowed {return nil,ErrAIAssistantForbidden}
	if len(args)==0 {args=json.RawMessage("{}")}
	dec:=json.NewDecoder(strings.NewReader(string(args)))
	dec.DisallowUnknownFields()
	if !strings.HasPrefix(strings.TrimSpace(string(args)),"{") {return nil,businessInvalid()}
	switch name {
	case SearchOpportunitiesTool:
		var in struct {Query string `json:"query"`}
		if dec.Decode(&in)!=nil || dec.Decode(new(any))!=io.EOF {return nil,businessInvalid()}
		in.Query=strings.TrimSpace(in.Query)
		if in.Query=="" || len([]rune(in.Query))>160 {return nil,businessInvalid()}
		rows,total,err:=ListVisibleProjects(ctx,actor,in.Query,"","",1,10,0)
		if err!=nil{return nil,err}
		out:=&BusinessToolResult{Message:fmt.Sprintf("找到 %d 条你可查看的机会点，最多显示 10 条。",total)}
		for _,row:=range rows {
			item:=map[string]any{"id":row.ID,"name":row.ProjectName,"code":row.ProjectCode,"customer":row.CustomerName,
				"status":ProjectStatusLabel(row.ProjectStatus),"stage":ProjectStageLabel(row.ProjectStage),
				"url":fmt.Sprintf("%sodm/projects/%d",setting.AppURL,row.ID)}
			if strings.EqualFold(in.Query,row.ProjectName) || strings.EqualFold(in.Query,row.ProjectCode) {
				description:=[]rune(row.Description)
				item["description"]=string(description[:min(500,len(description))])
			}
			out.Items=append(out.Items,item)
		}
		return out,nil
	case PrepareOpportunityTool:
		var in OpportunityToolInput
		if dec.Decode(&in)!=nil || dec.Decode(new(any))!=io.EOF {return nil,businessInvalid()}
		return prepareOpportunityTool(ctx,actor,cfg,in,true)
	}
	return nil,businessInvalid()
}

func businessInvalid() error {return fmt.Errorf("%w: 工具参数格式无效",ErrAIAssistantInput)}

func prepareOpportunityTool(ctx context.Context, actor *user_model.User, cfg odm_model.AIAssistantSettings, in OpportunityToolInput, issueToken bool) (*BusinessToolResult,error) {
	for _, v:=range []*string{&in.Name,&in.Customer,&in.Brand,&in.Type,&in.Description} {*v=strings.TrimSpace(*v)}
	if len([]rune(in.Name))>160 || len([]rune(in.Customer))>160 || len([]rune(in.Brand))>160 ||
		len([]rune(in.Type))>100 || len([]rune(in.Description))>1600 || in.CustomerID<0 || in.BrandID<0 || in.TypeID<0 {
		return nil,businessInvalid()
	}
	out:=&BusinessToolResult{Choices:map[string][]map[string]any{},Fields:map[string]string{"名称":in.Name,"负责人":actor.Name}}
	if in.Description!="" {out.Fields["描述"]=in.Description}
	if in.Name=="" {out.Missing=append(out.Missing,"机会点名称")}
	if in.CustomerID>0 {
		customer,err:=GetCustomerForUser(ctx,actor,in.CustomerID)
		if err==nil && customer.Status=="enabled" && (in.Customer=="" || in.Customer==customer.CustomerName) {
			out.Fields["客户"]=customer.CustomerName
		}
	} else if in.Customer!="" {
		customers,_,err:=ListCustomersForUser(ctx,actor,odm_model.CustomerListOptions{Keyword:in.Customer,Status:"enabled",Page:1,PageSize:8})
		if err!=nil {return nil,err}
		matches:=0
		for _, c:=range customers {
			out.Choices["客户"]=append(out.Choices["客户"],map[string]any{"id":c.ID,"name":c.CustomerName})
			if c.CustomerName==in.Customer {matches++;in.CustomerID=c.ID}
		}
		if matches==1 {out.Fields["客户"]=in.Customer;delete(out.Choices,"客户")}
	}
	if out.Fields["客户"]=="" {in.CustomerID=0;out.Missing=append(out.Missing,"客户")}
	if in.CustomerID>0 && in.BrandID==0 {
		brands,err:=ListCustomerBrands(ctx,in.CustomerID)
		if err!=nil {return nil,err}
		for _,b:=range brands {
			if b.Status!=odm_model.BrandStatusEnabled || !b.IsApproved {continue}
			if in.Brand==b.BrandName && in.Brand!="" {in.BrandID=b.ID}
			if len(out.Choices["品牌"])<10 {out.Choices["品牌"]=append(out.Choices["品牌"],map[string]any{"id":b.ID,"name":b.BrandName})}
		}
	}
	if in.CustomerID>0 && in.BrandID>0 {
		if b,err:=ResolveProjectBrand(ctx,in.CustomerID,in.BrandID,0);err==nil && b.IsApproved &&
			(in.Brand=="" || in.Brand==b.BrandName) {out.Fields["品牌"]=b.BrandName;delete(out.Choices,"品牌")}
	}
	if out.Fields["品牌"]=="" {out.Missing=append(out.Missing,"品牌")}
	types,err:=odm_model.ListProjectTypes(ctx)
	if err!=nil {return nil,err}
	for _,t:=range types {
		if t.Status!="enabled" {continue}
		if (in.TypeID==t.ID && (in.Type=="" || in.Type==t.Name)) || (in.TypeID==0 && in.Type!="" && in.Type==t.Name) {
			in.TypeID=t.ID;out.Fields["机会点类型"]=t.Name
		}
		if len(out.Choices["机会点类型"])<10 {out.Choices["机会点类型"]=append(out.Choices["机会点类型"],map[string]any{"id":t.ID,"name":t.Name})}
	}
	if out.Fields["机会点类型"]=="" {
		out.Missing=append(out.Missing,"机会点类型")
	} else {
		delete(out.Choices,"机会点类型")
	}
	if len(out.Missing)>0 {out.Message="还需要："+strings.Join(out.Missing,"、")+"。没有写入任何数据。";return out,nil}
	in.Customer=out.Fields["客户"];in.Brand=out.Fields["品牌"];in.Type=out.Fields["机会点类型"]
	out.Message="机会点草稿准备好了。核对后确认，系统按现有规则提交或发起审批。"
	if issueToken {
		if setting.SecretKey=="" {return nil,errors.New("缺少草稿签名配置")}
		out.ConfirmToken=signOpportunityToolDraft(opportunityToolDraft{Actor:actor.ID, Revision:cfg.Revision,
			Nonce:uuid.NewString(),Expires:time.Now().Add(15*time.Minute).Unix(),Input:in})
	}
	return out,nil
}

type opportunityToolDraft struct {
	Actor int64
	Revision string
	Nonce string
	Expires int64
	Input OpportunityToolInput
}

func opportunityToolSignature(data string) []byte {
	mac:=hmac.New(sha256.New,[]byte(setting.SecretKey))
	mac.Write([]byte("colaflow/business-tool/opportunity/v1:"+data))
	return mac.Sum(nil)
}

func signOpportunityToolDraft(draft opportunityToolDraft) string {
	raw,_:=json.Marshal(draft)
	data:=base64.RawURLEncoding.EncodeToString(raw)
	return data+"."+base64.RawURLEncoding.EncodeToString(opportunityToolSignature(data))
}

func readOpportunityToolDraft(ctx context.Context, actor *user_model.User, token string) (opportunityToolDraft,odm_model.AIAssistantSettings,error) {
	var draft opportunityToolDraft
	var cfg odm_model.AIAssistantSettings
	if actor==nil || len(token)>20000 || setting.SecretKey=="" {return draft,cfg,ErrAIAssistantDraftExpired}
	data,signature,ok:=strings.Cut(token,".")
	sig,err:=base64.RawURLEncoding.DecodeString(signature)
	if !ok || err!=nil || !hmac.Equal(sig,opportunityToolSignature(data)) {return draft,cfg,ErrAIAssistantDraftExpired}
	raw,err:=base64.RawURLEncoding.DecodeString(data)
	if err!=nil || json.Unmarshal(raw,&draft)!=nil || draft.Actor!=actor.ID || draft.Expires<=time.Now().Unix() {
		return draft,cfg,ErrAIAssistantDraftExpired
	}
	cfg,_,err=odm_model.GetAIAssistantSettings(ctx)
	if err!=nil {return draft,cfg,err}
	tools,err:=OpportunityBusinessTools(ctx,actor,cfg)
	if err!=nil {return draft,cfg,err}
	for _,tool:=range tools {
		if tool.Name==PrepareOpportunityTool && cfg.Revision==draft.Revision {return draft,cfg,nil}
	}
	return draft,cfg,ErrAIAssistantForbidden
}

func ReviewOpportunityToolDraft(ctx context.Context, actor *user_model.User, token string) (*BusinessToolResult,error) {
	draft,cfg,err:=readOpportunityToolDraft(ctx,actor,token)
	if err!=nil {return nil,err}
	result,err:=prepareOpportunityTool(ctx,actor,cfg,draft.Input,false)
	if err==nil && len(result.Missing)>0 {return nil,ErrAIAssistantDraftExpired}
	return result,err
}

func ConfirmOpportunityToolDraft(ctx context.Context,actor *user_model.User,token string) (*odm_model.Project,error) {
	draft,cfg,err:=readOpportunityToolDraft(ctx,actor,token)
	if err!=nil {return nil,err}
	receiptKey:=fmt.Sprintf("%x",sha256.Sum256([]byte(fmt.Sprintf("tool:opportunity:%d:%s",actor.ID,draft.Nonce))))
	receipt:=odm_model.MCPRequestReceipt{Key:receiptKey,Digest:receiptKey}
	var row *odm_model.Project
	reserveFailed:=false
	err=db.WithTx(ctx,func(tx context.Context) error {
		if _,e:=db.GetEngine(tx).Insert(&receipt);e!=nil {reserveFailed=true;return e}
		check,e:=prepareOpportunityTool(tx,actor,cfg,draft.Input,false)
		if e!=nil{return e}
		if len(check.Missing)>0{return ErrAIAssistantDraftExpired}
		in:=draft.Input
		row,e=CreateProject(tx,CreateProjectInput{CreatedBy:actor.ID,ProjectName:in.Name,CustomerID:in.CustomerID,
			BrandID:in.BrandID,ProjectTypeID:in.TypeID,Description:in.Description})
		if e!=nil{return e}
		if row==nil || row.ID<=0 {return errors.New("机会点没有返回有效编号")}
		receipt.ResultID=row.ID
		_,e=db.GetEngine(tx).ID(receiptKey).Cols("result_id").Update(&receipt)
		return e
	})
	if err==nil {return row,nil}
	if reserveFailed {
		var prior odm_model.MCPRequestReceipt
		if found,e:=db.GetEngine(ctx).ID(receiptKey).Get(&prior);e==nil && found && prior.ResultID>0 {
			return odm_model.GetProjectByID(ctx,prior.ResultID)
		}
	}
	return nil,err
}
