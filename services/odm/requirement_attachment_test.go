// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/storage"
	"github.com/stretchr/testify/require"
)

type requirementTestStorage struct {
	storage.ObjectStorage
	objects map[string][]byte
	writes  int
	failAt  int
}

func (s *requirementTestStorage) Save(key string, r io.Reader, _ int64) (int64, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return 0, err
	}
	s.objects[key] = data
	s.writes++
	if s.writes == s.failAt {
		return 0, fmt.Errorf("simulated partial storage failure")
	}
	return int64(len(data)), nil
}
func (s *requirementTestStorage) Delete(key string) error { delete(s.objects, key); return nil }

func requirementTestFiles(t *testing.T, names ...string) []*multipart.FileHeader {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, name := range names {
		part, err := writer.CreateFormFile("attachments", name)
		require.NoError(t, err)
		_, err = part.Write([]byte("requirement attachment content"))
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	request := httptest.NewRequest("POST", "/", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	require.NoError(t, request.ParseMultipartForm(8<<20))
	t.Cleanup(func() { _ = request.MultipartForm.RemoveAll() })
	return request.MultipartForm.File["attachments"]
}

func requirementTestEnv(t *testing.T) (*user_model.User, RequirementInput, *requirementTestStorage) {
	t.Helper()
	require.NoError(t, unittest.PrepareTestDatabase())
	originalSetting, originalStorage := setting.Attachment, storage.Attachments
	t.Cleanup(func() { setting.Attachment = originalSetting; storage.Attachments = originalStorage })
	setting.Attachment.Enabled, setting.Attachment.MaxFiles, setting.Attachment.MaxSize, setting.Attachment.AllowedTypes = true, 3, 1, ".txt,.pdf"
	store := &requirementTestStorage{objects: map[string][]byte{}}
	storage.Attachments = store
	user := &user_model.User{Name: "req006-owner", LowerName: "req006-owner", Email: "req006@example.test", IsActive: true}
	_, err := db.GetEngine(t.Context()).Insert(user)
	require.NoError(t, err)
	customer := &odm_model.Customer{CustomerCode: "REQ006-CUSTOMER", CustomerName: "需求附件客户", Status: "enabled"}
	_, err = db.GetEngine(t.Context()).Insert(customer)
	require.NoError(t, err)
	require.NoError(t, SaveRequirementType(t.Context(), 0, "REQ006类型", "", "enabled", 0))
	return user, RequirementInput{CustomerID: customer.ID, LeadID: insertTestOwnerLead(t, customer.ID, user.ID), Title: "富文本需求", RequirementType: "REQ006类型", OwnerID: user.ID, CreatedBy: user.ID, Description: `<h2>说明</h2><p><b>内容</b></p>`, DescriptionFormat: "html"}, store
}

func TestRequirementAttachmentsRoundTrip(t *testing.T) {
	user, input, store := requirementTestEnv(t)
	ctx := t.Context()
	item, err := SaveRequirementContent(ctx, user, 0, input, requirementTestFiles(t, "one.txt", "two.pdf"), nil)
	require.NoError(t, err)
	saved, err := odm_model.GetProjectRequirementByID(ctx, item.ID)
	require.NoError(t, err)
	require.Equal(t, "html", saved.DescriptionFormat)
	require.Contains(t, saved.Description, "<h2>说明</h2>")
	attachments, err := RequirementAttachmentsForDisplay(ctx, item.ID)
	require.NoError(t, err)
	require.Len(t, attachments, 2)
	require.Len(t, store.objects, 2)
	for _, attachment := range attachments {
		_, directErr := repo_model.GetAttachmentByUUID(ctx, attachment.UUID)
		require.True(t, repo_model.IsErrAttachmentNotExist(directErr), "native UUID endpoint cannot bypass requirement access")
		require.Equal(t, user.ID, attachment.UploaderID)
		require.Equal(t, user.Name, attachment.UploaderName)
		require.NotZero(t, attachment.CreatedAt)
		require.Equal(t, []byte("requirement attachment content"), store.objects[attachment.RelativePath()])
		readable, err := GetReadableRequirementAttachment(ctx, user, item.ID, attachment.ID)
		require.NoError(t, err)
		require.Equal(t, attachment.UUID, readable.UUID)
	}
	input.Title = "编辑并增加资料"
	_, err = SaveRequirementContent(ctx, user, item.ID, input, requirementTestFiles(t, "three.txt"), []int64{attachments[0].ID})
	require.NoError(t, err)
	require.NotContains(t, store.objects, attachments[0].RelativePath())
	remaining, err := odm_model.ListRequirementAttachments(ctx, item.ID)
	require.NoError(t, err)
	require.Len(t, remaining, 2)
	require.Equal(t, "two.pdf", remaining[0].Name)
	require.Equal(t, "three.txt", remaining[1].Name)
	setting.Attachment.Enabled = false
	_, err = GetReadableRequirementAttachment(ctx, user, item.ID, remaining[0].ID)
	require.NoError(t, err, "disabling uploads must not hide stored attachments")
	_, err = SaveRequirementContent(ctx, user, item.ID, input, nil, []int64{remaining[0].ID})
	require.NoError(t, err, "saved attachments can still be removed")
}

func TestRequirementAttachmentPermissions(t *testing.T) {
	user, input, store := requirementTestEnv(t)
	ctx := t.Context()
	item, err := SaveRequirementContent(ctx, user, 0, input, requirementTestFiles(t, "private.txt"), nil)
	require.NoError(t, err)
	attachments, err := odm_model.ListRequirementAttachments(ctx, item.ID)
	require.NoError(t, err)
	stranger := &user_model.User{ID: user.ID + 100000, IsAdmin: true}
	_, err = GetReadableRequirementAttachment(ctx, stranger, item.ID, attachments[0].ID)
	require.Error(t, err, "admin status does not bypass requirement access")
	_, err = GetReadableRequirementAttachment(ctx, nil, item.ID, attachments[0].ID)
	require.Error(t, err)
	_, err = SaveRequirementContent(ctx, stranger, item.ID, input, requirementTestFiles(t, "forged.txt"), []int64{attachments[0].ID})
	require.Error(t, err)
	other, err := SaveRequirementContent(ctx, user, 0, input, nil, nil)
	require.NoError(t, err)
	_, err = GetReadableRequirementAttachment(ctx, user, other.ID, attachments[0].ID)
	require.Error(t, err, "attachment ID from another requirement must fail")
	_, err = SaveRequirementContent(ctx, user, other.ID, input, nil, []int64{attachments[0].ID})
	require.Error(t, err, "cannot remove another requirement's file")
	require.Len(t, store.objects, 1)
	// Project requirements follow current project team membership, even for the
	// original uploader or administrator after that membership has been revoked.
	item.ProjectID = 999006
	_, err = db.GetEngine(ctx).ID(item.ID).Cols("project_id").Update(item)
	require.NoError(t, err)
	team := &odm_model.ProjectTeam{ProjectID: item.ProjectID, TeamLeaderID: user.ID}
	_, err = db.GetEngine(ctx).Insert(team)
	require.NoError(t, err)
	member := &odm_model.ProjectTeamMember{ProjectTeamID: team.ID, UserID: user.ID, TeamRole: "leader"}
	_, err = db.GetEngine(ctx).Insert(member)
	require.NoError(t, err)
	_, err = GetReadableRequirementAttachment(ctx, user, item.ID, attachments[0].ID)
	require.NoError(t, err)
	_, err = db.GetEngine(ctx).ID(member.ID).Delete(new(odm_model.ProjectTeamMember))
	require.NoError(t, err)
	_, err = GetReadableRequirementAttachment(ctx, user, item.ID, attachments[0].ID)
	require.Error(t, err)
}

func TestRequirementAttachmentRollback(t *testing.T) {
	user, input, store := requirementTestEnv(t)
	ctx := t.Context()
	item, err := SaveRequirementContent(ctx, user, 0, input, requirementTestFiles(t, "original.txt"), nil)
	require.NoError(t, err)
	attachments, err := odm_model.ListRequirementAttachments(ctx, item.ID)
	require.NoError(t, err)
	input.Title = "must roll back"
	for _, failure := range []string{"type", "storage"} {
		t.Run(failure, func(t *testing.T) {
			names := []string{"new.txt", "rejected.exe"}
			if failure == "storage" {
				names = []string{"new.txt", "partial.txt"}
				store.failAt = store.writes + 2
			}
			_, err = SaveRequirementContent(ctx, user, item.ID, input, requirementTestFiles(t, names...), []int64{attachments[0].ID})
			require.Error(t, err)
			saved, err := odm_model.GetProjectRequirementByID(ctx, item.ID)
			require.NoError(t, err)
			require.Equal(t, "富文本需求", saved.Title)
			rows, err := odm_model.ListRequirementAttachments(ctx, item.ID)
			require.NoError(t, err)
			require.Len(t, rows, 1)
			require.Len(t, store.objects, 1, "both complete and partial new objects are removed")
			require.Contains(t, store.objects, attachments[0].RelativePath())
		})
	}
	before, err := db.GetEngine(ctx).Count(new(odm_model.ProjectRequirement))
	require.NoError(t, err)
	_, err = SaveRequirementContent(ctx, user, 0, input, requirementTestFiles(t, "new.txt", "blocked.exe"), nil)
	require.Error(t, err)
	after, err := db.GetEngine(ctx).Count(new(odm_model.ProjectRequirement))
	require.NoError(t, err)
	require.Equal(t, before, after, "failed uploads must not create an empty requirement")
}

func TestRequirementAttachmentLimits(t *testing.T) {
	user, input, store := requirementTestEnv(t)
	ctx := t.Context()
	files := requirementTestFiles(t, "one.txt", "two.txt", "three.txt", "four.txt")
	_, err := SaveRequirementContent(ctx, user, 0, input, files, nil)
	require.Error(t, err)
	files = requirementTestFiles(t, "oversize.txt")
	files[0].Size = (1 << 20) + 1
	_, err = SaveRequirementContent(ctx, user, 0, input, files, nil)
	require.Error(t, err)
	setting.Attachment.Enabled = false
	_, err = SaveRequirementContent(ctx, user, 0, input, requirementTestFiles(t, "disabled.txt"), nil)
	require.Error(t, err)
	require.Empty(t, store.objects)
	setting.Attachment.Enabled = true
	item, err := SaveRequirementContent(ctx, user, 0, input, requirementTestFiles(t, "one.txt", "two.txt", "three.txt"), nil)
	require.NoError(t, err)
	_, err = SaveRequirementContent(ctx, user, item.ID, input, requirementTestFiles(t, "four.txt"), nil)
	require.Error(t, err, "editing enforces the retained plus new total")
	require.Len(t, store.objects, 3)
}

func TestRequirementContentDatabaseAssertions(t *testing.T) {
	user, input, _ := requirementTestEnv(t)
	ctx := t.Context()
	item, err := SaveRequirementContent(ctx, user, 0, input, requirementTestFiles(t, "checks.txt"), nil)
	require.NoError(t, err)
	sql, err := os.ReadFile(filepath.Join(setting.GetGiteaTestSourceRoot(), "docs", "cola_plm_doc", "演示闭环跟进与测试包", "sql", "09_requirement_content_checks.sql"))
	require.NoError(t, err)
	// The fixture query hook expects SELECT as the first token.
	query := string(sql)
	query = query[strings.Index(query, "SELECT "):]
	rows, err := db.GetEngine(ctx).Query(query)
	require.NoError(t, err)
	require.Len(t, rows, 4)
	for _, row := range rows {
		require.Equal(t, "PASS_DB", string(row["result"]), string(row["check_id"]))
	}
	_, err = db.GetEngine(ctx).ID(item.ID).Cols("description_format").Update(&odm_model.ProjectRequirement{DescriptionFormat: "bad"})
	require.NoError(t, err)
	_, err = db.GetEngine(ctx).Insert(&odm_model.RequirementAttachment{RequirementID: 99999999, UUID: "bad-uuid", Name: "invalid.txt", Size: -1, UploaderID: 0})
	require.NoError(t, err)
	rows, err = db.GetEngine(ctx).Query(query)
	require.NoError(t, err)
	for _, row := range rows {
		require.Equal(t, "FAIL", string(row["result"]), string(row["check_id"]))
	}
}
