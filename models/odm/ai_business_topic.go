// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"time"

	"gitea.dev/models/db"
)

type AIBusinessTopic struct {
	ID int64 `xorm:"pk autoincr" json:"id"`
	UserID int64 `xorm:"NOT NULL INDEX unique(topic_slot)" json:"-"`
	Slot int `xorm:"NOT NULL unique(topic_slot)" json:"-"`
	Revision int64 `xorm:"NOT NULL" json:"revision"`
	Payload string `xorm:"LONGTEXT NOT NULL" json:"-"`
	UpdatedAt time.Time `xorm:"updated INDEX" json:"-"`
}

func (AIBusinessTopic) TableName() string { return "odm_ai_business_topic" }

func init() { db.RegisterModel(new(AIBusinessTopic)) }

func ListAIBusinessTopics(ctx context.Context, actor int64) ([]AIBusinessTopic, error) {
	topics := make([]AIBusinessTopic, 0)
	err := db.GetEngine(ctx).Where("user_id = ?",actor).Desc("updated_at", "id").Limit(12).Find(&topics)
	return topics,err
}

func SaveAIBusinessTopic(ctx context.Context, topic *AIBusinessTopic) (bool,error) {
	if topic.ID == 0 {
		var slots []AIBusinessTopic
		if err := db.GetEngine(ctx).Table(new(AIBusinessTopic)).Where("user_id = ?",topic.UserID).Cols("slot").Find(&slots); err != nil {
			return false,err
		}
		used := make(map[int]bool,len(slots))
		for _, slot := range slots { used[slot.Slot] = true }
		for slot:=1; slot<=12; slot++ {
			if !used[slot] {
				topic.Slot = slot
				topic.Revision = 1
				_, err := db.GetEngine(ctx).Insert(topic)
				return err==nil,err
			}
		}
		return false,nil
	}
	version := topic.Revision+1
	rows, err := db.GetEngine(ctx).Where("id = ? AND user_id = ? AND revision = ?",topic.ID,topic.UserID,topic.Revision).
		Cols("payload","revision","updated_at").Update(&AIBusinessTopic{Payload:topic.Payload, Revision:version, UpdatedAt:time.Now()})
	topic.Revision = version
	return rows == 1,err
}

func DeleteAIBusinessTopic(ctx context.Context, actor,id int64) error {
	_, err := db.GetEngine(ctx).Where("id = ? AND user_id = ?",id,actor).Delete(new(AIBusinessTopic))
	return err
}
