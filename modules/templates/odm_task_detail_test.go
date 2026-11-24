// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package templates

import (
	"bytes"
	"html/template"
	"os"
	"strings"
	"testing"
	"time"

	odm_model "gitea.dev/models/odm"

	"github.com/stretchr/testify/require"
)

func TestODMTaskDetailRender(t *testing.T) {
	content, err := os.ReadFile("../../templates/odm/task_detail.tmpl")
	require.NoError(t, err)
	tmpl, err := template.New("task").Funcs(newFuncMapWebPage()).Parse(string(content))
	require.NoError(t, err)
	for _, name := range []string{"base/head", "base/footer", "base/alert"} {
		_, err = tmpl.New(name).Parse("")
		require.NoError(t, err)
	}
	for _, status := range []string{"pending", "in_progress", "completed", "rejected", "cancelled"} {
		for _, tab := range []string{"info", "workspaces", "records"} {
			for _, populated := range []bool{false, true} {
				t.Run(status+"/"+tab+"/"+map[bool]string{true: "populated", false: "empty"}[populated], func(t *testing.T) {
					task := &odm_model.ProjectTask{ID: 12, TaskCode: "TASK-12", TaskTitle: "任务 <script>", TaskStatus: status, ProductID: 2, ProductVersionID: 3, ProjectID: 4, CreatedAt: time.Now()}
					view := map[string]any{"StatusLabel": "状态", "TypeLabel": "业务任务", "InitiatorName": "发起人"}
					history := []map[string]any{}
					if populated {
						task.Description, task.WorkGoal, task.AcceptanceCriteria, task.ResultText = "说明 <script>", "目标", "标准", "执行结果"
						task.DueAt, task.StartedAt, task.CompletedAt = time.Now(), time.Now(), time.Now()
						view["ProjectName"], view["ProjectCode"] = "销售项目", "PJ-4"
						view["ProductName"], view["ProductCode"], view["VersionLabel"] = "产品", "PD-2", "V3"
						for i, stage := range []string{"open", "pending_approval", "rejected", "withdrawn", "committing", "completed"} {
							w := &odm_model.CommitWorkspace{ID: int64(i + 1), ProductID: 2, ProductVersionID: 3, Status: stage}
							if stage == "completed" {
								w.CommitSHA = strings.Repeat("a", 40)
							}
							history = append(history, map[string]any{"Workspace": w, "Code": stage, "StatusLabel": stage, "VersionLabel": "V3", "Description": "变更 <script>", "Author": "发起人", "CreatedAt": time.Now()})
						}
					}
					canMutate := status == "pending" || status == "in_progress"
					data := map[string]any{"Task": task, "TaskView": view, "ActiveTab": tab, "CanMutate": canMutate, "WorkspaceHistory": history, "CsrfTokenHtml": template.HTML(`<input name="_csrf" value="token">`)}
					var out bytes.Buffer
					require.NoError(t, tmpl.Execute(&out, data))
					html := out.String()
					require.Contains(t, html, "odm-engineering-page")
					require.NotContains(t, html, `<script>`)
					require.NotContains(t, html, `\n`)
					require.NotContains(t, html, "客户消息")
					require.NotContains(t, html, "工程工单")
					require.NotContains(t, html, "tab=issues")
					require.Equal(t, canMutate, strings.Contains(html, `/odm/tasks/12/complete`))
					require.Equal(t, canMutate, strings.Contains(html, `/odm/tasks/12/cancel`))
					require.Equal(t, canMutate, strings.Contains(html, `name="_csrf"`))
					if tab == "info" {
						for _, heading := range []string{"任务说明", "工作目标", "完成标准", "结果说明"} {
							require.Contains(t, html, heading)
						}
					}
					if tab == "workspaces" {
						if populated {
							require.Contains(t, html, `/odm/products/2/workspaces/1`)
							require.Contains(t, html, `pending_approval`)
							require.Contains(t, html, `尚未提交`)
							require.Contains(t, html, `/odm/products/2/changes/`+strings.Repeat("a", 40)+`?version_id=3`)
						} else {
							require.Contains(t, html, "暂无可查看的关联工程变更")
						}
					}
				})
			}
		}
	}
}
