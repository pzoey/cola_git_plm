// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package templates

import (
	"bytes"
	"html/template"
	"os"
	"testing"

	mail_model "gitea.dev/models/mail"
	mail_service "gitea.dev/services/mail"

	"github.com/stretchr/testify/require"
)

func TestMailProcessStatusRendering(t *testing.T) {
	for _, page := range []string{"mail_list", "mail_detail"} {
		tmpl := template.New("page").Funcs(newFuncMapWebPage())
		for _, name := range []string{page, "mail_styles", "mail_nav", "mail_status", "mail_process_status"} {
			b, err := os.ReadFile("../../templates/user/settings/" + name + ".tmpl")
			require.NoError(t, err)
			child := tmpl
			if name != page {
				child = tmpl.New("user/settings/" + name)
			}
			_, err = child.Parse(string(b))
			require.NoError(t, err)
		}
		for _, name := range []string{"base/head", "base/footer", "base/alert"} {
			_, err := tmpl.New(name).Parse("")
			require.NoError(t, err)
		}
		for _, option := range mail_model.ProcessStatuses() {
			t.Run(page+"/"+option.Value, func(t *testing.T) {
				m := &mail_model.Message{ID: 8, Direction: "in", ProcessStatus: option.Value, Status: "received", IsRead: true}
				data := map[string]any{"MailMessage": m, "MailFilter": mail_service.ListOptions{Direction: "in", ProcessStatus: option.Value, Page: 1}, "MailRows": []mail_service.MessageRow{{Message: m}}, "MailProcessStatuses": mail_model.ProcessStatuses(), "MailAttachments": []*mail_model.Attachment{}}
				var b bytes.Buffer
				require.NoError(t, tmpl.ExecuteTemplate(&b, "page", data))
				out := b.String()
				require.Contains(t, out, option.Label)
				if page == "mail_list" {
					require.Contains(t, out, "阅读状态")
					require.Contains(t, out, "已读")
					require.Contains(t, out, `value="`+option.Value+`" selected`)
				} else {
					require.Contains(t, out, "/messages/8/process-status")
					for _, target := range mail_model.ProcessStatuses() {
						if mail_model.CanChangeProcessStatus(option.Value, target.Value) {
							require.Contains(t, out, `value="`+target.Value+`"`)
						} else {
							require.NotContains(t, out, `value="`+target.Value+`"`)
						}
					}
				}
			})
		}
	}
}
