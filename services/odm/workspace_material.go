package odm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/storage"
	"github.com/google/uuid"
)

type WorkspaceMaterialDraft struct {
	UUID      string
	Input     MaterialInput
	Files     []*odm_model.MaterialAttachment
	CreatedAt time.Time
}

func WorkspaceMaterialDrafts(w *odm_model.CommitWorkspace) ([]WorkspaceMaterialDraft, error) {
	drafts := make([]WorkspaceMaterialDraft, 0)
	if w.MaterialChangesJSON != "" {
		if err := json.Unmarshal([]byte(w.MaterialChangesJSON), &drafts); err != nil {
			return nil, fmt.Errorf("工作区物料建档数据损坏: %w", err)
		}
	}
	return drafts, nil
}
func saveWorkspaceMaterialDrafts(ctx context.Context, w *odm_model.CommitWorkspace, drafts []WorkspaceMaterialDraft) error {
	data, err := json.Marshal(drafts)
	if err != nil {
		return err
	}
	w.MaterialChangesJSON = string(data)
	_, err = db.GetEngine(ctx).ID(w.ID).Cols("material_changes_json").Update(w)
	return err
}
func StageWorkspaceMaterial(ctx context.Context, doer *user_model.User, productID, versionID int64, expected WorkspaceExpectation, input MaterialInput, images, files []*multipart.FileHeader) error {
	if doer == nil || doer.ID <= 0 {
		return fmt.Errorf("请先登录")
	}
	input.normalize()
	if err := input.Validate(true); err != nil {
		return err
	}
	added, err := storeMaterialUploadGroups(images, files, doer.ID)
	if err != nil {
		return err
	}
	err = withWorkspaceEdit(ctx, doer, productID, versionID, expected, func(tx context.Context, w *odm_model.CommitWorkspace) error {
		if err := input.validateMeasurementDictionaries(tx, nil); err != nil {
			return err
		}
		if err := validateMaterialReferences(tx, input, 0, 0); err != nil {
			return err
		}
		extension, err := resolveMaterialExtension(tx, input, nil)
		if err != nil {
			return err
		}
		FreezeMaterialSchema(&input, extension)
		exists, err := db.GetEngine(tx).Where("material_code = ?", input.MaterialCode).Exist(new(odm_model.Material))
		if err != nil {
			return err
		}
		if exists {
			return fmt.Errorf("物料编码已经存在")
		}
		drafts, err := WorkspaceMaterialDrafts(w)
		if err != nil {
			return err
		}
		for _, d := range drafts {
			if d.Input.MaterialCode == input.MaterialCode {
				return fmt.Errorf("工作区已有相同物料编码")
			}
		}
		draft := WorkspaceMaterialDraft{UUID: uuid.NewString(), Input: input, Files: added, CreatedAt: time.Now()}
		for _, a := range added {
			a.WorkspaceID = w.ID
			a.DraftUUID = draft.UUID
			if _, err := db.GetEngine(tx).Insert(a); err != nil {
				return err
			}
		}
		return saveWorkspaceMaterialDrafts(tx, w, append(drafts, draft))
	})
	if err != nil {
		cleanupMaterialFiles(added)
	}
	return err
}
func CancelWorkspaceMaterial(ctx context.Context, doer *user_model.User, productID, versionID int64, expected WorkspaceExpectation, key string) error {
	var removed []*odm_model.MaterialAttachment
	err := withWorkspaceEdit(ctx, doer, productID, versionID, expected, func(tx context.Context, w *odm_model.CommitWorkspace) error {
		drafts, err := WorkspaceMaterialDrafts(w)
		if err != nil {
			return err
		}
		kept := make([]WorkspaceMaterialDraft, 0, len(drafts))
		found := false
		for _, d := range drafts {
			if d.UUID != key {
				kept = append(kept, d)
				continue
			}
			found = true
			removed = d.Files
		}
		if !found {
			return fmt.Errorf("物料建档操作不存在")
		}
		if _, err = db.GetEngine(tx).Where("workspace_id = ? AND draft_uuid = ? AND material_id = 0", w.ID, key).Delete(new(odm_model.MaterialAttachment)); err != nil {
			return err
		}
		return saveWorkspaceMaterialDrafts(tx, w, kept)
	})
	if err == nil {
		cleanupMaterialFiles(removed)
	}
	return err
}
func validateWorkspaceMaterials(ctx context.Context, w *odm_model.CommitWorkspace) error {
	drafts, err := WorkspaceMaterialDrafts(w)
	if err != nil {
		return err
	}
	for _, d := range drafts {
		if err := d.Input.Validate(true); err != nil {
			return err
		}
		if err := validateMaterialReferences(ctx, d.Input, 0, 0); err != nil {
			return err
		}
		if _, err := resolveMaterialExtension(ctx, d.Input, nil); err != nil {
			return err
		}
		exists, err := db.GetEngine(ctx).Where("material_code = ?", d.Input.MaterialCode).Exist(new(odm_model.Material))
		if err != nil {
			return err
		}
		if exists {
			return fmt.Errorf("待建档物料编码 %s 已存在", d.Input.MaterialCode)
		}
		for _, a := range d.Files {
			f, err := storage.Attachments.Open(a.RelativePath())
			if err != nil {
				return err
			}
			h := sha256.New()
			_, err = io.Copy(h, f)
			f.Close()
			if err != nil {
				return err
			}
			if hex.EncodeToString(h.Sum(nil)) != a.SHA256 {
				return fmt.Errorf("暂存物料附件内容已变化")
			}
		}
	}
	return nil
}

// Called only after the verified original Commit SHA is durably recorded. The
// nullable unique draft key makes application/recovery safe to repeat.
func applyWorkspaceMaterials(ctx context.Context, w *odm_model.CommitWorkspace) error {
	current := new(odm_model.CommitWorkspace)
	ok, err := db.GetEngine(ctx).ID(w.ID).Get(current)
	if err != nil {
		return err
	}
	if !ok || current.CommitSHA == "" || (current.Status != ODMWorkspaceStatusRecoveryRequired && current.Status != ODMWorkspaceStatusCompleted) {
		return fmt.Errorf("尚未持久化成功提交凭证，不能创建物料")
	}

	drafts, err := WorkspaceMaterialDrafts(w)
	if err != nil {
		return err
	}
	return db.WithTx(ctx, func(tx context.Context) error {
		for _, d := range drafts {
			material := new(odm_model.Material)
			exists, err := db.GetEngine(tx).Where("source_draft_uuid = ?", d.UUID).Get(material)
			if err != nil {
				return err
			}
			if !exists {
				// The workspace owner is the initiator: a material created here is
				// still an approval request, not an already approved record.
				input := d.Input
				input.CreatedBy = w.OwnerUserID
				material, err = createMaterialRecord(tx, input, &d.UUID)
				if err != nil {
					return err
				}
			}
			if _, err = db.GetEngine(tx).Where("workspace_id = ? AND draft_uuid = ? AND material_id = 0", w.ID, d.UUID).Cols("material_id").Update(&odm_model.MaterialAttachment{MaterialID: material.ID}); err != nil {
				return err
			}
		}
		return nil
	})
}

// Omit empty material content to preserve hashes of pre-upgrade workspaces.
func workspaceMaterialHashContent(w *odm_model.CommitWorkspace) string {
	if w.MaterialChangesJSON == "" || w.MaterialChangesJSON == "[]" || w.MaterialChangesJSON == "null" {
		return ""
	}
	return w.MaterialChangesJSON
}

// Optional task association uses the same editable revision and cannot be
// switched or cleared. It is metadata, not a second approval implementation.
func LinkWorkspaceTask(ctx context.Context, doer *user_model.User, productID, versionID int64, expected WorkspaceExpectation, taskID int64) error {
	return withWorkspaceEdit(ctx, doer, productID, versionID, expected, func(tx context.Context, w *odm_model.CommitWorkspace) error {
		if w.TaskID > 0 {
			if w.TaskID == taskID {
				return nil
			}
			return fmt.Errorf("工作区关联任务不可更换")
		}
		task, err := GetProjectTaskByID(tx, taskID)
		if err != nil {
			return err
		}
		if err := EnsureCanReadProjectTask(tx, doer, task); err != nil {
			return err
		}
		if task.ProductVersionID != versionID || task.ProductID != productID {
			return fmt.Errorf("任务不属于当前产品版本")
		}
		w.TaskID = task.ID
		w.TaskTitle = task.TaskTitle
		_, err = db.GetEngine(tx).ID(w.ID).Cols("task_id", "task_title").Update(w)
		return err
	})
}
