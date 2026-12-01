// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"time"

	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

func assignDetailAgenda(ctx *context.Context, todos []*odm_service.TodoItemView, events []*odm_service.CalendarEvent, navBase string) {
	if ctx == nil {
		return
	}
	now := time.Now()
	year, month := odm_service.ParseCalendarMonth(ctx.FormTrim("cal"), now)
	ctx.Data["DetailTodos"] = todos
	ctx.Data["DetailCalendar"] = odm_service.BuildCalendarView(year, month, events, now)
	ctx.Data["CalendarNavBase"] = navBase
}
