// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"
)

type aiBusinessTopicV466 struct {
	ID int64 `xorm:"pk autoincr"`
	UserID int64 `xorm:"NOT NULL INDEX unique(topic_slot)"`
	Slot int `xorm:"NOT NULL unique(topic_slot)"`
	Revision int64 `xorm:"NOT NULL"`
	Payload string `xorm:"LONGTEXT NOT NULL"`
	UpdatedAt time.Time `xorm:"updated INDEX"`
}

func (aiBusinessTopicV466) TableName() string { return "odm_ai_business_topic" }

func AddODMAIBusinessTopics(_ context.Context, x base.EngineMigration) error {
	return x.Sync(new(aiBusinessTopicV466))
}
