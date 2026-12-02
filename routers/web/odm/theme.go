// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"strings"

	user_model "gitea.dev/models/user"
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

// odmUISizeSettingKey stores the personal interface size. 大 is the current
// look and is stored as no setting at all.
const odmUISizeSettingKey = "odm.ui.size"

// odmUISizes lists the interface sizes of the avatar menu, largest first.
var odmUISizes = []struct{ Value, Label string }{
	{"large", "大"},
	{"medium", "中"},
	{"small", "小"},
}

func validUISize(size string) bool {
	for _, s := range odmUISizes {
		if s.Value == size {
			return true
		}
	}
	return false
}

// currentUISize reads the interface size of the signed-in user; anything
// unknown falls back to 大.
func currentUISize(ctx *context.Context) string {
	if ctx.Doer == nil {
		return "large"
	}
	size, err := user_model.GetUserSetting(ctx, ctx.Doer.ID, odmUISizeSettingKey, "large")
	if err != nil || !validUISize(size) {
		return "large"
	}
	return size
}

// publishThemeMenu hands the avatar menu 「外观」 section (theme and interface
// size) to base/head_navbar. ODMUISize is only set for 中/小 so the 大 pages
// keep the current markup.
func publishThemeMenu(ctx *context.Context) {
	if ctx.Doer == nil {
		return
	}
	if menu := buildThemeMenu(ctx); menu != nil {
		ctx.Data["ODMThemeMenu"] = menu
	}
	size := currentUISize(ctx)
	items := make([]*themeMenuItem, 0, len(odmUISizes))
	for _, s := range odmUISizes {
		items = append(items, &themeMenuItem{Name: s.Value, Label: s.Label, Active: s.Value == size})
	}
	ctx.Data["ODMSizeMenu"] = items
	if size != "large" {
		ctx.Data["ODMUISize"] = size
	}
}

// ThemeSwitch saves the theme or the interface size picked in the avatar menu
// and returns to the page it was picked on. Only enabled themes and the three
// sizes are accepted.
func ThemeSwitch(ctx *context.Context) {
	redirectTo := ctx.FormString("redirect_to")
	if size := strings.TrimSpace(ctx.FormString("size")); size != "" {
		var err error
		switch {
		case !validUISize(size):
			ctx.Flash.Error("界面大小不可用，请刷新页面后重试")
		case size == "large":
			err = user_model.DeleteUserSetting(ctx, ctx.Doer.ID, odmUISizeSettingKey)
		default:
			err = user_model.SetUserSetting(ctx, ctx.Doer.ID, odmUISizeSettingKey, size)
		}
		if err != nil {
			ctx.Flash.Error("切换界面大小失败，请稍后重试")
		}
		ctx.RedirectToCurrentSite(redirectTo, setting.AppSubURL+"/")
		return
	}

	name := strings.TrimSpace(ctx.FormString("theme"))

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
