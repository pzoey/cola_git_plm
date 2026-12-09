// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gitea.dev/models/perm/access"
	"gitea.dev/models/unit"
	"gitea.dev/modules/git"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	"gitea.dev/services/gitdiff"
	odm_service "gitea.dev/services/odm"
)

const (
	tplProductChangeHistory templates.TplName = "odm/product_change_history"
	tplProductChangeDetail  templates.TplName = "odm/product_change_detail"
)

type productChangeItem struct {
	SHA           string
	ShortSHA      string
	Title         string
	ChangeType    string
	AuthorName    string
	CommittedUnix int64
	CommittedAt   time.Time
	FileCount     int
	BOMCount      int
}

type parsedChangeMessage struct {
	Title       string
	ChangeType  string
	Reason      string
	Description string
	Raw         string
}

func parseChangeMessage(message string) parsedChangeMessage {
	parsed := parsedChangeMessage{Raw: message, Title: strings.TrimSpace(strings.Split(message, "\n")[0])}
	lines := strings.Split(strings.ReplaceAll(message, "\r\n", "\n"), "\n")
	section := ""
	var reason, description []string
	for _, line := range lines[1:] {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "变更类型："):
			parsed.ChangeType = strings.TrimSpace(strings.TrimPrefix(trimmed, "变更类型："))
			section = ""
		case trimmed == "变更原因：":
			section = "reason"
		case trimmed == "变更说明：":
			section = "description"
		case section == "reason":
			reason = append(reason, line)
		case section == "description":
			description = append(description, line)
		}
	}
	parsed.Reason = strings.TrimSpace(strings.Join(reason, "\n"))
	parsed.Description = strings.TrimSpace(strings.Join(description, "\n"))
	return parsed
}

func changeHistoryURL(productID, versionID int64, page int) string {
	params := url.Values{}
	if versionID > 0 {
		params.Set("version_id", strconv.FormatInt(versionID, 10))
	}
	if page > 1 {
		params.Set("page", strconv.Itoa(page))
	}
	path := fmt.Sprintf("%s/odm/products/%d/changes", setting.AppSubURL, productID)
	if encoded := params.Encode(); encoded != "" {
		return path + "?" + encoded
	}
	return path
}

func changeDetailURL(productID, versionID int64, sha string) string {
	path := fmt.Sprintf("%s/odm/products/%d/changes/%s", setting.AppSubURL, productID, url.PathEscape(sha))
	if versionID > 0 {
		return path + "?version_id=" + strconv.FormatInt(versionID, 10)
	}
	return path
}

func fileChangeLabel(file *gitdiff.DiffFile) string {
	switch {
	case file.IsCreated:
		return "新增"
	case file.IsDeleted:
		return "删除"
	case file.IsRenamed:
		return "重命名"
	default:
		return "修改"
	}
}

// ProductChangeHistory lists real Git commits as product engineering changes.
func ProductChangeHistory(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	detail, err := odm_service.GetProductDetail(ctx, ctx.Doer, productID)
	if err != nil {
		if odm_service.IsErrProductNotExist(err) {
			ctx.NotFound()
			return
		}
		ctx.ServerErrorAuto(err)
		return
	}

	if detail.Repository == nil {
		ctx.NotFound()
		return
	}

	permission, err := access.GetIndividualUserRepoPermission(ctx, detail.Repository, ctx.Doer)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if !permission.CanRead(unit.TypeCode) {
		ctx.NotFound()
		return
	}

	version := selectCurrentProductVersion(detail.Versions, ctx.FormInt64("version_id"), detail.Repository.DefaultBranch)
	if version == nil || !version.HasBranch() {
		ctx.Data["Title"] = "提交记录"
		ctx.Data["Product"] = detail.Product
		ctx.Data["CurrentVersion"] = version
		ctx.Data["Changes"] = []*productChangeItem{}
		ctx.HTML(http.StatusOK, tplProductChangeHistory)
		return
	}

	gitRepo, closer, err := git.RepositoryFromContextOrOpen(ctx, detail.Repository)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	defer closer.Close()

	branchCommit, err := gitRepo.GetBranchCommit(ctx, version.BranchName)
	if err != nil {
		ctx.Data["Title"] = "提交记录"
		ctx.Data["Product"] = detail.Product
		ctx.Data["CurrentVersion"] = version
		ctx.Data["FileError"] = "当前方案的工程资料暂无可追溯的变更记录"
		ctx.HTML(http.StatusOK, tplProductChangeHistory)
		return
	}

	const pageSize = 20
	page := max(ctx.FormInt("page"), 1)
	commits, err := branchCommit.CommitsByRange(ctx, gitRepo, page, pageSize, "", "", "")
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	items := make([]*productChangeItem, 0, len(commits))
	for _, commit := range commits {
		sha := commit.ID.String()
		parsed := parseChangeMessage(commit.MessageUTF8())
		item := &productChangeItem{
			SHA:        sha,
			ShortSHA:   sha,
			Title:      parsed.Title,
			ChangeType: parsed.ChangeType,
		}
		if len(item.ShortSHA) > 10 {
			item.ShortSHA = item.ShortSHA[:10]
		}
		if commit.Author != nil {
			item.AuthorName = commit.Author.Name
			item.CommittedAt = commit.Author.When
			item.CommittedUnix = commit.Author.When.Unix()
		}
		stat, statErr := gitdiff.GetDiffShortStat(ctx, gitRepo, &gitdiff.DiffCommonOptions{AfterCommitID: sha})
		if statErr == nil && stat != nil {
			item.FileCount = stat.NumFiles
		}
		items = append(items, item)
	}

	if version != nil && len(items) > 0 {
		shas := make([]string, 0, len(items))
		for _, item := range items {
			shas = append(shas, item.SHA)
		}
		bomCounts, bomErr := odm_service.CountBOMChangesByCommitSHAs(ctx, version.ID, shas)
		if bomErr != nil {
			ctx.ServerErrorAuto(bomErr)
			return
		}
		for _, item := range items {
			item.BOMCount = bomCounts[item.SHA]
		}
	}

	hasNext := false
	if len(commits) == pageSize {
		nextCommits, nextErr := branchCommit.CommitsByRange(ctx, gitRepo, page+1, pageSize, "", "", "")
		if nextErr != nil {
			ctx.ServerErrorAuto(nextErr)
			return
		}
		hasNext = len(nextCommits) > 0
	}

	ctx.Data["Title"] = "提交记录"
	ctx.Data["Product"] = detail.Product
	ctx.Data["CurrentVersion"] = version
	ctx.Data["CurrentVersionID"] = version.ID
	ctx.Data["Changes"] = items
	ctx.Data["CommitPage"] = page
	ctx.Data["HasPreviousCommits"] = page > 1
	ctx.Data["HasNextCommits"] = hasNext
	ctx.Data["PreviousPageURL"] = changeHistoryURL(productID, version.ID, page-1)
	ctx.Data["NextPageURL"] = changeHistoryURL(productID, version.ID, page+1)
	ctx.Data["ProductURL"] = fmt.Sprintf("%s/odm/products/%d?version_id=%d", setting.AppSubURL, productID, version.ID)
	ctx.HTML(http.StatusOK, tplProductChangeHistory)
}

// ProductChangeDetail shows one Git commit as an engineering change, including the file diff.
func ProductChangeDetail(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	sha := ctx.PathParam("sha")
	detail, err := odm_service.GetProductDetail(ctx, ctx.Doer, productID)
	if err != nil {
		if odm_service.IsErrProductNotExist(err) {
			ctx.NotFound()
			return
		}
		ctx.ServerErrorAuto(err)
		return
	}

	if detail.Repository == nil {
		ctx.NotFound()
		return
	}

	permission, err := access.GetIndividualUserRepoPermission(ctx, detail.Repository, ctx.Doer)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if !permission.CanRead(unit.TypeCode) {
		ctx.NotFound()
		return
	}

	version := selectCurrentProductVersion(detail.Versions, ctx.FormInt64("version_id"), detail.Repository.DefaultBranch)
	if version == nil || !version.HasBranch() {
		ctx.NotFound()
		return
	}
	gitRepo, closer, err := git.RepositoryFromContextOrOpen(ctx, detail.Repository)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	defer closer.Close()

	commit, err := gitRepo.GetCommit(ctx, sha)
	if err != nil {
		ctx.NotFound()
		return
	}
	fullSHA := commit.ID.String()
	parsed := parseChangeMessage(commit.MessageUTF8())

	diffCommonOptions := gitdiff.DiffCommonOptions{AfterCommitID: fullSHA}
	diff, err := gitdiff.GetDiffForRender(ctx, detail.Repository.Link(), gitRepo, &gitdiff.DiffOptions{
		DiffCommonOptions: diffCommonOptions,
		MaxLines:          setting.Git.MaxGitDiffLines,
		MaxLineCharacters: setting.Git.MaxGitDiffLineCharacters,
		MaxFiles:          setting.Git.MaxGitDiffFiles,
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	stat, err := gitdiff.GetDiffShortStat(ctx, gitRepo, &diffCommonOptions)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	fileViews := make([]map[string]any, 0, len(diff.Files))
	for _, file := range diff.Files {
		fileViews = append(fileViews, map[string]any{
			"Name":      file.Name,
			"OldName":   file.OldName,
			"Label":     fileChangeLabel(file),
			"Addition":  file.Addition,
			"Deletion":  file.Deletion,
			"IsBin":     file.IsBin,
			"IsCreated": file.IsCreated,
			"IsDeleted": file.IsDeleted,
			"Sections":  file.Sections,
		})
	}

	authorName := ""
	committedUnix := int64(0)
	if commit.Author != nil {
		authorName = commit.Author.Name
		committedUnix = commit.Author.When.Unix()
	}

	versionID := int64(0)
	if version != nil {
		versionID = version.ID
	}

	ctx.Data["Title"] = parsed.Title
	ctx.Data["Product"] = detail.Product
	ctx.Data["CurrentVersion"] = version
	ctx.Data["CurrentVersionID"] = versionID
	ctx.Data["Change"] = parsed
	ctx.Data["SHA"] = fullSHA
	ctx.Data["ShortSHA"] = fullSHA
	if len(fullSHA) > 10 {
		ctx.Data["ShortSHA"] = fullSHA[:10]
	}
	ctx.Data["AuthorName"] = authorName
	ctx.Data["CommittedUnix"] = committedUnix
	if commit.Author != nil {
		ctx.Data["CommittedAt"] = commit.Author.When
	}
	ctx.Data["FileCount"] = stat.NumFiles
	ctx.Data["Addition"] = stat.TotalAddition
	ctx.Data["Deletion"] = stat.TotalDeletion
	ctx.Data["Files"] = fileViews
	bomChanges, bomErr := odm_service.ListBOMChangesByCommitSHA(ctx, versionID, fullSHA)
	if bomErr != nil {
		ctx.ServerErrorAuto(bomErr)
		return
	}
	ctx.Data["BOMChanges"] = bomChanges
	ctx.Data["BOMRows"], ctx.Data["BOMPager"] = paginateList(ctx, "product_change_detail", "bom_page", bomChanges)
	ctx.Data["BOMCount"] = len(bomChanges)
	ctx.Data["HistoryURL"] = changeHistoryURL(productID, versionID, 1)
	ctx.Data["ProductURL"] = fmt.Sprintf("%s/odm/products/%d", setting.AppSubURL, productID)
	if versionID > 0 {
		ctx.Data["ProductURL"] = fmt.Sprintf("%s/odm/products/%d?version_id=%d", setting.AppSubURL, productID, versionID)
	}
	ctx.HTML(http.StatusOK, tplProductChangeDetail)
}
