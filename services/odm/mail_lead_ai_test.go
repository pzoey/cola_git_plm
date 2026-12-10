// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"encoding/json"
	"testing"

	odm_model "gitea.dev/models/odm"

	"github.com/stretchr/testify/require"
)

func TestDecodeMailLeadSuggestions(t *testing.T) {
	leads := []*odm_model.Lead{{ID: 71, LeadCode: "L-71", Name: "唇釉试样"}}
	const subject = "L-71 唇釉打样"
	const body = "请补发两份原来的唇釉试样。"
	completion := func(content, finishReason string) []byte {
		t.Helper()
		raw, err := json.Marshal(map[string]any{
			"choices": []any{map[string]any{
				"finish_reason": finishReason,
				"message":       map[string]string{"content": content, "reasoning_content": "不得写入日志"},
			}},
			"usage": map[string]int{"total_tokens": 20},
		})
		require.NoError(t, err)
		return raw
	}
	const matched = `{"suggestions":[{"candidate_key":1,"reason":"主题编号与线索一致","evidence":"L-71"}]}`
	rows, usage, err := decodeMailLeadSuggestions(completion(matched, "stop"), leads, subject, body)
	require.NoError(t, err)
	require.Equal(t, []MailLeadAISuggestion{{LeadID: 71, LeadCode: "L-71", Name: "唇釉试样", Reason: "主题编号与线索一致", Evidence: "L-71"}}, rows)
	require.JSONEq(t, `{"usage":{"total_tokens":20}}`, usage)

	rows, _, err = decodeMailLeadSuggestions(completion(`{"suggestions":[]}`, "stop"), leads, subject, body)
	require.NoError(t, err)
	require.NotNil(t, rows)
	require.Empty(t, rows)

	for _, invalid := range []string{
		`{"suggestions":[{"candidate_key":71,"reason":"伪造候选","evidence":"L-71"}]}`,
		`{"suggestions":[{"candidate_key":1,"reason":"伪造依据","evidence":"追加三百支"}]}`,
		`{"suggestions":[{"candidate_key":1,"reason":"恶意动作","evidence":"L-71","action":"link"}]}`,
		`{"suggestions":[{"candidate_key":1,"reason":"重复","evidence":"L-71"},{"candidate_key":1,"reason":"重复","evidence":"L-71"}]}`,
		`{"suggestions":null}`,
	} {
		_, _, err = decodeMailLeadSuggestions(completion(invalid, "stop"), leads, subject, body)
		require.ErrorIs(t, err, ErrMailLeadAIResponse)
	}
	_, _, err = decodeMailLeadSuggestions(completion(matched, "length"), leads, subject, body)
	require.ErrorIs(t, err, ErrMailLeadAIResponse)
}
