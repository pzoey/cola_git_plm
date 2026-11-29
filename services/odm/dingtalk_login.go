// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"
)

// 应用侧配置（钉钉开放平台 / 该企业内部应用，T17）：
//
//  1. 登录回调地址（须与系统 AppURL 的协议和主机完全一致，不要多余斜杠）：
//     {AppURL 去掉末尾 /}/user/login/dingtalk/callback
//  2. 登录权限：开通「登录」能力，授权 scope=openid，用于换取用户 UnionID；
//     如需用钉钉 userid 兜底匹配，还需开通「根据 unionid 获取成员」的通讯录权限。
//  3. 任务工作通知还需在应用中填写 AgentId，并开通「企业内工作通知 / 发送工作通知」权限。
//
// 本登录只匹配已经绑定的 odm_org_employee，不会自动创建 PLM 账号，也不会自动绑定。

const dingTalkLoginAuthorizeEndpoint = "https://login.dingtalk.com/oauth2/auth"
const dingTalkUserAccessTokenEndpoint = "https://api.dingtalk.com/v1.0/oauth2/userAccessToken"
const dingTalkUserMeEndpoint = "https://api.dingtalk.com/v1.0/contact/users/me"

// DingTalkLoginCallbackURL is the OAuth redirect URI registered on the DingTalk app.
func DingTalkLoginCallbackURL() string {
	if strings.TrimSpace(setting.AppURL) == "" {
		return ""
	}
	return strings.TrimSuffix(setting.AppURL, "/") + "/user/login/dingtalk/callback"
}

// DingTalkLoginAuthorizeURL starts the DingTalk authorization-code redirect.
func DingTalkLoginAuthorizeURL(ctx context.Context, state string) (string, error) {
	if strings.TrimSpace(state) == "" {
		return "", fmt.Errorf("登录状态无效")
	}
	settings, err := dingTalkSettings(ctx)
	if err != nil {
		return "", fmt.Errorf("读取钉钉配置失败")
	}
	if !settings.Enabled {
		return "", fmt.Errorf("钉钉集成未启用，无法使用钉钉登录")
	}
	if strings.TrimSpace(settings.ClientID) == "" {
		return "", fmt.Errorf("钉钉应用未配置 Client ID，无法使用钉钉登录")
	}
	callback := DingTalkLoginCallbackURL()
	if callback == "" {
		return "", fmt.Errorf("系统 AppURL 未配置，无法发起钉钉登录")
	}
	params := url.Values{}
	params.Set("redirect_uri", callback)
	params.Set("response_type", "code")
	params.Set("client_id", strings.TrimSpace(settings.ClientID))
	params.Set("scope", "openid")
	params.Set("state", state)
	params.Set("prompt", "consent")
	return dingTalkLoginAuthorizeEndpoint + "?" + params.Encode(), nil
}

// ResolveDingTalkLoginUser exchanges the authorization code and maps it to a
// bound, active PLM user. It never creates a user and never writes a binding.
func ResolveDingTalkLoginUser(ctx context.Context, code string) (*user_model.User, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, fmt.Errorf("钉钉未返回授权码")
	}
	settings, err := dingTalkSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("读取钉钉配置失败")
	}
	if !settings.Enabled {
		return nil, fmt.Errorf("钉钉集成未启用，无法使用钉钉登录")
	}
	config, err := loadDingTalkConfig(ctx)
	if err != nil {
		return nil, err
	}
	unionID, err := exchangeDingTalkLoginUnionID(ctx, config, code)
	if err != nil {
		return nil, err
	}
	employee, err := findDingTalkEmployeeForLogin(ctx, unionID)
	if err != nil {
		return nil, err
	}
	if employee == nil {
		return nil, fmt.Errorf("未找到已绑定的钉钉账号，无法登录（系统不会自动创建或绑定账号）")
	}
	if employee.EmploymentStatus != orgActive {
		return nil, fmt.Errorf("钉钉账号已停用或已离职，无法登录")
	}
	if employee.PLMUserID == nil || *employee.PLMUserID <= 0 {
		return nil, fmt.Errorf("该钉钉账号尚未绑定 PLM 用户，无法登录（系统不会自动绑定）")
	}
	user, err := user_model.GetUserByID(ctx, *employee.PLMUserID)
	if err != nil || user == nil {
		return nil, fmt.Errorf("绑定的 PLM 账号不存在或不可用，无法登录")
	}
	if !user.IsActive || user.ProhibitLogin || user.IsOrganization() {
		return nil, fmt.Errorf("绑定的 PLM 账号不可用，无法登录")
	}
	return user, nil
}

func exchangeDingTalkLoginUnionID(ctx context.Context, config *dingTalkConfig, code string) (string, error) {
	var tokenResult struct {
		AccessToken string `json:"accessToken"`
	}
	err := dingTalkLoginJSONRequest(ctx, http.MethodPost, dingTalkUserAccessTokenEndpoint, nil, map[string]string{
		"clientId":     config.ClientID,
		"clientSecret": config.Secret,
		"code":         code,
		"grantType":    "authorization_code",
	}, &tokenResult)
	if err != nil {
		return "", fmt.Errorf("换取钉钉登录凭证失败")
	}
	if strings.TrimSpace(tokenResult.AccessToken) == "" {
		return "", fmt.Errorf("钉钉未返回登录凭证")
	}
	var profile struct {
		UnionID string `json:"unionId"`
	}
	err = dingTalkLoginJSONRequest(ctx, http.MethodGet, dingTalkUserMeEndpoint, map[string]string{
		"x-acs-dingtalk-access-token": tokenResult.AccessToken,
	}, nil, &profile)
	if err != nil {
		return "", fmt.Errorf("读取钉钉登录身份失败")
	}
	unionID := strings.TrimSpace(profile.UnionID)
	if unionID == "" {
		return "", fmt.Errorf("钉钉未返回 UnionID")
	}
	return unionID, nil
}

func findDingTalkEmployeeForLogin(ctx context.Context, unionID string) (*odm_model.OrganizationEmployee, error) {
	if unionID != "" {
		row, err := lookupDingTalkEmployee(ctx, "source_type = ? AND union_id = ?", "dingtalk", unionID)
		if err != nil {
			return nil, err
		}
		if row != nil {
			return row, nil
		}
	}
	userID, err := dingTalkUserIDByUnionID(ctx, unionID)
	if err != nil || strings.TrimSpace(userID) == "" {
		return nil, nil
	}
	return lookupDingTalkEmployee(ctx, "source_type = ? AND external_user_id = ?", "dingtalk", strings.TrimSpace(userID))
}

func lookupDingTalkEmployee(ctx context.Context, cond string, args ...any) (*odm_model.OrganizationEmployee, error) {
	row := new(odm_model.OrganizationEmployee)
	has, err := db.GetEngine(ctx).Where(cond, args...).Get(row)
	if err != nil {
		return nil, fmt.Errorf("查询钉钉账号绑定失败")
	}
	if !has {
		return nil, nil
	}
	return row, nil
}

func dingTalkUserIDByUnionID(ctx context.Context, unionID string) (string, error) {
	if strings.TrimSpace(unionID) == "" {
		return "", nil
	}
	config, err := loadDingTalkConfig(ctx)
	if err != nil {
		return "", err
	}
	client := &dingTalkClient{settings: config}
	var result struct {
		UserID      string `json:"userid"`
		ContactType int    `json:"contact_type"`
	}
	if err := client.call(ctx, "/topapi/user/getbyunionid", map[string]string{"unionid": unionID}, &result); err != nil {
		return "", err
	}
	if result.ContactType != 0 {
		return "", nil
	}
	return strings.TrimSpace(result.UserID), nil
}

// dingTalkLoginJSONRequest talks to DingTalk login endpoints. Errors never
// include URLs, headers, tokens or response bodies.
func dingTalkLoginJSONRequest(ctx context.Context, method, endpoint string, headers map[string]string, input, output any) error {
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return fmt.Errorf("钉钉请求编码失败")
		}
		body = strings.NewReader(string(data))
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return fmt.Errorf("钉钉请求创建失败")
	}
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := dingTalkHTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("钉钉请求已取消或超时")
		}
		return fmt.Errorf("钉钉连接失败，请检查网络或稍后重试")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 8<<20))
		return fmt.Errorf("钉钉接口 HTTP %d，请检查应用凭证、登录权限或回调地址", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, (8<<20)+1))
	if err != nil || len(raw) > 8<<20 {
		return fmt.Errorf("钉钉响应读取失败或超过限制")
	}
	if err := json.Unmarshal(raw, output); err != nil {
		return fmt.Errorf("钉钉响应格式无效")
	}
	return nil
}
