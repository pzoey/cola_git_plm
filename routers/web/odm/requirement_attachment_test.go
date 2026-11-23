// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"testing"

	"gitea.dev/services/contexttest"
	"github.com/stretchr/testify/require"
)

func TestRequirementMultipartInputs(t *testing.T) {
	for _, remove := range []string{"7", "bad-id", "-1"} {
		t.Run(remove, func(t *testing.T) {
			ctx, response := contexttest.MockContext(t, "POST /odm/requirements/12/edit")
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			require.NoError(t, writer.WriteField("remove_attachment_ids", remove))
			for _, name := range []string{"first.txt", "second.txt"} {
				part, err := writer.CreateFormFile("attachments", name)
				require.NoError(t, err)
				_, err = part.Write([]byte("content"))
				require.NoError(t, err)
			}
			require.NoError(t, writer.Close())
			ctx.Req.Body = io.NopCloser(&body)
			ctx.Req.Header.Set("Content-Type", writer.FormDataContentType())
			files, ids, ok := readRequirementUploads(ctx)
			if ctx.Req.MultipartForm != nil {
				defer ctx.Req.MultipartForm.RemoveAll()
			}
			if remove != "7" {
				require.False(t, ok)
				require.Equal(t, http.StatusBadRequest, response.Code)
				return
			}
			require.True(t, ok)
			require.Equal(t, []int64{7}, ids)
			require.Len(t, files, 2)
			require.Equal(t, "first.txt", files[0].Filename)
			require.EqualValues(t, 7, files[0].Size)
			require.Equal(t, true, ctx.Data["ReselectRequirementFiles"])
		})
	}
}
