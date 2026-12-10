// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package mail

import (
	"bytes"
	"net/mail"
	"strings"

	mail_model "gitea.dev/models/mail"
	"gitea.dev/modules/setting"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
)

func RichTextEnabled() bool {
	return setting.CfgProvider != nil && setting.ConfigSectionKeyBool(setting.CfgProvider.Section("odm.mail"), "ENABLE_RICH_TEXT", false)
}

func renderRichMail(body string) (string, error) {
	var b bytes.Buffer
	// Raw HTML is not enabled in Goldmark. A second allow-list disallows
	// even generated images, CSS, remote resources and non-web URL schemes.
	if err := goldmark.Convert([]byte(body), &b); err != nil {
		return "", err
	}
	p := bluemonday.NewPolicy()
	p.AllowElements("p", "br", "strong", "em", "ul", "ol", "li", "blockquote", "pre", "code", "h1", "h2", "h3", "h4", "a")
	p.AllowAttrs("href").OnElements("a")
	p.AllowURLSchemes("https", "http", "mailto")
	p.RequireParseableURLs(true)
	return p.Sanitize(b.String()), nil
}

func ReplyRecipients(m *mail_model.Message, accounts []*mail_model.Account, all bool) (to, cc string) {
	seen := make(map[string]bool, len(accounts))
	for _, a := range accounts {
		seen[strings.ToLower(strings.TrimSpace(a.Address))] = true
	}
	collect := func(values ...string) []string {
		var out []string
		for _, value := range values {
			rows, err := mail.ParseAddressList(value)
			if err != nil {
				continue
			}
			for _, row := range rows {
				key := strings.ToLower(strings.TrimSpace(row.Address))
				if key == "" || !strings.Contains(key, "@") || strings.ContainsAny(row.Address+row.Name, "\r\n\x00") || seen[key] {
					continue
				}
				seen[key] = true
				out = append(out, row.String())
			}
		}
		return out
	}
	if m.Direction == "out" {
		to = strings.Join(collect(m.ToAddresses), ", ")
		if all {
			cc = strings.Join(collect(m.CcAddresses), ", ")
		}
		return to, cc
	}
	reply := collect(m.ReplyTo)
	if len(reply) == 0 {
		reply = collect(m.FromAddress)
	}
	if all {
		cc = strings.Join(collect(m.ToAddresses, m.CcAddresses), ", ")
	}
	return strings.Join(reply, ", "), cc
}
