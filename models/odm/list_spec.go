// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"gitea.dev/models/db"

	"xorm.io/builder"
	"xorm.io/xorm"
)

// ListSpec carries the column header filters and the single column sort of a
// common list page. services/odm.BuildListGrid builds it from the URL; every
// column name in it comes from the business object column definitions or a
// source-declared condition builder, never from the request.
type ListSpec struct {
	Filter   builder.Cond
	SortCol  string
	SortExpr string // SQL generated from trusted field metadata
	SortDesc bool
}

// Where adds the column filters to a query; an empty filter adds nothing
// (builder skips invalid conditions).
func (s ListSpec) Where(sess db.Engine) *xorm.Session {
	cond := s.Filter
	if cond == nil {
		cond = builder.NewCond()
	}
	return sess.Where(cond)
}

// Order applies the column sort, or the list's default descending order when
// no column is sorted. The last default column (the id) breaks ties.
func (s ListSpec) Order(sess db.Engine, defaultDesc ...string) *xorm.Session {
	if s.SortExpr != "" {
		return sess.OrderBy(s.sortExpression()).Desc(defaultDesc[len(defaultDesc)-1])
	}
	if s.SortCol == "" {
		return sess.Desc(defaultDesc...)
	}
	tie := defaultDesc[len(defaultDesc)-1]
	if s.SortDesc {
		return sess.Desc(s.SortCol, tie)
	}
	return sess.Asc(s.SortCol).Desc(tie)
}

// OrderBy is Order for a list whose default order is not a plain descending
// list, e.g. "customer_id ASC, brand_name ASC". tie breaks ties of a sorted
// column.
func (s ListSpec) OrderBy(sess db.Engine, defaultOrder, tie string) *xorm.Session {
	if s.SortExpr != "" {
		return sess.OrderBy(s.sortExpression()).Asc(tie)
	}
	if s.SortCol == "" {
		return sess.OrderBy(defaultOrder)
	}
	if s.SortDesc {
		return sess.Desc(s.SortCol).Asc(tie)
	}
	return sess.Asc(s.SortCol, tie)
}

func (s ListSpec) sortExpression() string {
	if s.SortDesc {
		return s.SortExpr + " DESC"
	}
	return s.SortExpr + " ASC"
}
