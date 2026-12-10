// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package mail

import (
	"context"
	"errors"

	"gitea.dev/models/db"
	mail_model "gitea.dev/models/mail"

	"xorm.io/builder"
)

var ErrLocalMailAction = errors.New("无效的本地邮件操作")

func NormalizeFolder(folder string) string {
	switch folder {
	case "out", "starred", "archive", "trash":
		return folder
	default:
		return "in"
	}
}

func FolderContains(m *mail_model.Message, folder string) bool {
	switch NormalizeFolder(folder) {
	case "trash":
		return m.Trashed
	case "archive":
		return !m.Trashed && m.Archived
	case "starred":
		return !m.Trashed && m.Starred
	default:
		return !m.Trashed && !m.Archived && m.Direction == NormalizeFolder(folder)
	}
}

func PrimaryFolder(m *mail_model.Message) string {
	switch {
	case m.Trashed:
		return "trash"
	case m.Archived:
		return "archive"
	default:
		return NormalizeFolder(m.Direction)
	}
}

func folderFilter(folder string) builder.Cond {
	switch NormalizeFolder(folder) {
	case "trash":
		return builder.Eq{"trashed": true}
	case "archive":
		return builder.Eq{"trashed": false, "archived": true}
	case "starred":
		return builder.Eq{"trashed": false, "starred": true}
	default:
		return builder.Eq{"trashed": false, "archived": false, "direction": NormalizeFolder(folder)}
	}
}

// SetLocalMailView affects only local presentation. In particular it never
// deletes a message, changes its source, or touches SMTP/IMAP.
func SetLocalMailView(ctx context.Context, userID, id int64, operation string) (*mail_model.Message, error) {
	if userID <= 0 || id <= 0 {
		return nil, ErrNotFound
	}
	session := db.GetEngine(ctx).Where("id = ? AND user_id = ?", id, userID).NoAutoTime()
	changed := new(mail_model.Message)
	switch operation {
	case "star", "unstar":
		session = session.Cols("starred")
		changed.Starred = operation == "star"
	case "archive", "unarchive":
		session = session.And("trashed = ?", false).Cols("archived")
		changed.Archived = operation == "archive"
	case "trash", "restore":
		session = session.Cols("trashed")
		changed.Trashed = operation == "trash"
	default:
		return nil, ErrLocalMailAction
	}
	if _, err := session.Update(changed); err != nil {
		return nil, err
	}
	return Message(ctx, userID, id)
}
