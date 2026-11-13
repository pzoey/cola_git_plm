// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package product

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
	"gitea.dev/models/organization"
	"gitea.dev/models/perm"
	access_model "gitea.dev/models/perm/access"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/models/unit"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/globallock"
	"gitea.dev/modules/util"
	"gitea.dev/services/biz/access"

	"xorm.io/builder"
)

var (
	ErrInvalid   = errors.New("invalid product fields")
	ErrConflict  = errors.New("product changed; reload before saving")
	ErrDuplicate = util.NewAlreadyExistErrorf("product code or repository already registered")
	ErrNotFound  = util.NewNotExistErrorf("product is not accessible")
	codePattern  = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._-]{0,63}$`)
)

type Fields struct {
	Name     string
	Category string
	OwnerID  int64
}

func normalize(ctx context.Context, scope *access.Context, fields Fields) (Fields, error) {
	fields.Name = strings.TrimSpace(fields.Name)
	fields.Category = strings.TrimSpace(fields.Category)
	if fields.Name == "" || !validText(fields.Name, 255) || !validText(fields.Category, 64) || fields.OwnerID <= 0 {
		return Fields{}, ErrInvalid
	}
	owner, err := user_model.GetUserByID(ctx, fields.OwnerID)
	if user_model.IsErrUserNotExist(err) {
		return Fields{}, ErrInvalid
	} else if err != nil {
		return Fields{}, err
	}
	member, err := organization.IsOrganizationMember(ctx, scope.OrganizationID(), owner.ID)
	if err != nil {
		return Fields{}, err
	}
	if !member || !owner.IsActive || owner.IsOrganization() {
		return Fields{}, ErrInvalid
	}
	return fields, nil
}

func validText(s string, limit int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit && !strings.ContainsFunc(s, unicode.IsControl)
}

func Register(ctx context.Context, scope *access.Context, repoID int64, code string, fields Fields, requestID string) (*biz.Product, error) {
	if err := scope.RequireMasterData(ctx, true); err != nil {
		return nil, err
	}
	if _, err := scope.RequireRepository(ctx, repoID, unit.TypeCode, perm.AccessModeWrite); err != nil {
		return nil, err
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	if !codePattern.MatchString(code) {
		return nil, ErrInvalid
	}
	fields, err := normalize(ctx, scope, fields)
	if err != nil {
		return nil, err
	}
	release, err := globallock.Lock(ctx, fmt.Sprintf("biz_product:%d", scope.OrganizationID()))
	if err != nil {
		return nil, err
	}
	defer release()
	return db.WithTx2(ctx, func(ctx context.Context) (*biz.Product, error) {
		var pending []*biz.ProductInitialization
		if err := db.GetEngine(ctx).Where("org_id = ?", scope.OrganizationID()).
			And(builder.Eq{"code": code}.Or(builder.Eq{"repo_id": repoID})).Find(&pending); err != nil {
			return nil, err
		}
		for _, op := range pending {
			if op.RequestID != requestID || op.Stage != "REGISTER" || op.RepoID != repoID || op.Code != code {
				return nil, ErrDuplicate
			}
		}
		exists, err := db.GetEngine(ctx).Where(builder.Eq{"repo_id": repoID}.Or(builder.Eq{"org_id": scope.OrganizationID(), "code": code})).Exist(new(biz.Product))
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, ErrDuplicate
		}
		p := &biz.Product{OrgID: scope.OrganizationID(), RepoID: repoID, Code: code, Name: fields.Name, Category: fields.Category, OwnerID: fields.OwnerID, Version: 1}
		if err := db.Insert(ctx, p); err != nil {
			return nil, err
		}
		if err := audit(ctx, scope, p, "product.register", requestID); err != nil {
			return nil, err
		}
		return p, nil
	})
}

func Get(ctx context.Context, scope *access.Context, id int64) (*biz.Product, *repo_model.Repository, error) {
	if err := scope.RequireMasterData(ctx, false); err != nil {
		return nil, nil, err
	}
	p, found, err := db.Get[biz.Product](ctx, builder.Eq{"org_id": scope.OrganizationID(), "id": id})
	if err != nil {
		return nil, nil, err
	}
	if !found {
		return nil, nil, ErrNotFound
	}
	repo, err := scope.RequireRepository(ctx, p.RepoID, unit.TypeCode, perm.AccessModeRead)
	if err != nil {
		return nil, nil, err
	}
	return p, repo, nil
}

func Update(ctx context.Context, scope *access.Context, id, expectedVersion int64, fields Fields, requestID string) error {
	if err := scope.RequireMasterData(ctx, true); err != nil {
		return err
	}
	p, _, err := Get(ctx, scope, id)
	if err != nil {
		return err
	}
	if _, err := scope.RequireRepository(ctx, p.RepoID, unit.TypeCode, perm.AccessModeWrite); err != nil {
		return err
	}
	fields, err = normalize(ctx, scope, fields)
	if err != nil {
		return err
	}
	if expectedVersion <= 0 {
		return ErrInvalid
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		p.Name, p.Category, p.OwnerID, p.Version = fields.Name, fields.Category, fields.OwnerID, expectedVersion+1
		n, err := db.GetEngine(ctx).Where("id = ? AND org_id = ? AND version = ?", id, scope.OrganizationID(), expectedVersion).
			Cols("name", "category", "owner_id", "version").Update(p)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		return audit(ctx, scope, p, "product.update", requestID)
	})
}

type ListOptions struct {
	db.ListOptions
	Query string
	scope access.QuerySpec
}

func (o ListOptions) ToConds() builder.Cond {
	cond := o.scope.ToConds()
	if o.Query != "" {
		cond = cond.And(builder.Like{"code", strings.ToUpper(o.Query)}.Or(builder.Like{"name", o.Query}).Or(builder.Like{"category", o.Query}))
	}
	return cond
}

func (o ListOptions) ToOrders() string {
	return "code ASC, id ASC"
}

func List(ctx context.Context, scope *access.Context, options ListOptions) ([]*biz.Product, int64, error) {
	if err := scope.RequireMasterData(ctx, false); err != nil {
		return nil, 0, err
	}
	spec, err := scope.Query(ctx, unit.TypeCode)
	if err != nil {
		return nil, 0, err
	}
	options.scope, options.Query = spec, strings.TrimSpace(options.Query)
	options.SetDefaultValues()
	return db.FindAndCount[biz.Product](ctx, &options)
}

func Candidates(ctx context.Context, scope *access.Context) ([]*repo_model.Repository, error) {
	if err := scope.RequireMasterData(ctx, true); err != nil {
		return nil, err
	}
	var repos []*repo_model.Repository
	if err := db.GetEngine(ctx).Where("owner_id = ?", scope.OrganizationID()).
		And(builder.NotIn("id", builder.Select("repo_id").From("biz_product"))).
		And(builder.NotIn("id", builder.Select("repo_id").From("biz_product_initialization"))).Asc("lower_name", "id").Find(&repos); err != nil {
		return nil, err
	}
	visible := make([]*repo_model.Repository, 0, len(repos))
	for _, repo := range repos {
		p, err := access_model.GetDoerRepoPermission(ctx, repo, scope.Actor())
		if err != nil {
			return nil, err
		}
		if p.CanWrite(unit.TypeCode) {
			visible = append(visible, repo)
		}
	}
	return visible, nil
}

func audit(ctx context.Context, scope *access.Context, p *biz.Product, action, requestID string) error {
	return biz.RecordOperation(ctx, &biz.OperationAudit{OrgID: scope.OrganizationID(), RepoID: p.RepoID, ActorID: scope.Actor().ID, Action: action, ResourceType: "product", ResourceID: strconv.FormatInt(p.ID, 10), Outcome: "success", RequestID: requestID})
}
