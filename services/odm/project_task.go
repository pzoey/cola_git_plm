package odm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"

	"xorm.io/builder"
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

// ProjectTaskListOptions filters the work-item list.
type ProjectTaskListOptions struct {
	UserID   int64
	Scope    string
	Status   string
	Keyword  string
	Page     int
	PageSize int
}

// ProjectTaskItem is a work item with display fields for the list page.
type ProjectTaskItem struct {
	*odm_model.ProjectTask
	InitiatorName string
	ProductName   string
	ProductCode   string
	VersionLabel  string
	StatusLabel   string
	TypeLabel     string
	TargetPath    string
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

	cond := builder.NewCond()
	switch opts.Scope {
	case "initiated":
		cond = cond.And(builder.Eq{"initiator_id": opts.UserID})
	case "all":
		cond = cond.And(builder.Or(
			builder.Eq{"assignee_id": opts.UserID},
			builder.Eq{"initiator_id": opts.UserID},
		))
	default:
		opts.Scope = "assigned"
		cond = cond.And(builder.Eq{"assignee_id": opts.UserID})
	}

	switch opts.Status {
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

	engine := db.GetEngine(ctx)
	total, err := engine.Where(cond).Count(new(odm_model.ProjectTask))
	if err != nil {
		return nil, 0, fmt.Errorf("统计工作事项失败: %w", err)
	}

	tasks := make([]*odm_model.ProjectTask, 0)
	err = engine.
		Where(cond).
		Desc("created_at").
		Desc("id").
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
	seenUser := map[int64]struct{}{}
	seenProduct := map[int64]struct{}{}
	seenVersion := map[int64]struct{}{}
	for _, task := range tasks {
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

	for _, task := range tasks {
		item := &ProjectTaskItem{
			ProjectTask:   task,
			InitiatorName: displayUserName(userNames, task.InitiatorID, "未知发起人"),
			StatusLabel:   projectTaskStatusLabel(task.TaskStatus),
			TypeLabel:     projectTaskTypeLabel(task.TaskType),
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
	switch status {
	case odm_model.ProjectTaskStatusPending:
		return "待处理"
	case odm_model.ProjectTaskStatusInProgress:
		return "处理中"
	case odm_model.ProjectTaskStatusCompleted:
		return "已完成"
	case odm_model.ProjectTaskStatusRejected:
		return "已驳回"
	case odm_model.ProjectTaskStatusCancelled:
		return "已取消"
	default:
		return status
	}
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
