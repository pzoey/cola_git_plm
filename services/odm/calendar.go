// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"
	"time"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

const workbenchCalendarLimit = 80

// TodoItemView is one row in the shared todo component.
type TodoItemView struct {
	Title   string
	Href    string
	Meta    string
	Status  string
	DueText string
	Overdue bool
}

// CalendarEvent is one dated item shown on the shared calendar.
type CalendarEvent struct {
	Date      time.Time
	Title     string
	Href      string
	Kind      string
	KindLabel string
}

// CalendarDayView is one cell in the month grid, optionally with events.
type CalendarDayView struct {
	Date      time.Time
	Day       int
	DateText  string
	InMonth   bool
	IsToday   bool
	HasEvents bool
	Events    []*CalendarEvent
}

// CalendarView is a server-rendered month calendar and a day-grouped event list.
type CalendarView struct {
	Year       int
	Month      time.Month
	Title      string
	PrevQuery  string
	NextQuery  string
	TodayQuery string
	Weeks      [][]*CalendarDayView
	EventDays  []*CalendarDayView
}

// ParseCalendarMonth reads YYYY-MM. Invalid or empty values fall back to now.
func ParseCalendarMonth(raw string, now time.Time) (int, time.Month) {
	if now.IsZero() {
		now = time.Now()
	}
	now = now.In(time.Local)
	raw = strings.TrimSpace(raw)
	if raw != "" {
		if parsed, err := time.ParseInLocation("2006-01", raw, time.Local); err == nil {
			return parsed.Year(), parsed.Month()
		}
	}
	return now.Year(), now.Month()
}

// BuildCalendarView lays out events in a Monday-first month grid.
func BuildCalendarView(year int, month time.Month, events []*CalendarEvent, now time.Time) *CalendarView {
	if now.IsZero() {
		now = time.Now()
	}
	now = now.In(time.Local)
	if year < 1970 || year > 9999 || month < 1 || month > 12 {
		year, month = now.Year(), now.Month()
	}
	first := time.Date(year, month, 1, 0, 0, 0, 0, time.Local)
	prev := first.AddDate(0, -1, 0)
	next := first.AddDate(0, 1, 0)
	view := &CalendarView{
		Year:       year,
		Month:      month,
		Title:      first.Format("2006年1月"),
		PrevQuery:  prev.Format("2006-01"),
		NextQuery:  next.Format("2006-01"),
		TodayQuery: now.Format("2006-01"),
	}

	byDay := map[string][]*CalendarEvent{}
	for _, event := range events {
		if event == nil || event.Date.IsZero() {
			continue
		}
		key := calendarDate(event.Date).Format("2006-01-02")
		byDay[key] = append(byDay[key], event)
	}

	weekday := int(first.Weekday()) // Sunday = 0
	if weekday == 0 {
		weekday = 7
	}
	cursor := first.AddDate(0, 0, -(weekday - 1))
	today := calendarDate(now)
	for w := 0; w < 6; w++ {
		week := make([]*CalendarDayView, 7)
		for d := 0; d < 7; d++ {
			day := calendarDate(cursor)
			key := day.Format("2006-01-02")
			cell := &CalendarDayView{
				Date:      day,
				Day:       day.Day(),
				DateText:  day.Format("01-02"),
				InMonth:   day.Month() == month && day.Year() == year,
				IsToday:   day.Equal(today),
				Events:    byDay[key],
				HasEvents: len(byDay[key]) > 0,
			}
			week[d] = cell
			if cell.InMonth && cell.HasEvents {
				view.EventDays = append(view.EventDays, cell)
			}
			cursor = cursor.AddDate(0, 0, 1)
		}
		view.Weeks = append(view.Weeks, week)
		if cursor.Month() != month && cursor.After(first) {
			break
		}
	}
	return view
}

// TodoItemsFromTasks maps assigned or related tasks into todo rows.
func TodoItemsFromTasks(items []*ProjectTaskItem, now time.Time) []*TodoItemView {
	if now.IsZero() {
		now = time.Now()
	}
	today := calendarDate(now)
	rows := make([]*TodoItemView, 0, len(items))
	for _, item := range items {
		if item == nil || item.ProjectTask == nil {
			continue
		}
		row := &TodoItemView{
			Title:  item.TaskTitle,
			Href:   fmt.Sprintf("/odm/tasks/%d", item.ID),
			Status: item.StatusLabel,
		}
		if item.TaskCode != "" {
			row.Meta = item.TaskCode
		}
		if item.ProjectName != "" {
			if row.Meta != "" {
				row.Meta += " · "
			}
			row.Meta += item.ProjectName
		}
		if !item.DueAt.IsZero() {
			due := calendarDate(item.DueAt)
			row.DueText = "截止 " + due.Format("2006-01-02")
			row.Overdue = due.Before(today) && item.TaskStatus != odm_model.ProjectTaskStatusCompleted && item.TaskStatus != odm_model.ProjectTaskStatusCancelled
		} else {
			row.DueText = "未设置截止日期"
		}
		rows = append(rows, row)
	}
	return rows
}

// LoadWorkbenchCalendar gathers dated todos, work items and leads for one month.
// Each source reads at most workbenchCalendarLimit visible records.
func LoadWorkbenchCalendar(ctx context.Context, doer *user_model.User, year int, month time.Month) (*CalendarView, error) {
	now := time.Now()
	year, month = normalizeMonth(year, month, now)
	events := make([]*CalendarEvent, 0, 32)

	var userID int64
	if doer != nil {
		userID = doer.ID
	}
	if userID > 0 {
		todoRows, err := ListOpenProjectTasksByAssignee(ctx, userID, workbenchCalendarLimit)
		if err != nil {
			return nil, err
		}
		visible, err := filterReadableTasks(ctx, doer, todoRows)
		if err != nil {
			return nil, err
		}
		tasks, err := decorateProjectTasks(ctx, visible)
		if err != nil {
			return nil, err
		}
		events = append(events, CalendarEventsFromTasks(tasks)...)
	}

	leads, _, err := ListLeadsForUser(ctx, doer, odm_model.LeadListOptions{Page: 1, PageSize: workbenchCalendarLimit})
	if err != nil {
		return nil, err
	}
	events = append(events, CalendarEventsFromLeads(leads)...)

	items, _, err := ListProjectRequirementsForUser(ctx, doer, odm_model.RequirementListOptions{Page: 1, PageSize: workbenchCalendarLimit})
	if err != nil {
		return nil, err
	}
	events = append(events, CalendarEventsFromRequirements(items)...)

	return BuildCalendarView(year, month, events, now), nil
}

// CalendarEventsFromTasks uses each task's due date.
func CalendarEventsFromTasks(items []*ProjectTaskItem) []*CalendarEvent {
	events := make([]*CalendarEvent, 0, len(items))
	for _, item := range items {
		if item == nil || item.ProjectTask == nil || item.DueAt.IsZero() {
			continue
		}
		events = append(events, &CalendarEvent{
			Date:      item.DueAt,
			Title:     item.TaskTitle,
			Href:      fmt.Sprintf("/odm/tasks/%d", item.ID),
			Kind:      "task_due",
			KindLabel: "任务截止",
		})
	}
	return events
}

// CalendarEventsFromLeads uses each lead's expected close date.
func CalendarEventsFromLeads(items []*odm_model.Lead) []*CalendarEvent {
	events := make([]*CalendarEvent, 0, len(items))
	for _, item := range items {
		if item == nil || item.ExpectedCloseAt == nil || item.ExpectedCloseAt.IsZero() {
			continue
		}
		title := item.Name
		if title == "" {
			title = item.LeadCode
		}
		events = append(events, &CalendarEvent{
			Date:      *item.ExpectedCloseAt,
			Title:     title,
			Href:      fmt.Sprintf("/odm/leads/%d", item.ID),
			Kind:      "lead_close",
			KindLabel: "线索预计成交",
		})
	}
	return events
}

// CalendarEventsFromRequirements uses each work item's expected completion date.
func CalendarEventsFromRequirements(items []*odm_model.ProjectRequirement) []*CalendarEvent {
	events := make([]*CalendarEvent, 0, len(items))
	for _, item := range items {
		if item == nil || item.ExpectedCompletionAt.IsZero() {
			continue
		}
		title := item.Title
		if title == "" {
			title = item.RequirementCode
		}
		events = append(events, &CalendarEvent{
			Date:      item.ExpectedCompletionAt,
			Title:     title,
			Href:      fmt.Sprintf("/odm/work-items/%d", item.ID),
			Kind:      "work_item",
			KindLabel: "事项预计完成",
		})
	}
	return events
}

// ProjectTasksFromRequirementTasks unwraps work-item action items for todo and calendar views.
func ProjectTasksFromRequirementTasks(items []*RequirementTaskItem) []*ProjectTaskItem {
	out := make([]*ProjectTaskItem, 0, len(items))
	for _, item := range items {
		if item != nil && item.ProjectTaskItem != nil {
			out = append(out, item.ProjectTaskItem)
		}
	}
	return out
}

func calendarDate(t time.Time) time.Time {
	t = t.In(time.Local)
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
}

func normalizeMonth(year int, month time.Month, now time.Time) (int, time.Month) {
	if year < 1970 || year > 9999 || month < 1 || month > 12 {
		if now.IsZero() {
			now = time.Now()
		}
		now = now.In(time.Local)
		return now.Year(), now.Month()
	}
	return year, month
}

func filterReadableTasks(ctx context.Context, doer *user_model.User, rows []*odm_model.ProjectTask) ([]*odm_model.ProjectTask, error) {
	visible := make([]*odm_model.ProjectTask, 0, len(rows))
	for _, task := range rows {
		if task == nil {
			continue
		}
		allowed, err := CanReadData(ctx, doer, "project_task", task.ID)
		if err != nil {
			return nil, err
		}
		if allowed {
			visible = append(visible, task)
		}
	}
	return visible, nil
}
