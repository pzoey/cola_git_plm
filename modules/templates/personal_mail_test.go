// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package templates

import (
	"bytes"
	mail_model "gitea.dev/models/mail"
	mail_service "gitea.dev/services/mail"
	"github.com/stretchr/testify/require"
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type mailTemplateRow struct {
	mail_service.MessageRow
	URL string
}

func TestPersonalMailTemplates(t *testing.T) {
	for _, page := range []string{"mail_accounts", "mail_list", "mail_detail", "mail_compose", "mail_drafts"} {
		t.Run(page, func(t *testing.T) {
			tmpl := template.New("page").Funcs(newFuncMapWebPage())
			names := []string{page, "mail_styles", "mail_nav", "mail_status", "mail_workspace", "mail_rows", "mail_relations", "mail_view_fields", "mail_capture"}
			if page != "mail_detail" {
				names = append(names, "mail_detail")
			}
			for _, name := range names {
				b, err := os.ReadFile(filepath.Join("../../templates/user/settings", name+".tmpl"))
				require.NoError(t, err)
				n := "user/settings/" + name
				if name == page {
					n = "page"
				}
				child := tmpl
				if name != page {
					child = tmpl.New(n)
				}
				_, err = child.Funcs(newFuncMapWebPage()).Parse(string(b))
				require.NoError(t, err)
			}
			for _, name := range []string{"base/head", "base/footer", "base/alert"} {
				_, err := tmpl.New(name).Parse("")
				require.NoError(t, err)
			}
			for _, populated := range []bool{false, true} {
				a := &mail_model.Account{ID: 5, Name: "邮箱", Address: "a@example.test", Provider: "custom", IntervalMinutes: 5, SMTPEnabled: true, IMAPEnabled: true}
				m := &mail_model.Message{ID: 8, AccountID: 5, UserID: 42, Subject: `主题<script>alert(1)</script>`, Direction: "out", Status: "unknown", HTMLBody: `<script>bad</script>`, TextBody: `<script>plain</script>`, CreatedAt: time.Now()}
				data := map[string]any{"MailUploadMaxSize": int64(100), "MailUploadMaxFiles": 5, "MailAccount": a, "MailAccounts": []*mail_model.Account{a}, "MailIntervals": []int{1, 5, 10, 15, 30, 60}, "MailProtocols": []string{"imap", "smtp"}, "MailFilter": mail_service.ListOptions{Direction: "out", Page: 1}, "MailMessage": m, "MailCompose": &mail_service.ComposeInput{Token: "token", AccountID: 5, Subject: m.Subject, Body: m.TextBody}, "MailRows": []mailTemplateRow{}, "MailAttachments": []*mail_model.Attachment{}}
				if populated {
					data["MailRows"] = []mailTemplateRow{{MessageRow: mail_service.MessageRow{Message: m, Summary: "摘要"}, URL: "/user/settings/mail?message_id=8"}}
					data["MailAttachments"] = []*mail_model.Attachment{{ID: 9, Name: `<script>file</script>`, Size: 2}}
				}
				var b bytes.Buffer
				require.NoError(t, tmpl.ExecuteTemplate(&b, "page", data))
				out := b.String()
				require.NotContains(t, out, "<script>alert(1)</script>")
				require.NotContains(t, out, "<script>bad</script>")
				require.Contains(t, out, "/user/settings/mail")
				for _, retired := range []string{"process_status", "/process-status", "/to-requirement", "/to-followup", "requirement-automation"} {
					require.NotContains(t, out, retired)
				}
				if page == "mail_list" {
					require.Contains(t, out, "odm-mail-workspace-reader")
				}
				if page == "mail_detail" || page == "mail_list" {
					require.Contains(t, out, `sandbox="allow-same-origin"`)
					require.Contains(t, out, "/messages/8/html")
					require.Contains(t, out, "结果待核实")
				}
				if page == "mail_accounts" {
					require.NotContains(t, out, `name="imap_password" value=`)
					require.NotContains(t, out, `name="smtp_password" value=`)
					require.Contains(t, out, `value="5" selected`)
				}
			}
		})
	}
}

// Compile the real template set with Gitea's scoped renderer, including every
// referenced base/settings/shared template, to catch startup parser regressions.
func TestPersonalMailFullTemplateSet(t *testing.T) {
	root := filepath.Join("..", "..", "templates")
	tr := &tmplRender{
		collectTemplateNames: func() ([]string, error) {
			var names []string
			err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.IsDir() {
					return nil
				}
				rel, err := filepath.Rel(root, path)
				if err != nil {
					return err
				}
				rel = filepath.ToSlash(rel)
				if strings.HasSuffix(rel, ".tmpl") && !strings.HasPrefix(rel, "mail/") {
					names = append(names, strings.TrimSuffix(rel, ".tmpl"))
				}
				return nil
			})
			return names, err
		},
		readTemplateContent: func(name string) ([]byte, error) {
			return os.ReadFile(filepath.Join(root, filepath.FromSlash(name)+".tmpl"))
		},
	}
	require.NoError(t, tr.recompileTemplates((&pageRenderer{}).funcMapDummy()))
}
