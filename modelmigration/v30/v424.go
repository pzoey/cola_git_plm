// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

// businessEventDeliveryClaimTokenV424 adds the claim token of one processing
// pass to odm_business_event_delivery. Sync adds the missing column and
// never drops existing ones.
type businessEventDeliveryClaimTokenV424 struct {
	ID         int64  `xorm:"pk autoincr"`
	ClaimToken string `xorm:"VARCHAR(64) NOT NULL DEFAULT ''"`
}

func (businessEventDeliveryClaimTokenV424) TableName() string {
	return "odm_business_event_delivery"
}

// AddODMBusinessEventDeliveryClaimToken adds claim_token so a result is
// written back only for the claim that produced it. Existing rows keep an
// empty token; the next claim writes a new one.
func AddODMBusinessEventDeliveryClaimToken(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(businessEventDeliveryClaimTokenV424),
	); err != nil {
		return fmt.Errorf("同步事件执行记录领取标识失败: %w", err)
	}
	return nil
}
