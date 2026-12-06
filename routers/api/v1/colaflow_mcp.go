// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v1

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"

	auth_model "gitea.dev/models/auth"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"
	webctx "gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const colaMCPVersion = "2025-11-25"

func colaMCPVersionOK(s string) bool {
	return s==colaMCPVersion || s=="2025-06-18" || s=="2025-03-26"
}

func colaMCP(ctx *webctx.APIContext) {
	ctx.Resp.Header().Set("Cache-Control","no-store")
	if origin:=ctx.Req.Header.Get("Origin");origin!="" {
		given,e1:=url.Parse(origin)
		expected,e2:=url.Parse(setting.AppURL)
		if e1!=nil || e2!=nil || given.Scheme!=expected.Scheme ||
			!strings.EqualFold(given.Host,expected.Host) || given.User!=nil ||
			given.Path!="" || given.RawQuery!="" || given.Fragment!="" {
			ctx.APIError(http.StatusForbidden,"MCP Origin is not allowed")
			return
		}
	}
	// Accept scoped Gitea Bearer tokens, not cookies or tokens supplied in a URL.
	header:=strings.Fields(ctx.Req.Header.Get("Authorization"))
	scope,scoped:=user_model.GetDoerTokenScope(ctx.Doer)
	query:=ctx.Req.URL.Query()
	if len(header)!=2 || !strings.EqualFold(header[0],"Bearer") || !scoped ||
		ctx.Data["AuthedMethod"]!="oauth2" || ctx.Doer==nil || ctx.Doer.ID<=0 ||
		query.Has("token") || query.Has("access_token") || query.Has("sudo") || ctx.Req.Header.Get("Sudo")!="" {
		ctx.Resp.Header().Set("WWW-Authenticate","Bearer")
		ctx.APIError(http.StatusUnauthorized,"MCP requires a scoped Bearer token")
		return
	}
	allowed,err:=scope.HasScope(auth_model.GetRequiredScopes(auth_model.Read,auth_model.AccessTokenScopeCategoryUser)...)
	if err!=nil || !allowed {
		ctx.APIError(http.StatusForbidden,"MCP requires read:user scope")
		return
	}
	cfg,_,err:=odm_model.GetAIAssistantSettings(ctx)
	if err!=nil {ctx.APIErrorInternal(err);return}
	if !cfg.MCPEnabled || !cfg.AllowsAccount(ctx.Doer.ID) {
		ctx.APIError(http.StatusForbidden,"ColaFlow MCP is not enabled for this account")
		return
	}
	if ctx.Req.Method!=http.MethodPost {
		ctx.Resp.Header().Set("Allow",http.MethodPost)
		ctx.Resp.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	kind,_,_:=mime.ParseMediaType(ctx.Req.Header.Get("Content-Type"))
	if kind!="application/json" {
		ctx.APIError(http.StatusUnsupportedMediaType,"MCP requires application/json")
		return
	}
	var req struct {
		JSONRPC string `json:"jsonrpc"`
		ID json.RawMessage `json:"id"`
		Method string `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	rpcError:=func(status,code int,message string){
		ctx.JSON(status,map[string]any{"jsonrpc":"2.0","id":req.ID,"error":map[string]any{"code":code,"message":message}})
	}
	dec:=json.NewDecoder(http.MaxBytesReader(ctx.Resp,ctx.Req.Body,64<<10))
	if err:=dec.Decode(&req);err!=nil || dec.Decode(new(any))!=io.EOF {
		req.ID=nil
		rpcError(http.StatusBadRequest,-32700,"Invalid JSON-RPC payload")
		return
	}
	if req.JSONRPC!="2.0" || req.Method=="" {
		rpcError(http.StatusBadRequest,-32600,"Invalid JSON-RPC request")
		return
	}
	if v:=ctx.Req.Header.Get("MCP-Protocol-Version");v!="" && !colaMCPVersionOK(v) {
		rpcError(http.StatusBadRequest,-32600,"Unsupported MCP protocol version")
		return
	}
	if len(req.ID)==0 {
		ctx.Resp.WriteHeader(http.StatusAccepted)
		return // In particular notifications/initialized never trigger business actions.
	}
	var id any
	_ = json.Unmarshal(req.ID,&id)
	switch id.(type) {
	case string,float64:
	default:
		req.ID=nil
		rpcError(http.StatusBadRequest,-32600,"Invalid JSON-RPC ID")
		return
	}
	ok:=func(result any){ctx.JSON(http.StatusOK,map[string]any{"jsonrpc":"2.0","id":req.ID,"result":result})}
	switch req.Method {
	case "initialize":
		var params struct {Version string `json:"protocolVersion"`}
		if json.Unmarshal(req.Params,&params)!=nil || params.Version=="" {
			rpcError(http.StatusOK,-32602,"protocolVersion is required");return
		}
		if !colaMCPVersionOK(params.Version) {params.Version=colaMCPVersion}
		ok(map[string]any{"protocolVersion":params.Version,"capabilities":map[string]any{"tools":map[string]any{}},
			"serverInfo":map[string]string{"name":"colaflow","version":"1.0.0"},
			"instructions":"ColaFlow business tools. Writes require the authenticated user to review and confirm in ColaFlow."})
	case "ping":
		ok(map[string]any{})
	case "tools/list":
		list,e:=odm_service.OpportunityBusinessTools(ctx,ctx.Doer,cfg)
		if e!=nil {rpcError(http.StatusOK,-32603,"Cannot list tools");return}
		ok(map[string]any{"tools":list})
	case "tools/call":
		var params struct {Name string `json:"name"`; Arguments json.RawMessage `json:"arguments"`}
		if json.Unmarshal(req.Params,&params)!=nil || params.Name=="" {
			rpcError(http.StatusOK,-32602,"Tool name is required");return
		}
		result,e:=odm_service.RunOpportunityBusinessTool(ctx,ctx.Doer,params.Name,params.Arguments)
		if e!=nil {
			message:="业务工具暂时不可用。"
			if errors.Is(e,odm_service.ErrAIAssistantForbidden) {
				rpcError(http.StatusOK,-32602,"Tool is not available to this account");return
			}
			if errors.Is(e,odm_service.ErrAIAssistantInput) {message="工具参数格式无效。"}
			ok(map[string]any{"isError":true,"content":[]map[string]string{{"type":"text","text":message}}})
			return
		}
		if result.ConfirmToken!="" {
			result.ReviewURL=setting.AppURL+"odm/ai-assistant/business-review#"+result.ConfirmToken
			result.ConfirmToken=""
		}
		payload,_:=json.Marshal(result)
		response:=map[string]any{"content":[]map[string]string{{"type":"text","text":string(payload)}}}
		if ctx.Req.Header.Get("MCP-Protocol-Version")!="2025-03-26" {response["structuredContent"]=result}
		ok(response)
	default:
		rpcError(http.StatusOK,-32601,"Method not found")
	}
}
