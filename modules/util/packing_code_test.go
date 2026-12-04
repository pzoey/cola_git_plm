// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package util

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPackingCodeDisplay(t *testing.T) {
	const raw = "00123\x1dAB\x1d09"
	require.Equal(t, "00123[GS]AB[GS]09", PackingCodeDisplay(raw))
	require.Equal(t, "00123?AB", PackingCodeDisplay("00123?AB"))
	normalized, hash := PackingCodeKey(raw)
	require.Equal(t, raw, normalized)
	_, withoutSeparator := PackingCodeKey("00123AB09")
	require.NotEqual(t, withoutSeparator, hash)
}
