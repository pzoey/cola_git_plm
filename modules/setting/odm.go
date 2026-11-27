// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package setting

// ODM holds system-level organization settings for Cola Git PLM.
var ODM = struct {
	SystemOrgID               int64
	SystemOrgName             string
	DisableCreateOrganization bool
	// EventExecutors limits the requirement/task event executors (T05) that
	// receive new events, by executor key. Empty means every registered
	// executor.
	EventExecutors []string
}{}

func loadODMFrom(rootCfg ConfigProvider) {
	sec := rootCfg.Section("odm")
	ODM.SystemOrgID = sec.Key("SYSTEM_ORG_ID").MustInt64(0)
	ODM.SystemOrgName = sec.Key("SYSTEM_ORG_NAME").MustString("")
	ODM.EventExecutors = sec.Key("EVENT_EXECUTORS").Strings(",")

	// After the default organization exists, no additional organizations can be created.
	// The zero-value remains false when this loader is not used, so existing unit tests stay unchanged.
	if sec.HasKey("DISABLE_CREATE_ORGANIZATION") {
		ODM.DisableCreateOrganization = sec.Key("DISABLE_CREATE_ORGANIZATION").MustBool(true)
	} else {
		ODM.DisableCreateOrganization = ODM.SystemOrgID > 0 || ODM.SystemOrgName != ""
	}

	if ODM.DisableCreateOrganization {
		Service.Explore.DisableOrganizationsPage = true
		Admin.DisableRegularOrgCreation = true
	}
}

// ApplySystemOrg updates in-memory system organization settings.
// Call this after an existing organization is bound, so the current process
// matches a completed [odm] configuration.
func ApplySystemOrg(id int64, name string) {
	ODM.SystemOrgID = id
	ODM.SystemOrgName = name
	ODM.DisableCreateOrganization = true
	Service.Explore.DisableOrganizationsPage = true
	Admin.DisableRegularOrgCreation = true
}
