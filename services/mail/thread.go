// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package mail

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"gitea.dev/models/db"
	mail_model "gitea.dev/models/mail"

	"xorm.io/builder"
)

const (
	MailThreadLimit = 40
	maxHeaderIDs    = 24
	maxThreadIDs    = 48
)

var mailMessageIDPattern = regexp.MustCompile(`<[^<>\x00-\x20\x7f]+>`)
var mailLikeLiteral = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

func headerMessageIDs(header string) []string {
	var ids []string
	for _, id := range mailMessageIDPattern.FindAllString(header, maxHeaderIDs) {
		local, host, found := strings.Cut(strings.Trim(id, "<>"), "@")
		if found && local != "" && host != "" && !strings.Contains(host, "@") && len(id) <= 255 && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

func firstMessageID(header string) string {
	if ids := headerMessageIDs(header); len(ids) > 0 {
		return ids[0]
	}
	return ""
}

func messageThreadIDs(m *mail_model.Message) []string {
	return headerMessageIDs(strings.Join([]string{m.MessageID, m.InReplyTo, m.ReferenceIDs}, " "))
}

// ReplyReferences keeps the root and the most recent links without generating
// unbounded email headers. Only syntactically valid header identifiers survive.
func ReplyReferences(m *mail_model.Message) string {
	ids := headerMessageIDs(m.ReferenceIDs + " " + m.InReplyTo)
	parent := firstMessageID(m.MessageID)
	if parent != "" && !slices.Contains(ids, parent) {
		ids = append(ids, parent)
	}
	for len(strings.Join(ids, " ")) > 900 && len(ids) > 2 {
		ids = append(ids[:1], ids[2:]...)
	}
	return strings.Join(ids, " ")
}

// RelatedMail follows only header links in the same owned mailbox. It never
// guesses from similar subjects, participants, or the commercial relationship.
func RelatedMail(ctx context.Context, userID int64, m *mail_model.Message) ([]*mail_model.Message, error) {
	if m == nil || userID <= 0 || m.UserID != userID || m.AccountID <= 0 {
		return nil, ErrNotFound
	}
	keys := messageThreadIDs(m)
	if len(keys) == 0 {
		return nil, nil
	}
	seen := map[int64]bool{m.ID: true}
	result := make([]*mail_model.Message, 0)
	for round := 0; round < 4 && len(result) < MailThreadLimit; round++ {
		link := builder.Or(builder.In("message_id", keys))
		for _, id := range keys {
			like := "%" + mailLikeLiteral.Replace(id) + "%"
			link = link.Or(builder.Expr("in_reply_to LIKE ? ESCAPE '!' OR "+mail_model.MessageReferenceColumn+" LIKE ? ESCAPE '!'", like, like))
		}
		// A broad database collation can produce approximate matches;
		// validate exact identifier intersection before adding any row.
		query := db.GetEngine(ctx).Where("user_id = ? AND account_id = ?", userID, m.AccountID).
			And(link).Omit("text_body", "html_body", "raw_uuid").Desc("id").Limit(100)
		if !m.Trashed {
			query = query.And("trashed = ?", false)
		}
		var candidates []*mail_model.Message
		if err := query.Find(&candidates); err != nil {
			return nil, err
		}
		before := len(keys)
		for _, candidate := range candidates {
			if seen[candidate.ID] || candidate.UserID != userID || candidate.AccountID != m.AccountID || (candidate.Trashed && !m.Trashed) {
				continue
			}
			ids := messageThreadIDs(candidate)
			if !slices.ContainsFunc(ids, func(id string) bool { return slices.Contains(keys, id) }) {
				continue
			}
			seen[candidate.ID] = true
			result = append(result, candidate)
			for _, id := range ids {
				if len(keys) < maxThreadIDs && !slices.Contains(keys, id) {
					keys = append(keys, id)
				}
			}
			if len(result) == MailThreadLimit {
				break
			}
		}
		if len(keys) == before {
			break
		}
	}
	slices.SortFunc(result, func(a, b *mail_model.Message) int {
		switch {
		case a.ID < b.ID:
			return -1
		case a.ID > b.ID:
			return 1
		default:
			return 0
		}
	})
	return result, nil
}
