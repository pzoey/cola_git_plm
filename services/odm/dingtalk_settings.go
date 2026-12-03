// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
)

type DingTalkSettingsView struct {
	CorpID    string `json:"corp_id"`
	ClientID  string `json:"client_id"`
	AgentID   string `json:"agent_id"`
	Enabled   bool   `json:"enabled"`
	HasSecret bool   `json:"has_secret"`
	Revision  int64  `json:"revision"`
	// LastSuccessAt and NextSyncAt expose the history-based schedule decision to the page.
	LastSuccessAt *time.Time `json:"last_success_at"`
	NextSyncAt    *time.Time `json:"next_sync_at"`
}

type DingTalkSettingsInput struct {
	CorpID       string `json:"corp_id"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	AgentID      string `json:"agent_id"`
	Enabled      bool   `json:"enabled"`
	Revision     int64  `json:"revision"`
}

type dingTalkConfig struct {
	CorpID, ClientID, Secret string
	AgentID                  string
	Revision                 int64
}

func dingTalkSettings(ctx context.Context) (*odm_model.DingTalkSettings, error) {
	row, exists, err := db.GetByID[odm_model.DingTalkSettings](ctx, 1)
	if err != nil {
		return nil, err
	}
	if !exists {
		// New installations may initialize schemas without replaying historical migrations.
		row = &odm_model.DingTalkSettings{ID: 1}
		if insertErr := db.Insert(ctx, row); insertErr != nil {
			existing, found, readErr := db.GetByID[odm_model.DingTalkSettings](ctx, 1)
			if readErr != nil {
				return nil, readErr
			}
			if !found {
				return nil, insertErr
			}
			return existing, nil
		}
	}
	return row, nil
}

func GetDingTalkSettings(ctx context.Context) (*DingTalkSettingsView, error) {
	row, err := dingTalkSettings(ctx)
	if err != nil {
		return nil, err
	}
	// The page shows when the next automatic calibration is actually due, so an
	// operator can tell why a restart did not trigger another full sync.
	var lastSuccessAt, nextSyncAt *time.Time
	if success, err := dingTalkLastLog(ctx, "success"); err != nil {
		return nil, err
	} else if success != nil {
		finished := dingTalkSyncTime(success)
		next := finished.Add(dingTalkSyncInterval)
		lastSuccessAt, nextSyncAt = &finished, &next
	}
	return &DingTalkSettingsView{CorpID: row.CorpID, ClientID: row.ClientID, AgentID: row.AgentID,
		Enabled: row.Enabled, HasSecret: row.SecretCipher != "", Revision: row.Revision,
		LastSuccessAt: lastSuccessAt, NextSyncAt: nextSyncAt}, nil
}

func dingTalkAEAD() (cipher.AEAD, error) {
	if setting.SecretKey == "" {
		return nil, errors.New("系统 SECRET_KEY 未配置")
	}
	// Keep the v1 derivation label so previously saved Client Secrets still decrypt.
	key := sha256.Sum256([]byte("colagitplm-dingtalk-v1\x00" + setting.SecretKey))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func dingTalkSecret(ciphertext, plaintext, corpID, clientID string) (string, error) {
	aead, err := dingTalkAEAD()
	if err != nil {
		return "", err
	}
	aad := []byte(corpID + "\x00" + clientID)
	if plaintext != "" {
		nonce := make([]byte, aead.NonceSize())
		if _, err := rand.Read(nonce); err != nil {
			return "", err
		}
		return base64.RawStdEncoding.EncodeToString(aead.Seal(nonce, nonce, []byte(plaintext), aad)), nil
	}
	data, err := base64.RawStdEncoding.DecodeString(ciphertext)
	if err != nil || len(data) < aead.NonceSize() {
		return "", errors.New("钉钉密钥无效，请重新保存 Client Secret")
	}
	plain, err := aead.Open(nil, data[:aead.NonceSize()], data[aead.NonceSize():], aad)
	if err != nil {
		return "", errors.New("钉钉密钥解密失败，请检查 SECRET_KEY 或重新保存 Client Secret")
	}
	return string(plain), nil
}

func SaveDingTalkSettings(ctx context.Context, input DingTalkSettingsInput) error {
	input.CorpID, input.ClientID, input.AgentID = strings.TrimSpace(input.CorpID), strings.TrimSpace(input.ClientID), strings.TrimSpace(input.AgentID)
	for _, v := range []string{input.CorpID, input.ClientID, input.AgentID} {
		if len(v) > 128 || strings.ContainsAny(v, "\r\n\x00") {
			return invalidOrg("钉钉配置字段格式无效")
		}
	}
	if len(input.ClientSecret) > 2048 || strings.ContainsAny(input.ClientSecret, "\r\n\x00") {
		return invalidOrg("Client Secret 格式无效")
	}
	return withOrganizationWrite(ctx, func(ctx context.Context) error {
		row, err := dingTalkSettings(ctx)
		if err != nil {
			return err
		}
		if row.Revision != input.Revision {
			return invalidOrg("配置已被其他管理员修改，请刷新后重试")
		}
		if row.LeaseUntil > nowUnix() {
			return invalidOrg("同步正在执行，完成后才能修改配置")
		}
		if row.CorpID != "" && row.CorpID != input.CorpID {
			has, err := db.GetEngine(ctx).Where("source_type = ?", "dingtalk").Exist(new(odm_model.Department))
			if err != nil {
				return err
			}
			if has {
				return invalidOrg("已有钉钉组织数据，不能切换企业 CorpId")
			}
		}
		if (row.ClientID != input.ClientID || row.CorpID != input.CorpID) && input.ClientSecret == "" && row.SecretCipher != "" {
			return invalidOrg("更换企业或 Client ID 时必须重新输入 Client Secret")
		}
		if input.ClientSecret != "" {
			row.SecretCipher, err = dingTalkSecret("", input.ClientSecret, input.CorpID, input.ClientID)
			if err != nil {
				return err
			}
		}
		if input.Enabled && (input.CorpID == "" || input.ClientID == "" || row.SecretCipher == "") {
			return invalidOrg("启用前请填写 CorpId、Client ID 和 Client Secret")
		}
		row.CorpID, row.ClientID, row.AgentID, row.Enabled = input.CorpID, input.ClientID, input.AgentID, input.Enabled
		row.Revision++
		_, err = db.GetEngine(ctx).ID(1).Cols("corp_id", "client_id", "agent_id", "enabled", "secret_cipher", "revision").Update(row)
		return err
	})
}

func loadDingTalkConfig(ctx context.Context) (*dingTalkConfig, error) {
	row, err := dingTalkSettings(ctx)
	if err != nil {
		return nil, err
	}
	if row.CorpID == "" || row.ClientID == "" || row.SecretCipher == "" {
		return nil, invalidOrg("请先完整保存钉钉应用配置")
	}
	secret, err := dingTalkSecret(row.SecretCipher, "", row.CorpID, row.ClientID)
	if err != nil {
		return nil, err
	}
	return &dingTalkConfig{CorpID: row.CorpID, ClientID: row.ClientID, Secret: secret, AgentID: row.AgentID, Revision: row.Revision}, nil
}

// Manual account management remains available, but organization fields have a single authority.
func requireLocalOrganization(ctx context.Context) error {
	row, err := dingTalkSettings(ctx)
	if err != nil {
		return err
	}
	if row.Enabled {
		return invalidOrg("组织架构由钉钉统一维护，请在钉钉修改后同步")
	}
	return nil
}

func DingTalkSyncLogs(ctx context.Context, page int) ([]*odm_model.OrganizationSyncLog, error) {
	if page < 1 {
		page = 1
	}
	if page > 100000 {
		return nil, invalidOrg("页码超过范围")
	}
	rows := make([]*odm_model.OrganizationSyncLog, 0)
	err := db.GetEngine(ctx).Desc("id").Limit(25, (page-1)*25).Find(&rows)
	return rows, err
}

func dingTalkBusy() error {
	return invalidOrg("钉钉同步正在执行，请稍后查看同步记录")
}

func dingTalkFailure(err error) string {
	// All external errors are sanitized in dingtalk_client.go; DB errors are never sent to the directory UI.
	if err == nil {
		return ""
	}
	var remote *dingTalkFetchError
	if errors.As(err, &remote) {
		return remote.Error()
	}
	return "组织同步未完成，本批次未应用。请检查服务器日志中的数据库或系统错误后重试。"
}

type dingTalkFetchError struct{ cause error }

func (e *dingTalkFetchError) Error() string {
	return fmt.Sprintf("钉钉数据读取失败：%v", e.cause)
}
