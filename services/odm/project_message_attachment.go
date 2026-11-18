// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	access_model "gitea.dev/models/perm/access"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/models/unit"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/httplib"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/storage"
	"gitea.dev/modules/structs"
	"gitea.dev/services/context/upload"
	repo_service "gitea.dev/services/repository"

	"github.com/google/uuid"
)

func requirePortalAttachmentStorage() error {
	if !setting.Attachment.Enabled || storage.Attachments == nil {
		return portalInvalid("请启用Gitea附件存储后再传输消息附件")
	}
	return nil
}

func validMessageFilename(name string) bool {
	return name != "" && name != "." && name != ".." && len(name) <= 255 && utf8.ValidString(name) && path.Base(name) == name && !strings.ContainsAny(name, "\\/\r\n\x00")
}
func messageAttachmentKey(id string) string {
	return odm_model.ProjectMessageStoragePrefix + id[:2] + "/" + id
}
func getMessageAttachment(ctx context.Context, id string) (*odm_model.ProjectMessageAttachment, error) {
	a := new(odm_model.ProjectMessageAttachment)
	has, err := db.GetEngine(ctx).Where("attachment_id = ?", id).Get(a)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, portalMissing()
	}
	return a, nil
}

// inspectMessageFile combines Gitea's configured extension check with content checks.
// Office files must contain the matching package part, not simply a renamed ZIP.
func inspectMessageFile(file *os.File, name string, size int64) (string, error) {
	buf := make([]byte, 512)
	n, err := file.ReadAt(buf, 0)
	if err != nil && err != io.EOF {
		return "", err
	}
	buf = buf[:n]
	if err = upload.Verify(buf, name, setting.ODMPortal.AllowedTypes); err != nil {
		return "", portalInvalid("不允许上传该类型的附件")
	}
	mime := http.DetectContentType(buf)
	ext := strings.ToLower(path.Ext(name))
	valid := false
	switch ext {
	case ".pdf":
		valid = bytes.HasPrefix(buf, []byte("%PDF-"))
		mime = "application/pdf"
	case ".png":
		valid = mime == "image/png"
	case ".jpg", ".jpeg":
		valid = mime == "image/jpeg"
	case ".gif":
		valid = mime == "image/gif"
	case ".webp":
		valid = mime == "image/webp"
	case ".txt", ".md", ".csv", ".json":
		if _, err = file.Seek(0, io.SeekStart); err != nil {
			return "", err
		}
		data, err := io.ReadAll(io.LimitReader(file, setting.ODMPortal.MaxFileSize+1))
		if err != nil {
			return "", err
		}
		valid = utf8.Valid(data) && !bytes.ContainsRune(data, 0)
		mime = "text/plain; charset=utf-8"
	case ".zip", ".docx", ".xlsx", ".pptx":
		zr, err := zip.NewReader(file, size)
		if err == nil {
			valid = ext == ".zip"
			for _, entry := range zr.File {
				if (ext == ".docx" && entry.Name == "word/document.xml") || (ext == ".xlsx" && entry.Name == "xl/workbook.xml") || (ext == ".pptx" && entry.Name == "ppt/presentation.xml") {
					valid = true
					break
				}
			}
		}
		mime = "application/zip"
		if ext == ".docx" {
			mime = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
		}
		if ext == ".xlsx" {
			mime = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
		}
		if ext == ".pptx" {
			mime = "application/vnd.openxmlformats-officedocument.presentationml.presentation"
		}
	}
	if !valid {
		return "", portalInvalid("附件扩展名与实际内容不一致或不受支持")
	}
	_, err = file.Seek(0, io.SeekStart)
	return mime, err
}
func spoolMessageFile(reader io.Reader, name string, expected *structs.PortalAttachment) (*os.File, int64, string, string, error) {
	if !validMessageFilename(name) {
		return nil, 0, "", "", portalInvalid("附件名称无效")
	}
	file, err := os.CreateTemp("", "plm-message-file-*")
	if err != nil {
		return nil, 0, "", "", err
	}
	fail := func(err error) (*os.File, int64, string, string, error) {
		_ = file.Close()
		_ = os.Remove(file.Name())
		return nil, 0, "", "", err
	}
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(reader, setting.ODMPortal.MaxFileSize+1))
	if err != nil {
		return fail(err)
	}
	if size > setting.ODMPortal.MaxFileSize {
		return fail(portalError(413, "attachment_limit", "单个附件超限"))
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	if expected != nil && (size != expected.Size || digest != expected.SHA256) {
		return fail(portalInvalid("附件大小或SHA-256不一致"))
	}
	mime, err := inspectMessageFile(file, name, size)
	if err != nil {
		return fail(err)
	}
	return file, size, mime, digest, nil
}
func checkDraftAttachmentCapacity(ctx context.Context, m *odm_model.ProjectMessage, size int64) error {
	atts, err := MessageAttachments(ctx, m.MessageID)
	if err != nil {
		return err
	}
	if len(atts) >= setting.ODMPortal.MaxFiles {
		return portalInvalid("附件数量超限")
	}
	total := size
	for _, a := range atts {
		total += a.ByteSize
	}
	if total > setting.ODMPortal.MaxTotalSize {
		return portalInvalid("附件总大小超限")
	}
	return nil
}
func UploadProjectMessageAttachment(ctx context.Context, doer *user_model.User, messageID, name string, reader io.Reader) error {
	if err := requirePortalAttachmentStorage(); err != nil {
		return err
	}
	m, err := GetProjectMessage(ctx, doer, messageID)
	if err != nil {
		return err
	}
	if m.PublishState != "draft" || m.Direction != "outbound" {
		return portalConflict()
	}
	file, size, mime, digest, err := spoolMessageFile(reader, name, nil)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close(); _ = os.Remove(file.Name()) }()
	attachmentID := uuid.NewString()
	key := messageAttachmentKey(attachmentID)
	err = db.WithTx(ctx, func(ctx context.Context) error {
		// Every draft mutation serializes through its revision, including publication.
		n, err := db.GetEngine(ctx).Where("id = ? AND publish_state = ? AND revision = ?", m.ID, "draft", m.Revision).Cols("revision").Update(&odm_model.ProjectMessage{Revision: m.Revision + 1})
		if err != nil {
			return err
		}
		if n != 1 {
			return portalConflict()
		}
		if err = checkDraftAttachmentCapacity(ctx, m, size); err != nil {
			return err
		}
		a := &odm_model.ProjectMessageAttachment{AttachmentID: attachmentID, MessageID: messageID, ExternalRequirementID: m.ExternalRequirementID, ProjectID: m.ProjectID, StorageKey: key, Filename: name, MimeType: mime, ByteSize: size, SHA256: digest, SourceSystem: "plm", UploaderID: doer.ID, Selected: true, State: "uploading", ExpiresAt: time.Now().Add(24 * time.Hour).Unix()}
		if err = db.Insert(ctx, a); err != nil {
			return err
		}
		if _, err = storage.Attachments.Save(key, file, size); err != nil {
			return err
		}
		if _, err = db.GetEngine(ctx).ID(a.ID).Cols("state", "expires_at").Update(&odm_model.ProjectMessageAttachment{State: "ready", ExpiresAt: 0}); err != nil {
			return err
		}
		return messageAudit(ctx, m, doer.ID, "attachment.added", attachmentID)
	})
	if err != nil {
		_ = storage.Attachments.Delete(key)
	}
	return err
}
func DeleteProjectMessageAttachment(ctx context.Context, doer *user_model.User, messageID, id string) error {
	var key string
	err := db.WithTx(ctx, func(ctx context.Context) error {
		if err := requirePortalAttachmentStorage(); err != nil {
			return err
		}
		m, err := GetProjectMessage(ctx, doer, messageID)
		if err != nil {
			return err
		}
		if m.PublishState != "draft" {
			return portalConflict()
		}
		a, err := getMessageAttachment(ctx, id)
		if err != nil {
			return err
		}
		if a.MessageID != messageID {
			return portalMissing()
		}
		n, err := db.GetEngine(ctx).Where("id = ? AND revision = ? AND publish_state = ?", m.ID, m.Revision, "draft").Cols("revision").Update(&odm_model.ProjectMessage{Revision: m.Revision + 1})
		if err != nil {
			return err
		}
		if n != 1 {
			return portalConflict()
		}
		if _, err = db.GetEngine(ctx).ID(a.ID).Delete(new(odm_model.ProjectMessageAttachment)); err != nil {
			return err
		}
		key = a.StorageKey
		return messageAudit(ctx, m, doer.ID, "attachment.removed", id)
	})
	if err != nil {
		return err
	}
	if key != "" {
		_ = storage.Attachments.Delete(key)
	}
	return nil
}

// References are copied into an immutable message-owned snapshot after both resource
// permissions have been checked. Deleting the source does not delete the sent file.
func ReferenceProjectMessageAttachment(ctx context.Context, doer *user_model.User, messageID, kind, reference string) error {
	m, err := GetProjectMessage(ctx, doer, messageID)
	if err != nil {
		return err
	}
	switch kind {
	case "project_log":
		a := new(odm_model.ProjectLogAttachment)
		has, err := db.GetEngine(ctx).Where("id = ?", reference).Get(a)
		if err != nil {
			return err
		}
		if !has {
			return portalMissing()
		}
		log, err := odm_model.GetProjectLogByID(ctx, a.LogID)
		if err != nil {
			return err
		}
		if log.ProjectID != m.ProjectID {
			return portalMissing()
		}
		file, err := os.Open(filepath.Join(setting.AppDataPath, "odm-project-logs", filepath.Base(a.StorageName)))
		if err != nil {
			return err
		}
		defer file.Close()
		return UploadProjectMessageAttachment(ctx, doer, messageID, a.FileName, file)
	case "gitea":
		if err := requirePortalAttachmentStorage(); err != nil {
			return err
		}
		a, err := repo_model.GetAttachmentByUUID(ctx, reference)
		if err != nil {
			return err
		}
		kind, repoID, err := repo_service.GetAttachmentLinkedTypeAndRepoID(ctx, a)
		if err != nil {
			return err
		}
		if kind == unit.TypeInvalid {
			if a.UploaderID != doer.ID {
				return portalMissing()
			}
			repoID = a.RepoID
		}
		repo, err := repo_model.GetRepositoryByID(ctx, repoID)
		if err != nil {
			return err
		}
		perm, err := access_model.GetDoerRepoPermission(ctx, repo, doer)
		if err != nil {
			return err
		}
		if kind != unit.TypeInvalid && !perm.CanRead(kind) {
			return portalMissing()
		}
		if a.ReleaseID != 0 {
			release, err := repo_model.GetReleaseByID(ctx, a.ReleaseID)
			if err != nil {
				return err
			}
			if release.IsDraft && !perm.CanWrite(unit.TypeReleases) {
				return portalMissing()
			}
		}
		file, err := storage.Attachments.Open(a.RelativePath())
		if err != nil {
			return err
		}
		defer file.Close()
		return UploadProjectMessageAttachment(ctx, doer, messageID, a.Name, file)
	default:
		return portalInvalid("仅支持项目跟进附件或Gitea附件引用")
	}
}
func ServeProjectMessageAttachment(w http.ResponseWriter, r *http.Request, a *odm_model.ProjectMessageAttachment) error {
	if err := requirePortalAttachmentStorage(); err != nil {
		return err
	}
	if !a.Selected || a.State != "ready" {
		return portalError(409, "attachment_not_ready", "附件尚未就绪")
	}
	file, err := storage.Attachments.Open(a.StorageKey)
	if err != nil {
		return err
	}
	defer file.Close()
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-SHA256", a.SHA256)
	httplib.ServeUserContentByFile(r, w, file, httplib.ServeHeaderOptions{Filename: a.Filename, ContentDisposition: httplib.ContentDispositionAttachment, CacheDuration: -1})
	return nil
}
func GetUserMessageAttachment(ctx context.Context, doer *user_model.User, messageID, id string) (*odm_model.ProjectMessageAttachment, error) {
	if _, err := GetProjectMessage(ctx, doer, messageID); err != nil {
		return nil, err
	}
	a, err := getMessageAttachment(ctx, id)
	if err != nil {
		return nil, err
	}
	if a.MessageID != messageID {
		return nil, portalMissing()
	}
	return a, nil
}
func GetSharedMessageAttachment(ctx context.Context, messageID, id, email string) (*odm_model.ProjectMessageAttachment, error) {
	m, err := GetSharedPortalMessage(ctx, messageID, email)
	if err != nil {
		return nil, err
	}
	// The peer can only retrieve attachments already included in a frozen shared message.
	if m.PublishState != "published" {
		return nil, portalMissing()
	}
	a, err := getMessageAttachment(ctx, id)
	if err != nil {
		return nil, err
	}
	if a.MessageID != m.MessageID || !a.Selected {
		return nil, portalMissing()
	}
	return a, nil
}

// Pre-upload requires an immutable future message UUID plus requirement and verified
// customer asserted by the signed Website service. The subsequent event claims the bytes.
func PreuploadPortalAttachment(ctx context.Context, messageID, requirementID, requirementNo, email, id, name string, reader io.Reader) (*odm_model.ProjectMessageAttachment, error) {
	if err := requirePortalAttachmentStorage(); err != nil {
		return nil, err
	}
	if !PortalUUID(messageID) || !PortalUUID(requirementID) || !PortalUUID(id) || requirementNo == "" || len(requirementNo) > 100 {
		return nil, portalInvalid("附件上传归属无效")
	}
	actor, err := PortalEmail(email)
	if err != nil {
		return nil, err
	}
	file, size, mime, digest, err := spoolMessageFile(reader, name, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close(); _ = os.Remove(file.Name()) }()
	var a *odm_model.ProjectMessageAttachment
	err = db.WithTx(ctx, func(ctx context.Context) error {
		binding, e := getMapping(ctx, requirementID)
		if e != nil {
			if _, ok := e.(*PortalError); !ok {
				return e
			}
			binding = &odm_model.ProjectExternalRequirement{SourceSystem: "website", RequirementID: requirementID, RequirementNo: requirementNo, CustomerEmail: actor, Revision: 1}
			if e = db.Insert(ctx, binding); e != nil {
				return e
			}
		}
		if binding.CustomerEmail != actor || binding.RequirementNo != requirementNo {
			return portalMissing()
		}
		n, e := db.GetEngine(ctx).Where("id = ? AND revision = ?", binding.ID, binding.Revision).Cols("revision").Update(&odm_model.ProjectExternalRequirement{Revision: binding.Revision + 1})
		if e != nil {
			return e
		}
		if n != 1 {
			return portalConflict()
		}
		old, e := getMessageAttachment(ctx, id)
		if e == nil {
			if old.SourceSystem != "website" || old.MessageID != messageID || old.ExternalRequirementID != requirementID || old.ActorEmail != actor || old.Filename != name || old.ByteSize != size || old.SHA256 != digest {
				return portalConflict()
			}
			a = old
			return nil
		}
		if _, ok := e.(*PortalError); !ok {
			return e
		}
		if _, e = getMessage(ctx, messageID); e == nil {
			return portalConflict()
		} else if _, ok := e.(*PortalError); !ok {
			return e
		}
		atts := make([]*odm_model.ProjectMessageAttachment, 0)
		if e = db.GetEngine(ctx).Where("message_id = ?", messageID).Find(&atts); e != nil {
			return e
		}
		total := size
		for _, item := range atts {
			total += item.ByteSize
		}
		if len(atts) >= setting.ODMPortal.MaxFiles || total > setting.ODMPortal.MaxTotalSize {
			return portalInvalid("附件数量或总大小超限")
		}
		a = &odm_model.ProjectMessageAttachment{AttachmentID: id, MessageID: messageID, ExternalRequirementID: requirementID, ProjectID: binding.ProjectID, StorageKey: messageAttachmentKey(id), Filename: name, MimeType: mime, ByteSize: size, SHA256: digest, SourceSystem: "website", ActorEmail: actor, State: "uploading", ExpiresAt: time.Now().Add(24 * time.Hour).Unix()}
		return db.Insert(ctx, a)
	})
	if err != nil {
		return nil, err
	}
	if a.State == "pending" || a.State == "ready" {
		return a, nil
	}
	if _, err = storage.Attachments.Save(a.StorageKey, file, size); err != nil {
		return nil, err
	}
	_, err = db.GetEngine(ctx).Where("id = ? AND state = ?", a.ID, "uploading").Cols("state", "mime_type").Update(&odm_model.ProjectMessageAttachment{State: "pending", MimeType: mime})
	if err != nil {
		return nil, err
	}
	return getMessageAttachment(ctx, id)
}
func hydratePortalAttachment(ctx context.Context, m *odm_model.ProjectMessage, wire structs.PortalAttachment) error {
	if err := requirePortalAttachmentStorage(); err != nil {
		return err
	}
	a, err := getMessageAttachment(ctx, wire.AttachmentID)
	if err == nil {
		if a.SourceSystem != "website" || a.MessageID != m.MessageID || a.ExternalRequirementID != m.ExternalRequirementID || a.ActorEmail != m.SenderEmail || a.SHA256 != wire.SHA256 || a.ByteSize != wire.Size || a.Filename != wire.Filename {
			return portalConflict()
		}
		if a.State == "ready" {
			return nil
		}
	} else {
		if _, ok := err.(*PortalError); !ok {
			return err
		}
		a = &odm_model.ProjectMessageAttachment{AttachmentID: wire.AttachmentID, MessageID: m.MessageID, ProjectID: m.ProjectID, ExternalRequirementID: m.ExternalRequirementID, StorageKey: messageAttachmentKey(wire.AttachmentID), Filename: wire.Filename, ByteSize: wire.Size, SHA256: wire.SHA256, SourceSystem: "website", ActorEmail: m.SenderEmail, State: "uploading"}
		if err = db.Insert(ctx, a); err != nil {
			return err
		}
	}
	if a.State != "pending" {
		endpoint := "/messages/" + url.PathEscape(m.MessageID) + "/attachments/" + url.PathEscape(a.AttachmentID)
		response, err := portalRemoteRequest(ctx, http.MethodGet, endpoint, url.Values{"customer_email": {m.SenderEmail}}, nil, PortalBodyDigest(nil))
		if err != nil {
			return err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return fmt.Errorf("对端附件读取失败（HTTP %d）", response.StatusCode)
		}
		file, size, mime, digest, err := spoolMessageFile(response.Body, wire.Filename, &wire)
		if err != nil {
			return err
		}
		defer func() { _ = file.Close(); _ = os.Remove(file.Name()) }()
		if _, err = storage.Attachments.Save(a.StorageKey, file, size); err != nil {
			return err
		}
		a.MimeType = mime
		a.SHA256 = digest
	}
	a.State = "ready"
	a.Selected = true
	a.ExpiresAt = 0
	a.ProjectID = m.ProjectID
	_, err = db.GetEngine(ctx).ID(a.ID).Cols("state", "selected", "expires_at", "project_id", "mime_type").Update(a)
	return err
}
func cleanupPortalAttachments(ctx context.Context) error {
	rows := make([]*odm_model.ProjectMessageAttachment, 0)
	if err := db.GetEngine(ctx).Where("expires_at > ? AND expires_at < ?", 0, time.Now().Unix()).Limit(100).Find(&rows); err != nil {
		return err
	}
	for _, a := range rows {
		exists, err := db.GetEngine(ctx).Where("message_id = ?", a.MessageID).Exist(new(odm_model.ProjectMessage))
		if err != nil {
			return err
		}
		if exists && a.Selected {
			continue
		}
		// Expired uploads are only removed when no inbox/outbox event reserves them.
		exists, err = db.GetEngine(ctx).Where("message_id = ?", a.MessageID).Exist(new(odm_model.ProjectMessageExchange))
		if err != nil {
			return err
		}
		if exists && a.Selected {
			continue
		}
		if _, err = db.GetEngine(ctx).Where("id = ? AND expires_at = ?", a.ID, a.ExpiresAt).Delete(new(odm_model.ProjectMessageAttachment)); err != nil {
			return err
		}
		_ = storage.Attachments.Delete(a.StorageKey)
	}
	_, err := db.GetEngine(ctx).Where("expires_at < ?", time.Now().Unix()).Delete(new(odm_model.ProjectMessageNonce))
	return err
}

// MessageReferenceOption is presentation metadata, not a grant to the original file.
// ReferenceProjectMessageAttachment always rechecks permission when adding it.
type MessageReferenceOption struct {
	Value string
	Label string
}

func ProjectMessageReferenceOptions(ctx context.Context, doer *user_model.User, m *odm_model.ProjectMessage) ([]MessageReferenceOption, error) {
	if err := requireMessageProject(ctx, doer, m.ProjectID); err != nil {
		return nil, err
	}
	options := make([]MessageReferenceOption, 0)
	logs := make([]*odm_model.ProjectLog, 0)
	if err := db.GetEngine(ctx).Where("project_id = ?", m.ProjectID).Desc("id").Limit(100).Find(&logs); err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(logs))
	for _, entry := range logs {
		ids = append(ids, entry.ID)
	}
	if len(ids) > 0 {
		atts := make([]*odm_model.ProjectLogAttachment, 0)
		if err := db.GetEngine(ctx).In("log_id", ids).Desc("id").Limit(100).Find(&atts); err != nil {
			return nil, err
		}
		for _, a := range atts {
			options = append(options, MessageReferenceOption{Value: fmt.Sprintf("project_log:%d", a.ID), Label: "项目跟进 · " + a.FileName})
		}
	}
	if m.SourceTaskID > 0 {
		links := make([]*odm_model.ProjectTaskIssue, 0)
		if err := db.GetEngine(ctx).Where("task_id = ?", m.SourceTaskID).Find(&links); err != nil {
			return nil, err
		}
		issueIDs := make([]int64, 0, len(links))
		for _, link := range links {
			issueIDs = append(issueIDs, link.IssueID)
		}
		if len(issueIDs) > 0 {
			atts := make([]*repo_model.Attachment, 0)
			if err := db.GetEngine(ctx).In("issue_id", issueIDs).Desc("id").Limit(100).Find(&atts); err != nil {
				return nil, err
			}
			for _, a := range atts {
				kind, repoID, err := repo_service.GetAttachmentLinkedTypeAndRepoID(ctx, a)
				if err != nil {
					return nil, err
				}
				if kind == unit.TypeInvalid {
					continue
				}
				repo, err := repo_model.GetRepositoryByID(ctx, repoID)
				if err != nil {
					return nil, err
				}
				perm, err := access_model.GetDoerRepoPermission(ctx, repo, doer)
				if err != nil {
					return nil, err
				}
				if !perm.CanRead(kind) {
					continue
				}
				options = append(options, MessageReferenceOption{Value: "gitea:" + a.UUID, Label: "工程工单 · " + a.Name})
			}
		}
	}
	return options, nil
}
