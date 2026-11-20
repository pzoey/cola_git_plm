// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type productTeamV383 struct {
	ID                 int64     `xorm:"pk autoincr"`
	ProductVersionID   int64     `xorm:"NOT NULL UNIQUE"`
	TeamLeaderID       int64     `xorm:"NOT NULL INDEX"`
	GiteaTeamID        int64     `xorm:"INDEX NOT NULL DEFAULT 0"`
	SyncStatus         string    `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`
	LastSyncAt         time.Time `xorm:"DATETIME"`
	LastSyncError      string    `xorm:"TEXT"`
	SyncRevision       int64     `xorm:"NOT NULL DEFAULT 0"`
	SyncedRevision     int64     `xorm:"NOT NULL DEFAULT 0"`
	SyncTargetMembers  string    `xorm:"TEXT"`
	SyncTargetHash     string    `xorm:"VARCHAR(64)"`
	SyncTargetLeaderID int64     `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt          time.Time `xorm:"created"`
	UpdatedAt          time.Time `xorm:"updated"`
}

func (productTeamV383) TableName() string { return "product_team" }

type productTeamMemberV383 struct {
	ID            int64 `xorm:"pk autoincr"`
	ProductTeamID int64 `xorm:"NOT NULL INDEX UNIQUE(product_team_user)"`
	UserID        int64 `xorm:"NOT NULL INDEX UNIQUE(product_team_user)"`
}

func (productTeamMemberV383) TableName() string { return "product_team_member" }

// AddODMProductTeamSyncTargets persists a canonical desired-state snapshot for
// every legacy ProductTeam. It never edits the business membership rows.
func AddODMProductTeamSyncTargets(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(productTeamV383)); err != nil {
		return err
	}
	sess := x.NewSession()
	defer sess.Close()
	if err := sess.Begin(); err != nil {
		return err
	}
	teams := make([]*productTeamV383, 0)
	if err := sess.Asc("id").Find(&teams); err != nil {
		return err
	}
	for _, team := range teams {
		if team.SyncRevision > 0 && team.SyncTargetMembers != "" && team.SyncTargetHash != "" {
			continue
		}
		members := make([]*productTeamMemberV383, 0)
		if err := sess.Where("product_team_id = ?", team.ID).Asc("user_id").Find(&members); err != nil {
			return err
		}
		ids := make([]int64, 0, len(members))
		for _, member := range members {
			ids = append(ids, member.UserID)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		encoded, err := json.Marshal(ids)
		if err != nil {
			return err
		}
		sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", team.TeamLeaderID, encoded)))
		hash := hex.EncodeToString(sum[:])
		revision := team.SyncRevision
		if revision < 1 {
			revision = 1
		}
		affected, err := sess.Where("id = ?", team.ID).
			Cols("sync_revision", "synced_revision", "sync_target_members", "sync_target_hash", "sync_target_leader_id", "sync_status", "last_sync_error").
			Update(&productTeamV383{
				SyncRevision: revision, SyncedRevision: 0, SyncTargetMembers: string(encoded),
				SyncTargetHash: hash, SyncTargetLeaderID: team.TeamLeaderID,
				SyncStatus: "pending", LastSyncError: "",
			})
		if err != nil {
			return err
		}
		if affected == 0 && (team.SyncRevision == 0 || team.SyncTargetMembers == "" || team.SyncTargetHash == "") {
			return fmt.Errorf("W12迁移：产品团队 %d 同步目标初始化发生并发变化，请重试迁移", team.ID)
		}
	}
	return sess.Commit()
}
