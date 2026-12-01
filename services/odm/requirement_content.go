// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"html"
	"strings"
	"sync"

	"github.com/microcosm-cc/bluemonday"
)

const RequirementDescriptionHTML = "html"

// Reuse Gitea's HTML sanitizer dependency, with a deliberately small policy for
// user-authored rich text. No styles, event handlers, embeds or external images.
var requirementContentPolicy = sync.OnceValue(func() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("p", "div", "br", "h1", "h2", "h3", "h4", "h5", "h6", "b", "strong", "i", "em", "ul", "ol", "li")
	p.AllowURLSchemes("http", "https", "mailto")
	p.AllowRelativeURLs(true)
	p.AllowAttrs("href").OnElements("a")
	p.RequireNoFollowOnLinks(true)
	return p
})

func normalizeRequirementDescription(input *RequirementInput) error {
	if len(input.Description) > 60000 {
		return fmt.Errorf("工作事项描述过长，请控制在 60000 字节以内")
	}
	switch input.DescriptionFormat {
	case "", "plain":
		input.DescriptionFormat = "plain"
	case RequirementDescriptionHTML:
		input.Description = requirementContentPolicy().Sanitize(input.Description)
		if len(input.Description) > 60000 {
			return fmt.Errorf("工作事项描述格式化后过长，请减少内容")
		}
	default:
		return fmt.Errorf("工作事项描述格式不正确")
	}
	return nil
}

// Format metadata, rather than detecting HTML-looking text, preserves historical
// descriptions such as '<零件>' and line breaks exactly as user text.
func RequirementDescriptionForDisplay(description, format string) string {
	if format == RequirementDescriptionHTML {
		return requirementContentPolicy().Sanitize(description)
	}
	return "<p>" + strings.ReplaceAll(html.EscapeString(strings.ReplaceAll(description, "\r\n", "\n")), "\n", "<br>") + "</p>"
}
