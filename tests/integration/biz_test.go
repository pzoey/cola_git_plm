// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package integration

import (
	"fmt"
	"net/http"
	"testing"

	"gitea.dev/models/biz"
	"gitea.dev/models/unittest"
	"gitea.dev/tests"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBizWorkbench(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	MakeRequest(t, NewRequest(t, "GET", "/-/biz"), http.StatusSeeOther)
	session := loginUser(t, "user4")
	resp := session.MakeRequest(t, NewRequest(t, "GET", "/-/biz"), http.StatusOK)
	doc := NewHTMLParser(t, resp.Body)
	assert.Equal(t, 1, doc.doc.Find(`a[href="/-/biz/org3"]`).Length())
	session.MakeRequest(t, NewRequest(t, "GET", "/-/biz/org3"), http.StatusOK)
	session.MakeRequest(t, NewRequest(t, "GET", "/-/biz/user2"), http.StatusNotFound)
	session.MakeRequest(t, NewRequest(t, "GET", "/-/biz/org6"), http.StatusNotFound)
}

func TestBizMaterial(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	session := loginUser(t, "user2")
	base := "/-/biz/org3/materials"
	session.MakeRequest(t, NewRequest(t, "GET", base+"/new"), http.StatusOK)
	fields := map[string]string{"code": "cap-test", "name": "<script>material</script>", "unit": "PCS"}
	req := NewRequestWithValues(t, "POST", base+"/new", fields)
	req.Header.Set("Origin", "https://untrusted.example")
	session.MakeRequest(t, req, http.StatusForbidden)
	session.MakeRequest(t, NewRequestWithValues(t, "POST", base+"/new", fields), http.StatusSeeOther)
	m := unittest.AssertExistsAndLoadBean(t, &biz.Material{OrgID: 3, Code: "CAP-TEST"})
	require.Equal(t, int64(1), m.Version)
	session.MakeRequest(t, NewRequestWithValues(t, "POST", base+"/new", fields), http.StatusConflict)
	resp := session.MakeRequest(t, NewRequest(t, "GET", base), http.StatusOK)
	doc := NewHTMLParser(t, resp.Body)
	assert.Zero(t, doc.doc.Find("tbody script").Length())
	assert.Contains(t, doc.doc.Find("tbody").Text(), "<script>material</script>")
	optionsURL := "/-/biz/org3/material-options?q=CAP-TEST"
	resp = session.MakeRequest(t, NewRequest(t, "GET", optionsURL), http.StatusOK)
	assert.Contains(t, resp.Body.String(), `"CAP-TEST"`)
	assert.NotContains(t, resp.Body.String(), `"notes"`)
	editURL := fmt.Sprintf("%s/%d", base, m.ID)
	session.MakeRequest(t, NewRequest(t, "GET", editURL), http.StatusOK)
	update := map[string]string{"name": "cap", "unit": "PCS", "version": "1", "disabled": "true", "code": "UNTRUSTED-RENAME"}
	session.MakeRequest(t, NewRequestWithValues(t, "POST", editURL, update), http.StatusSeeOther)
	session.MakeRequest(t, NewRequestWithValues(t, "POST", editURL, update), http.StatusConflict)
	m = unittest.AssertExistsAndLoadBean(t, &biz.Material{ID: m.ID})
	assert.Equal(t, "CAP-TEST", m.Code)
	assert.True(t, m.Disabled)
	resp = session.MakeRequest(t, NewRequest(t, "GET", optionsURL), http.StatusOK)
	assert.NotContains(t, resp.Body.String(), `"CAP-TEST"`)
	member := loginUser(t, "user4")
	member.MakeRequest(t, NewRequest(t, "GET", base), http.StatusOK)
	member.MakeRequest(t, NewRequestWithValues(t, "POST", base+"/new", fields), http.StatusForbidden)
	other := loginUser(t, "user5")
	other.MakeRequest(t, NewRequest(t, "GET", base), http.StatusNotFound)
}

func TestBizSOPs(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	session := loginUser(t, "user2")
	resp := session.MakeRequest(t, NewRequest(t, "GET", "/-/biz/org3/sops"), http.StatusOK)
	assert.Contains(t, resp.Body.String(), "全新产品开发")
	assert.Contains(t, resp.Body.String(), "已有产品定制调整")
	unittest.AssertNotExistsBean(t, &biz.IssueType{OrgID: 3})
	edit := "/-/biz/org3/issue-types/RELEASE"
	session.MakeRequest(t, NewRequest(t, "GET", edit), http.StatusOK)
	fields := map[string]string{"name": "发布确认", "version": "0", "template_path": ".gitea/ISSUE_TEMPLATE/release.yaml", "default_description": "明确版本依据"}
	session.MakeRequest(t, NewRequestWithValues(t, "POST", edit, fields), http.StatusSeeOther)
	saved := unittest.AssertExistsAndLoadBean(t, &biz.IssueType{OrgID: 3, Code: "RELEASE"})
	assert.Equal(t, "发布确认", saved.Name)
	assert.EqualValues(t, 1, saved.Version)
	session.MakeRequest(t, NewRequestWithValues(t, "POST", edit, fields), http.StatusConflict)
	fields["version"] = "1"
	fields["template_path"] = ".gitea/ISSUE_TEMPLATE/../../app.ini"
	session.MakeRequest(t, NewRequestWithValues(t, "POST", edit, fields), http.StatusUnprocessableEntity)
	member := loginUser(t, "user4")
	member.MakeRequest(t, NewRequest(t, "GET", "/-/biz/org3/sops"), http.StatusOK)
	member.MakeRequest(t, NewRequestWithValues(t, "POST", edit, fields), http.StatusForbidden)
	member.MakeRequest(t, NewRequest(t, "GET", "/-/biz/org6/sops"), http.StatusNotFound)
}
