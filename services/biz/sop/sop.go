// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package sop

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"gitea.dev/models/biz"
	"gitea.dev/models/db"
	sop_catalog "gitea.dev/modules/biz/sop"
	"gitea.dev/modules/globallock"
	"gitea.dev/services/biz/access"
)

var (
	ErrInvalid              = errors.New("invalid issue type configuration")
	ErrConflict             = errors.New("issue type changed; reload before saving")
	ErrRequiredTypeDisabled = errors.New("a required SOP issue type is disabled")
)

func Types(ctx context.Context, scope *access.Context) ([]*biz.IssueType, error) {
	if err := scope.RequireMasterData(ctx, false); err != nil {
		return nil, err
	}
	var configured []*biz.IssueType
	if err := db.GetEngine(ctx).Where("org_id = ?", scope.OrganizationID()).Find(&configured); err != nil {
		return nil, err
	}
	byCode := make(map[string]*biz.IssueType, len(configured))
	for _, item := range configured {
		byCode[item.Code] = item
	}
	types := make([]*biz.IssueType, 0, len(sop_catalog.IssueTypes()))
	for _, item := range sop_catalog.IssueTypes() {
		if saved, ok := byCode[item.Code]; ok {
			types = append(types, saved)
		} else {
			types = append(types, &biz.IssueType{OrgID: scope.OrganizationID(), Code: item.Code, Name: item.Name})
		}
	}
	return types, nil
}

func Initialize(ctx context.Context, scope *access.Context) error {
	if err := scope.RequireMasterData(ctx, true); err != nil {
		return err
	}
	release, err := globallock.Lock(ctx, fmt.Sprintf("biz_sop:%d", scope.OrganizationID()))
	if err != nil {
		return err
	}
	defer release()
	return db.WithTx(ctx, func(ctx context.Context) error {
		if err := seed(ctx, scope.OrganizationID()); err != nil {
			return err
		}
		return biz.RecordOperation(ctx, &biz.OperationAudit{OrgID: scope.OrganizationID(), ActorID: scope.Actor().ID, Action: "sop.initialize", ResourceType: "sop", ResourceID: sop_catalog.Version, Outcome: "success"})
	})
}

func seed(ctx context.Context, orgID int64) error {
	for _, item := range sop_catalog.IssueTypes() {
		exists, err := db.GetEngine(ctx).Where("org_id = ? AND code = ?", orgID, item.Code).Exist(new(biz.IssueType))
		if err != nil {
			return err
		}
		if !exists {
			if err := db.Insert(ctx, &biz.IssueType{OrgID: orgID, Code: item.Code, Name: item.Name, Version: 1}); err != nil {
				return err
			}
		}
	}
	return nil
}

type TypeFields struct {
	Name               string
	Disabled           bool
	TemplatePath       string
	DefaultDescription string
}

func validTemplatePath(value string) bool {
	if value == "" {
		return true
	}
	const prefix = ".gitea/ISSUE_TEMPLATE/"
	if !strings.HasPrefix(value, prefix) || path.Clean(value) != value || len(value) > 255 {
		return false
	}
	file := strings.TrimPrefix(value, prefix)
	if path.Base(file) != file || strings.ContainsAny(file, "\\\x00\r\n") {
		return false
	}
	return path.Ext(file) == ".yaml" || path.Ext(file) == ".yml" || path.Ext(file) == ".md"
}

func UpdateType(ctx context.Context, scope *access.Context, code string, expectedVersion int64, fields TypeFields) error {
	if err := scope.RequireMasterData(ctx, true); err != nil {
		return err
	}
	fields.Name = strings.TrimSpace(fields.Name)
	if !sop_catalog.IsType(code) || fields.Name == "" || !utf8.ValidString(fields.Name) ||
		utf8.RuneCountInString(fields.Name) > 128 || strings.ContainsFunc(fields.Name, unicode.IsControl) ||
		!utf8.ValidString(fields.DefaultDescription) || utf8.RuneCountInString(fields.DefaultDescription) > 8192 ||
		!validTemplatePath(fields.TemplatePath) || expectedVersion < 0 {
		return ErrInvalid
	}
	release, err := globallock.Lock(ctx, fmt.Sprintf("biz_sop:%d", scope.OrganizationID()))
	if err != nil {
		return err
	}
	defer release()
	return db.WithTx(ctx, func(ctx context.Context) error {
		saved := &biz.IssueType{OrgID: scope.OrganizationID(), Code: code}
		found, err := db.GetEngine(ctx).Where("org_id = ? AND code = ?", scope.OrganizationID(), code).Get(saved)
		if err != nil {
			return err
		}
		if (!found && expectedVersion != 0) || (found && saved.Version != expectedVersion) {
			return ErrConflict
		}
		if !found {
			saved.Version = 1
		} else {
			saved.Version++
		}
		saved.Name, saved.Disabled, saved.TemplatePath, saved.DefaultDescription = fields.Name, fields.Disabled, fields.TemplatePath, fields.DefaultDescription
		if !found {
			if err := db.Insert(ctx, saved); err != nil {
				return err
			}
		} else {
			updated, err := db.GetEngine(ctx).Where("id = ? AND org_id = ? AND version = ?", saved.ID, scope.OrganizationID(), expectedVersion).Cols("name", "disabled", "template_path", "default_description", "version").Update(saved)
			if err != nil {
				return err
			}
			if updated != 1 {
				return ErrConflict
			}
		}
		return biz.RecordOperation(ctx, &biz.OperationAudit{OrgID: scope.OrganizationID(), ActorID: scope.Actor().ID, Action: "sop.type.update", ResourceType: "issue_type", ResourceID: code, Outcome: "success"})
	})
}

func Preview(ctx context.Context, scope *access.Context, templateCode string) (sop_catalog.Template, error) {
	template, err := sop_catalog.Get(templateCode)
	if err != nil {
		return sop_catalog.Template{}, err
	}
	types, err := Types(ctx, scope)
	if err != nil {
		return sop_catalog.Template{}, err
	}
	byCode := make(map[string]*biz.IssueType, len(types))
	for _, item := range types {
		byCode[item.Code] = item
	}
	for i := range template.Stages {
		items := make([]sop_catalog.Item, 0, len(template.Stages[i].Items))
		for _, item := range template.Stages[i].Items {
			issueType := byCode[item.TypeCode]
			if issueType.Disabled {
				if item.Required {
					return sop_catalog.Template{}, ErrRequiredTypeDisabled
				}
				continue
			}
			item.TypeName = issueType.Name
			item.Description = issueType.DefaultDescription
			items = append(items, item)
		}
		template.Stages[i].Items = items
	}
	return template, nil
}
