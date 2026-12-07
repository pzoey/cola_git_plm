// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package mail

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	netmail "net/mail"
	"strconv"
	"strings"
	"time"

	"gitea.dev/models/db"
	mail_model "gitea.dev/models/mail"
	"gitea.dev/modules/setting"
	"github.com/google/uuid"
)

var ErrNotFound = errors.New("邮箱或邮件不存在")
var ErrBusy = errors.New("邮箱正在收取邮件，请稍后重试")

func Accounts(ctx context.Context, userID int64) ([]*mail_model.Account, error) {
	out := make([]*mail_model.Account, 0)
	if userID <= 0 {
		return nil, ErrNotFound
	}
	err := db.GetEngine(ctx).Where("user_id = ?", userID).Asc("id").Find(&out)
	return out, err
}
func Account(ctx context.Context, userID, id int64) (*mail_model.Account, error) {
	a := new(mail_model.Account)
	if userID <= 0 || id <= 0 {
		return nil, ErrNotFound
	}
	has, err := db.GetEngine(ctx).Where("id = ? AND user_id = ?", id, userID).Get(a)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, ErrNotFound
	}
	return a, nil
}

type AccountInput struct {
	Account                    mail_model.Account
	IMAPPassword, SMTPPassword string
}

func validateAccount(a *mail_model.Account) error {
	a.Name = strings.TrimSpace(a.Name)
	a.Address = strings.TrimSpace(a.Address)
	if a.Name == "" || len(a.Name) > 100 {
		return errors.New("邮箱名称必填，最多 100 字节")
	}
	addr, err := netmail.ParseAddress(a.Address)
	if err != nil || addr.Address != a.Address || len(a.Address) > 254 || !strings.Contains(a.Address, "@") {
		return errors.New("请输入有效的邮箱地址")
	}
	switch a.Provider {
	case "tencent", "aliyun", "personal", "custom":
	default:
		return errors.New("邮箱类型无效")
	}
	switch a.IntervalMinutes {
	case 1, 5, 10, 15, 30, 60:
	default:
		return errors.New("收件频率无效")
	}
	for _, cfg := range []struct {
		enabled        bool
		host           string
		port           int
		security, user string
	}{{a.IMAPEnabled, a.IMAPHost, a.IMAPPort, a.IMAPSecurity, a.IMAPUsername}, {a.SMTPEnabled, a.SMTPHost, a.SMTPPort, a.SMTPSecurity, a.SMTPUsername}} {
		if !cfg.enabled {
			continue
		}
		if cfg.host == "" || len(cfg.host) > 253 || strings.ContainsAny(cfg.host, "/\\\r\n\x00 :") && net.ParseIP(cfg.host) == nil || cfg.port < 1 || cfg.port > 65535 || strings.TrimSpace(cfg.user) == "" || len(cfg.user) > 254 || strings.ContainsAny(cfg.user, "\r\n\x00") {
			return errors.New("请填写有效的服务器、端口和用户名")
		}
		if cfg.security != "tls" && cfg.security != "starttls" {
			return errors.New("连接必须使用 SSL/TLS 或 STARTTLS")
		}
	}
	if a.AutoReceive && !a.IMAPEnabled {
		return errors.New("自动收件需要启用 IMAP")
	}
	return nil
}

// AES-GCM authenticates ciphertext and binds it to a user, account and protocol.
func credentialAEAD() (cipher.AEAD, error) {
	if setting.SecretKey == "" {
		return nil, errors.New("请先配置系统 SECRET_KEY")
	}
	key := sha256.Sum256([]byte("colapm-personal-mail-v1\x00" + setting.SecretKey))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
func credentialAAD(userID, accountID int64, protocol string) []byte {
	return []byte(fmt.Sprintf("%d:%d:%s", userID, accountID, protocol))
}
func encryptCredential(plain string, userID, accountID int64, protocol string) (string, error) {
	aead, err := credentialAEAD()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.RawStdEncoding.EncodeToString(aead.Seal(nonce, nonce, []byte(plain), credentialAAD(userID, accountID, protocol))), nil
}
func decryptCredential(value string, userID, accountID int64, protocol string) (string, error) {
	aead, err := credentialAEAD()
	if err != nil {
		return "", err
	}
	data, err := base64.RawStdEncoding.DecodeString(value)
	if err != nil || len(data) < aead.NonceSize() {
		return "", errors.New("邮箱凭据不可用，请重新保存授权码")
	}
	plain, err := aead.Open(nil, data[:aead.NonceSize()], data[aead.NonceSize():], credentialAAD(userID, accountID, protocol))
	if err != nil {
		return "", errors.New("邮箱凭据解密失败，请检查 SECRET_KEY 或重新保存授权码")
	}
	return string(plain), nil
}
func credentials(ctx context.Context, a *mail_model.Account) (*mail_model.Credential, error) {
	c := new(mail_model.Credential)
	has, err := db.GetEngine(ctx).ID(a.ID).Get(c)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, errors.New("请先保存邮箱认证信息")
	}
	return c, nil
}

func SaveAccount(ctx context.Context, userID int64, in AccountInput) (*mail_model.Account, error) {
	if userID <= 0 {
		return nil, ErrNotFound
	}
	a := in.Account
	a.UserID = userID
	if err := validateAccount(&a); err != nil {
		return nil, err
	}
	if len(in.IMAPPassword) > 4096 || len(in.SMTPPassword) > 4096 {
		return nil, errors.New("授权码过长")
	}
	err := db.WithTx(ctx, func(tx context.Context) error {
		var c *mail_model.Credential
		if a.ID > 0 {
			old, err := Account(tx, userID, a.ID)
			if err != nil {
				return err
			}
			if old.ReceiveLeaseUntil > time.Now().Unix() {
				return ErrBusy
			}
			if old.Revision != a.Revision {
				return errors.New("配置已更新，请刷新后重新编辑")
			}
			c, err = credentials(tx, old)
			if err != nil {
				return err
			}
			a.SyncKey = old.SyncKey
			a.UIDValidity = old.UIDValidity
			a.LastUID = old.LastUID
			a.LastReceiveUnix = old.LastReceiveUnix
			a.LastResult = old.LastResult
			a.AutoRequirementSince = old.AutoRequirementSince
			a.CreatedAt = old.CreatedAt
			if old.IMAPHost != a.IMAPHost || old.IMAPPort != a.IMAPPort || old.IMAPUsername != a.IMAPUsername || old.Address != a.Address {
				a.SyncKey = uuid.NewString()
				a.UIDValidity = 0
				a.AutoRequirementSince = nil
				a.LastUID = 0
			}
			if !a.IMAPEnabled { a.AutoRequirementSince = nil }
			a.Revision++
			count, err := db.GetEngine(tx).Where("id = ? AND user_id = ? AND revision = ? AND receive_lease_until <= ?", a.ID, userID, old.Revision, time.Now().Unix()).AllCols().Update(&a)
			if err != nil {
				return err
			}
			if count != 1 {
				return ErrBusy
			}
		} else {
			a.ID = 0
			a.SyncKey = uuid.NewString()
			a.Revision = 1
			if _, err := db.GetEngine(tx).Insert(&a); err != nil {
				return err
			}
			c = &mail_model.Credential{AccountID: a.ID}
		}
		var err error
		if in.IMAPPassword != "" {
			c.IMAPCipher, err = encryptCredential(in.IMAPPassword, userID, a.ID, "imap")
			if err != nil {
				return err
			}
		}
		if in.SMTPPassword != "" {
			c.SMTPCipher, err = encryptCredential(in.SMTPPassword, userID, a.ID, "smtp")
			if err != nil {
				return err
			}
		}
		if a.IMAPEnabled && c.IMAPCipher == "" || a.SMTPEnabled && c.SMTPCipher == "" {
			return errors.New("启用的协议需要填写密码或授权码；IMAP 和 SMTP 分别保存")
		}
		exists, err := db.GetEngine(tx).ID(a.ID).Exist(new(mail_model.Credential))
		if err != nil {
			return err
		}
		if exists {
			_, err = db.GetEngine(tx).ID(a.ID).AllCols().Update(c)
		} else {
			_, err = db.GetEngine(tx).Insert(c)
		}
		return err
	})
	return &a, err
}

// Connection errors exposed to the UI are intentionally fixed messages. Never
// persist remote IMAP/SMTP responses: a server may echo authentication material.
func protocolError(protocol, stage string) error {
	return fmt.Errorf("%s %s失败，请检查服务器、加密方式、授权码及网络", strings.ToUpper(protocol), stage)
}
func address(host string, port int) string { return net.JoinHostPort(host, strconv.Itoa(port)) }
