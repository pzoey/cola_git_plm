// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"

	"gitea.dev/models/organization"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
)

// GetSystemOrg returns the default system organization.
// All ODM business modules should use this helper instead of hardcoding an organization ID or name.
func GetSystemOrg(ctx context.Context) (*organization.Organization, error) {
	if setting.ODM.SystemOrgID > 0 {
		org, err := organization.GetOrgByID(ctx, setting.ODM.SystemOrgID)
		if err == nil {
			return org, nil
		}
		if !organization.IsErrOrgNotExist(err) {
			return nil, err
		}
		if setting.ODM.SystemOrgName == "" {
			return nil, err
		}
		log.Warn("System organization id=%d was not found, trying name=%s", setting.ODM.SystemOrgID, setting.ODM.SystemOrgName)
	}

	if setting.ODM.SystemOrgName != "" {
		return organization.GetOrgByName(ctx, setting.ODM.SystemOrgName)
	}

	return nil, fmt.Errorf("system organization is not configured: missing SYSTEM_ORG_ID and SYSTEM_ORG_NAME")
}

// CheckSystemOrg verifies that the configured default organization exists.
func CheckSystemOrg(ctx context.Context) error {
	if !setting.InstallLock {
		return nil
	}

	org, err := GetSystemOrg(ctx)
	if err != nil {
		return fmt.Errorf("system organization is not available (id=%d, name=%s): %w", setting.ODM.SystemOrgID, setting.ODM.SystemOrgName, err)
	}

	log.Info("System organization ready: id=%d name=%s", org.ID, org.Name)
	return nil
}

// IsSystemOrg reports whether org is the configured default system organization.
func IsSystemOrg(org *organization.Organization) bool {
	if org == nil {
		return false
	}
	if setting.ODM.SystemOrgID > 0 && org.ID == setting.ODM.SystemOrgID {
		return true
	}
	return setting.ODM.SystemOrgName != "" && org.Name == setting.ODM.SystemOrgName
}
