// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// Only fixed DingTalk HTTPS endpoints are used; redirects must not receive credentials.
var dingTalkHTTP = &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}}

var dingTalkTokenCache struct {
	sync.Mutex
	Key [32]byte
	Token string
	Expires time.Time
}

type dingTalkClient struct {
	settings *dingTalkConfig
}

// Do not include transport error strings, request URLs or response bodies in errors:
// legacy DingTalk URLs contain the access token, and remote errors may echo credentials.
func dingTalkRequest(ctx context.Context, method, endpoint string, input any, output any) error {
	return dingTalkRequestWithToken(ctx, method, endpoint, "", input, output)
}

// dingTalkRequestWithToken sends the new-style (api.dingtalk.com) access token
// in the x-acs-dingtalk-access-token header; an empty token sends no header.
func dingTalkRequestWithToken(ctx context.Context, method, endpoint, token string, input any, output any) error {
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return errors.New("钉钉请求编码失败")
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return errors.New("钉钉请求创建失败")
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("x-acs-dingtalk-access-token", token)
	}
	resp, err := dingTalkHTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return errors.New("钉钉请求已取消或同步超时")
		}
		return errors.New("钉钉连接失败，请检查网络或稍后重试")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("钉钉接口 HTTP %d，请检查应用凭证、权限或调用频率", resp.StatusCode)
	}
	reader := io.LimitReader(resp.Body, (8 << 20) + 1)
	raw, err := io.ReadAll(reader)
	if err != nil || len(raw) > 8 << 20 {
		return errors.New("钉钉响应读取失败或超过限制")
	}
	if err := json.Unmarshal(raw, output); err != nil {
		return errors.New("钉钉响应格式无效")
	}
	return nil
}

func (c *dingTalkClient) accessToken(ctx context.Context) (string, error) {
	key := sha256.Sum256([]byte(c.settings.CorpID + "\x00" + c.settings.ClientID + "\x00" + c.settings.Secret))
	dingTalkTokenCache.Lock()
	defer dingTalkTokenCache.Unlock()
	if dingTalkTokenCache.Key == key && time.Now().Before(dingTalkTokenCache.Expires) {
		return dingTalkTokenCache.Token, nil
	}
	var result struct {
		Token string `json:"accessToken"`
		ExpireIn int64 `json:"expireIn"`
	}
	err := dingTalkRequest(ctx, http.MethodPost, "https://api.dingtalk.com/v1.0/oauth2/accessToken",
		map[string]string{"appKey": c.settings.ClientID, "appSecret": c.settings.Secret}, &result)
	if err != nil {
		return "", err
	}
	if result.Token == "" || result.ExpireIn < 1 || result.ExpireIn > 86400 {
		return "", errors.New("钉钉未返回有效的应用凭证")
	}
	dingTalkTokenCache.Key, dingTalkTokenCache.Token = key, result.Token
	ttl := time.Duration(result.ExpireIn) * time.Second
	// Refresh before expiry without turning very short lifetimes into permanent misses.
	dingTalkTokenCache.Expires = time.Now().Add(ttl - min(time.Minute, ttl / 10))
	return result.Token, nil
}

func (c *dingTalkClient) call(ctx context.Context, path string, input, output any) error {
	for attempt := 0; attempt < 2; attempt++ {
		token, err := c.accessToken(ctx)
		if err != nil {
			return err
		}
		method := http.MethodPost
		if input == nil {
			method = http.MethodGet
		}
		var result struct {
			Code *int `json:"errcode"`
			Result json.RawMessage `json:"result"`
			Scopes json.RawMessage `json:"auth_org_scopes"`
		}
		err = dingTalkRequest(ctx, method, "https://oapi.dingtalk.com" + path + "?access_token=" + url.QueryEscape(token), input, &result)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if result.Code == nil {
			return fmt.Errorf("%s: 钉钉响应缺少状态", path)
		}
		if (*result.Code == 40014 || *result.Code == 42001 || *result.Code == 40001) && attempt == 0 {
			dingTalkTokenCache.Lock()
			if dingTalkTokenCache.Token == token {
				dingTalkTokenCache.Expires = time.Time{}
			}
			dingTalkTokenCache.Unlock()
			continue
		}
		if *result.Code != 0 {
			return fmt.Errorf("%s: 钉钉错误码 %d，请检查通讯录权限范围、应用凭证或调用频率", path, *result.Code)
		}
		data := result.Result
		if path == "/auth/scopes" {
			data = result.Scopes
		}
		if len(data) == 0 || string(data) == "null" {
			return fmt.Errorf("%s: 钉钉响应缺少数据", path)
		}
		if err := json.Unmarshal(data, output); err != nil {
			return fmt.Errorf("%s: 钉钉响应数据格式无效", path)
		}
		return nil
	}
	return errors.New("钉钉应用凭证刷新失败")
}

func (c *dingTalkClient) fullScope(ctx context.Context) error {
	var scopes struct { Departments []int64 `json:"authed_dept"` }
	if err := c.call(ctx, "/auth/scopes", nil, &scopes); err != nil {
		return err
	}
	for _, id := range scopes.Departments {
		if id == 1 {
			return nil
		}
	}
	return errors.New("全量同步要求通讯录权限覆盖企业根部门（全部员工），当前范围不足，未修改本地组织数据")
}

type dingTalkDepartment struct {
	ID        int64    `json:"dept_id"`
	ParentID  int64    `json:"parent_id"`
	Name      string   `json:"name"`
	Order     int64    `json:"order"`
	LeaderIDs []string `json:"dept_manager_userid_list"`
}

type dingTalkUser struct {
	ID            string  `json:"userid"`
	UnionID       string  `json:"unionid"`
	Name          string  `json:"name"`
	Mobile        string  `json:"mobile"`
	Email         string  `json:"email"`
	OrgEmail      string  `json:"org_email"`
	JobNumber     string  `json:"job_number"`
	Title         string  `json:"title"`
	ManagerUserID string  `json:"manager_userid"`
	DepartmentIDs []int64 `json:"dept_id_list"`
	// MainDepartmentID is the DingTalk main department (external id), 0 when
	// it could not be determined. It is not part of /topapi/v2/user/get.
	MainDepartmentID int64 `json:"-"`
}

type dingTalkSnapshot struct {
	Departments []*dingTalkDepartment
	People      map[string]*dingTalkUser
	// RosterNote explains why main departments could not be read from the roster.
	RosterNote string
}

// dingTalkRosterBatch is the userIdList limit of the roster field API.
const dingTalkRosterBatch = 100

// rosterMainDepartments reads the roster field sys00-mainDeptId (主部门id).
//
// DingTalk 「获取员工花名册字段信息」:
//
//	POST https://api.dingtalk.com/v1.0/hrm/rosters/lists/query
//	header x-acs-dingtalk-access-token; body userIdList (≤100), fieldFilterList, appAgentId
//	https://open.dingtalk.com/document/development/api-getemployeerosterbyfield
//
// Field codes: https://open.dingtalk.com/document/orgapp/roster-custom-field-business-code
// The application needs the permission 智能人事个人信息读权限 (qyapi_hrm_read_user).
// /topapi/v2/user/get has no main department field
// (https://open.dingtalk.com/document/development/query-user-details), so the
// first entry of dept_id_list must not be taken as the main department.
func (c *dingTalkClient) rosterMainDepartments(ctx context.Context, userIDs []string) (map[string]int64, error) {
	agentID, err := strconv.ParseInt(c.settings.AgentID, 10, 64)
	if err != nil || agentID <= 0 {
		return nil, errors.New("未配置有效的钉钉应用 AgentId，无法读取花名册主部门")
	}
	result := make(map[string]int64, len(userIDs))
	for start := 0; start < len(userIDs); start += dingTalkRosterBatch {
		end := min(start+dingTalkRosterBatch, len(userIDs))
		token, err := c.accessToken(ctx)
		if err != nil {
			return nil, err
		}
		var page struct {
			Result []struct {
				UserID        string `json:"userId"`
				FieldDataList []struct {
					FieldCode      string `json:"fieldCode"`
					FieldValueList []struct {
						Value string `json:"value"`
					} `json:"fieldValueList"`
				} `json:"fieldDataList"`
			} `json:"result"`
		}
		err = dingTalkRequestWithToken(ctx, http.MethodPost, "https://api.dingtalk.com/v1.0/hrm/rosters/lists/query", token, map[string]any{
			"userIdList": userIDs[start:end], "fieldFilterList": []string{"sys00-mainDeptId"}, "appAgentId": agentID,
		}, &page)
		if err != nil {
			return nil, fmt.Errorf("花名册主部门读取失败（需要智能人事个人信息读权限）: %w", err)
		}
		for _, person := range page.Result {
			for _, field := range person.FieldDataList {
				if field.FieldCode != "sys00-mainDeptId" {
					continue
				}
				for _, value := range field.FieldValueList {
					if id, err := strconv.ParseInt(value.Value, 10, 64); err == nil && id > 0 {
						result[person.UserID] = id
					}
				}
			}
		}
	}
	return result, nil
}

// fillMainDepartments sets MainDepartmentID. A person in exactly one
// department has that department; for several departments the roster value
// is used only when it is one of them. Otherwise it stays 0 and the person is
// listed for administrator confirmation. Roster failures do not cancel the batch.
func (c *dingTalkClient) fillMainDepartments(ctx context.Context, snapshot *dingTalkSnapshot) {
	var ask []string
	for _, person := range snapshot.People {
		person.MainDepartmentID = 0
		if len(person.DepartmentIDs) == 1 {
			person.MainDepartmentID = person.DepartmentIDs[0]
			continue
		}
		ask = append(ask, person.ID)
	}
	if len(ask) == 0 {
		return
	}
	mains, err := c.rosterMainDepartments(ctx, ask)
	if err != nil {
		snapshot.RosterNote = err.Error()
		return
	}
	for _, id := range ask {
		person, main := snapshot.People[id], mains[id]
		for _, departmentID := range person.DepartmentIDs {
			if main != 0 && departmentID == main {
				person.MainDepartmentID = main
			}
		}
	}
}

func (c *dingTalkClient) department(ctx context.Context, id int64) (*dingTalkDepartment, error) {
	var d dingTalkDepartment
	err := c.call(ctx, "/topapi/v2/department/get", map[string]any{"dept_id": id, "language": "zh_CN"}, &d)
	if err != nil {
		return nil, err
	}
	if d.ID != id || d.Name == "" {
		return nil, fmt.Errorf("部门 %d 详情不完整", id)
	}
	return &d, nil
}

func (c *dingTalkClient) snapshot(ctx context.Context) (*dingTalkSnapshot, error) {
	if err := c.fullScope(ctx); err != nil {
		return nil, err
	}
	root, err := c.department(ctx, 1)
	if err != nil {
		return nil, err
	}
	root.ParentID = 0
	snapshot := &dingTalkSnapshot{Departments: []*dingTalkDepartment{root}, People: map[string]*dingTalkUser{}}
	seen := map[int64]bool{1: true}
	listedMembers := map[int64]map[string]bool{}
	for i := 0; i < len(snapshot.Departments); i++ {
		d := snapshot.Departments[i]
		var children []*dingTalkDepartment
		if err := c.call(ctx, "/topapi/v2/department/listsub", map[string]any{"dept_id": d.ID, "language": "zh_CN"}, &children); err != nil {
			return nil, fmt.Errorf("部门 %d 子部门读取失败: %w", d.ID, err)
		}
		for _, child := range children {
			if child == nil || child.ID < 1 || seen[child.ID] {
				return nil, errors.New("钉钉部门树存在重复或无效节点，本批次取消")
			}
			detail, err := c.department(ctx, child.ID)
			if err != nil {
				return nil, err
			}
			if detail.ParentID != d.ID {
				return nil, errors.New("读取期间部门层级发生变化，请重试")
			}
			seen[child.ID] = true
			snapshot.Departments = append(snapshot.Departments, detail)
			if len(snapshot.Departments) > 50000 {
				return nil, errors.New("部门数量超过同步上限")
			}
		}
		listedMembers[d.ID] = map[string]bool{}
		cursor := int64(0)
		cursors := map[int64]bool{}
		for {
			if cursors[cursor] {
				return nil, fmt.Errorf("部门 %d 员工分页游标重复", d.ID)
			}
			cursors[cursor] = true
			var page struct {
				List *[]*dingTalkUser `json:"list"`
				HasMore *bool `json:"has_more"`
				NextCursor *int64 `json:"next_cursor"`
			}
			if err := c.call(ctx, "/topapi/v2/user/list", map[string]any{
				"dept_id": d.ID, "cursor": cursor, "size": 100, "language": "zh_CN",
			}, &page); err != nil { return nil, fmt.Errorf("部门 %d 员工分页读取失败: %w", d.ID, err) }
			if page.List == nil || page.HasMore == nil {
				return nil, errors.New("员工分页响应不完整，本批次取消")
			}
			for _, entry := range *page.List {
				if entry == nil || entry.ID == "" {
					return nil, errors.New("员工列表缺少 userId")
				}
				if listedMembers[d.ID][entry.ID] {
					return nil, errors.New("员工分页存在重复数据，本批次取消")
				}
				listedMembers[d.ID][entry.ID] = true
				person := snapshot.People[entry.ID]
				if person == nil {
					var detail dingTalkUser
					if err := c.call(ctx, "/topapi/v2/user/get", map[string]string{"userid": entry.ID, "language": "zh_CN"}, &detail); err != nil {
						return nil, fmt.Errorf("员工详情读取失败: %w", err)
					}
					if detail.ID != entry.ID || detail.Name == "" || len(detail.DepartmentIDs) == 0 {
						return nil, errors.New("员工详情不完整，本批次取消")
					}
					person = &detail
					snapshot.People[entry.ID] = person
				}
				found := false
				for _, id := range person.DepartmentIDs {
					if id == d.ID {
						found = true
					}
				}
				if !found {
					return nil, errors.New("读取期间员工部门关系发生变化，请重试")
				}
			}
			if !*page.HasMore {
				break
			}
			if len(*page.List) == 0 || page.NextCursor == nil || *page.NextCursor < 0 {
				return nil, errors.New("员工分页不完整，本批次取消")
			}
			cursor = *page.NextCursor
			if len(cursors) > 10000 {
				return nil, errors.New("员工分页数量超过同步上限")
			}
		}
	}
	for _, person := range snapshot.People {
		for _, id := range person.DepartmentIDs {
			if !seen[id] || !listedMembers[id][person.ID] {
				return nil, errors.New("员工存在不可见或变动中的部门关系，本批次取消，请重试并检查通讯录范围")
			}
		}
	}
	c.fillMainDepartments(ctx, snapshot)
	// Recheck scope immediately before applying; a scope reduction must never look like resignations.
	if err := c.fullScope(ctx); err != nil {
		return nil, err
	}
	return snapshot, nil
}

type DingTalkEnterprise struct {
	CorpID           string `json:"corp_id"`
	Name             string `json:"name"`
	RootDepartmentID string `json:"root_department_id"`
}

// The enterprise root department provides its directory name; CorpID is administrator configuration.
func TestDingTalkConnection(ctx context.Context) (*DingTalkEnterprise, error) {
	config, err := loadDingTalkConfig(ctx)
	if err != nil {
		return nil, err
	}
	client := &dingTalkClient{settings: config}
	if err := client.fullScope(ctx); err != nil {
		return nil, invalidOrg(err.Error())
	}
	root, err := client.department(ctx, 1)
	if err != nil {
		return nil, invalidOrg(err.Error())
	}
	return &DingTalkEnterprise{CorpID: config.CorpID, Name: root.Name, RootDepartmentID: strconv.FormatInt(root.ID, 10)}, nil
}
