package odm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"
	issues_model "gitea.dev/models/issues"
	odm_model "gitea.dev/models/odm"
	access_model "gitea.dev/models/perm/access"
	repo_model "gitea.dev/models/repo"
	user_model "gitea.dev/models/user"
	issue_service "gitea.dev/services/issue"
)

// ProjectTaskIssueView is an Issue linked to an ODM task.
type ProjectTaskIssueView struct {
	ID            int64
	TaskID        int64
	IssueID       int64
	Index         int64
	Title         string
	IsClosed      bool
	StatusLabel   string
	ProductID     int64
	ProductName   string
	RepoName      string
	AssigneeNames []string
	CreatedAt     time.Time
	Link          string
}

// ProjectTaskIssueSummary counts issues linked to a task.
type ProjectTaskIssueSummary struct {
	Total     int64
	Open      int64
	Closed    int64
	AllClosed bool
}

// CreateProjectTaskIssueInput is the payload for creating a Gitea Issue
// from an ODM task and linking it to that task.
type CreateProjectTaskIssueInput struct {
	TaskID     int64
	Title      string
	Content    string
	AssigneeID int64
}

// GetProjectTaskIssueSummary returns issue counts for one task.
func GetProjectTaskIssueSummary(
	ctx context.Context,
	taskID int64,
) (*ProjectTaskIssueSummary, error) {
	if taskID <= 0 {
		return nil, fmt.Errorf("任务ID无效")
	}

	type countRow struct {
		Total  int64
		Closed int64
	}
	row := &countRow{}
	_, err := db.GetEngine(ctx).SQL(
		`SELECT COUNT(*) AS total,
		        COALESCE(SUM(CASE WHEN issue.is_closed = 1 THEN 1 ELSE 0 END), 0) AS closed
		   FROM odm_project_task_issue
		   INNER JOIN issue ON issue.id = odm_project_task_issue.issue_id
		  WHERE odm_project_task_issue.task_id = ?`,
		taskID,
	).Get(row)
	if err != nil {
		return nil, fmt.Errorf("统计任务工程工单失败: %w", err)
	}

	summary := &ProjectTaskIssueSummary{
		Total:  row.Total,
		Closed: row.Closed,
		Open:   row.Total - row.Closed,
	}
	summary.AllClosed = summary.Total > 0 && summary.Open == 0
	return summary, nil
}

func countProjectTaskIssuesByTaskIDs(
	ctx context.Context,
	taskIDs []int64,
) (map[int64]int64, map[int64]int64, error) {
	totals := map[int64]int64{}
	opens := map[int64]int64{}
	if len(taskIDs) == 0 {
		return totals, opens, nil
	}

	type countRow struct {
		TaskID int64
		Total  int64
		Open   int64
	}
	rows := make([]*countRow, 0)
	err := db.GetEngine(ctx).SQL(
		`SELECT odm_project_task_issue.task_id AS task_id,
		        COUNT(*) AS total,
		        COALESCE(SUM(CASE WHEN issue.is_closed = 0 THEN 1 ELSE 0 END), 0) AS open
		   FROM odm_project_task_issue
		   INNER JOIN issue ON issue.id = odm_project_task_issue.issue_id
		  WHERE odm_project_task_issue.task_id IN (`+placeholders(len(taskIDs))+`)
		  GROUP BY odm_project_task_issue.task_id`,
		int64Args(taskIDs)...,
	).Find(&rows)
	if err != nil {
		return nil, nil, fmt.Errorf("统计任务工程工单数量失败: %w", err)
	}
	for _, row := range rows {
		totals[row.TaskID] = row.Total
		opens[row.TaskID] = row.Open
	}
	return totals, opens, nil
}

// ListProjectTaskIssues returns Issues linked to a task, newest first.
func ListProjectTaskIssues(
	ctx context.Context,
	taskID int64,
) ([]*ProjectTaskIssueView, error) {
	if taskID <= 0 {
		return nil, fmt.Errorf("任务ID无效")
	}

	links := make([]*odm_model.ProjectTaskIssue, 0)
	err := db.GetEngine(ctx).
		Where("task_id = ?", taskID).
		Desc("id").
		Find(&links)
	if err != nil {
		return nil, fmt.Errorf("读取任务工程工单关联失败: %w", err)
	}
	if len(links) == 0 {
		return []*ProjectTaskIssueView{}, nil
	}

	issueIDs := make([]int64, 0, len(links))
	for _, link := range links {
		issueIDs = append(issueIDs, link.IssueID)
	}
	issues, err := issues_model.GetIssuesByIDs(ctx, issueIDs, true)
	if err != nil {
		return nil, fmt.Errorf("读取工程工单失败: %w", err)
	}
	issueMap := make(map[int64]*issues_model.Issue, len(issues))
	repoIDs := make([]int64, 0)
	seenRepo := map[int64]struct{}{}
	for _, issue := range issues {
		issueMap[issue.ID] = issue
		if issue.RepoID > 0 {
			if _, ok := seenRepo[issue.RepoID]; !ok {
				seenRepo[issue.RepoID] = struct{}{}
				repoIDs = append(repoIDs, issue.RepoID)
			}
		}
		if err := issue.LoadAssignees(ctx); err != nil {
			return nil, fmt.Errorf("读取工程工单处理人失败: %w", err)
		}
	}

	productsByRepo := map[int64]*odm_model.Product{}
	if len(repoIDs) > 0 {
		products := make([]*odm_model.Product, 0)
		if err := db.GetEngine(ctx).In("repo_id", repoIDs).Find(&products); err != nil {
			return nil, fmt.Errorf("读取工程工单关联产品失败: %w", err)
		}
		for _, product := range products {
			productsByRepo[product.RepoID] = product
		}
	}

	views := make([]*ProjectTaskIssueView, 0, len(links))
	for _, link := range links {
		issue, ok := issueMap[link.IssueID]
		if !ok {
			continue
		}
		if err := issue.LoadRepo(ctx); err != nil {
			return nil, fmt.Errorf("读取工程工单仓库失败: %w", err)
		}
		view := &ProjectTaskIssueView{
			ID:          link.ID,
			TaskID:      link.TaskID,
			IssueID:     issue.ID,
			Index:       issue.Index,
			Title:       issue.Title,
			IsClosed:    issue.IsClosed,
			StatusLabel: "进行中",
			CreatedAt:   issue.CreatedUnix.AsTime(),
			Link:        issue.Link(),
		}
		if issue.IsClosed {
			view.StatusLabel = "已关闭"
		}
		if issue.Repo != nil {
			view.RepoName = issue.Repo.Name
		}
		if product, ok := productsByRepo[issue.RepoID]; ok {
			view.ProductID = product.ID
			view.ProductName = product.ProductName
		}
		for _, assignee := range issue.Assignees {
			name := assignee.Name
			if assignee.FullName != "" {
				name = assignee.FullName
			}
			view.AssigneeNames = append(view.AssigneeNames, name)
		}
		views = append(views, view)
	}
	return views, nil
}

// LinkProjectTaskIssue associates an existing Issue with a task.
// If the Issue is already linked to the same task, this is a no-op.
func LinkProjectTaskIssue(
	ctx context.Context,
	taskID, issueID, doerID int64,
) (*odm_model.ProjectTaskIssue, error) {
	if taskID <= 0 {
		return nil, fmt.Errorf("任务ID无效")
	}
	if issueID <= 0 {
		return nil, fmt.Errorf("工程工单ID无效")
	}
	if doerID <= 0 {
		return nil, fmt.Errorf("当前用户无效")
	}
	if _, err := GetProjectTaskByID(ctx, taskID); err != nil {
		return nil, err
	}
	if _, err := issues_model.GetIssueByID(ctx, issueID); err != nil {
		return nil, fmt.Errorf("工程工单不存在: %w", err)
	}
	return insertOrGetTaskIssueLink(ctx, taskID, issueID, doerID)
}

// CreateProjectTaskIssue creates a Gitea Issue in the task's product
// repository and links it to the task.
func CreateProjectTaskIssue(
	ctx context.Context,
	doer *user_model.User,
	input CreateProjectTaskIssueInput,
) (*issues_model.Issue, *odm_model.ProjectTaskIssue, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, nil, fmt.Errorf("当前用户无效")
	}

	title := strings.TrimSpace(input.Title)
	if title == "" {
		return nil, nil, fmt.Errorf("工单标题不能为空")
	}

	task, repo, permission, err := prepareCreateProjectTaskIssue(ctx, doer, input.TaskID)
	if err != nil {
		return nil, nil, err
	}

	var assigneeIDs []int64
	if input.AssigneeID > 0 {
		if _, err := user_model.GetUserByID(ctx, input.AssigneeID); err != nil {
			if user_model.IsErrUserNotExist(err) {
				return nil, nil, fmt.Errorf("工单处理人不存在")
			}
			return nil, nil, fmt.Errorf("校验工单处理人失败: %w", err)
		}
		assigneeIDs = []int64{input.AssigneeID}
	}

	var issue *issues_model.Issue
	var link *odm_model.ProjectTaskIssue
	err = db.WithTx(ctx, func(txCtx context.Context) error {
		if err := lockProjectTaskRow(txCtx, task.ID); err != nil {
			return err
		}

		exists, err := hasOpenTaskIssueWithTitle(txCtx, task.ID, title)
		if err != nil {
			return err
		}
		if exists {
			return fmt.Errorf("该任务已有相同标题的未关闭工程工单，请勿重复创建")
		}

		issue = &issues_model.Issue{
			RepoID:   repo.ID,
			Repo:     repo,
			Title:    title,
			Content:  input.Content,
			PosterID: doer.ID,
			Poster:   doer,
		}
		// Use the same transaction when Gitea's native creation can join it,
		// so a failed link can roll back the issue instead of leaving an orphan.
		if err := issue_service.NewIssue(
			txCtx,
			repo,
			permission,
			issue,
			nil,
			nil,
			assigneeIDs,
			nil,
		); err != nil {
			return fmt.Errorf("创建工程工单失败: %w", err)
		}

		created, err := insertOrGetTaskIssueLink(txCtx, task.ID, issue.ID, doer.ID)
		if err != nil {
			created, err = insertOrGetTaskIssueLink(txCtx, task.ID, issue.ID, doer.ID)
		}
		if err != nil {
			return fmt.Errorf("工程工单创建后关联任务失败: %w", err)
		}
		link = created
		return nil
	})
	if err != nil {
		if issue != nil && issue.ID > 0 {
			if leftover, getErr := issues_model.GetIssueByID(ctx, issue.ID); getErr == nil && leftover != nil {
				note := fmt.Sprintf(
					"该工单已创建，但未能关联到 ODM 任务 %s（任务ID %d）。请到源任务中重试关联。",
					task.TaskCode,
					task.ID,
				)
				if commentErr := commentIssueAssociationFailure(ctx, doer, repo, leftover, note); commentErr != nil {
					note = note + " 同时未能在工单中写入说明。"
				}
				return nil, nil, fmt.Errorf("%s 工单编号 #%d。原因：%w", note, leftover.Index, err)
			}
		}
		return nil, nil, err
	}
	return issue, link, nil
}

func prepareCreateProjectTaskIssue(
	ctx context.Context,
	doer *user_model.User,
	taskID int64,
) (*odm_model.ProjectTask, *repo_model.Repository, access_model.Permission, error) {
	var permission access_model.Permission
	task, err := GetProjectTaskByID(ctx, taskID)
	if err != nil {
		return nil, nil, permission, err
	}
	if task.ProjectID <= 0 {
		return nil, nil, permission, fmt.Errorf("该任务尚未关联机会点，不能创建工程工单")
	}
	if task.ProductID <= 0 {
		return nil, nil, permission, fmt.Errorf("没有关联产品的任务不能创建工程工单")
	}
	if task.TaskStatus == odm_model.ProjectTaskStatusPlanned {
		return nil, nil, permission, fmt.Errorf("计划中的任务需先正式下达，才能创建工程工单")
	}
	if err := validateProjectTaskRelations(
		ctx,
		doer,
		task.LeadID,
		task.ProjectID,
		task.ProductID,
		task.ProductVersionID,
	); err != nil {
		return nil, nil, permission, err
	}

	product, err := odm_model.GetProductByID(ctx, task.ProductID)
	if err != nil {
		return nil, nil, permission, err
	}
	if product.RepoID <= 0 {
		return nil, nil, permission, fmt.Errorf("关联产品没有可用的工程仓库")
	}
	repo, err := repo_model.GetRepositoryByID(ctx, product.RepoID)
	if err != nil {
		return nil, nil, permission, fmt.Errorf("读取产品工程仓库失败: %w", err)
	}

	permission, err = access_model.GetDoerRepoPermission(ctx, repo, doer)
	if err != nil {
		return nil, nil, permission, fmt.Errorf("校验仓库权限失败: %w", err)
	}
	return task, repo, permission, nil
}

func insertOrGetTaskIssueLink(
	ctx context.Context,
	taskID, issueID, doerID int64,
) (*odm_model.ProjectTaskIssue, error) {
	existing, err := getProjectTaskIssueByIssueID(ctx, issueID)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		if existing.TaskID != taskID {
			return nil, fmt.Errorf("该工程工单已关联其他任务")
		}
		return existing, nil
	}

	link := &odm_model.ProjectTaskIssue{
		TaskID:    taskID,
		IssueID:   issueID,
		CreatedBy: doerID,
	}
	if _, err := db.GetEngine(ctx).Insert(link); err != nil {
		if isUniqueConstraintError(err) {
			existing, getErr := getProjectTaskIssueByIssueID(ctx, issueID)
			if getErr != nil {
				return nil, getErr
			}
			if existing != nil && existing.TaskID == taskID {
				return existing, nil
			}
			if existing != nil {
				return nil, fmt.Errorf("该工程工单已关联其他任务")
			}
		}
		return nil, fmt.Errorf("保存任务与工程工单关联失败: %w", err)
	}
	return link, nil
}

// GetProjectTaskByIssueID returns the ODM task linked to a Gitea Issue.
// It returns nil, nil when the issue is not linked to a task.
func GetProjectTaskByIssueID(
	ctx context.Context,
	issueID int64,
) (*ProjectTaskItem, error) {
	if issueID <= 0 {
		return nil, nil
	}
	link, err := getProjectTaskIssueByIssueID(ctx, issueID)
	if err != nil {
		return nil, err
	}
	if link == nil {
		return nil, nil
	}
	task, err := GetProjectTaskByID(ctx, link.TaskID)
	if err != nil {
		if strings.Contains(err.Error(), "不存在") || strings.Contains(err.Error(), "无效") {
			return nil, nil
		}
		return nil, err
	}
	items, err := decorateProjectTasks(ctx, []*odm_model.ProjectTask{task})
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	return items[0], nil
}

func getProjectTaskIssueByIssueID(
	ctx context.Context,
	issueID int64,
) (*odm_model.ProjectTaskIssue, error) {
	link := new(odm_model.ProjectTaskIssue)
	has, err := db.GetEngine(ctx).Where("issue_id = ?", issueID).Get(link)
	if err != nil {
		return nil, fmt.Errorf("读取任务工程工单关联失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return link, nil
}

func hasOpenTaskIssueWithTitle(
	ctx context.Context,
	taskID int64,
	title string,
) (bool, error) {
	has, err := db.GetEngine(ctx).
		Table("odm_project_task_issue").
		Join("INNER", "issue", "issue.id = odm_project_task_issue.issue_id").
		Where(
			"odm_project_task_issue.task_id = ? AND issue.is_closed = ? AND issue.name = ?",
			taskID,
			false,
			title,
		).
		Exist()
	if err != nil {
		return false, fmt.Errorf("检查重复工程工单失败: %w", err)
	}
	return has, nil
}

func lockProjectTaskRow(ctx context.Context, taskID int64) error {
	_, err := db.GetEngine(ctx).Exec(
		"SELECT id FROM odm_project_task WHERE id = ? FOR UPDATE",
		taskID,
	)
	if err == nil {
		return nil
	}
	// SQLite may not accept FOR UPDATE; fall back to a plain read.
	if _, fallbackErr := db.GetEngine(ctx).Exec(
		"SELECT id FROM odm_project_task WHERE id = ?",
		taskID,
	); fallbackErr == nil {
		return nil
	}
	return fmt.Errorf("锁定任务失败: %w", err)
}

func commentIssueAssociationFailure(
	ctx context.Context,
	doer *user_model.User,
	repo *repo_model.Repository,
	issue *issues_model.Issue,
	note string,
) error {
	_, err := issue_service.CreateIssueComment(ctx, doer, repo, issue, note, nil)
	if err != nil {
		return err
	}
	return nil
}

func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "duplicate entry") ||
		strings.Contains(msg, "duplicate key") ||
		strings.Contains(msg, "unique index")
}

func placeholders(n int) string {
	if n <= 0 {
		return "NULL"
	}
	return strings.Repeat("?,", n-1) + "?"
}

func int64Args(ids []int64) []any {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return args
}
