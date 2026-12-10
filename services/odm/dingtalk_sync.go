// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/graceful"
	"gitea.dev/modules/log"

	"xorm.io/builder"
)

func nowUnix() int64 { return time.Now().Unix() }

const (
	// dingTalkSyncInterval is the normal calibration period. A scheduled or startup run
	// only downloads the directory again when the last successful batch is older than this.
	dingTalkSyncInterval = 24 * time.Hour
	// dingTalkFailureCooldown keeps a crash-restart loop from retrying a failing full sync
	// on every start. Manual and configuration runs ignore it.
	dingTalkFailureCooldown = time.Hour
)

type dingTalkBatch struct {
	Config *dingTalkConfig
	Lease  string
	Log    *odm_model.OrganizationSyncLog
}

func acquireDingTalkBatch(ctx context.Context, trigger string, actorID int64) (*dingTalkBatch, error) {
	var batch *dingTalkBatch
	err := withOrganizationWrite(ctx, func(ctx context.Context) error {
		row, err := dingTalkSettings(ctx)
		if err != nil {
			return err
		}
		if !row.Enabled {
			return invalidOrg("钉钉集成未启用")
		}
		if row.LeaseUntil > nowUnix() {
			return dingTalkBusy()
		}
		config, err := loadDingTalkConfig(ctx)
		if err != nil {
			return err
		}
		key := make([]byte, 24)
		if _, err := rand.Read(key); err != nil {
			return err
		}
		now := time.Now()
		// A crashed process leaves a bounded lease. Its unfinished log is closed on the next attempt.
		_, err = db.GetEngine(ctx).Where("status = ?", "running").Cols("status", "finished_at", "message").
			Update(&odm_model.OrganizationSyncLog{Status: "failed", FinishedAt: &now, Message: "上次同步中断或超时，未完成的批次未应用"})
		if err != nil {
			return err
		}
		row.Lease, row.LeaseUntil = hex.EncodeToString(key), now.Add(30*time.Minute).Unix()
		if _, err := db.GetEngine(ctx).ID(1).Cols("lease", "lease_until").Update(row); err != nil {
			return err
		}
		entry := &odm_model.OrganizationSyncLog{Trigger: trigger, ActorID: actorID, Status: "running", StartedAt: now}
		if err := db.Insert(ctx, entry); err != nil {
			return err
		}
		batch = &dingTalkBatch{Config: config, Lease: row.Lease, Log: entry}
		return nil
	})
	return batch, err
}

// Start returns after recording the batch. HTTP disconnects do not abandon a running directory synchronization.
func StartDingTalkSync(ctx context.Context, trigger string, actorID int64) (int64, error) {
	batch, err := acquireDingTalkBatch(ctx, trigger, actorID)
	if err != nil {
		return 0, err
	}
	go graceful.GetManager().RunWithShutdownContext(func(ctx context.Context) {
		if err := runDingTalkBatch(ctx, batch); err != nil {
			log.Error("DingTalk organization sync batch %d failed: %v", batch.Log.ID, err)
		}
	})
	return batch.Log.ID, nil
}

// RunDingTalkSchedule is used both at startup and by the daily tick. The history table
// decides whether another full sync is needed, so restarting the process does not
// download the whole directory again.
func RunDingTalkSchedule(ctx context.Context) error {
	settings, err := dingTalkSettings(ctx)
	if err != nil || !settings.Enabled {
		return err
	}
	if settings.LeaseUntil > nowUnix() {
		return nil
	}
	due, reason, err := dingTalkSyncDue(ctx, time.Now())
	if err != nil {
		return err
	}
	if !due {
		log.Info("DingTalk organization sync skipped: %s", reason)
		return nil
	}
	batch, err := acquireDingTalkBatch(ctx, "scheduled", 0)
	if err != nil {
		return err
	}
	return runDingTalkBatch(ctx, batch)
}

// dingTalkSyncTime is the moment a batch counts as finished; an unfinished batch falls
// back to its start so a stale running entry cannot postpone every later calibration.
func dingTalkSyncTime(row *odm_model.OrganizationSyncLog) time.Time {
	if row.FinishedAt != nil && !row.FinishedAt.IsZero() {
		return *row.FinishedAt
	}
	return row.StartedAt
}

func dingTalkLastLog(ctx context.Context, status string) (*odm_model.OrganizationSyncLog, error) {
	rows := make([]*odm_model.OrganizationSyncLog, 0, 1)
	query := db.GetEngine(ctx).Desc("id").Limit(1)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	if err := query.Find(&rows); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return rows[0], nil
}

// dingTalkSyncDue reports whether the scheduled calibration still needs a full sync.
func dingTalkSyncDue(ctx context.Context, now time.Time) (bool, string, error) {
	success, err := dingTalkLastLog(ctx, "success")
	if err != nil {
		return false, "", err
	}
	if success != nil {
		next := dingTalkSyncTime(success).Add(dingTalkSyncInterval)
		if now.Before(next) {
			return false, fmt.Sprintf("最近一次成功同步为批次 #%d（%s），未到 24 小时校准周期", success.ID, dingTalkSyncTime(success).Format("2006-01-02 15:04")), nil
		}
	}
	latest, err := dingTalkLastLog(ctx, "")
	if err != nil {
		return false, "", err
	}
	if latest != nil {
		if latest.Status == "running" {
			return false, fmt.Sprintf("批次 #%d 正在执行", latest.ID), nil
		}
		if latest.Status == "failed" && now.Sub(dingTalkSyncTime(latest)) < dingTalkFailureCooldown {
			return false, fmt.Sprintf("批次 #%d 刚刚失败，等待冷却后重试", latest.ID), nil
		}
	}
	return true, "", nil
}

func runDingTalkBatch(parent context.Context, batch *dingTalkBatch) (runErr error) {
	ctx, cancel := context.WithTimeout(parent, 20*time.Minute)
	defer cancel()
	// Finish failure logs even when the request, scheduler or process shutdown context was canceled.
	defer func() {
		if recovered := recover(); recovered != nil {
			runErr = errors.New("组织同步发生内部异常")
		}
		if runErr == nil {
			return
		}
		finishCtx, finishCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer finishCancel()
		err := withOrganizationWrite(finishCtx, func(ctx context.Context) error {
			now := time.Now()
			_, err := db.GetEngine(ctx).Where("id = ? AND status = ?", batch.Log.ID, "running").
				Cols("status", "finished_at", "message").Update(&odm_model.OrganizationSyncLog{
				Status: "failed", FinishedAt: &now, Message: dingTalkFailure(runErr),
			})
			if err != nil {
				return err
			}
			_, err = db.GetEngine(ctx).Table(new(odm_model.DingTalkSettings)).Where("id = ? AND lease = ?", 1, batch.Lease).
				Update(map[string]any{"lease": "", "lease_until": int64(0)})
			return err
		})
		if err != nil {
			log.Error("DingTalk sync batch %d failure log could not be saved: %v", batch.Log.ID, err)
		}
	}()
	snapshot, err := (&dingTalkClient{settings: batch.Config}).snapshot(ctx)
	if err != nil {
		return &dingTalkFetchError{cause: err}
	}
	if err := withOrganizationWrite(ctx, func(ctx context.Context) error {
		settings, err := dingTalkSettings(ctx)
		if err != nil {
			return err
		}
		if !settings.Enabled || settings.Revision != batch.Config.Revision || settings.Lease != batch.Lease || settings.LeaseUntil <= nowUnix() {
			return errors.New("钉钉配置或同步租约已改变，拒绝应用过期批次")
		}
		if err := applyDingTalkSnapshot(ctx, batch, snapshot); err != nil {
			return err
		}
		now := time.Now()
		message := "全量同步完成"
		if snapshot.RosterNote != "" {
			message += "；" + snapshot.RosterNote + "，多部门人员的主部门已列入待处理"
		}
		batch.Log.Status, batch.Log.FinishedAt, batch.Log.Message = "success", &now, message
		if _, err := db.GetEngine(ctx).ID(batch.Log.ID).AllCols().Update(batch.Log); err != nil {
			return err
		}
		_, err = db.GetEngine(ctx).Table(new(odm_model.DingTalkSettings)).Where("id = ? AND lease = ?", 1, batch.Lease).
			Update(map[string]any{"lease": "", "lease_until": int64(0)})
		return err
	}); err != nil {
		return err
	}
	var doer *user_model.User
	if batch.Log != nil && batch.Log.ActorID > 0 {
		user, userErr := user_model.GetUserByID(ctx, batch.Log.ActorID)
		if userErr != nil {
			log.Warn("DingTalk auto provision actor %d could not be loaded: %v", batch.Log.ActorID, userErr)
		} else {
			doer = user
		}
	}
	created, failed, autoErr := AutoProvisionDingTalkNewMembers(ctx, doer)
	if created > 0 || failed > 0 {
		log.Info("DingTalk auto provision after sync batch %d: created %d, failed %d", batch.Log.ID, created, failed)
	}
	if autoErr != nil {
		log.Error("DingTalk auto provision after sync batch %d failed: %v", batch.Log.ID, autoErr)
	}
	return nil
}

func applyDingTalkSnapshot(ctx context.Context, batch *dingTalkBatch, snapshot *dingTalkSnapshot) error {
	now := time.Now()
	departments := map[int64]*odm_model.Department{}
	batch.Log.Departments, batch.Log.People = len(snapshot.Departments), len(snapshot.People)
	// Snapshot order is parent-first. The enterprise root is a real department in the existing tree.
	for _, remote := range snapshot.Departments {
		externalID := strconv.FormatInt(remote.ID, 10)
		row, exists, err := db.Get[odm_model.Department](ctx, builder.Eq{"source_type": "dingtalk", "external_department_id": externalID})
		if err != nil {
			return err
		}
		if !exists {
			code, err := dingTalkDepartmentCode(ctx, externalID)
			if err != nil {
				return err
			}
			row = &odm_model.Department{Code: code, SourceType: "dingtalk", ExternalDepartmentID: &externalID}
		}
		leaderBytes, err := json.Marshal(remote.LeaderIDs)
		if err != nil {
			return err
		}
		leaderIDs := string(leaderBytes)
		parentID := int64(0)
		if remote.ParentID != 0 {
			parent := departments[remote.ParentID]
			if parent == nil {
				return errors.New("同步快照缺少上级部门")
			}
			parentID = parent.ID
		}
		changed := row.ExternalLeaderIDs != leaderIDs || row.Name != remote.Name || row.ParentID != parentID || row.Status != orgActive || row.Archived || row.SortOrder != int(remote.Order)
		row.Name, row.ParentID, row.SortOrder, row.ExternalLeaderIDs = remote.Name, parentID, int(remote.Order), leaderIDs
		row.Status, row.Archived, row.SyncStatus, row.SyncBatchID, row.LastSyncedAt = orgActive, false, "synced", batch.Log.ID, &now
		if !exists {
			if err := db.Insert(ctx, row); err != nil {
				return err
			}
			batch.Log.Added++
		} else {
			if _, err := db.GetEngine(ctx).ID(row.ID).Cols("name", "parent_id", "sort_order", "external_leader_ids", "status", "archived", "sync_status", "sync_batch_id", "last_synced_at").Update(row); err != nil {
				return err
			}
			if changed {
				batch.Log.Updated++
			}
		}
		departments[remote.ID] = row
	}
	for _, remote := range snapshot.People {
		row, exists, err := db.Get[odm_model.OrganizationEmployee](ctx, builder.Eq{"source_type": "dingtalk", "external_user_id": remote.ID})
		if err != nil {
			return err
		}
		if !exists {
			row = &odm_model.OrganizationEmployee{SourceType: "dingtalk", ExternalUserID: remote.ID}
		}
		email := remote.OrgEmail
		if email == "" {
			email = remote.Email
		}
		// Only the DingTalk main department is kept (T33 D2); non-main memberships are not imported.
		candidates := make([]int64, 0, len(remote.DepartmentIDs))
		for _, externalID := range remote.DepartmentIDs {
			candidates = append(candidates, departments[externalID].ID)
		}
		candidateKey := orgCandidateKey(candidates)
		mainDepartment := int64(0)
		if local := departments[remote.MainDepartmentID]; remote.MainDepartmentID != 0 && local != nil {
			mainDepartment = local.ID
		} else if exists {
			if mainDepartment, err = confirmedMainDepartment(ctx, row.ID, candidateKey); err != nil {
				return err
			}
		}
		changed := row.Name != remote.Name || row.UnionID != remote.UnionID || row.Mobile != remote.Mobile || row.Email != email ||
			row.SupervisorExternalID != remote.ManagerUserID || row.JobNumber != remote.JobNumber || row.Title != remote.Title || row.DepartmentID != mainDepartment || row.EmploymentStatus != orgActive
		row.Name, row.UnionID, row.Mobile, row.Email, row.JobNumber, row.Title = remote.Name, remote.UnionID, remote.Mobile, email, remote.JobNumber, remote.Title
		row.SupervisorExternalID = remote.ManagerUserID
		row.DepartmentID, row.EmploymentStatus, row.SyncStatus, row.SyncBatchID, row.LastSyncedAt = mainDepartment, orgActive, "synced", batch.Log.ID, &now
		if !exists {
			if err := db.Insert(ctx, row); err != nil {
				return err
			}
			batch.Log.Added++
		} else {
			if _, err := db.GetEngine(ctx).ID(row.ID).Cols("name", "union_id", "mobile", "email", "job_number", "title", "supervisor_external_id",
				"department_id", "employment_status", "sync_status", "sync_batch_id", "last_synced_at").Update(row); err != nil {
				return err
			}
			if changed {
				batch.Log.Updated++
			}
		}
		if remote.MainDepartmentID != 0 && mainDepartment != 0 {
			if err := closeOrgPending(ctx, row.ID, odm_model.OrgPendingMainDepartment); err != nil {
				return err
			}
		} else if mainDepartment == 0 {
			reason := "钉钉未返回主部门"
			if snapshot.RosterNote != "" {
				reason = "花名册主部门读取失败"
			}
			if err := recordOrgPending(ctx, &odm_model.OrgPendingChange{
				EmployeeID: row.ID, UserID: employeeUserID(row), Kind: odm_model.OrgPendingMainDepartment,
				CandidateDepartmentIDs: orgCandidateJSON(candidates), ChangeKey: candidateKey, Reason: reason, SyncBatchID: batch.Log.ID,
			}); err != nil {
				return err
			}
		}
	}
	// Deactivation is only reached after every remote department, page and user detail was read.
	var missing []*odm_model.OrganizationEmployee
	if err := db.GetEngine(ctx).Where("source_type = ? AND sync_batch_id <> ? AND employment_status <> ?", "dingtalk", batch.Log.ID, orgResigned).Find(&missing); err != nil {
		return err
	}
	for _, row := range missing {
		row.EmploymentStatus, row.SyncStatus, row.LastSyncedAt = orgResigned, "absent", &now
		if _, err := db.GetEngine(ctx).ID(row.ID).Cols("employment_status", "sync_status", "last_synced_at").Update(row); err != nil {
			return err
		}
		batch.Log.Disabled++
		// Keep the employee and their last known memberships and business history.
	}
	var missingDepartments []*odm_model.Department
	if err := db.GetEngine(ctx).Where("source_type = ? AND sync_batch_id <> ? AND status <> ?", "dingtalk", batch.Log.ID, orgDisabled).Find(&missingDepartments); err != nil {
		return err
	}
	for _, row := range missingDepartments {
		row.Status, row.SyncStatus, row.LastSyncedAt = orgDisabled, "absent", &now
		if _, err := db.GetEngine(ctx).ID(row.ID).Cols("status", "sync_status", "last_synced_at").Update(row); err != nil {
			return err
		}
		batch.Log.Disabled++
	}
	if err := projectDingTalkIdentities(ctx); err != nil {
		return err
	}
	return projectDingTalkLeaders(ctx)
}

func projectDingTalkIdentities(ctx context.Context) error {
	var employees []*odm_model.OrganizationEmployee
	if err := db.GetEngine(ctx).Where("source_type = ? AND plm_user_id IS NOT NULL", "dingtalk").Find(&employees); err != nil {
		return err
	}
	for _, employee := range employees {
		if err := projectDingTalkIdentity(ctx, employee); err != nil {
			return err
		}
	}
	return nil
}

func projectDingTalkIdentity(ctx context.Context, employee *odm_model.OrganizationEmployee) error {
	if employee.PLMUserID == nil {
		return nil
	}
	user, exists, err := db.GetByID[user_model.User](ctx, *employee.PLMUserID)
	if err != nil {
		return err
	}
	if !exists || user.Type != user_model.UserTypeIndividual {
		return nil
	}
	row, err := getUserOrg(ctx, *employee.PLMUserID)
	if err != nil {
		return err
	}
	if row.DingTalkUserID != nil && *row.DingTalkUserID != employee.ExternalUserID {
		return invalidOrg("该 PLM 用户已关联其他钉钉身份")
	}
	// Values maintained in PLM (override flags) are kept; DingTalk never receives writes.
	if !row.SupervisorOverride {
		supervisor := int64(0)
		if employee.SupervisorExternalID != "" && employee.SupervisorExternalID != employee.ExternalUserID {
			manager, found, err := db.Get[odm_model.OrganizationEmployee](ctx, builder.Eq{"source_type": "dingtalk", "external_user_id": employee.SupervisorExternalID})
			if err != nil {
				return err
			}
			if found && manager.PLMUserID != nil && manager.EmploymentStatus == orgActive {
				supervisor = *manager.PLMUserID
			}
		}
		row.SupervisorUserID = supervisor
	}
	// T33 D8: an account that already has a department or an employment
	// status keeps it; a DingTalk change becomes a pending record and takes
	// effect through the administrator's handover (ORG-06). Only an account
	// without a department, or a newly created organization row, takes the
	// DingTalk value directly. Locally maintained values (override) are kept.
	userID := *employee.PLMUserID
	switch {
	case row.DepartmentOverride || employee.DepartmentID == 0 || row.DepartmentID == employee.DepartmentID:
		if err := closeOrgPending(ctx, employee.ID, odm_model.OrgPendingDepartmentChange); err != nil {
			return err
		}
	case row.DepartmentID == 0:
		row.DepartmentID = employee.DepartmentID
		if err := closeOrgPending(ctx, employee.ID, odm_model.OrgPendingDepartmentChange); err != nil {
			return err
		}
	default:
		if err := recordOrgPending(ctx, &odm_model.OrgPendingChange{
			EmployeeID: employee.ID, UserID: userID, Kind: odm_model.OrgPendingDepartmentChange,
			FromDepartmentID: row.DepartmentID, ToDepartmentID: employee.DepartmentID,
			ChangeKey: fmt.Sprintf("%d>%d", row.DepartmentID, employee.DepartmentID), Reason: "钉钉主部门变更", SyncBatchID: employee.SyncBatchID,
		}); err != nil {
			return err
		}
	}
	switch {
	case row.EmploymentOverride || row.EmploymentStatus == employee.EmploymentStatus || employee.EmploymentStatus == "":
		if err := closeOrgPending(ctx, employee.ID, odm_model.OrgPendingEmploymentChange); err != nil {
			return err
		}
	case row.ID == 0 || row.EmploymentStatus == "":
		row.EmploymentStatus = employee.EmploymentStatus
	default:
		reason := "钉钉人员状态变更"
		if employee.EmploymentStatus == orgResigned {
			reason = "钉钉检测到离职"
		}
		if err := recordOrgPending(ctx, &odm_model.OrgPendingChange{
			EmployeeID: employee.ID, UserID: userID, Kind: odm_model.OrgPendingEmploymentChange,
			FromStatus: row.EmploymentStatus, ToStatus: employee.EmploymentStatus, FromDepartmentID: row.DepartmentID,
			ChangeKey: row.EmploymentStatus + ">" + employee.EmploymentStatus, Reason: reason, SyncBatchID: employee.SyncBatchID,
		}); err != nil {
			return err
		}
	}
	// Job number, title and mobile are local fields, only filled once while empty.
	if row.JobNumber == "" {
		row.JobNumber = employee.JobNumber
	}
	if row.Title == "" {
		row.Title = employee.Title
	}
	if row.Mobile == "" {
		row.Mobile = employee.Mobile
	}
	row.SourceType = "dingtalk"
	row.DingTalkUserID, row.DingTalkUnionID, row.LastSyncedAt = &employee.ExternalUserID, nil, employee.LastSyncedAt
	if employee.UnionID != "" {
		row.DingTalkUnionID = &employee.UnionID
	}
	if row.ID == 0 {
		return db.Insert(ctx, row)
	}
	_, err = db.GetEngine(ctx).ID(row.ID).Cols("department_id", "supervisor_user_id", "employment_status", "job_number", "title", "mobile",
		"source_type", "dingtalk_user_id", "dingtalk_union_id", "last_synced_at").Update(row)
	return err
}

func detachDingTalkIdentity(ctx context.Context, userID int64) error {
	_, err := db.GetEngine(ctx).Table(new(odm_model.UserOrg)).Where("user_id = ? AND source_type = ?", userID, "dingtalk").Update(map[string]any{
		"source_type": "local", "dingtalk_user_id": nil, "dingtalk_union_id": nil,
		"department_id": int64(0), "department_override": false, "supervisor_user_id": int64(0), "supervisor_override": false,
		"employment_status": orgActive, "employment_override": false, "last_synced_at": nil,
	})
	if err != nil {
		return err
	}
	// Pending account changes belong to the old binding.
	_, err = db.GetEngine(ctx).Table(new(odm_model.OrgPendingChange)).
		Where("user_id = ? AND status = ?", userID, odm_model.OrgPendingOpen).
		And(builder.In("kind", odm_model.OrgPendingDepartmentChange, odm_model.OrgPendingEmploymentChange)).
		Update(map[string]any{"status": odm_model.OrgPendingObsolete})
	return err
}

// projectDingTalkLeaders keeps odm_department.leader_user_id in line with
// DingTalk without silently replacing a leader who is still employed in PLM
// (T33 D8 / Tom 2026-12-10): a department without a leader, or whose leader
// has left PLM (handover done, account disabled), takes the DingTalk leader;
// otherwise the current leader stays. A DingTalk resignation keeps the leader
// until the resignation handover moves the role (offboarding item
// department_leader); a DingTalk leader change with the old leader still
// employed is listed on the 「待处理」 view for confirmation.
func projectDingTalkLeaders(ctx context.Context) error {
	var departments []*odm_model.Department
	if err := db.GetEngine(ctx).Where("source_type = ?", "dingtalk").Find(&departments); err != nil {
		return err
	}
	for _, department := range departments {
		candidate, err := dingTalkLeaderCandidate(ctx, department)
		if err != nil {
			return err
		}
		if candidate == department.LeaderUserID {
			continue
		}
		if department.LeaderUserID > 0 {
			employed, err := orgLeaderEmployed(ctx, department.LeaderUserID)
			if err != nil {
				return err
			}
			if employed {
				continue
			}
		}
		if _, err := db.GetEngine(ctx).Table(new(odm_model.Department)).ID(department.ID).Update(map[string]any{"leader_user_id": candidate}); err != nil {
			return err
		}
	}
	return nil
}

// dingTalkLeaderCandidate is the first bound, DingTalk-active leader of an
// active department, or 0.
func dingTalkLeaderCandidate(ctx context.Context, department *odm_model.Department) (int64, error) {
	if department.Status != orgActive || department.ExternalLeaderIDs == "" {
		return 0, nil
	}
	var leaders []string
	if err := json.Unmarshal([]byte(department.ExternalLeaderIDs), &leaders); err != nil {
		return 0, err
	}
	for _, externalID := range leaders {
		person, found, err := db.Get[odm_model.OrganizationEmployee](ctx, builder.Eq{"source_type": "dingtalk", "external_user_id": externalID})
		if err != nil {
			return 0, err
		}
		if found && person.PLMUserID != nil && person.EmploymentStatus == orgActive {
			return *person.PLMUserID, nil
		}
	}
	return 0, nil
}

// orgLeaderEmployed reports whether a leader is still employed in PLM: an
// active individual account whose organization status is not resigned. The
// DingTalk status is deliberately not consulted (it only creates a pending
// employment change).
func orgLeaderEmployed(ctx context.Context, userID int64) (bool, error) {
	user, exists, err := db.GetByID[user_model.User](ctx, userID)
	if err != nil || !exists {
		return false, err
	}
	if user.Type != user_model.UserTypeIndividual || !user.IsActive {
		return false, nil
	}
	row, err := getUserOrg(ctx, userID)
	if err != nil {
		return false, err
	}
	return row.EmploymentStatus != orgResigned, nil
}

func dingTalkDepartmentCode(ctx context.Context, externalID string) (string, error) {
	for suffix := 0; suffix < 1000; suffix++ {
		code := "DT-" + externalID
		if suffix > 0 {
			code = fmt.Sprintf("%s-%d", code, suffix)
		}
		exists, err := db.GetEngine(ctx).Where("code = ?", code).Exist(new(odm_model.Department))
		if err != nil {
			return "", err
		}
		if !exists {
			return code, nil
		}
	}
	return "", invalidOrg("无法分配钉钉部门编码，请检查已有本地部门编码")
}
