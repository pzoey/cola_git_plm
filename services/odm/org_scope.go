// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"slices"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"

	"xorm.io/builder"
)

// Unified view scope (T33 ORG-05).
//
// A department leader is the superior of every member of the department and
// of all its sub-departments (D1); odm_user_org.supervisor_user_id is not
// used. A viewer may lead several departments. The view scope of a viewer is
//
//	own scope ∪ own scope of every subordinate ∪ rows shared to the viewer
//
// where a subordinate is an active individual account whose main department
// lies in a led subtree, and "shared" rows are the rows owned by the members
// of the source subtree of an enabled share rule whose target subtree
// contains the viewer or one of the viewer's subordinates (so a superior gets
// shared rows by inheritance, never sideways). Inherited rows are not a share
// source and shared rows are not passed further down: both are computed from
// ownership only. Everything is computed per request without a cache (D10),
// so a leader change, a transfer or a disabled rule applies on the next query.

// orgTreeMaxDepth bounds every walk of the department tree; together with the
// visited sets it also stops a cycle in dirty data.
const orgTreeMaxDepth = 16

// orgViewer is the organization context of one viewer.
type orgViewer struct {
	userID int64
	// ownDepartment is the viewer's main department (0 when unassigned).
	ownDepartment int64
	// ledSubtree is every department led by the viewer with all descendants.
	ledSubtree []int64
	// subordinates are the active individual accounts whose main department
	// is in ledSubtree, without the viewer.
	subordinates []int64
	// subordinateDepartments are the distinct main departments of subordinates.
	subordinateDepartments []int64
}

func loadOrgViewer(ctx context.Context, userID int64) (*orgViewer, error) {
	viewer := &orgViewer{userID: userID}
	if userID <= 0 {
		return viewer, nil
	}
	own, err := getUserOrg(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("读取用户部门关系失败: %w", err)
	}
	viewer.ownDepartment = own.DepartmentID
	var led []int64
	if err := db.GetEngine(ctx).Table(new(odm_model.Department)).Where("leader_user_id = ? AND archived = ?", userID, false).
		Cols("id").Find(&led); err != nil {
		return nil, fmt.Errorf("读取负责部门失败: %w", err)
	}
	if len(led) == 0 {
		return viewer, nil
	}
	if viewer.ledSubtree, err = departmentDescendants(ctx, led); err != nil {
		return nil, err
	}
	rows := make([]struct {
		UserID       int64 `xorm:"user_id"`
		DepartmentID int64 `xorm:"department_id"`
	}, 0)
	if err := db.GetEngine(ctx).Table("odm_user_org").Alias("o").
		Join("INNER", []string{"user", "u"}, "u.id = o.user_id").
		Where(builder.In("o.department_id", viewer.ledSubtree)).
		And(builder.Neq{"o.employment_status": orgResigned}).
		And(builder.Eq{"u.is_active": true, "u.type": user_model.UserTypeIndividual}).
		And(builder.Neq{"o.user_id": userID}).
		Cols("o.user_id", "o.department_id").Find(&rows); err != nil {
		return nil, fmt.Errorf("读取下属失败: %w", err)
	}
	for _, row := range rows {
		viewer.subordinates = append(viewer.subordinates, row.UserID)
		if !slices.Contains(viewer.subordinateDepartments, row.DepartmentID) {
			viewer.subordinateDepartments = append(viewer.subordinateDepartments, row.DepartmentID)
		}
	}
	return viewer, nil
}

// userIDs is the viewer followed by every subordinate.
func (v *orgViewer) userIDs() []int64 {
	return append([]int64{v.userID}, v.subordinates...)
}

// departmentDescendants returns roots with all descendants, breadth first.
func departmentDescendants(ctx context.Context, roots []int64) ([]int64, error) {
	ids := make([]int64, 0, len(roots))
	seen := make(map[int64]bool, len(roots))
	frontier := make([]int64, 0, len(roots))
	for _, id := range roots {
		if id > 0 && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
			frontier = append(frontier, id)
		}
	}
	for round := 0; round < orgTreeMaxDepth && len(frontier) > 0; round++ {
		var children []int64
		if err := db.GetEngine(ctx).Table(new(odm_model.Department)).Where(builder.In("parent_id", frontier)).Cols("id").Find(&children); err != nil {
			return nil, fmt.Errorf("读取下级部门失败: %w", err)
		}
		next := make([]int64, 0, len(children))
		for _, id := range children {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
				next = append(next, id)
			}
		}
		frontier = next
	}
	return ids, nil
}

// departmentAncestors returns ids with all their ancestors.
func departmentAncestors(ctx context.Context, ids []int64) ([]int64, error) {
	result := make([]int64, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	frontier := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			result = append(result, id)
			frontier = append(frontier, id)
		}
	}
	for round := 0; round < orgTreeMaxDepth && len(frontier) > 0; round++ {
		var parents []int64
		if err := db.GetEngine(ctx).Table(new(odm_model.Department)).Where(builder.In("id", frontier)).And(builder.Gt{"parent_id": 0}).
			Cols("parent_id").Find(&parents); err != nil {
			return nil, fmt.Errorf("读取上级部门失败: %w", err)
		}
		next := make([]int64, 0, len(parents))
		for _, id := range parents {
			if !seen[id] {
				seen[id] = true
				result = append(result, id)
				next = append(next, id)
			}
		}
		frontier = next
	}
	return result, nil
}

// shareTargetDepartments are the departments whose share rules reach the
// viewer: the viewer's own department and every led department, with all
// their ancestors (a rule on department T reaches every member of T's
// subtree, and their superiors by inheritance).
func (v *orgViewer) shareTargetDepartments(ctx context.Context) ([]int64, error) {
	roots := append([]int64{v.ownDepartment}, v.ledSubtree...)
	return departmentAncestors(ctx, roots)
}

// sharedSourceTree returns the source departments (with descendants) of the
// enabled rules on objectCode that reach the viewer; nil when none applies.
func (v *orgViewer) sharedSourceTree(ctx context.Context, objectCode string) ([]int64, error) {
	if v.userID <= 0 {
		return nil, nil
	}
	has, err := hasEnabledOrgShare(ctx, objectCode)
	if err != nil || !has {
		return nil, err
	}
	targets, err := v.shareTargetDepartments(ctx)
	if err != nil {
		return nil, err
	}
	sources, err := enabledOrgShareSources(ctx, objectCode, targets)
	if err != nil || len(sources) == 0 {
		return nil, err
	}
	return departmentDescendants(ctx, sources)
}

// sharedSourceUsers is the sub-select of the users whose rows of objectCode
// are shared to the viewer, or nil when no enabled rule applies. Ownership is
// by the owner's current main department.
func (v *orgViewer) sharedSourceUsers(ctx context.Context, objectCode string) (*builder.Builder, error) {
	tree, err := v.sharedSourceTree(ctx, objectCode)
	if err != nil || len(tree) == 0 {
		return nil, err
	}
	return builder.Select("user_id").From("odm_user_org").Where(builder.In("department_id", tree)), nil
}

// sharedCond is the condition on the main object's own table of the rows
// shared to the viewer, or nil.
func (v *orgViewer) sharedCond(ctx context.Context, objectCode string) (builder.Cond, error) {
	users, err := v.sharedSourceUsers(ctx, objectCode)
	if err != nil || users == nil {
		return nil, err
	}
	cond, ok := OwnedRowsCond(objectCode, users)
	if !ok {
		return nil, nil
	}
	return cond, nil
}

// MailboxOwner is a mailbox the viewer may browse read-only.
type MailboxOwner struct {
	UserID int64
	Name   string
	// Shared marks a mailbox reached through a share rule on mail_message
	// rather than as a subordinate.
	Shared bool
}

// BrowsableMailboxes lists the other users whose mailbox the viewer may
// browse read-only (T33 D6): subordinates and the members of share sources
// of mail_message, limited to users with a configured mail account. Site and
// system administrators get no extra mailboxes: mail stays owner-only for
// them as well (D5 keeps the full visibility of administrators out of mail).
func BrowsableMailboxes(ctx context.Context, doer *user_model.User) ([]MailboxOwner, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, nil
	}
	viewer, err := loadOrgViewer(ctx, doer.ID)
	if err != nil {
		return nil, err
	}
	shared := map[int64]bool{}
	ids := slices.Clone(viewer.subordinates)
	tree, err := viewer.sharedSourceTree(ctx, "mail_message")
	if err != nil {
		return nil, err
	}
	if len(tree) > 0 {
		var sharedIDs []int64
		if err := db.GetEngine(ctx).Table(new(odm_model.UserOrg)).Where(builder.In("department_id", tree)).Cols("user_id").Find(&sharedIDs); err != nil {
			return nil, err
		}
		for _, id := range sharedIDs {
			if id != doer.ID && !slices.Contains(ids, id) {
				ids = append(ids, id)
				shared[id] = true
			}
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	var users []*user_model.User
	if err := db.GetEngine(ctx).In("id", ids).
		And(builder.In("id", builder.Select("user_id").From("odm_mail_account"))).
		Asc("name").Find(&users); err != nil {
		return nil, err
	}
	owners := make([]MailboxOwner, 0, len(users))
	for _, user := range users {
		owners = append(owners, MailboxOwner{UserID: user.ID, Name: user.DisplayName(), Shared: shared[user.ID]})
	}
	return owners, nil
}

// CanBrowseMailbox reports whether the viewer may browse the mailbox of
// ownerID read-only. The viewer's own mailbox is not "browsed".
func CanBrowseMailbox(ctx context.Context, doer *user_model.User, ownerID int64) (bool, error) {
	if doer == nil || ownerID <= 0 || ownerID == doer.ID {
		return false, nil
	}
	owners, err := BrowsableMailboxes(ctx, doer)
	if err != nil {
		return false, err
	}
	for _, owner := range owners {
		if owner.UserID == ownerID {
			return true, nil
		}
	}
	return false, nil
}
