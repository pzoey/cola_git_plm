package odm

import (
	"fmt"
	"testing"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type taskTestEnv struct {
	Doer     *user_model.User
	User2    *user_model.User
	Project  *odm_model.Project
	Product  *odm_model.Product
	Version  *odm_model.ProductVersion
	Product2 *odm_model.Product
	Version2 *odm_model.ProductVersion
	// Requirement is the requirement new tasks belong to (T04).
	Requirement *odm_model.ProjectRequirement
}

func setupTaskTestEnv(t *testing.T) *taskTestEnv {
	t.Helper()
	require.NoError(t, unittest.PrepareTestDatabase())

	env := &taskTestEnv{
		Doer:  unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 1}),
		User2: unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2}),
	}

	env.Project = insertTestProject(t, "PJ-P2-1", "P2测试项目", env.Doer.ID)
	env.Product = insertTestProduct(t, 1, "PD-P2-1", "P2测试产品", env.Doer.ID)
	env.Version = insertTestVersionAndTeam(t, env.Product.ID, env.Doer.ID, env.User2.ID, "v1")
	bindApprovedProductFixture(t, env.Project, env.Product.ID)
	require.NoError(t, odm_model.InsertProjectProduct(t.Context(), &odm_model.ProjectProduct{
		ProjectID: env.Project.ID,
		ProductID: env.Product.ID,
		CreatedBy: env.Doer.ID,
	}))

	env.Product2 = insertTestProduct(t, 2, "PD-P2-2", "P2未关联产品", env.Doer.ID)
	env.Version2 = insertTestVersionAndTeam(t, env.Product2.ID, env.Doer.ID, env.User2.ID, "v2")
	ensureTestTaskTypes(t)
	env.Requirement = insertTestTaskRequirement(t, env, "REQ-T04-1", env.Project.ID)
	return env
}

// bindApprovedProductFixture deliberately leaves the old version-team fixtures
// in place; only the opportunity/approved lead may grant business access.
func bindApprovedProductFixture(t *testing.T, project *odm_model.Project, productID int64) {
	t.Helper()
	ctx := t.Context()
	_, err := db.GetEngine(ctx).ID(project.ID).Cols("is_approved").Update(&odm_model.Project{IsApproved: true})
	require.NoError(t, err)
	_, err = db.GetEngine(ctx).Insert(&odm_model.Lead{
		LeadCode: fmt.Sprintf("PROJECT-GIT-ACCESS-%d", project.ID), Name: "Git access fixture",
		ProjectID: project.ID, ProductID: productID, CustomerID: project.CustomerID,
		OwnerID: project.OwnerID, CreatedBy: project.OwnerID, IsApproved: true, Status: odm_model.LeadStatusOpen,
	})
	require.NoError(t, err)
}

// ensureTestTaskTypes seeds the two standard task categories of migration
// v420, which the unit test fixtures do not contain.
func ensureTestTaskTypes(t *testing.T) {
	t.Helper()
	for i, code := range []string{odm_model.ProjectTaskTypeApproval, odm_model.ProjectTaskTypeWork} {
		found, err := odm_model.GetTaskTypeByCode(t.Context(), code)
		require.NoError(t, err)
		if found != nil {
			continue
		}
		_, err = db.GetEngine(t.Context()).Insert(&odm_model.TaskType{Code: code, Name: code, Enabled: true, SortOrder: i, ApprovalTrigger: odm_model.TaskTypeApprovalTriggerNone})
		require.NoError(t, err)
	}
}

func insertTestTaskRequirement(t *testing.T, env *taskTestEnv, code string, projectID int64) *odm_model.ProjectRequirement {
	t.Helper()
	item := &odm_model.ProjectRequirement{
		RequirementCode: code,
		ProjectID:       projectID,
		Title:           "T04 测试需求 " + code,
		Priority:        odm_model.RequirementPriorityNormal,
		OwnerID:         env.Doer.ID,
		Status:          odm_model.RequirementStatusOpen,
		IsApproved:      true,
		CreatedBy:       env.Doer.ID,
	}
	_, err := db.GetEngine(t.Context()).Insert(item)
	require.NoError(t, err)
	return item
}

// createReleasedTask creates a task (saved as planned) and releases it, the
// way a task reaches execution since T04.
func createReleasedTask(t *testing.T, env *taskTestEnv, task *odm_model.ProjectTask) {
	t.Helper()
	require.NoError(t, CreateProjectTask(t.Context(), env.Doer, task))
	require.Equal(t, odm_model.ProjectTaskStatusPlanned, task.TaskStatus)
	require.NoError(t, ReleaseProjectTask(t.Context(), env.Doer, task.ID))
	task.TaskStatus = odm_model.ProjectTaskStatusPending
}

func insertTestProject(t *testing.T, code, name string, ownerID int64) *odm_model.Project {
	t.Helper()
	project := &odm_model.Project{
		ProjectCode:   code,
		ProjectName:   name,
		CustomerName:  "测试客户",
		OwnerID:       ownerID,
		ProjectStatus: odm_model.ProjectStatusInProgress,
		CreatedBy:     ownerID,
	}
	require.NoError(t, odm_model.InsertProject(t.Context(), project))
	require.NotZero(t, project.ID)
	return project
}

func insertTestProduct(t *testing.T, repoID int64, code, name string, creatorID int64) *odm_model.Product {
	t.Helper()
	product := &odm_model.Product{
		RepoID:        repoID,
		ProductCode:   code,
		ProductName:   name,
		CategoryID:    1,
		ProductStatus: "active",
		CreatedBy:     creatorID,
	}
	_, err := db.GetEngine(t.Context()).Insert(product)
	require.NoError(t, err)
	return product
}

func insertTestVersionAndTeam(t *testing.T, productID, leaderID, memberID int64, code string) *odm_model.ProductVersion {
	t.Helper()
	version := &odm_model.ProductVersion{
		ProductID:     productID,
		BranchName:    "main",
		BranchID:      1,
		VersionCode:   code,
		VersionName:   code,
		VersionStatus: "active",
		CreatedBy:     leaderID,
	}
	require.NoError(t, odm_model.CreateProductVersion(t.Context(), version))

	team := &odm_model.ProductTeam{
		ProductVersionID: version.ID,
		TeamLeaderID:     leaderID,
	}
	_, err := db.GetEngine(t.Context()).Insert(team)
	require.NoError(t, err)
	for _, userID := range uniqueIDs(leaderID, memberID) {
		_, err = db.GetEngine(t.Context()).Insert(&odm_model.ProductTeamMember{
			ProductTeamID: team.ID,
			UserID:        userID,
			TeamRole:      odm_model.ProductTeamRoleMember,
			JoinedAt:      time.Now(),
		})
		require.NoError(t, err)
	}
	return version
}

func uniqueIDs(ids ...int64) []int64 {
	seen := map[int64]struct{}{}
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func newWorkTask(env *taskTestEnv, title string) *odm_model.ProjectTask {
	return &odm_model.ProjectTask{
		TaskTitle:     title,
		TaskType:      odm_model.ProjectTaskTypeWork,
		ProjectID:     env.Project.ID,
		InitiatorID:   env.Doer.ID,
		AssigneeID:    env.User2.ID,
		RequirementID: env.Requirement.ID,
		// Only used by tests that insert rows directly; CreateProjectTask
		// always saves a new task as planned.
		TaskStatus: odm_model.ProjectTaskStatusPending,
	}
}

func TestCreateProjectTaskRequiresProject(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()

	t.Run("MissingRequirement", func(t *testing.T) {
		task := newWorkTask(env, "无需求任务")
		task.RequirementID = 0
		err := CreateProjectTask(ctx, env.Doer, task)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "必须关联一个需求")
	})

	t.Run("InheritsRequirementProject", func(t *testing.T) {
		task := newWorkTask(env, "继承需求机会点")
		task.ProjectID = 0
		require.NoError(t, CreateProjectTask(ctx, env.Doer, task))
		saved, err := GetProjectTaskByID(ctx, task.ID)
		require.NoError(t, err)
		assert.Equal(t, env.Project.ID, saved.ProjectID)
		assert.Equal(t, env.Requirement.ID, saved.RequirementID)
		assert.Equal(t, odm_model.ProjectTaskStatusPlanned, saved.TaskStatus)
		assert.NotZero(t, saved.TaskTypeID)
	})

	t.Run("ProjectNotFound", func(t *testing.T) {
		task := newWorkTask(env, "项目不存在")
		task.ProjectID = 999999
		err := CreateProjectTask(ctx, env.Doer, task)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "机会点不存在")
	})

	t.Run("ValidProject", func(t *testing.T) {
		task := newWorkTask(env, "仅关联项目")
		createReleasedTask(t, env, task)
		require.NotZero(t, task.ID)

		saved, err := GetProjectTaskByID(ctx, task.ID)
		require.NoError(t, err)
		assert.Equal(t, env.Project.ID, saved.ProjectID)
		assert.Equal(t, "project", saved.BusinessType)
		assert.Equal(t, env.Project.ID, saved.BusinessID)
		assert.Equal(t, odm_model.ProjectTaskStatusPending, saved.TaskStatus)
		assert.NotEmpty(t, saved.TaskCode)
	})
}

func TestCreateProjectTaskProductAndVersion(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()

	t.Run("ProductNotInProject", func(t *testing.T) {
		task := newWorkTask(env, "产品未加入项目")
		task.ProductID = env.Product2.ID
		err := CreateProjectTask(ctx, env.Doer, task)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "尚未加入该机会点")
	})

	t.Run("VersionWithoutProduct", func(t *testing.T) {
		task := newWorkTask(env, "只传版本")
		task.ProductVersionID = env.Version.ID
		err := CreateProjectTask(ctx, env.Doer, task)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "必须指定产品")
	})

	t.Run("VersionNotBelongToProduct", func(t *testing.T) {
		task := newWorkTask(env, "版本不匹配")
		task.ProductID = env.Product.ID
		task.ProductVersionID = env.Version2.ID
		err := CreateProjectTask(ctx, env.Doer, task)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "不属于所选产品")
	})

	t.Run("ValidProductAndVersion", func(t *testing.T) {
		task := newWorkTask(env, "完整关联")
		task.ProductID = env.Product.ID
		task.ProductVersionID = env.Version.ID
		createReleasedTask(t, env, task)
		saved, err := GetProjectTaskByID(ctx, task.ID)
		require.NoError(t, err)
		assert.Equal(t, env.Project.ID, saved.ProjectID)
		assert.Equal(t, env.Product.ID, saved.ProductID)
		assert.Equal(t, env.Version.ID, saved.ProductVersionID)
		assert.Equal(t, env.Version.BranchName, saved.BranchName)
	})
}

func TestUpdateAndAssignProjectTask(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()

	task := newWorkTask(env, "待更新任务")
	createReleasedTask(t, env, task)

	require.NoError(t, UpdateProjectTask(ctx, env.Doer, task.ID, UpdateProjectTaskInput{
		TaskTitle:        "已更新标题",
		TaskType:         odm_model.ProjectTaskTypeWork,
		ProductID:        env.Product.ID,
		ProductVersionID: env.Version.ID,
	}))
	saved, err := GetProjectTaskByID(ctx, task.ID)
	require.NoError(t, err)
	assert.Equal(t, "已更新标题", saved.TaskTitle)
	assert.Equal(t, env.Project.ID, saved.ProjectID)
	assert.Equal(t, "project", saved.BusinessType)
	assert.Equal(t, env.Project.ID, saved.BusinessID)
	assert.Equal(t, env.Product.ID, saved.ProductID)

	require.NoError(t, AssignProjectTask(ctx, task.ID, env.Doer.ID))
	saved, err = GetProjectTaskByID(ctx, task.ID)
	require.NoError(t, err)
	assert.Equal(t, env.Doer.ID, saved.AssigneeID)

	unmapped := &odm_model.ProjectTask{
		TaskCode:     fmt.Sprintf("ODM-TASK-UNMAPPED-%d", time.Now().UnixNano()),
		TaskTitle:    "历史未映射任务",
		TaskType:     odm_model.ProjectTaskTypeWork,
		ProjectID:    0,
		BusinessType: "product",
		BusinessID:   env.Product.ID,
		InitiatorID:  env.Doer.ID,
		AssigneeID:   env.User2.ID,
		TaskStatus:   odm_model.ProjectTaskStatusPending,
	}
	_, err = db.GetEngine(ctx).Insert(unmapped)
	require.NoError(t, err)
	err = UpdateProjectTask(ctx, env.Doer, unmapped.ID, UpdateProjectTaskInput{
		TaskTitle: "试图补产品",
		TaskType:  odm_model.ProjectTaskTypeWork,
		ProductID: env.Product.ID,
	})
	require.NoError(t, err)
	saved, err = GetProjectTaskByID(ctx, unmapped.ID)
	require.NoError(t, err)
	assert.Equal(t, "试图补产品", saved.TaskTitle)
	assert.Equal(t, env.Product.ID, saved.ProductID)
}

func TestProjectTaskIssueLinkAndComplete(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()

	taskA := newWorkTask(env, "任务A")
	taskA.ProductID = env.Product.ID
	taskA.ProductVersionID = env.Version.ID
	createReleasedTask(t, env, taskA)

	taskB := newWorkTask(env, "任务B")
	createReleasedTask(t, env, taskB)

	link, err := LinkProjectTaskIssue(ctx, taskA.ID, 1, env.Doer.ID)
	require.NoError(t, err)
	require.NotNil(t, link)
	assert.Equal(t, taskA.ID, link.TaskID)
	assert.EqualValues(t, 1, link.IssueID)

	again, err := LinkProjectTaskIssue(ctx, taskA.ID, 1, env.Doer.ID)
	require.NoError(t, err)
	assert.Equal(t, link.ID, again.ID)

	_, err = LinkProjectTaskIssue(ctx, taskB.ID, 1, env.Doer.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "已关联其他任务")

	err = CompleteProjectTask(ctx, taskA.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "未关闭的工程工单")

	_, err = LinkProjectTaskIssue(ctx, taskA.ID, 5, env.Doer.ID)
	require.NoError(t, err)

	summary, err := GetProjectTaskIssueSummary(ctx, taskA.ID)
	require.NoError(t, err)
	assert.EqualValues(t, 2, summary.Total)
	assert.EqualValues(t, 1, summary.Open)
	assert.EqualValues(t, 1, summary.Closed)
	assert.False(t, summary.AllClosed)

	views, err := ListProjectTaskIssues(ctx, taskA.ID)
	require.NoError(t, err)
	require.Len(t, views, 2)

	// Closing is not done here; complete a task that only has a closed issue.
	closedOnly := newWorkTask(env, "只有已关闭工单")
	createReleasedTask(t, env, closedOnly)
	_, err = LinkProjectTaskIssue(ctx, closedOnly.ID, 4, env.Doer.ID)
	require.NoError(t, err)
	require.NoError(t, CompleteProjectTask(ctx, closedOnly.ID))
	saved, err := GetProjectTaskByID(ctx, closedOnly.ID)
	require.NoError(t, err)
	assert.Equal(t, odm_model.ProjectTaskStatusCompleted, saved.TaskStatus)
	assert.False(t, saved.CompletedAt.IsZero())
}

func TestCreateProjectTaskIssue(t *testing.T) {
	env := setupTaskTestEnv(t)
	addTaskAssigneeToProjectFixture(t, env)
	ctx := t.Context()

	noProduct := newWorkTask(env, "无产品不能建工单")
	createReleasedTask(t, env, noProduct)
	_, _, err := CreateProjectTaskIssue(ctx, env.User2, CreateProjectTaskIssueInput{
		TaskID: noProduct.ID,
		Title:  "不应创建",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "没有关联产品")

	task := newWorkTask(env, "可建工单的任务")
	task.ProductID = env.Product.ID
	task.ProductVersionID = env.Version.ID
	createReleasedTask(t, env, task)

	issue, link, err := CreateProjectTaskIssue(ctx, env.User2, CreateProjectTaskIssueInput{
		TaskID:     task.ID,
		Title:      "P2工程工单",
		Content:    "由任务创建",
		AssigneeID: env.User2.ID,
	})
	require.NoError(t, err)
	require.NotNil(t, issue)
	require.NotNil(t, link)
	assert.Equal(t, task.ID, link.TaskID)
	assert.Equal(t, issue.ID, link.IssueID)
	assert.Equal(t, int64(1), issue.RepoID)
	assert.False(t, issue.IsClosed)

	_, _, err = CreateProjectTaskIssue(ctx, env.User2, CreateProjectTaskIssueInput{
		TaskID:  task.ID,
		Title:   "P2工程工单",
		Content: "重复标题",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "相同标题")
}

func TestListProjectTasksIncludesProjectAndIssueCount(t *testing.T) {
	env := setupTaskTestEnv(t)
	addTaskAssigneeToProjectFixture(t, env)
	ctx := t.Context()

	task := newWorkTask(env, "列表展示任务")
	task.ProductID = env.Product.ID
	createReleasedTask(t, env, task)
	_, err := LinkProjectTaskIssue(ctx, task.ID, 1, env.Doer.ID)
	require.NoError(t, err)

	items, total, err := ListProjectTasks(ctx, ProjectTaskListOptions{
		UserID:   env.User2.ID,
		Scope:    "assigned",
		Status:   "open",
		Page:     1,
		PageSize: 20,
	})
	require.NoError(t, err)
	assert.GreaterOrEqual(t, total, int64(1))

	var found *ProjectTaskItem
	for _, item := range items {
		if item.ID == task.ID {
			found = item
			break
		}
	}
	require.NotNil(t, found)
	assert.Equal(t, env.Project.ProjectName, found.ProjectName)
	assert.Equal(t, env.Project.ProjectCode, found.ProjectCode)
	assert.EqualValues(t, 1, found.IssueCount)
	assert.EqualValues(t, 1, found.OpenIssueCount)
}

func TestListProjectTasksByProjectIDAndIssueLookup(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()

	task := newWorkTask(env, "项目汇总任务")
	createReleasedTask(t, env, task)
	_, err := LinkProjectTaskIssue(ctx, task.ID, 1, env.Doer.ID)
	require.NoError(t, err)

	items, total, err := ListProjectTasksByProjectID(ctx, env.Project.ID, 200)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, total, int64(1))

	var found *ProjectTaskItem
	for _, item := range items {
		if item.ID == task.ID {
			found = item
			break
		}
	}
	require.NotNil(t, found)
	assert.Equal(t, "项目汇总任务", found.TaskTitle)
	assert.EqualValues(t, 1, found.IssueCount)

	source, err := GetProjectTaskByIssueID(ctx, 1)
	require.NoError(t, err)
	require.NotNil(t, source)
	assert.Equal(t, task.ID, source.ID)

	missing, err := GetProjectTaskByIssueID(ctx, 5)
	require.NoError(t, err)
	assert.Nil(t, missing)
}

func addTaskAssigneeToProjectFixture(t *testing.T, env *taskTestEnv) {
	t.Helper()
	team := new(odm_model.ProjectTeam)
	ok, err := db.GetEngine(t.Context()).Where("project_id = ?", env.Project.ID).Get(team)
	require.NoError(t, err)
	require.True(t, ok)
	_, err = db.GetEngine(t.Context()).Insert(&odm_model.ProjectTeamMember{ProjectTeamID: team.ID, UserID: env.User2.ID, TeamRole: "member"})
	require.NoError(t, err)
}
