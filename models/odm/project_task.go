package odm

import (
	"time"

	"gitea.dev/models/db"
)

const (
	ProjectTaskTypeApproval = "approval"
	ProjectTaskTypeWork     = "work"

	// ProjectTaskStatusPlanned (计划中) is a task that is arranged on its
	// requirement but not released yet: it never shows up in anyone's to-do
	// list, and its assignee and times may still be adjusted. Releasing it
	// moves it to pending (待处理).
	ProjectTaskStatusPlanned    = "planned"
	ProjectTaskStatusPending    = "pending"
	ProjectTaskStatusInProgress = "in_progress"
	ProjectTaskStatusCompleted  = "completed"
	ProjectTaskStatusRejected   = "rejected"
	ProjectTaskStatusCancelled  = "cancelled"
)

// ProjectTask represents a unified ODM business task.
type ProjectTask struct {
	ID int64 `xorm:"pk autoincr"`

	TaskCode           string `xorm:"VARCHAR(64) UNIQUE NOT NULL"`
	TaskTitle          string `xorm:"VARCHAR(255) NOT NULL"`
	Description        string `xorm:"TEXT"`
	WorkGoal           string `xorm:"TEXT"`
	AcceptanceCriteria string `xorm:"TEXT"`
	ResultText         string `xorm:"TEXT"`
	// TaskType is the code of the task category, kept for existing queries
	// and labels; TaskTypeID is the stable category (odm_task_type.id).
	TaskType   string `xorm:"VARCHAR(30) NOT NULL INDEX"`
	TaskTypeID int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	// SchemaVersion is the task category schema version the extension fields
	// were saved with; 0 means the task has no extension fields.
	SchemaVersion int    `xorm:"NOT NULL DEFAULT 0"`
	ExtJSON       string `xorm:"TEXT"`

	// RequirementID is the requirement the task belongs to (T04). Every new
	// task has one; historical tasks keep 0 until their owner is confirmed.
	RequirementID int64 `xorm:"'work_item_id' NOT NULL DEFAULT 0 INDEX"`

	// Process fields (T07): the requirement process instance, generated item,
	// source template version and item key of a task generated from an
	// action item template, and the snapshot of its start conditions and
	// completion fields. Manual tasks keep zero values and an empty snapshot.
	ProcessInstanceID      int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ProcessItemID          int64  `xorm:"NOT NULL DEFAULT 0"`
	ProcessTemplateID      int64  `xorm:"NOT NULL DEFAULT 0"`
	ProcessTemplateVersion int    `xorm:"NOT NULL DEFAULT 0"`
	ProcessItemKey         string `xorm:"VARCHAR(64) NOT NULL DEFAULT ''"`
	ProcessConfigJSON      string `xorm:"TEXT"`

	// SourceObject and SourceID identify the business record a generated
	// task was expanded from (T02 default-value rules). Manual tasks and
	// items without a multi-record relation keep empty values.
	SourceObject string `xorm:"VARCHAR(40) NOT NULL DEFAULT '' INDEX"`
	SourceID     int64  `xorm:"NOT NULL DEFAULT 0"`

	// MaterialInquiryID is the material inquiry a T09 inquiry task refers
	// to. The quotes live in the inquiry; tasks of several requirements may
	// refer to the same inquiry.
	MaterialInquiryID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`

	// Business context
	// ProjectID is the owning sales opportunity. 0 means not yet mapped.
	ProjectID        int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	LeadID           int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ProductID        int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ProductVersionID int64  `xorm:"NOT NULL DEFAULT 0 INDEX(task_version_status)"`
	BranchName       string `xorm:"VARCHAR(255)"`

	// ExecutionObject/ID are the concrete business record this task handles,
	// separate from the owning work item and the generation source.
	ExecutionObject string `xorm:"VARCHAR(40) NOT NULL DEFAULT '' INDEX(task_execution)"`
	ExecutionID     int64  `xorm:"NOT NULL DEFAULT 0 INDEX(task_execution)"`

	BusinessType string `xorm:"VARCHAR(50) NOT NULL INDEX"`
	BusinessID   int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`

	// Participants
	InitiatorID int64 `xorm:"NOT NULL INDEX"`
	AssigneeID  int64 `xorm:"NOT NULL DEFAULT 0 INDEX(task_assignee_status)"`

	// Task state
	TaskStatus string `xorm:"VARCHAR(30) NOT NULL INDEX(task_version_status)"`

	// Optional external OA workflow instance reference.
	WorkflowInstanceID string `xorm:"VARCHAR(100)"`

	StartedAt   time.Time `xorm:"DATETIME"`
	DueAt       time.Time `xorm:"DATETIME"`
	CompletedAt time.Time `xorm:"DATETIME"`

	// ReleasedAt/ReleasedBy record when and by whom a planned task was
	// formally released into execution.
	ReleasedAt time.Time `xorm:"DATETIME"`
	ReleasedBy int64     `xorm:"NOT NULL DEFAULT 0"`

	IsApproved bool `xorm:"NOT NULL DEFAULT true"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`

	// Display-only field.
	AssigneeName string `xorm:"-"`
}

func (ProjectTask) TableName() string {
	return "odm_project_task"
}

// RequiresMaterialInquiry identifies a task generated from an inquiry source.
// The material source is retained for older tasks split by material.
func (task *ProjectTask) RequiresMaterialInquiry() bool {
	return task.MaterialInquiryID > 0 || (task.RequirementID > 0 && task.ProcessInstanceID > 0 && task.SourceID > 0 &&
		(task.SourceObject == InquiryTaskSourceObject || task.SourceObject == "material"))
}

// ProjectTaskIssue links one Gitea Issue to one ODM project task.
// An Issue can belong to only one task.
type ProjectTaskIssue struct {
	ID int64 `xorm:"pk autoincr"`

	TaskID  int64 `xorm:"NOT NULL INDEX UNIQUE(project_task_issue)"`
	IssueID int64 `xorm:"NOT NULL UNIQUE UNIQUE(project_task_issue)"`

	CreatedBy int64     `xorm:"NOT NULL INDEX"`
	CreatedAt time.Time `xorm:"created"`
}

func (ProjectTaskIssue) TableName() string {
	return "odm_project_task_issue"
}

func init() {
	db.RegisterModel(new(ProjectTask))
	db.RegisterModel(new(ProjectTaskIssue))
}
