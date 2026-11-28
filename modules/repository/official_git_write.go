// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package repository

import (
	"context"
	"strings"

	repo_model "gitea.dev/models/repo"
	user_model "gitea.dev/models/user"
)

// EnvODMOfficialWrite marks a server-side ODM write in the Git hook environment.
// It is only set by OfficialPushingEnvironment when the request context was
// opened by an ODM workspace, version-branch or release path. External Git
// clients cannot set this variable through SSH or HTTP receive-pack.
const EnvODMOfficialWrite = "GITEA_ODM_OFFICIAL_WRITE"

type officialGitWriteContextKey struct{}

// ContextWithOfficialGitWrite marks this request as an official ODM Git write.
func ContextWithOfficialGitWrite(ctx context.Context) context.Context {
	return context.WithValue(ctx, officialGitWriteContextKey{}, true)
}

// IsOfficialGitWrite reports whether the context is an official ODM Git write.
func IsOfficialGitWrite(ctx context.Context) bool {
	v, _ := ctx.Value(officialGitWriteContextKey{}).(bool)
	return v
}

// OfficialPushingEnvironment is PushingEnvironment plus the official-write
// marker when the context was opened by an ODM write path.
func OfficialPushingEnvironment(ctx context.Context, doer *user_model.User, repo *repo_model.Repository) []string {
	env := PushingEnvironment(doer, repo)
	if IsOfficialGitWrite(ctx) {
		env = append(env, EnvODMOfficialWrite+"=1")
	}
	return env
}

// OfficialWriteFromEnv reports whether the hook process inherited the official
// ODM write marker. Only the values set by OfficialPushingEnvironment count.
func OfficialWriteFromEnv(value string) bool {
	switch strings.TrimSpace(strings.ToLower(value)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}
