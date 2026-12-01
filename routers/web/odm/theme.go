// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"strings"

	"gitea.dev/modules/optional"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/web/middleware"
	"gitea.dev/services/context"
	user_service "gitea.dev/services/user"
	"gitea.dev/services/webtheme"
)

// themeMenuItem is one entry of the theme switch in the avatar menu.
type themeMenuItem struct {
	Name   string // internal theme name posted to ThemeSwitch
	Label  string
	Icon   string
	Active bool
}

// themeMenu is published as ODMThemeMenu for base/head_navbar. When the
// site enables gitea-auto it lists 白天/黑夜/跟随系统; otherwise Toggle holds
// the single theme that flips the current light or dark scheme.
type themeMenu struct {
	Items  []*themeMenuItem
	Toggle *themeMenuItem
}

// pickSchemeTheme returns the enabled theme used for a color scheme: the
// built-in gitea-<scheme> first, then the first enabled non-colorblind theme
// of that scheme.
func pickSchemeTheme(themes []*webtheme.ThemeMetaInfo, scheme string) *webtheme.ThemeMetaInfo {
	if info := webtheme.GetThemeMetaInfo("gitea-" + scheme); info != nil && info.ColorScheme == scheme {
		return info
	}
	for _, info := range themes {
		if info.ColorScheme == scheme && info.ColorblindType == "" {
			return info
		}
	}
	return nil
}

// buildThemeMenu works out the theme switch for the signed-in user. The
// current theme follows the same order as ctx.CurrentWebTheme: the user
// setting, then the theme cookie, then the site default theme.
func buildThemeMenu(ctx *context.Context) *themeMenu {
	if ctx.Doer == nil {
		return nil
	}
	name := ctx.Doer.Theme
	if name == "" {
		name = middleware.GetSiteCookie(ctx.Req, middleware.CookieTheme)
	}
	current := webtheme.GuaranteeGetThemeMetaInfo(name)

	themes := webtheme.GetAvailableThemes()
	light := pickSchemeTheme(themes, "light")
	dark := pickSchemeTheme(themes, "dark")
	auto := webtheme.GetThemeMetaInfo("gitea-auto")

	if auto != nil && light != nil && dark != nil {
		return &themeMenu{Items: []*themeMenuItem{
			{Name: light.InternalName, Label: "白天", Icon: "octicon-sun", Active: current.ColorScheme == "light"},
			{Name: dark.InternalName, Label: "黑夜", Icon: "octicon-moon", Active: current.ColorScheme == "dark"},
			{Name: auto.InternalName, Label: "跟随系统", Icon: "gitea-eclipse", Active: current.ColorScheme == "auto"},
		}}
	}

	if current.ColorScheme == "dark" {
		if light != nil {
			return &themeMenu{Toggle: &themeMenuItem{Name: light.InternalName, Label: "切换到白天", Icon: "octicon-sun"}}
		}
		return nil
	}
	if dark != nil {
		return &themeMenu{Toggle: &themeMenuItem{Name: dark.InternalName, Label: "切换到黑夜", Icon: "octicon-moon"}}
	}
	return nil
}

// publishThemeMenu hands the avatar menu theme switch to base/head_navbar.
func publishThemeMenu(ctx *context.Context) {
	if menu := buildThemeMenu(ctx); menu != nil {
		ctx.Data["ODMThemeMenu"] = menu
	}
}

// ThemeSwitch saves the theme picked in the avatar menu and returns to the
// page it was picked on. Only enabled themes are accepted.
func ThemeSwitch(ctx *context.Context) {
	name := strings.TrimSpace(ctx.FormString("theme"))
	redirectTo := ctx.FormString("redirect_to")

	if webtheme.GetThemeMetaInfo(name) == nil {
		ctx.Flash.Error("主题不可用，请刷新页面后重试")
		ctx.RedirectToCurrentSite(redirectTo, setting.AppSubURL+"/")
		return
	}
	if err := user_service.UpdateUser(ctx, ctx.Doer, &user_service.UpdateOptions{Theme: optional.Some(name)}); err != nil {
		ctx.Flash.Error("切换主题失败，请稍后重试")
	}
	ctx.RedirectToCurrentSite(redirectTo, setting.AppSubURL+"/")
}
