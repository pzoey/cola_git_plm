// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type collaborationProjectGrantV469 struct {
	ProjectMode int `xorm:"DEFAULT 0 NOT NULL"`
}

func (collaborationProjectGrantV469) TableName() string { return "collaboration" }

// RemoveODMProductTeamGrants replaces the old authorization mechanism on this
// pre-launch schema. No legacy team memberships are copied to collaborators.
func RemoveODMProductTeamGrants(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(collaborationProjectGrantV469)); err != nil {
		return err
	}
	exists, err := x.IsTableExist("product_team")
	if err != nil {
		return err
	}
	if exists {
		if err := detachLegacyProductTeams(ctx, x); err != nil {
			return err
		}
	}
	for _, table := range []string{"product_team_member", "product_team"} {
		exists, err := x.IsTableExist(table)
		if err != nil {
			return err
		}
		if exists {
			if err := x.DropTables(table); err != nil {
				return fmt.Errorf("drop obsolete %s: %w", table, err)
			}
		}
	}
	return nil
}

type odmLegacyProductTeamV469 struct {
	MappingID int64
	TeamID    int64
	RepoID    int64
	OrgID     int64
	TeamName  string
}

func detachLegacyProductTeams(ctx context.Context, x base.EngineMigration) error {
	s := x.NewSession().Context(ctx)
	defer s.Close()
	if err := s.Begin(); err != nil {
		return err
	}
	var links []odmLegacyProductTeamV469
	if err := s.SQL(`
		SELECT pt.id AS mapping_id, t.id AS team_id, p.repo_id, t.org_id, t.name AS team_name
		FROM product_team pt
		JOIN odm_product_version v ON v.id = pt.product_version_id
		JOIN odm_product p ON p.id = v.product_id
		JOIN repository r ON r.id = p.repo_id
		JOIN team t ON t.id = pt.gitea_team_id AND t.org_id = r.owner_id
		JOIN team_repo tr ON tr.team_id = t.id AND tr.repo_id = r.id AND tr.org_id = t.org_id
		WHERE t.includes_all_repositories = ? AND t.can_create_org_repo = ?`, false, false).Find(&links); err != nil {
		return fmt.Errorf("read obsolete product team grants: %w", err)
	}
	for _, link := range links {
		// Don't guess using a name prefix alone and never delete a native team:
		// it can still be referenced by another repository or a review rule.
		if link.TeamName != fmt.Sprintf("odm-pt-%d", link.MappingID) {
			continue
		}
		var oldMembers []struct{ UserID int64 }
		if err := s.SQL("SELECT DISTINCT uid AS user_id FROM team_user WHERE org_id = ? AND team_id = ?", link.OrgID, link.TeamID).Find(&oldMembers); err != nil {
			return err
		}
		if _, err := s.Exec("DELETE FROM team_repo WHERE org_id = ? AND team_id = ? AND repo_id = ?", link.OrgID, link.TeamID, link.RepoID); err != nil {
			return err
		}
		repos, err := s.Table("team_repo").Where("team_id = ?", link.TeamID).Count()
		if err != nil {
			return err
		}
		if _, err := s.Exec("UPDATE team SET num_repos = ? WHERE id = ?", repos, link.TeamID); err != nil {
			return err
		}
		for _, member := range oldMembers {
			if err := updateLegacyProductAccessV469(s, link, member.UserID); err != nil {
				return fmt.Errorf("remove obsolete grant for repository %d, user %d: %w", link.RepoID, member.UserID, err)
			}
		}
	}
	return s.Commit()
}

// Gitea's access rows cache the maximum of the user's native direct and
// organization grants. Update only affected users, keeping independent grants.
func updateLegacyProductAccessV469(s base.Session, link odmLegacyProductTeamV469, userID int64) error {
	var modes []struct{ Mode int }
	if err := s.SQL(`
		SELECT CASE WHEN LOWER(t.name) = 'owners' THEN 4 ELSE t.authorize END AS mode
		FROM team_user tu JOIN team t ON t.id = tu.team_id AND t.org_id = tu.org_id
		LEFT JOIN team_repo tr ON tr.team_id = t.id AND tr.org_id = t.org_id AND tr.repo_id = ?
		WHERE tu.org_id = ? AND tu.uid = ? AND (tr.repo_id IS NOT NULL OR LOWER(t.name) = 'owners')
		UNION ALL
		SELECT CASE WHEN project_mode > mode THEN project_mode ELSE mode END FROM collaboration WHERE repo_id = ? AND user_id = ?`,
		link.RepoID, link.OrgID, userID, link.RepoID, userID).Find(&modes); err != nil {
		return err
	}
	mode := 0
	for _, grant := range modes {
		mode = max(mode, grant.Mode)
	}
	if mode == 0 {
		_, err := s.Exec("DELETE FROM access WHERE repo_id = ? AND user_id = ?", link.RepoID, userID)
		return err
	}
	var cached struct{ ID int64 }
	found, err := s.SQL("SELECT id FROM access WHERE repo_id = ? AND user_id = ?", link.RepoID, userID).Get(&cached)
	if err != nil {
		return err
	}
	if found {
		_, err := s.Exec("UPDATE access SET mode = ? WHERE id = ?", mode, cached.ID)
		return err
	}
	_, err = s.Exec("INSERT INTO access (repo_id, user_id, mode) VALUES (?, ?, ?)", link.RepoID, userID, mode)
	return err
}
