// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package mail

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"io"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	mail_model "gitea.dev/models/mail"
	"gitea.dev/modules/setting"
	"github.com/jhillyerd/enmime/v2"
	"github.com/microcosm-cc/bluemonday"
	"golang.org/x/net/html"
)

const MaxMessageBytes = 25 << 20
const MaxAttachmentCount = 50

type File struct {
	Name, MIMEType, ContentID string
	Inline                    bool
	Data                      []byte
}
type Parsed struct {
	Message mail_model.Message
	Files   []File
}

func safeFilename(name string) string {
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == "/" {
		name = "attachment"
	}
	for len(name) > 255 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return name
}

func Parse(raw []byte) (*Parsed, error) {
	if len(raw) > MaxMessageBytes {
		return nil, errors.New("邮件超过 25 MiB 限制")
	}
	env, err := enmime.ReadEnvelope(bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("邮件 MIME 解析失败")
	}
	out := &Parsed{Message: mail_model.Message{MessageID: env.GetHeader("Message-ID"), InReplyTo: env.GetHeader("In-Reply-To"), ReferenceIDs: strings.Join(headerMessageIDs(env.GetHeader("References")), " "), ReplyTo: env.GetHeader("Reply-To"), FromAddress: env.GetHeader("From"), ToAddresses: env.GetHeader("To"), CcAddresses: env.GetHeader("Cc"), Subject: env.GetHeader("Subject"), TextBody: env.Text, HTMLBody: env.HTML}}
	out.Message.SentAt, _ = env.Date()
	seen := map[*enmime.Part]bool{}
	for _, parts := range [][]*enmime.Part{env.Attachments, env.Inlines, env.OtherParts} {
		for _, p := range parts {
			if seen[p] || len(p.Content) == 0 {
				continue
			}
			seen[p] = true
			if len(out.Files) >= MaxAttachmentCount {
				return nil, errors.New("单封邮件附件超过 50 个")
			}
			out.Files = append(out.Files, File{Name: safeFilename(p.FileName), MIMEType: p.ContentType, ContentID: strings.Trim(p.ContentID, "<>"), Inline: p.Disposition == "inline" || p.ContentID != "", Data: p.Content})
		}
	}
	out.Message.HasAttachments = len(out.Files) > 0
	return out, nil
}

// The policy removes scripts, styles, forms, embedded frames, remote images and
// event handlers. CID images are rewritten to authenticated routes AFTER parsing,
// then a second policy only allows this application's attachment path.
func SafeHTML(body string, messageID int64, attachments []*mail_model.Attachment) template.HTML {
	return SafeHTMLInMailbox(body, messageID, attachments, 0)
}

// SafeHTMLInMailbox is SafeHTML for a mailbox browsed read-only by a superior
// (T33 ORG-05): inline image links carry the mailbox owner so the attachment
// route checks the browse right instead of the viewer's own mailbox.
func SafeHTMLInMailbox(body string, messageID int64, attachments []*mail_model.Attachment, mailboxUserID int64) template.HTML {
	inlineQuery := "?inline=1"
	if mailboxUserID > 0 {
		inlineQuery += fmt.Sprintf("&mailbox=%d", mailboxUserID)
	}
	root, err := html.Parse(strings.NewReader(body))
	if err != nil {
		return ""
	}
	cids := map[string]*mail_model.Attachment{}
	for _, a := range attachments {
		if a.IsInline && a.ContentID != "" && (a.MIMEType == "image/png" || a.MIMEType == "image/jpeg" || a.MIMEType == "image/gif" || a.MIMEType == "image/webp") {
			cids[a.ContentID] = a
		}
	}
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "img" {
			var src string
			for _, attr := range n.Attr {
				if attr.Key == "src" {
					src = attr.Val
				}
			}
			n.Attr = nil
			if strings.HasPrefix(strings.ToLower(src), "cid:") {
				if a := cids[strings.Trim(src[4:], "<>")]; a != nil {
					n.Attr = []html.Attribute{{Key: "src", Val: fmt.Sprintf("%s/user/settings/mail/messages/%d/attachments/%d%s", setting.AppSubURL, messageID, a.ID, inlineQuery)}, {Key: "alt", Val: a.Name}}
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(root)
	var buf bytes.Buffer
	if html.Render(&buf, root) != nil {
		return ""
	}
	p := bluemonday.UGCPolicy()
	p.AllowRelativeURLs(true)
	p.AllowURLSchemes("http", "https", "mailto")
	// UGCPolicy allows http images; the traversal above has already removed all
	// external src/srcset attributes, including relative and data URLs.
	return template.HTML(p.Sanitize(buf.String()))
}

func messageSummary(body string) string {
	body = strings.Join(strings.Fields(body), " ")
	r := []rune(body)
	if len(r) > 120 {
		return string(r[:120]) + "…"
	}
	return body
}
func readLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("内容超过大小限制 " + strconv.FormatInt(limit, 10))
	}
	return data, nil
}

func ReadUpload(r io.Reader) ([]byte, error) {
	limit := int64(MaxMessageBytes)
	if setting.Attachment.MaxSize >= 0 {
		limit = min(limit, setting.Attachment.MaxSize<<20)
	}
	data, err := readLimited(r, limit)
	if err != nil {
		return nil, err
	}

	return data, nil
}
