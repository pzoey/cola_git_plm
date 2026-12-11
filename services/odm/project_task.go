package odm

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"

	"xorm.io/builder"
)

// CreateProjectTask creates a unified ODM task without extension fields.
func CreateProjectTask(
	ctx context.Context,
	doer *user_model.User,
	task *odm_model.ProjectTask,
) error {
	return CreateProjectTaskWithExt(ctx, doer, task, nil)
}

// CreateProjectTaskWithExt creates a task (T04 action item). Every new task
// belongs to a readable requirement, uses an enabled task category whose
// active schema validates extForm, and starts as planned (计划中): it only
// reaches the assignee's to-do list after ReleaseProjectTask. Lead,
// opportunity and product stay optional context.
func CreateProjectTaskWithExt(
	ctx context.Context,
	doer *user_model.User,
	task *odm_model.ProjectTask,
	extForm url.Values,
) error {
	return createProjectTask(ctx, doer, task, extForm, createProjectTaskOptions{})
}

// createProjectTaskOptions adjusts task creation for generated action items
// (T07).
type createProjectTaskOptions struct {
	// SubmitToken makes the approval submit key of the task unique, so several
	// tasks created in one request never share one approval instance.
	SubmitToken string
	// DeferExtValidation skips the required check of fields that were not
	// configured for auto-fill. Generated planned tasks complete those
	// fields before release. Auto-fill fields are always filled and checked.
	DeferExtValidation bool
	// Fill is the create-time context used to resolve schema default values.
	Fill *SchemaFillContext
	// UseSchemaVersion uses SchemaVersion (and SchemaDoc when set) instead
	// of the category's currently active schema, including version 0.
	UseSchemaVersion bool
	SchemaVersion    int
	SchemaDoc        *SchemaDocument
	// SkipApproval is reserved for action items generated from an already
	// approved work item. Manual task creation must use the public
	// CreateProjectTaskWithExt path and always runs the project_task flow.
	SkipApproval        bool
	UseActionDefinition bool
}

func createProjectTask(
	ctx context.Context,
	doer *user_model.User,
	task *odm_model.ProjectTask,
	extForm url.Values,
	opts createProjectTaskOptions,
) error {
	if task == nil {
		return fmt.Errorf("任务对象不能为空")
	}
	if doer == nil || doer.ID <= 0 {
		return fmt.Errorf("当前用户无效")
	}
	task.TaskTitle = strings.TrimSpace(task.TaskTitle)
	task.TaskType = strings.TrimSpace(task.TaskType)
	task.BranchName = strings.TrimSpace(task.BranchName)
	task.Description = strings.TrimSpace(task.Description)
	task.WorkGoal = strings.TrimSpace(task.WorkGoal)
	task.AcceptanceCriteria = strings.TrimSpace(task.AcceptanceCriteria)
	task.ResultText = strings.TrimSpace(task.ResultText)

	if task.TaskTitle == "" {
		return fmt.Errorf("任务标题不能为空")
	}
	if opts.UseActionDefinition && task.TaskTypeID == 0 {
		// The legacy code stays populated for existing status/list readers;
		// there is no category or category Schema behind this task.
		task.TaskType = odm_model.ProjectTaskTypeWork
	} else {
		category, err := resolveNewTaskCategory(ctx, task.TaskTypeID, task.TaskType)
		if err != nil {
			return err
		}
		task.TaskTypeID, task.TaskType = category.ID, category.Code
	}
	if task.InitiatorID <= 0 {
		task.InitiatorID = doer.ID
	}
	if err := requireAssigneeUser(ctx, task.AssigneeID); err != nil {
		return err
	}
	if err := applyLeadToTask(ctx, doer, task); err != nil {
		return err
	}
	requirement, err := loadTaskRequirement(ctx, doer, task.RequirementID)
	if err != nil {
		return err
	}
	if err := applyRequirementToTask(ctx, doer, task, requirement); err != nil {
		return err
	}
	if err := validateTaskContext(ctx, doer, task.RequirementID, task.LeadID, task.ProjectID, task.ProductID, task.ProductVersionID); err != nil {
		return err
	}

	cfg, err := ParseProcessTaskConfig(task.ProcessConfigJSON)
	if err != nil {
		return err
	}
	var target *ProcessTaskTarget
	if cfg != nil {
		target = cfg.Target
	}
	execution, err := resolveTaskExecution(ctx, doer, requirement, target, task)
	if err != nil {
		return err
	}
	task.ExecutionObject, task.ExecutionID = execution.Object, execution.ID

	var doc *SchemaDocument
	var version int
	if opts.UseSchemaVersion {
		version = opts.SchemaVersion
		doc = opts.SchemaDoc
		if version > 0 && doc == nil {
			doc, _, err = LoadSchemaDocument(ctx, odm_model.SchemaObjectTask, task.TaskTypeID, version)
			if err != nil {
				return fmt.Errorf("读取任务分类 Schema 失败：%w", err)
			}
		}
	} else if task.TaskTypeID > 0 {
		doc, version, err = activeTaskSchema(ctx, task.TaskTypeID)
		if err != nil {
			return err
		}
	}
	fill := opts.Fill
	if fill == nil {
		fill = &SchemaFillContext{Doer: doer, Requirement: requirement}
	} else {
		cloned := *fill
		if cloned.Doer == nil {
			cloned.Doer = doer
		}
		if cloned.Requirement == nil {
			cloned.Requirement = requirement
		}
		fill = &cloned
	}
	// A generated task reads its defaults from its own source record: one
	// lead (T02) or one chosen BOM line (T09).
	if (task.SourceObject == FillObjectLead || task.SourceObject == FillObjectBOM) && task.SourceID > 0 {
		fill.Pinned = &SchemaFillSourceRef{Object: task.SourceObject, ID: task.SourceID}
	}
	ext, err := buildTaskExt(ctx, fill, doc, task.TaskTypeID, extForm, opts.DeferExtValidation)
	if err != nil {
		return err
	}
	task.SchemaVersion, task.ExtJSON = version, ext

	if task.ProductVersionID > 0 && task.BranchName == "" {
		version, err := odm_model.GetProductVersionByID(ctx, task.ProductVersionID)
		if err != nil {
			return err
		}
		task.BranchName = version.BranchName
	}

	// Keep legacy polymorphic fields in sync for compatibility.
	if task.ProjectID > 0 {
		task.BusinessType = "project"
		task.BusinessID = task.ProjectID
	} else if task.LeadID > 0 {
		task.BusinessType = "lead"
		task.BusinessID = task.LeadID
	} else if task.ProductID > 0 {
		task.BusinessType = "product"
		task.BusinessID = task.ProductID
	} else {
		task.BusinessType = "requirement"
		task.BusinessID = task.RequirementID
	}

	// Planning and execution are separate: a new task is always planned and
	// enters execution (pending) only through ReleaseProjectTask.
	task.TaskStatus = odm_model.ProjectTaskStatusPlanned
	task.ReleasedAt, task.ReleasedBy = time.Time{}, 0

	if task.TaskCode == "" {
		task.TaskCode = fmt.Sprintf(
			"ODM-TASK-%d",
			time.Now().UnixNano(),
		)
	}

	now := time.Now()
	if task.CreatedAt.IsZero() {
		task.CreatedAt = now
	}
	task.UpdatedAt = now

	// Tasks generated from an approved work-item template are already covered
	// by the parent work-item approval. They are inserted as approved to avoid
	// creating a duplicate project_task approval instance. This option is
	// private to the template generator; manual creation cannot set it.
	if opts.SkipApproval {
		task.IsApproved = true
		if _, err := db.GetEngine(ctx).Insert(task); err != nil {
			return fmt.Errorf("创建自动生成的ODM任务失败: %w", err)
		}
		return nil
	}

	// Manual task creation always runs through the project_task approval flow.
	_, err = CreateBusinessWithApproval(ctx, ApprovalCreateRequest{
		BusinessType: "project_task",
		Title:        task.TaskTitle,
		Initiator:    doer,
		SubmitToken:  opts.SubmitToken,
		Store: func(ctx context.Context, pending bool) (int64, string, error) {
			row := *task
			row.IsApproved = !pending
			if _, err := db.GetEngine(ctx).Insert(&row); err != nil {
				return 0, "", fmt.Errorf("创建ODM任务失败: %w", err)
			}
			*task = row
			return row.ID, row.TaskTitle, nil
		},
	})
	return err
}

// GetProjectTaskByID returns a task by ID.
func GetProjectTaskByID(
	ctx context.Context,
	taskID int64,
) (*odm_model.ProjectTask, error) {
	if taskID <= 0 {
		return nil, fmt.Errorf("任务ID无效")
	}

	task := new(odm_model.ProjectTask)
	has, err := db.GetEngine(ctx).ID(taskID).Get(task)
	if err != nil {
		return nil, fmt.Errorf("读取ODM任务失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("ODM任务不存在")
	}
	return task, nil
}

// ListOpenProjectTasksByProductVersion returns active tasks
// belonging to one product version.
func ListOpenProjectTasksByProductVersion(
	ctx context.Context,
	versionID int64,
) ([]*odm_model.ProjectTask, error) {
	if versionID <= 0 {
		return nil, fmt.Errorf("产品版本ID无效")
	}

	tasks := make([]*odm_model.ProjectTask, 0)
	err := db.GetEngine(ctx).
		Where("product_version_id = ?", versionID).
		In(
			"task_status",
			odm_model.ProjectTaskStatusPending,
			odm_model.ProjectTaskStatusInProgress,
		).
		Desc("created_at").
		Desc("id").
		Limit(50).
		Find(&tasks)
	if err != nil {
		return nil, fmt.Errorf(
			"ListOpenProjectTasksByProductVersion: %w",
			err,
		)
	}

	// 缓存用户名称，避免同一处理人重复查询。
	userNames := make(map[int64]string)
	for _, task := range tasks {
		if task.AssigneeID <= 0 {
			task.AssigneeName = "未分配"
			continue
		}
		if name, ok := userNames[task.AssigneeID]; ok {
			task.AssigneeName = name
			continue
		}
		user, err := user_model.GetUserByID(ctx, task.AssigneeID)
		if err != nil {
			task.AssigneeName = fmt.Sprintf("用户 #%d", task.AssigneeID)
			continue
		}
		task.AssigneeName = user.Name
		userNames[task.AssigneeID] = user.Name
	}
	return tasks, nil
}

// UpdateProjectTaskStatus updates the task state without a known operator.
func UpdateProjectTaskStatus(
	ctx context.Context,
	taskID int64,
	status string,
) error {
	return ChangeProjectTaskStatus(ctx, nil, taskID, status)
}

// ChangeProjectTaskStatus updates the task state. Cancelling a task records
// the T05 "task cancelled" event in the same transaction.
func ChangeProjectTaskStatus(
	ctx context.Context,
	doer *user_model.User,
	taskID int64,
	status string,
) error {
	if taskID <= 0 {
		return fmt.Errorf("任务ID无效")
	}
	if err := EnsureBusinessWritable(ctx, "project_task", taskID); err != nil {
		return err
	}
	if err := validateTaskStatus(status); err != nil {
		return err
	}

	if status == odm_model.ProjectTaskStatusPlanned {
		return fmt.Errorf("任务不能退回计划中")
	}
	if status == odm_model.ProjectTaskStatusCompleted {
		return CompleteProjectTaskBy(ctx, doer, taskID)
	}

	err := db.WithTx(ctx, func(ctx context.Context) error {
		task, err := GetProjectTaskByID(ctx, taskID)
		if err != nil {
			return err
		}
		if task.TaskStatus == odm_model.ProjectTaskStatusPlanned && status != odm_model.ProjectTaskStatusCancelled {
			return fmt.Errorf("计划中的任务需先正式下达，才能开始执行")
		}
		previous := task.TaskStatus

		task.TaskStatus = status
		task.UpdatedAt = time.Now()
		if status == odm_model.ProjectTaskStatusInProgress && task.StartedAt.IsZero() {
			task.StartedAt = task.UpdatedAt
		}

		if status == odm_model.ProjectTaskStatusRejected ||
			status == odm_model.ProjectTaskStatusCancelled {
			task.CompletedAt = time.Now()
		} else {
			task.CompletedAt = time.Time{}
		}

		// The previous status is part of the condition, so two concurrent
		// changes cannot both pass and report the same transition twice.
		affected, err := db.GetEngine(ctx).
			Where("id = ? AND task_status = ?", task.ID, previous).
			Cols("task_status", "started_at", "completed_at", "updated_at").
			Update(task)
		if err != nil {
			return fmt.Errorf("更新ODM任务状态失败: %w", err)
		}
		if affected == 0 {
			return fmt.Errorf("任务状态未发生更新，请刷新后重试")
		}
		if status == odm_model.ProjectTaskStatusCancelled && previous != odm_model.ProjectTaskStatusCancelled {
			return emitTaskFinished(ctx, task, odm_model.BusinessEventTaskCancelled, operatorIDOf(doer))
		}
		return nil
	})
	if err != nil {
		return err
	}
	KickBusinessEventDispatch()
	return nil
}

func operatorIDOf(doer *user_model.User) int64 {
	if doer == nil {
		return 0
	}
	return doer.ID
}

// UpdateProjectTaskInput describes editable task fields.
// Project ownership cannot be changed here.
type UpdateProjectTaskInput struct {
	StartedAt *time.Time
	TaskTitle string
	// TaskType is only checked: the category is locked after creation, so a
	// different value is rejected. Empty keeps the stored category.
	TaskType string
	// RequirementID links a historical task (work_item_id = 0) to its
	// confirmed requirement. A linked requirement cannot be changed.
	RequirementID int64
	// ExtForm is the posted form with the extension fields; nil keeps the
	// stored extension values.
	ExtForm            url.Values
	LeadID             int64
	ProductID          int64
	ProductVersionID   int64
	BranchName         string
	DueAt              time.Time
	ClearDueAt         bool
	Description        string
	WorkGoal           string
	ResultText         string
	AcceptanceCriteria string
}

// UpdateProjectTask updates task fields except project ownership.
func UpdateProjectTask(
	ctx context.Context,
	doer *user_model.User,
	taskID int64,
	input UpdateProjectTaskInput,
) error {
	if err := EnsureBusinessWritable(ctx, "project_task", taskID); err != nil {
		return err
	}
	task, err := GetProjectTaskByID(ctx, taskID)
	if err != nil {
		return err
	}
	startedAtBefore := task.StartedAt
	dueAtBefore := task.DueAt
	statusBefore := task.TaskStatus

	title := strings.TrimSpace(input.TaskTitle)
	if title == "" {
		return fmt.Errorf("任务标题不能为空")
	}
	taskType := strings.TrimSpace(input.TaskType)
	if taskType != "" && taskType != task.TaskType {
		return fmt.Errorf("任务分类创建后不可修改")
	}
	if input.RequirementID > 0 && task.RequirementID > 0 && input.RequirementID != task.RequirementID {
		return fmt.Errorf("任务所属需求不可更换")
	}
	if input.RequirementID > 0 && task.RequirementID == 0 {
		requirement, err := loadTaskRequirement(ctx, doer, input.RequirementID)
		if err != nil {
			return err
		}
		task.RequirementID = requirement.ID
	}
	extJSON := task.ExtJSON
	if input.ExtForm != nil {
		doc, err := TaskSchemaDocument(ctx, task)
		if err != nil {
			return fmt.Errorf("读取任务分类 Schema 失败：%w", err)
		}
		if extJSON, err = buildTaskExt(ctx, nil, doc, task.TaskTypeID, input.ExtForm, false); err != nil {
			return err
		}
	}

	productID := input.ProductID
	versionID := input.ProductVersionID
	if productID <= 0 {
		versionID = 0
	}

	task.LeadID = input.LeadID
	if err := applyLeadToTask(ctx, doer, task); err != nil {
		return err
	}
	if err := validateTaskContext(ctx, doer, task.RequirementID, task.LeadID, task.ProjectID, productID, versionID); err != nil {
		return err
	}
	if task.RequirementID > 0 {
		requirement, err := odm_model.GetProjectRequirementByID(ctx, task.RequirementID)
		if err != nil {
			return err
		}
		if err := ensureTaskMatchesRequirement(ctx, doer, task, requirement); err != nil {
			return err
		}
	}

	branchName := strings.TrimSpace(input.BranchName)
	if versionID > 0 && branchName == "" {
		version, err := odm_model.GetProductVersionByID(ctx, versionID)
		if err != nil {
			return err
		}
		branchName = version.BranchName
	}

	task.TaskTitle = title
	task.Description = strings.TrimSpace(input.Description)
	task.WorkGoal = strings.TrimSpace(input.WorkGoal)
	task.AcceptanceCriteria = strings.TrimSpace(input.AcceptanceCriteria)
	task.ResultText = strings.TrimSpace(input.ResultText)
	task.ExtJSON = extJSON
	task.ProductID = productID
	task.ProductVersionID = versionID
	task.BranchName = branchName
	task.UpdatedAt = time.Now()
	if input.StartedAt != nil {
		task.StartedAt = *input.StartedAt
	}
	if input.ClearDueAt {
		task.DueAt = time.Time{}
	} else if !input.DueAt.IsZero() {
		task.DueAt = input.DueAt
	}

	affected, err := db.GetEngine(ctx).
		ID(task.ID).
		Cols(
			"task_title",
			"description",
			"work_goal",
			"acceptance_criteria",
			"result_text",
			"started_at",
			"work_item_id",
			"ext_json",
			"lead_id",
			"project_id",
			"product_id",
			"product_version_id",
			"branch_name",
			"due_at",
			"updated_at",
		).
		Update(task)
	if err != nil {
		return fmt.Errorf("更新ODM任务失败: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("任务未发生更新")
	}
	notifyProjectTaskPlanChanged(ctx, task, statusBefore, startedAtBefore, dueAtBefore)
	return nil
}

// AssignProjectTask changes the task assignee (manual adjustment, no known operator).
func AssignProjectTask(
	ctx context.Context,
	taskID int64,
	assigneeID int64,
) error {
	return AssignProjectTaskWithReason(ctx, nil, taskID, assigneeID, TaskAssignReasonManual)
}

// AssignProjectTaskWithReason changes the task assignee and, for a released
// task, tells the new assignee who it came from and why.
func AssignProjectTaskWithReason(
	ctx context.Context,
	doer *user_model.User,
	taskID int64,
	assigneeID int64,
	reason string,
) error {
	task, err := GetProjectTaskByID(ctx, taskID)
	if err != nil {
		return err
	}
	if err := requireAssigneeUser(ctx, assigneeID); err != nil {
		return err
	}
	previousAssigneeID := task.AssigneeID
	previousStatus := task.TaskStatus

	affected, err := updateProjectTaskAssignee(ctx, task, assigneeID, 0)
	if err != nil {
		return err
	}
	if affected == 0 {
		return fmt.Errorf("任务处理人未发生更新")
	}
	notifyReassignedProjectTask(ctx, doer, task, previousAssigneeID, previousStatus, reason)
	return nil
}

// updateProjectTaskAssignee writes the new assignee of task. With
// expectedAssignee > 0 it is a conditional update that also requires the
// task to still belong to that person and be open (T33 ORG-07 handover); the
// caller checks the affected count. AssignProjectTaskWithReason and the
// handover share it; both send notifyReassignedProjectTask, the handover
// after its commit.
func updateProjectTaskAssignee(ctx context.Context, task *odm_model.ProjectTask, assigneeID, expectedAssignee int64) (int64, error) {
	task.AssigneeID = assigneeID
	task.UpdatedAt = time.Now()
	session := db.GetEngine(ctx).ID(task.ID)
	if expectedAssignee > 0 {
		session = session.And("assignee_id = ?", expectedAssignee).In("task_status", openTaskStatuses)
	}
	affected, err := session.Cols("assignee_id", "updated_at").Update(task)
	if err != nil {
		return 0, fmt.Errorf("指派ODM任务失败: %w", err)
	}
	return affected, nil
}

// CompleteProjectTask marks a task completed without a known operator.
func CompleteProjectTask(
	ctx context.Context,
	taskID int64,
) error {
	return CompleteProjectTaskBy(ctx, nil, taskID)
}

// CompleteProjectTaskBy marks a released task completed after checking open
// issues, and records the T05 "task completed" event with the task's
// requirement, status and result in the same transaction.
func CompleteProjectTaskBy(
	ctx context.Context,
	doer *user_model.User,
	taskID int64,
) error {
	return completeProjectTaskBy(ctx, doer, taskID, false)
}

func completeProjectTaskBy(ctx context.Context, doer *user_model.User, taskID int64, hasBusinessAction bool) error {
	err := db.WithTx(ctx, func(ctx context.Context) error {
		task, err := GetProjectTaskByID(ctx, taskID)
		if err != nil {
			return err
		}
		if task.TaskStatus == odm_model.ProjectTaskStatusPlanned {
			return fmt.Errorf("计划中的任务需先正式下达，才能完成")
		}
		if task.TaskStatus != odm_model.ProjectTaskStatusPending && task.TaskStatus != odm_model.ProjectTaskStatusInProgress {
			return fmt.Errorf("任务当前状态为「%s」，不能完成", projectTaskStatusLabel(task.TaskStatus))
		}
		// A user completes only as the assignee or an administrator with read
		// access to the requirement; a nil doer is an internal call.
		if doer != nil {
			if err := EnsureCanCompleteProjectTask(ctx, doer, task, nil); err != nil {
				return err
			}
		}
		// T07: a generated task with completion fields completes only through
		// CompleteProjectTaskWithFields.
		if cfg, err := ParseProcessTaskConfig(task.ProcessConfigJSON); err != nil {
			return err
		} else if TaskExecutionAction(cfg) != "" && !hasBusinessAction {
			return fmt.Errorf("该任务需先办理对应业务操作")
		} else if HasProcessCompletion(cfg) {
			return fmt.Errorf("该任务配置了完成必填字段，请在任务详情页填写后完成")
		}

		summary, err := GetProjectTaskIssueSummary(ctx, task.ID)
		if err != nil {
			return err
		}
		if summary.Open > 0 {
			return fmt.Errorf(
				"仍有 %d 个未关闭的工程工单，不能完成任务",
				summary.Open,
			)
		}
		// T09: an inquiry task completes only after its inquiry is completed
		// with an effective unit price.
		if err := ensureTaskInquiryCompleted(ctx, task); err != nil {
			return err
		}

		previous := task.TaskStatus
		task.TaskStatus = odm_model.ProjectTaskStatusCompleted
		task.CompletedAt = time.Now()
		task.UpdatedAt = task.CompletedAt

		affected, err := db.GetEngine(ctx).
			Where("id = ? AND task_status = ?", task.ID, previous).
			Cols("task_status", "completed_at", "updated_at").
			Update(task)
		if err != nil {
			return fmt.Errorf("更新ODM任务状态失败: %w", err)
		}
		if affected == 0 {
			return fmt.Errorf("任务状态已变化，请刷新后重试")
		}
		return emitTaskFinished(ctx, task, odm_model.BusinessEventTaskCompleted, operatorIDOf(doer))
	})
	if err != nil {
		return err
	}
	KickBusinessEventDispatch()
	return nil
}

// ListOpenProjectTasksByAssignee returns active tasks assigned to the user.
func ListOpenProjectTasksByAssignee(
	ctx context.Context,
	userID int64,
	limit int,
) ([]*odm_model.ProjectTask, error) {
	if userID <= 0 {
		return []*odm_model.ProjectTask{}, nil
	}
	if limit <= 0 {
		limit = 8
	}

	tasks := make([]*odm_model.ProjectTask, 0)
	err := db.GetEngine(ctx).
		Where("assignee_id = ?", userID).
		In(
			"task_status",
			odm_model.ProjectTaskStatusPending,
			odm_model.ProjectTaskStatusInProgress,
		).
		Desc("created_at").
		Desc("id").
		Limit(limit).
		Find(&tasks)
	if err != nil {
		return nil, fmt.Errorf("查询待办任务失败: %w", err)
	}
	return tasks, nil
}

// ListProjectTasksByProjectID returns tasks owned by a sales project.
func ListProjectTasksByProjectID(
	ctx context.Context,
	projectID int64,
	limit int,
) ([]*ProjectTaskItem, int64, error) {
	return ListProjectTasksByProjectPage(ctx, projectID, 1, limit)
}

func CountProjectTasksByProjectID(ctx context.Context, projectID int64) (int64, error) {
	if projectID <= 0 {
		return 0, nil
	}
	total, err := db.GetEngine(ctx).Where("project_id = ?", projectID).Count(new(odm_model.ProjectTask))
	if err != nil {
		return 0, fmt.Errorf("统计机会点任务失败: %w", err)
	}
	return total, nil
}

func ListProjectTasksByProjectPage(ctx context.Context, projectID int64, page, pageSize int) ([]*ProjectTaskItem, int64, error) {
	if projectID <= 0 {
		return []*ProjectTaskItem{}, 0, nil
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}

	total, err := CountProjectTasksByProjectID(ctx, projectID)
	if err != nil {
		return nil, 0, err
	}

	tasks := make([]*odm_model.ProjectTask, 0)
	err = db.GetEngine(ctx).
		Where("project_id = ?", projectID).
		Desc("created_at").
		Desc("id").
		Limit(pageSize, (page-1)*pageSize).
		Find(&tasks)
	if err != nil {
		return nil, 0, fmt.Errorf("查询机会点任务失败: %w", err)
	}
	items, err := decorateProjectTasks(ctx, tasks)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// ProjectTaskListOptions filters the work-item list.
type ProjectTaskListOptions struct {
	UserID   int64
	Scope    string
	Status   string
	Keyword  string
	Page     int
	PageSize int
	// DataScope is the unified data permission condition of the caller. When it
	// is nil the legacy team-visible condition is used.
	DataScope builder.Cond
	// ListSpec is the column header filter and sort of the task list.
	ListSpec odm_model.ListSpec
}

// ProjectTaskItem is a work item with display fields for the list page.
type ProjectTaskItem struct {
	*odm_model.ProjectTask
	InitiatorName  string
	ProductName    string
	ProductCode    string
	ProjectName    string
	ProjectCode    string
	LeadName       string
	LeadCode       string
	VersionLabel   string
	StatusLabel    string
	TypeLabel      string
	TargetPath     string
	IssueCount     int64
	OpenIssueCount int64
	// Ownership chain of §24.7, filled by the opportunity and lead pages.
	RequirementCode     string
	RequirementTitle    string
	RequirementReadable bool
	SourceLeads         []*LeadRef
}

// ListProjectTasks returns paginated ODM tasks visible to the user.
func ListProjectTasks(
	ctx context.Context,
	opts ProjectTaskListOptions,
) ([]*ProjectTaskItem, int64, error) {
	if opts.UserID <= 0 {
		return []*ProjectTaskItem{}, 0, nil
	}
	if opts.Page <= 0 {
		opts.Page = 1
	}
	if opts.PageSize <= 0 {
		opts.PageSize = 20
	}

	// A planned task is not released yet: its assignee does not see it in
	// "my tasks"; only its initiator sees it (and the requirement detail).
	assignedCond := builder.And(
		builder.Eq{"assignee_id": opts.UserID},
		builder.Neq{"task_status": odm_model.ProjectTaskStatusPlanned},
	)
	cond := builder.NewCond()
	switch opts.Scope {
	case "initiated":
		cond = cond.And(builder.Eq{"initiator_id": opts.UserID})
	case "all":
		cond = cond.And(builder.Or(
			assignedCond,
			builder.Eq{"initiator_id": opts.UserID},
		))
	default:
		opts.Scope = "assigned"
		cond = cond.And(assignedCond)
	}

	switch opts.Status {
	case "planned":
		cond = cond.And(builder.Eq{"task_status": odm_model.ProjectTaskStatusPlanned})
	case "done":
		cond = cond.And(builder.In(
			"task_status",
			odm_model.ProjectTaskStatusCompleted,
			odm_model.ProjectTaskStatusRejected,
			odm_model.ProjectTaskStatusCancelled,
		))
	case "all":
	default:
		opts.Status = "open"
		cond = cond.And(builder.In(
			"task_status",
			odm_model.ProjectTaskStatusPending,
			odm_model.ProjectTaskStatusInProgress,
		))
	}

	keyword := strings.TrimSpace(opts.Keyword)
	if keyword != "" {
		like := "%" + keyword + "%"
		cond = cond.And(builder.Or(
			builder.Like{"task_title", like},
			builder.Like{"task_code", like},
		))
	}

	if opts.DataScope != nil {
		cond = cond.And(opts.DataScope)
	} else {
		// Callers without a resolved scope get the project_task team rule of
		// the unified data scope (T33 ORG-03), never a separate team SQL.
		cond = cond.And(projectTaskTeamCond(opts.UserID))
	}
	if opts.ListSpec.Filter != nil {
		cond = cond.And(opts.ListSpec.Filter)
	}
	engine := db.GetEngine(ctx)
	total, err := engine.Where(cond).Count(new(odm_model.ProjectTask))
	if err != nil {
		return nil, 0, fmt.Errorf("统计工作事项失败: %w", err)
	}

	tasks := make([]*odm_model.ProjectTask, 0)
	err = opts.ListSpec.Order(engine.Where(cond), "created_at", "id").
		Limit(opts.PageSize, (opts.Page-1)*opts.PageSize).
		Find(&tasks)
	if err != nil {
		return nil, 0, fmt.Errorf("查询工作事项失败: %w", err)
	}

	items, err := decorateProjectTasks(ctx, tasks)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func decorateProjectTasks(
	ctx context.Context,
	tasks []*odm_model.ProjectTask,
) ([]*ProjectTaskItem, error) {
	items := make([]*ProjectTaskItem, 0, len(tasks))
	if len(tasks) == 0 {
		return items, nil
	}

	userIDs := make([]int64, 0)
	productIDs := make([]int64, 0)
	versionIDs := make([]int64, 0)
	projectIDs := make([]int64, 0)
	leadIDs := make([]int64, 0)
	taskIDs := make([]int64, 0, len(tasks))
	seenUser := map[int64]struct{}{}
	seenProduct := map[int64]struct{}{}
	seenVersion := map[int64]struct{}{}
	seenProject := map[int64]struct{}{}
	seenLead := map[int64]struct{}{}
	for _, task := range tasks {
		taskIDs = append(taskIDs, task.ID)
		for _, id := range []int64{task.AssigneeID, task.InitiatorID} {
			if id > 0 {
				if _, ok := seenUser[id]; !ok {
					seenUser[id] = struct{}{}
					userIDs = append(userIDs, id)
				}
			}
		}
		if task.ProductID > 0 {
			if _, ok := seenProduct[task.ProductID]; !ok {
				seenProduct[task.ProductID] = struct{}{}
				productIDs = append(productIDs, task.ProductID)
			}
		}
		if task.ProductVersionID > 0 {
			if _, ok := seenVersion[task.ProductVersionID]; !ok {
				seenVersion[task.ProductVersionID] = struct{}{}
				versionIDs = append(versionIDs, task.ProductVersionID)
			}
		}
		if task.ProjectID > 0 {
			if _, ok := seenProject[task.ProjectID]; !ok {
				seenProject[task.ProjectID] = struct{}{}
				projectIDs = append(projectIDs, task.ProjectID)
			}
		}
		if task.LeadID > 0 {
			if _, ok := seenLead[task.LeadID]; !ok {
				seenLead[task.LeadID] = struct{}{}
				leadIDs = append(leadIDs, task.LeadID)
			}
		}
	}

	userNames := map[int64]string{}
	if len(userIDs) > 0 {
		users := make([]*user_model.User, 0)
		if err := db.GetEngine(ctx).In("id", userIDs).Find(&users); err != nil {
			return nil, fmt.Errorf("读取任务相关用户失败: %w", err)
		}
		for _, user := range users {
			name := user.Name
			if user.FullName != "" {
				name = user.FullName
			}
			userNames[user.ID] = name
		}
	}

	products := map[int64]*odm_model.Product{}
	if len(productIDs) > 0 {
		rows := make([]*odm_model.Product, 0)
		if err := db.GetEngine(ctx).In("id", productIDs).Find(&rows); err != nil {
			return nil, fmt.Errorf("读取任务关联产品失败: %w", err)
		}
		for _, product := range rows {
			products[product.ID] = product
		}
	}

	versions := map[int64]*odm_model.ProductVersion{}
	if len(versionIDs) > 0 {
		rows := make([]*odm_model.ProductVersion, 0)
		if err := db.GetEngine(ctx).In("id", versionIDs).Find(&rows); err != nil {
			return nil, fmt.Errorf("读取任务关联产品版本失败: %w", err)
		}
		for _, version := range rows {
			versions[version.ID] = version
		}
	}

	projects := map[int64]*odm_model.Project{}
	if len(projectIDs) > 0 {
		rows := make([]*odm_model.Project, 0)
		if err := db.GetEngine(ctx).In("id", projectIDs).Find(&rows); err != nil {
			return nil, fmt.Errorf("读取任务所属机会点失败: %w", err)
		}
		for _, project := range rows {
			projects[project.ID] = project
		}
	}

	leads := map[int64]*odm_model.Lead{}
	if len(leadIDs) > 0 {
		rows := make([]*odm_model.Lead, 0)
		if err := db.GetEngine(ctx).In("id", leadIDs).Find(&rows); err != nil {
			return nil, fmt.Errorf("读取任务关联线索失败: %w", err)
		}
		for _, lead := range rows {
			leads[lead.ID] = lead
		}
	}

	issueCounts, openIssueCounts, err := countProjectTaskIssuesByTaskIDs(ctx, taskIDs)
	if err != nil {
		return nil, err
	}

	for _, task := range tasks {
		item := &ProjectTaskItem{
			ProjectTask:    task,
			InitiatorName:  displayUserName(userNames, task.InitiatorID, "未知发起人"),
			StatusLabel:    projectTaskStatusLabel(task.TaskStatus),
			TypeLabel:      projectTaskTypeLabel(task.TaskType),
			IssueCount:     issueCounts[task.ID],
			OpenIssueCount: openIssueCounts[task.ID],
		}
		if name, ok := userNames[task.AssigneeID]; ok {
			task.AssigneeName = name
		} else if task.AssigneeID <= 0 {
			task.AssigneeName = "未分配"
		} else {
			task.AssigneeName = fmt.Sprintf("用户 #%d", task.AssigneeID)
		}
		if product, ok := products[task.ProductID]; ok {
			item.ProductName = product.ProductName
			item.ProductCode = product.ProductCode
		}
		if project, ok := projects[task.ProjectID]; ok {
			item.ProjectName = project.ProjectName
			item.ProjectCode = project.ProjectCode
		}
		if lead, ok := leads[task.LeadID]; ok {
			item.LeadName = lead.Name
			item.LeadCode = lead.LeadCode
		}
		if version, ok := versions[task.ProductVersionID]; ok {
			if version.VersionName != "" {
				item.VersionLabel = version.VersionName
			} else {
				item.VersionLabel = version.VersionCode
			}
		} else if task.BranchName != "" {
			item.VersionLabel = task.BranchName
		}
		if task.ProductID > 0 {
			item.TargetPath = fmt.Sprintf("/odm/products/%d", task.ProductID)
			if task.ProductVersionID > 0 {
				item.TargetPath += fmt.Sprintf("?version_id=%d", task.ProductVersionID)
			}
		} else if task.LeadID > 0 {
			item.TargetPath = fmt.Sprintf("/odm/leads/%d", task.LeadID)
		} else if task.ProjectID > 0 {
			item.TargetPath = fmt.Sprintf("/odm/projects/%d", task.ProjectID)
		} else if task.BusinessType == "project" && task.BusinessID > 0 {
			item.TargetPath = fmt.Sprintf("/odm/projects/%d", task.BusinessID)
		}
		items = append(items, item)
	}
	return items, nil
}

func displayUserName(names map[int64]string, userID int64, empty string) string {
	if userID <= 0 {
		return empty
	}
	if name, ok := names[userID]; ok {
		return name
	}
	return fmt.Sprintf("用户 #%d", userID)
}

func projectTaskStatusLabel(status string) string {
	return odm_model.ProjectTaskStatusLabel(status)
}

func projectTaskTypeLabel(taskType string) string {
	switch taskType {
	case odm_model.ProjectTaskTypeApproval:
		return "审批任务"
	case odm_model.ProjectTaskTypeWork:
		return "业务任务"
	default:
		if taskType == "" {
			return "工作事项"
		}
		return taskType
	}
}

func validateTaskStatus(status string) error {
	switch status {
	case odm_model.ProjectTaskStatusPlanned,
		odm_model.ProjectTaskStatusPending,
		odm_model.ProjectTaskStatusInProgress,
		odm_model.ProjectTaskStatusCompleted,
		odm_model.ProjectTaskStatusRejected,
		odm_model.ProjectTaskStatusCancelled:
		return nil
	default:
		return fmt.Errorf("不支持的任务状态")
	}
}

func requireAssigneeUser(ctx context.Context, assigneeID int64) error {
	if assigneeID <= 0 {
		return fmt.Errorf("请选择处理人")
	}
	if _, err := user_model.GetUserByID(ctx, assigneeID); err != nil {
		if user_model.IsErrUserNotExist(err) {
			return fmt.Errorf("处理人不存在")
		}
		return fmt.Errorf("校验处理人失败: %w", err)
	}
	return nil
}

func applyLeadToTask(ctx context.Context, doer *user_model.User, task *odm_model.ProjectTask) error {
	if task == nil || task.LeadID <= 0 {
		return nil
	}
	lead, err := getLeadForFill(ctx, doer, task.LeadID)
	if err != nil {
		return fmt.Errorf("关联线索无效：%w", err)
	}
	if task.ProjectID == 0 {
		task.ProjectID = lead.ProjectID
	} else if lead.ProjectID > 0 && task.ProjectID != lead.ProjectID {
		return fmt.Errorf("任务所属机会点必须与线索一致")
	}
	if task.ProductVersionID == 0 && lead.ProductVersionID > 0 {
		version, err := odm_model.GetProductVersionByID(ctx, lead.ProductVersionID)
		if err != nil {
			return fmt.Errorf("线索产品版本无效：%w", err)
		}
		task.ProductVersionID = version.ID
		if task.ProductID == 0 {
			task.ProductID = version.ProductID
		}
	}
	return nil
}

func validateProjectTaskRelations(
	ctx context.Context,
	doer *user_model.User,
	leadID, projectID, productID, productVersionID int64,
) error {
	if leadID <= 0 && projectID <= 0 && productID <= 0 {
		return fmt.Errorf("任务至少需要关联线索、机会点或产品之一")
	}
	if leadID > 0 {
		if _, err := getLeadForFill(ctx, doer, leadID); err != nil {
			return fmt.Errorf("关联线索无效：%w", err)
		}
	}
	if projectID > 0 {
		if _, err := odm_model.GetProjectByID(ctx, projectID); err != nil {
			return err
		}
		if err := EnsureCanReadProject(ctx, doer, projectID); err != nil {
			return err
		}
	}
	if productID < 0 || productVersionID < 0 {
		return fmt.Errorf("产品关联参数无效")
	}
	if productVersionID > 0 && productID <= 0 {
		return fmt.Errorf("关联产品版本时必须指定产品")
	}
	if productID > 0 {
		if _, err := GetProduct(ctx, doer, productID); err != nil {
			return fmt.Errorf("关联产品不存在，或没有读取权限")
		}
		if projectID > 0 && leadID == 0 {
			link, err := odm_model.GetProjectProduct(ctx, projectID, productID)
			if err != nil {
				return err
			}
			if link == nil {
				return fmt.Errorf("关联产品尚未加入该机会点")
			}
		}
	}
	if productVersionID > 0 {
		version, err := odm_model.GetProductVersionByID(ctx, productVersionID)
		if err != nil {
			return err
		}
		if version.ProductID != productID {
			return fmt.Errorf("产品版本不属于所选产品")
		}
	}
	return nil
}

// ParseTaskStartedAt uses the same local-time convention as other ODM forms.
func ParseTaskStartedAt(value string) (time.Time, error) {
	if strings.TrimSpace(value) == "" {
		return time.Time{}, nil
	}
	at, err := time.ParseInLocation("2006-01-02T15:04", value, time.Local)
	if err != nil {
		return time.Time{}, fmt.Errorf("开始时间格式不正确")
	}
	return at, nil
}
