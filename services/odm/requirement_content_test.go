// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRequirementRichTextSafety(t *testing.T) {
	good := `<h2>标题</h2><p><strong>粗体</strong><em>斜体</em></p><ul><li>一</li></ul><ol><li>二</li></ol><a href="https://example.com">资料</a>`
	input := RequirementInput{Description: good, DescriptionFormat: "html"}
	require.NoError(t, normalizeRequirementDescription(&input))
	for _, tag := range []string{"<h2>", "<p>", "<strong>", "<em>", "<ul>", "<ol>", "<li>", `href="https://example.com"`} {
		require.Contains(t, input.Description, tag)
	}
	require.Equal(t, input.Description, RequirementDescriptionForDisplay(input.Description, "html"), "display sanitization is idempotent")
	for _, attack := range []string{
		`<script>alert(1)</script><p onclick="alert(1)">文本</p>`,
		`<a href="javascript:alert(1)">链接</a>`,
		`<a href="java&#x73;cript:alert(1)">链接</a>`,
		`<a href="data:text/html,attack">链接</a>`,
		`<img src=x onerror=alert(1)><iframe src="https://example.com"></iframe>`,
		`<svg onload=alert(1)><a href="javascript:alert(1)">链接</a></svg>`,
		`<p style="background:url(javascript:alert(1))">文本</p>`,
	} {
		t.Run(attack, func(t *testing.T) {
			cleaned := RequirementDescriptionForDisplay(attack, "html")
			for _, forbidden := range []string{"<script", "onclick=", "onerror=", "<img", "<iframe", "<svg", "javascript:", "data:text/html", "style="} {
				require.NotContains(t, strings.ToLower(cleaned), forbidden)
			}
		})
	}
}

func TestRequirementHistoricalPlainText(t *testing.T) {
	text := "<零件> & <strong>不是标签</strong>\r\n第二行"
	display := RequirementDescriptionForDisplay(text, "plain")
	require.Equal(t, "<p>&lt;零件&gt; &amp; &lt;strong&gt;不是标签&lt;/strong&gt;<br>第二行</p>", display)
	require.Equal(t, display, RequirementDescriptionForDisplay(text, ""))
	input := RequirementInput{Description: text}
	require.NoError(t, normalizeRequirementDescription(&input))
	require.Equal(t, text, input.Description)
	require.Equal(t, "plain", input.DescriptionFormat)
	require.Error(t, normalizeRequirementDescription(&RequirementInput{DescriptionFormat: "unsafe"}))
	require.Error(t, normalizeRequirementDescription(&RequirementInput{Description: "<p>" + strings.Repeat("&", 15000) + "</p>", DescriptionFormat: "html"}), "escaped output must still fit TEXT")
	require.Error(t, normalizeRequirementDescription(&RequirementInput{Description: strings.Repeat("字", 20001), DescriptionFormat: "html"}))
}
