// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	api "gitea.dev/modules/structs"

	"github.com/google/uuid"
)

const PortalClockWindow = 300

func portalSigningString(req *http.Request, keyID, timestamp, nonce, digest string) string {
	return strings.Join([]string{keyID, req.Method, req.URL.EscapedPath(), req.URL.Query().Encode(), timestamp, nonce, digest}, "\n")
}
func portalSignature(secret, canonical string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil))
}
func PortalSignRequest(req *http.Request, bodyHash string) error {
	cfg := setting.ODMPortal
	if len(cfg.Secret) < 32 || cfg.KeyID == "" {
		return portalInvalid("请配置至少32字符的门户集成密钥和KEY_ID")
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := uuid.NewString()
	req.Header.Set("X-Portal-Key-Id", cfg.KeyID)
	req.Header.Set("X-Portal-Timestamp", ts)
	req.Header.Set("X-Portal-Nonce", nonce)
	req.Header.Set("X-Portal-Content-SHA256", bodyHash)
	req.Header.Set("X-Portal-Signature", portalSignature(cfg.Secret, portalSigningString(req, cfg.KeyID, ts, nonce, bodyHash)))
	return nil
}

// VerifyPortalRequest authenticates a machine, never a browser session. The bounded
// spool allows body integrity verification before parsing without buffering large files.
func VerifyPortalRequest(req *http.Request) (func(), error) {
	cfg := setting.ODMPortal
	if !cfg.Enabled {
		return nil, portalMissing()
	}
	keyID := req.Header.Get("X-Portal-Key-Id")
	secret := ""
	if keyID != "" && keyID == cfg.KeyID {
		secret = cfg.Secret
	} else if keyID != "" && keyID == cfg.PreviousKeyID {
		secret = cfg.PreviousSecret
	}
	ts := req.Header.Get("X-Portal-Timestamp")
	nonce := req.Header.Get("X-Portal-Nonce")
	digest := req.Header.Get("X-Portal-Content-SHA256")
	when, err := strconv.ParseInt(ts, 10, 64)
	now := time.Now().Unix()
	bad := func() (func(), error) { return nil, portalError(401, "invalid_signature", "集成鉴权失败") }
	if err != nil || when < now-PortalClockWindow || when > now+PortalClockWindow || len(secret) < 32 || !PortalUUID(nonce) || len(digest) != 64 {
		return bad()
	}
	if _, err = hex.DecodeString(digest); err != nil {
		return bad()
	}
	got, err := hex.DecodeString(req.Header.Get("X-Portal-Signature"))
	if err != nil {
		return bad()
	}
	expected, _ := hex.DecodeString(portalSignature(secret, portalSigningString(req, keyID, ts, nonce, digest)))
	if !hmac.Equal(got, expected) {
		return bad()
	}
	var cleanup func()
	if req.Body != nil {
		file, err := os.CreateTemp("", "plm-portal-request-*")
		if err != nil {
			return nil, err
		}
		cleanup = func() { _ = file.Close(); _ = os.Remove(file.Name()) }
		limit := int64(1 << 20)
		if strings.HasSuffix(req.URL.Path, "/attachments") && req.Method == http.MethodPost {
			limit = cfg.MaxFileSize
		}
		hash := sha256.New()
		size, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(req.Body, limit+1))
		_ = req.Body.Close()
		if err != nil {
			cleanup()
			return nil, err
		}
		if size > limit {
			cleanup()
			return nil, portalError(413, "payload_too_large", "上传内容超过限制")
		}
		if !hmac.Equal([]byte(hex.EncodeToString(hash.Sum(nil))), []byte(digest)) {
			cleanup()
			return bad()
		}
		if _, err = file.Seek(0, io.SeekStart); err != nil {
			cleanup()
			return nil, err
		}
		req.Body = file
	} else {
		sum := sha256.Sum256(nil)
		if digest != hex.EncodeToString(sum[:]) {
			return bad()
		}
		cleanup = func() {}
	}
	sum := sha256.Sum256([]byte(keyID + ":" + nonce))
	if err = db.Insert(req.Context(), &odm_model.ProjectMessageNonce{NonceHash: hex.EncodeToString(sum[:]), ExpiresAt: when + PortalClockWindow + 60}); err != nil {
		cleanup()
		exists, queryErr := db.GetEngine(req.Context()).Where("nonce_hash = ?", hex.EncodeToString(sum[:])).Exist(new(odm_model.ProjectMessageNonce))
		if queryErr != nil {
			return nil, queryErr
		}
		if !exists {
			return nil, err
		}
		return nil, portalError(401, "replayed_request", "请求已处理，请使用新的签名重试原事件")
	}
	return cleanup, nil
}
func portalBaseURL() (*url.URL, error) {
	u, err := url.Parse(strings.TrimRight(setting.ODMPortal.WebsiteURL, "/"))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, portalInvalid("WEBSITE_URL必须为受控HTTPS地址，不得包含凭据、查询参数或片段")
	}
	return u, nil
}
func portalRemoteRequest(ctx context.Context, method, endpoint string, query url.Values, body io.Reader, digest string) (*http.Response, error) {
	base, err := portalBaseURL()
	if err != nil {
		return nil, err
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/api/integration" + endpoint
	base.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, method, base.String(), body)
	if err != nil {
		return nil, err
	}
	if err = PortalSignRequest(req, digest); err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	return client.Do(req)
}
func PortalBodyDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
func PortalResult(ctx context.Context, e *odm_model.ProjectMessageExchange) apiPortalResult {
	return apiPortalResult{EventID: e.EventID, MessageID: e.MessageID, State: e.State, AttachmentsReady: e.State == "processed" || e.State == "delivered"}
}

// Kept as an alias so routers use the public DTO without exposing inbox payloads.
type apiPortalResult = api.PortalResult
