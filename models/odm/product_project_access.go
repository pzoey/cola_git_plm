// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"

	"gitea.dev/models/db"

	"xorm.io/builder"
)

// productLeadLinks is the current product ownership path. The old
// odm_project_product relation is retained as history, not an access grant.
func productLeadLinks() builder.Cond {
	return builder.And(
		builder.Gt{"odm_lead.project_id": 0, "odm_lead.product_id": 0},
		builder.Eq{"odm_lead.is_approved": true},
	)
}

// ProductIDsForOpportunity selects products bound through approved leads.
func ProductIDsForOpportunity(projectID int64) *builder.Builder {
	return builder.Select("odm_lead.product_id").From("odm_lead").
		Where(builder.And(productLeadLinks(), builder.Eq{"odm_lead.project_id": projectID}))
}

func productProjectMembers(columns ...string) *builder.Builder {
	return builder.Select(columns...).From("odm_lead").
		InnerJoin("odm_project", "odm_project.id = odm_lead.project_id").
		InnerJoin("odm_project_team", "odm_project_team.project_id = odm_project.id").
		InnerJoin("odm_project_team_member", "odm_project_team_member.project_team_id = odm_project_team.id").
		Where(builder.And(productLeadLinks(), builder.Or(
			builder.Eq{"odm_project.is_approved": true},
			builder.Expr("odm_project.owner_id = odm_project_team_member.user_id"),
		)))
}

func productsWithProject() *builder.Builder {
	return builder.Select("odm_lead.product_id").From("odm_lead").Where(productLeadLinks())
}

func productProjectScope(member, creator builder.Cond) builder.Cond {
	return builder.Or(
		builder.In("id", productProjectMembers("odm_lead.product_id").And(member)),
		builder.And(builder.NotIn("id", productsWithProject()), creator),
	)
}

// ProductProjectScope limits a query on odm_product to its opportunity team
// or, until it has an approved lead, the product creator.
func ProductProjectScope(userID int64) builder.Cond {
	if userID <= 0 {
		return builder.Expr("1 = 0")
	}
	return productProjectScope(builder.Eq{"odm_project_team_member.user_id": userID}, builder.Eq{"created_by": userID})
}

// ProductProjectScopeForUsers is ProductProjectScope for a set of users: the
// viewer and the subordinates (T33 ORG-05).
func ProductProjectScopeForUsers(userIDs []int64) builder.Cond {
	if len(userIDs) == 0 {
		return builder.Expr("1 = 0")
	}
	if len(userIDs) == 1 {
		return ProductProjectScope(userIDs[0])
	}
	return productProjectScope(builder.In("odm_project_team_member.user_id", userIDs), builder.In("created_by", userIDs))
}

// ProductsForProjectUsers applies the department scope using project members,
// not old product team members.
func ProductsForProjectUsers(users *builder.Builder) builder.Cond {
	return productProjectScope(builder.In("odm_project_team_member.user_id", users), builder.In("created_by", users))
}

// ProductsForOpportunityOwners is the ownership of products (T33 ORG-03): a
// product belongs to the owner of the opportunity of its approved lead, or to
// its creator while it has none.
func ProductsForOpportunityOwners(users *builder.Builder) builder.Cond {
	owned := builder.Select("odm_lead.product_id").From("odm_lead").
		InnerJoin("odm_project", "odm_project.id = odm_lead.project_id").
		Where(builder.And(productLeadLinks(), builder.In("odm_project.owner_id", users)))
	return builder.Or(
		builder.In("id", owned),
		builder.And(builder.NotIn("id", productsWithProject()), builder.In("created_by", users)),
	)
}

// ListProductProjectAccessUserIDs returns the business identities for the
// technical Git mapping. Inactive account filtering is done by the caller.
func ListProductProjectAccessUserIDs(ctx context.Context, product *Product) ([]int64, error) {
	ids := make([]int64, 0)
	hasProject, err := db.GetEngine(ctx).In("id", productsWithProject()).ID(product.ID).Exist(new(Product))
	if err != nil {
		return nil, err
	}
	if !hasProject {
		if product.CreatedBy > 0 {
			ids = append(ids, product.CreatedBy)
		}
		return ids, nil
	}
	sql, args, err := productProjectMembers("odm_project_team_member.user_id").
		And(builder.Eq{"odm_lead.product_id": product.ID}).ToSQL()
	if err != nil {
		return nil, err
	}
	rows := make([]struct{ UserID int64 }, 0)
	if err := db.GetEngine(ctx).SQL(sql, args...).Find(&rows); err != nil {
		return nil, err
	}
	seen := make(map[int64]bool, len(rows))
	for _, row := range rows {
		if row.UserID > 0 && !seen[row.UserID] {
			seen[row.UserID] = true
			ids = append(ids, row.UserID)
		}
	}
	return ids, nil
}
