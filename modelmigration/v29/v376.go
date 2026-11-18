// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package v29
import (
 "context"
 "time"
 "gitea.dev/modelmigration/base"
)
type aiInteractionV376 struct {
 ID int64 `xorm:"pk autoincr"`
 BusinessType string `xorm:"VARCHAR(64) NOT NULL INDEX"`
 BusinessID int64 `xorm:"NOT NULL INDEX"`
 Scenario string `xorm:"VARCHAR(100) NOT NULL INDEX"`
 InitiatorID int64 `xorm:"NOT NULL INDEX"`
 Provider string `xorm:"VARCHAR(64)"`
 ModelName string `xorm:"VARCHAR(128)"`
 RoleDefinition string `xorm:"TEXT"`
 SystemPrompt string `xorm:"TEXT"`
 UserPrompt string `xorm:"LONGTEXT"`
 QueryManifest string `xorm:"TEXT"`
 InputSnapshot string `xorm:"LONGTEXT"`
 RequestPayload string `xorm:"LONGTEXT"`
 ResponsePayload string `xorm:"LONGTEXT"`
 ResultText string `xorm:"LONGTEXT"`
 Status string `xorm:"VARCHAR(24) NOT NULL INDEX"`
 ErrorMessage string `xorm:"TEXT"`
 DurationMS int64 `xorm:"BIGINT"`
 StartedAt time.Time `xorm:"DATETIME"`
 CompletedAt time.Time `xorm:"DATETIME"`
 CreatedAt time.Time `xorm:"created"`
 UpdatedAt time.Time `xorm:"updated"`
}

func (aiInteractionV376) TableName() string {return "odm_ai_interaction"}
func AddODMAIInteractionLogs(_ context.Context,x base.EngineMigration) error {return x.Sync(new(aiInteractionV376))}
