// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package material

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"gitea.dev/models/biz"
	"gitea.dev/models/db"
	"gitea.dev/modules/globallock"
	"gitea.dev/modules/util"
	"gitea.dev/services/biz/access"

	"xorm.io/builder"
)

var (
	ErrInvalid   = errors.New("invalid material fields")
	ErrConflict  = errors.New("material changed; reload before saving")
	ErrDuplicate = util.NewAlreadyExistErrorf("material code already exists")
	ErrNotFound  = util.NewNotExistErrorf("material is not accessible")
	codePattern  = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._-]{0,63}$`)
)

type Fields struct {
	Name     string
	Category string
	Spec     string
	Unit     string
	Notes    string
	Disabled bool
}

func validText(s string, maxLen int, multiline bool) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= maxLen &&
		!strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) && !(multiline && (r == '\n' || r == '\t')) })
}

func normalize(fields Fields) (Fields, error) {
	fields.Name = strings.TrimSpace(fields.Name)
	fields.Unit = strings.TrimSpace(fields.Unit)
	fields.Category = strings.TrimSpace(fields.Category)
	fields.Spec = strings.TrimSpace(fields.Spec)
	fields.Notes = strings.ReplaceAll(fields.Notes, "\r\n", "\n")
	if fields.Name == "" || fields.Unit == "" || !validText(fields.Name, 255, false) ||
		!validText(fields.Unit, 32, false) || !validText(fields.Category, 64, false) ||
		!validText(fields.Spec, 255, false) || !validText(fields.Notes, 2048, true) {
		return Fields{}, ErrInvalid
	}
	return fields, nil
}

func Create(ctx context.Context, scope *access.Context, code string, fields Fields, requestID string) (*biz.Material, error) {
	if err := scope.RequireMasterData(ctx, true); err != nil {
		return nil, err
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	if !codePattern.MatchString(code) {
		return nil, ErrInvalid
	}
	fields, err := normalize(fields)
	if err != nil {
		return nil, err
	}
	release, err := globallock.Lock(ctx, fmt.Sprintf("biz_material:%d", scope.OrganizationID()))
	if err != nil {
		return nil, err
	}
	defer release()
	return db.WithTx2(ctx, func(ctx context.Context) (*biz.Material, error) {
		exists, err := db.GetEngine(ctx).Where("org_id = ? AND code = ?", scope.OrganizationID(), code).Exist(new(biz.Material))
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, ErrDuplicate
		}
		m := &biz.Material{OrgID: scope.OrganizationID(), Code: code, Name: fields.Name, Category: fields.Category, Spec: fields.Spec, Unit: fields.Unit, Notes: fields.Notes, Disabled: fields.Disabled, Version: 1}
		if err := db.Insert(ctx, m); err != nil {
			return nil, err
		}
		if err := audit(ctx, scope, m.ID, "material.create", requestID); err != nil {
			return nil, err
		}
		return m, nil
	})
}

func Get(ctx context.Context, scope *access.Context, id int64) (*biz.Material, error) {
	if err := scope.RequireMasterData(ctx, false); err != nil {
		return nil, err
	}
	m, found, err := db.Get[biz.Material](ctx, builder.Eq{"id": id, "org_id": scope.OrganizationID()})
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrNotFound
	}
	return m, nil
}

func Update(ctx context.Context, scope *access.Context, id, expectedVersion int64, fields Fields, requestID string) error {
	if err := scope.RequireMasterData(ctx, true); err != nil {
		return err
	}
	fields, err := normalize(fields)
	if err != nil || expectedVersion <= 0 {
		return ErrInvalid
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		m := &biz.Material{Name: fields.Name, Category: fields.Category, Spec: fields.Spec, Unit: fields.Unit, Notes: fields.Notes, Disabled: fields.Disabled, Version: expectedVersion + 1}
		updated, err := db.GetEngine(ctx).Where("id = ? AND org_id = ? AND version = ?", id, scope.OrganizationID(), expectedVersion).
			Cols("name", "category", "spec", "unit", "notes", "disabled", "version").Update(m)
		if err != nil {
			return err
		}
		if updated != 1 {
			return ErrConflict
		}
		return audit(ctx, scope, id, "material.update", requestID)
	})
}

type ListOptions struct {
	db.ListOptions
	orgID      int64
	Query      string
	ActiveOnly bool
}

func (o ListOptions) ToConds() builder.Cond {
	cond := builder.Eq{"org_id": o.orgID}
	var result builder.Cond = cond
	if o.Query != "" {
		result = result.And(builder.Like{"code", strings.ToUpper(o.Query)}.Or(builder.Like{"name", o.Query}))
	}
	if o.ActiveOnly {
		result = result.And(builder.Eq{"disabled": false})
	}
	return result
}

func (o ListOptions) ToOrders() string {
	return "code ASC, id ASC"
}

func List(ctx context.Context, scope *access.Context, options ListOptions) ([]*biz.Material, int64, error) {
	if err := scope.RequireMasterData(ctx, false); err != nil {
		return nil, 0, err
	}
	options.orgID = scope.OrganizationID()
	options.Query = strings.TrimSpace(options.Query)
	options.SetDefaultValues()
	return db.FindAndCount[biz.Material](ctx, &options)
}

func audit(ctx context.Context, scope *access.Context, id int64, action, requestID string) error {
	return biz.RecordOperation(ctx, &biz.OperationAudit{OrgID: scope.OrganizationID(), ActorID: scope.Actor().ID, Action: action, ResourceType: "material", ResourceID: strconv.FormatInt(id, 10), Outcome: "success", RequestID: requestID})
}
