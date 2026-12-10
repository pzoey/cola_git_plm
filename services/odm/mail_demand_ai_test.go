// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gitea.dev/modules/setting"

	"github.com/stretchr/testify/require"
)

func TestMailDemandCompletion(t *testing.T) {
	build := func(content, reason string) []byte {
		raw, err := json.Marshal(map[string]any{
			"choices": []any{map[string]any{
				"finish_reason": reason,
				"message":       map[string]string{"content": content, "reasoning_content": "勿写入日志"},
			}},
			"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 20, "total_tokens": 30, "unexpected": "不要保存"},
		})
		require.NoError(t, err)
		return raw
	}
	const text = "客户说：请在月底前提供十支试样。"
	excerpts := mailDemandExcerpts([]rune(text))
	t.Run("with evidence", func(t *testing.T) {
		rows, usage, err := decodeMailDemandCompletion(build(`{"requirements":[{"requirement":"月底前提供十支试样","evidence_id":1}]}`, "stop"), excerpts)
		require.NoError(t, err)
		require.Equal(t, []MailDemandItem{{Requirement: "月底前提供十支试样", Evidence: text}}, rows)
		require.JSONEq(t, `{"usage":{"prompt_tokens":10,"completion_tokens":20,"total_tokens":30}}`, usage)
	})
	t.Run("no demand", func(t *testing.T) {
		rows, _, err := decodeMailDemandCompletion(build(`{"requirements":[]}`, "stop"), excerpts)
		require.NoError(t, err)
		require.NotNil(t, rows)
		require.Empty(t, rows)
	})
	t.Run("reject ungrounded or malformed results", func(t *testing.T) {
		for _, invalid := range []string{
			`{"requirements":[{"requirement":"两周内下订单","evidence_id":99}]}`,
			`{"requirements":[{"requirement":"核对","evidence_id":1,"action":"send"}]}`,
			`{"requirements":null}`,
			`{"requirements":[]} extra`,
		} {
			_, _, err := decodeMailDemandCompletion(build(invalid, "stop"), excerpts)
			require.ErrorIs(t, err, ErrMailDemandResponse)
		}
		_, _, err := decodeMailDemandCompletion(build(`{"requirements":[]}`, "length"), excerpts)
		require.ErrorIs(t, err, ErrMailDemandResponse)
		require.ErrorContains(t, err, "模型输出达到长度上限")
	})
}

func TestMailDemandExcerptsPreserveSource(t *testing.T) {
	body := strings.Repeat("客户提供颜色要求。", 72)
	excerpts := mailDemandExcerpts([]rune(body))
	require.Greater(t, len(excerpts), 1)
	var combined strings.Builder
	for i, excerpt := range excerpts {
		require.Equal(t, i+1, excerpt.ID)
		require.LessOrEqual(t, len([]rune(excerpt.Text)), 200)
		combined.WriteString(excerpt.Text)
	}
	require.Equal(t, body, combined.String())
}

func TestMailDemandDraftScope(t *testing.T) {
	old := setting.SecretKey
	setting.SecretKey = "test-mail-demand-draft-key"
	t.Cleanup(func() { setting.SecretKey = old })
	rec := mailDemandDraft{AuditID: 7, ActorID: 1, MessageID: 8, LeadID: 9, FormToken: "form-1", Expires: time.Now().Add(time.Minute).Unix()}
	token := signMailDemandDraft(rec)
	draft, err := verifyMailDemandDraft(token, 1, 8, 9, "form-1")
	require.NoError(t, err)
	require.Equal(t, rec, draft)
	_, err = verifyMailDemandDraft(token, 2, 8, 9, "form-1")
	require.ErrorIs(t, err, ErrMailDemandExpired)
	_, err = verifyMailDemandDraft(token, 1, 8, 10, "form-1")
	require.ErrorIs(t, err, ErrMailDemandExpired)
	_, err = verifyMailDemandDraft(token, 1, 8, 9, "form-2")
	require.ErrorIs(t, err, ErrMailDemandExpired)
	rec.Expires = time.Now().Add(-time.Minute).Unix()
	_, err = verifyMailDemandDraft(signMailDemandDraft(rec), 1, 8, 9, "form-1")
	require.ErrorIs(t, err, ErrMailDemandExpired)
}
