package odm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// CreateProjectTask creates a unified ODM task.
func CreateProjectTask(
	ctx context.Context,
	task *odm_model.ProjectTask,
) error {
	if task == nil {
		return fmt.Errorf("任务对象不能为空")
	}

	task.TaskTitle = strings.TrimSpace(task.TaskTitle)
	task.TaskType = strings.TrimSpace(task.TaskType)
	task.BusinessType = strings.TrimSpace(task.BusinessType)

	if task.TaskTitle == "" {
		return fmt.Errorf("任务标题不能为空")
	}

	if task.TaskType == "" {
		return fmt.Errorf("任务类型不能为空")
	}

	if task.BusinessType == "" || task.BusinessID <= 0 {
		return fmt.Errorf("业务关联信息不完整")
	}

	if task.InitiatorID <= 0 {
		return fmt.Errorf("任务发起人无效")
	}

	if task.ProductID < 0 || task.ProductVersionID < 0 {
		return fmt.Errorf("产品关联参数无效")
	}

	if task.ProductVersionID > 0 && task.ProductID <= 0 {
		return fmt.Errorf("关联产品版本时必须指定产品")
	}

	if task.TaskStatus == "" {
		task.TaskStatus = odm_model.ProjectTaskStatusPending
	}

	switch task.TaskStatus {
	case odm_model.ProjectTaskStatusPending,
		odm_model.ProjectTaskStatusInProgress,
		odm_model.ProjectTaskStatusCompleted,
		odm_model.ProjectTaskStatusRejected,
		odm_model.ProjectTaskStatusCancelled:
	default:
		return fmt.Errorf("不支持的任务状态")
	}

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

	_, err := db.GetEngine(ctx).Insert(task)
	if err != nil {
		return fmt.Errorf("创建ODM任务失败: %w", err)
	}

	return nil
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

	has, err := db.GetEngine(ctx).
		ID(taskID).
		Get(task)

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
			task.AssigneeName = fmt.Sprintf(
				"用户 #%d",
				task.AssigneeID,
			)
			continue
		}

		task.AssigneeName = user.Name
		userNames[task.AssigneeID] = user.Name
	}

	return tasks, nil
}

// UpdateProjectTaskStatus updates the task state.
func UpdateProjectTaskStatus(
	ctx context.Context,
	taskID int64,
	status string,
) error {
	if taskID <= 0 {
		return fmt.Errorf("任务ID无效")
	}

	switch status {
	case odm_model.ProjectTaskStatusPending,
		odm_model.ProjectTaskStatusInProgress,
		odm_model.ProjectTaskStatusCompleted,
		odm_model.ProjectTaskStatusRejected,
		odm_model.ProjectTaskStatusCancelled:
	default:
		return fmt.Errorf("不支持的任务状态")
	}

	task, err := GetProjectTaskByID(ctx, taskID)
	if err != nil {
		return err
	}

	task.TaskStatus = status
	task.UpdatedAt = time.Now()

	if status == odm_model.ProjectTaskStatusCompleted ||
		status == odm_model.ProjectTaskStatusRejected ||
		status == odm_model.ProjectTaskStatusCancelled {
		task.CompletedAt = time.Now()
	} else {
		task.CompletedAt = time.Time{}
	}

	affected, err := db.GetEngine(ctx).
		ID(task.ID).
		Cols("task_status", "completed_at", "updated_at").
		Update(task)

	if err != nil {
		return fmt.Errorf("更新ODM任务状态失败: %w", err)
	}

	if affected == 0 {
		return fmt.Errorf("任务状态未发生更新")
	}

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
