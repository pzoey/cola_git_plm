// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package biz

import (
	"context"
	"errors"
	"regexp"
	"unicode/utf8"

	"gitea.dev/models/db"
	"gitea.dev/modules/timeutil"
)

type SchemaVersion struct {
	ID      int64  `xorm:"pk autoincr"`
	Name    string `xorm:"VARCHAR(64) UNIQUE NOT NULL"`
	Version int64  `xorm:"NOT NULL"`
}

func (*SchemaVersion) TableName() string {
	return "biz_schema_version"
}

// OperationAudit stores business outcomes even when optional instance audit logging is disabled.
type OperationAudit struct {
	ID           int64              `xorm:"pk autoincr"`
	OrgID        int64              `xorm:"INDEX NOT NULL"`
	RepoID       int64              `xorm:"INDEX"`
	ActorID      int64              `xorm:"INDEX NOT NULL"`
	Action       string             `xorm:"VARCHAR(64) NOT NULL"`
	ResourceType string             `xorm:"VARCHAR(64) NOT NULL"`
	ResourceID   string             `xorm:"VARCHAR(128) NOT NULL"`
	Outcome      string             `xorm:"VARCHAR(16) NOT NULL"`
	RequestID    string             `xorm:"VARCHAR(64) INDEX"`
	CreatedUnix  timeutil.TimeStamp `xorm:"created INDEX NOT NULL"`
}

func (*OperationAudit) TableName() string {
	return "biz_operation_audit"
}

func init() {
	db.RegisterModel(new(SchemaVersion))
	db.RegisterModel(new(OperationAudit))
}

var auditCode = regexp.MustCompile(`^[a-z][a-z0-9_.:-]{0,63}$`)

func RecordOperation(ctx context.Context, entry *OperationAudit) error {
	if entry == nil || entry.ID != 0 || entry.OrgID <= 0 || entry.ActorID <= 0 || entry.RepoID < 0 ||
		!auditCode.MatchString(entry.Action) || !auditCode.MatchString(entry.ResourceType) ||
		entry.ResourceID == "" || utf8.RuneCountInString(entry.ResourceID) > 128 ||
		utf8.RuneCountInString(entry.RequestID) > 64 ||
		(entry.Outcome != "success" && entry.Outcome != "failed" && entry.Outcome != "denied") {
		return errors.New("invalid business operation audit")
	}
	return db.Insert(ctx, entry)
}
