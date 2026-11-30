// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strings"

	auth_model "gitea.dev/models/auth"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	odm_router "gitea.dev/routers/web/odm"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// Dedicated DingTalk login (T17). This is not the generic OAuth provider:
// a successful callback never auto-registers or auto-binds an account.
//
// 应用侧配置（钉钉开放平台 / 该企业内部应用）：
//  1. 回调地址：{AppURL 去掉末尾 /}/user/login/dingtalk/callback
//  2. 开通「登录」能力，授权 scope=openid（获取 UnionID）；userid 兜底匹配还需
//     「根据 unionid 获取成员」通讯录权限。
//  3. 任务工作通知另需 AgentId 和「企业内工作通知」权限。

const (
	dingTalkLoginStateSessionKey  = "dingtalkLoginState"
	dingTalkLoginTargetSessionKey = "dingtalkLoginTarget"
	// dingTalkLoginTargetWorkshop sends a finished DingTalk login back to the
	// 「美源车间」page instead of the PLM workbench.
	dingTalkLoginTargetWorkshop = "workshop"
)

// DingTalkSignIn starts the DingTalk authorization-code redirect.
func DingTalkSignIn(ctx *context.Context) {
	rememberAuthRedirectLink(ctx)
	startDingTalkSignIn(ctx, "")
}

// DingTalkWorkshopSignIn starts the same DingTalk login for the「美源车间」
// entry. The callback URL registered on the DingTalk app is unchanged; only a
// session mark decides where the finished login lands.
func DingTalkWorkshopSignIn(ctx *context.Context) {
	if ctx.IsSigned {
		ctx.Redirect(setting.AppSubURL + odm_service.ProductionAssistantPath)
		return
	}
	startDingTalkSignIn(ctx, dingTalkLoginTargetWorkshop)
}

func startDingTalkSignIn(ctx *context.Context, target string) {
	state, err := newDingTalkLoginState()
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if err := ctx.Session.Set(dingTalkLoginStateSessionKey, state); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if target == "" {
		err = ctx.Session.Delete(dingTalkLoginTargetSessionKey)
	} else {
		err = ctx.Session.Set(dingTalkLoginTargetSessionKey, target)
	}
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if err := ctx.Session.Release(); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	authorizeURL, err := odm_service.DingTalkLoginAuthorizeURL(ctx, state)
	if err != nil {
		failDingTalkSignIn(ctx, target, err.Error())
		return
	}
	ctx.Redirect(authorizeURL)
}

// DingTalkSignInCallback finishes the dedicated DingTalk login round-trip.
func DingTalkSignInCallback(ctx *context.Context) {
	expected, _ := ctx.Session.Get(dingTalkLoginStateSessionKey).(string)
	target, _ := ctx.Session.Get(dingTalkLoginTargetSessionKey).(string)
	_ = ctx.Session.Delete(dingTalkLoginStateSessionKey)
	_ = ctx.Session.Delete(dingTalkLoginTargetSessionKey)
	_ = ctx.Session.Release()

	if ctx.Req.FormValue("error") != "" {
		failDingTalkSignIn(ctx, target, "钉钉登录已取消或被拒绝")
		return
	}
	state := strings.TrimSpace(ctx.Req.FormValue("state"))
	if expected == "" || state == "" || !dingTalkLoginStateEqual(expected, state) {
		failDingTalkSignIn(ctx, target, "钉钉登录状态无效或已过期，请重新发起")
		return
	}

	u, err := odm_service.ResolveDingTalkLoginUser(ctx, ctx.Req.FormValue("code"))
	if err != nil {
		log.Warn("Failed DingTalk authentication attempt from %s", ctx.RemoteAddr())
		if user_model.IsErrUserProhibitLogin(err) {
			if target == dingTalkLoginTargetWorkshop {
				odm_router.RenderProductionAssistantMessage(ctx, http.StatusForbidden, "账号不可用", "当前账号已被禁止登录，请联系管理员。", false)
				return
			}
			ctx.Data["Title"] = ctx.Tr("auth.prohibit_login")
			ctx.HTML(http.StatusOK, "user/auth/prohibit_login")
			return
		}
		failDingTalkSignIn(ctx, target, err.Error())
		return
	}

	hasTwoFactor, err := auth_model.HasTwoFactorOrWebAuthn(ctx, u.ID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if target == dingTalkLoginTargetWorkshop {
		if hasTwoFactor {
			// The two-factor pages belong to the PLM site; the closed mobile
			// entry does not open them.
			odm_router.RenderProductionAssistantMessage(ctx, http.StatusForbidden, "需要两步验证", "该账号已开启两步验证，请在电脑端登录处理。", false)
			return
		}
		handleSignInFull(ctx, u, false)
		if ctx.Written() {
			return
		}
		ctx.Redirect(setting.AppSubURL + odm_service.ProductionAssistantPath)
		return
	}
	if hasTwoFactor {
		handleTwoFactorRequired(ctx, u, false, nil)
		return
	}
	handleSignIn(ctx, u, false)
}

func newDingTalkLoginState() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func dingTalkLoginStateEqual(expected, actual string) bool {
	if len(expected) == 0 || len(expected) != len(actual) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(expected), []byte(actual)) == 1
}

func failDingTalkSignIn(ctx *context.Context, target, message string) {
	if target == dingTalkLoginTargetWorkshop {
		odm_router.RenderProductionAssistantMessage(ctx, http.StatusOK, "登录失败", message, true)
		return
	}
	// The message is shown on the login page after the redirect, so it must be
	// stored for the next request (no "current page only" flag).
	ctx.Flash.Error(message)
	ctx.Redirect(setting.AppSubURL + "/user/login")
}
