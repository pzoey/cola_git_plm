// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"gitea.dev/models/db"
	"gitea.dev/models/organization"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
	"gitea.dev/modules/optional"
	"gitea.dev/modules/setting"
	user_service "gitea.dev/services/user"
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

// CheckSystemOrg verifies that the default organization is bound and available.
// For an upgraded installation that already has exactly one organization,
// it binds that organization and writes the [odm] settings. It does not guess
// when more than one organization exists.
func CheckSystemOrg(ctx context.Context) error {
	if !setting.InstallLock {
		return nil
	}

	org, err := EnsureSystemOrg(ctx)
	if err != nil {
		return err
	}

	log.Info("System organization ready: id=%d name=%s", org.ID, org.Name)

	rows, listErr := ListProductReposOutsideSystemOrg(ctx)
	if listErr != nil {
		log.Warn("Unable to check product repository owners: %v", listErr)
		return nil
	}
	if len(rows) > 0 {
		log.Warn("Found %d product repository(ies) not owned by the system organization. Run `gitea doctor check --run odm-migrate-product-repos --fix` to transfer them with the native repository transfer.", len(rows))
	}
	return nil
}

// EnsureSystemOrg binds the default organization for the current installation.
// New installs already persist SYSTEM_ORG_ID and SYSTEM_ORG_NAME during setup.
// Old installs without those keys are compatible when exactly one organization exists.
func EnsureSystemOrg(ctx context.Context) (*organization.Organization, error) {
	if !setting.InstallLock {
		return nil, fmt.Errorf("系统尚未完成安装，无法绑定系统组织")
	}

	if setting.ODM.SystemOrgID > 0 || setting.ODM.SystemOrgName != "" {
		org, err := GetSystemOrg(ctx)
		if err != nil {
			return nil, fmt.Errorf("已配置的系统组织无法使用（SYSTEM_ORG_ID=%d，SYSTEM_ORG_NAME=%q）：%w。请检查 app.ini 的 [odm] 配置是否与数据库中已有组织一致。不要重新初始化数据库，也不要删除或重建现有组织、用户和仓库", setting.ODM.SystemOrgID, setting.ODM.SystemOrgName, err)
		}
		if setting.ODM.SystemOrgID != org.ID || setting.ODM.SystemOrgName != org.Name {
			if err := bindSystemOrg(org); err != nil {
				return nil, err
			}
		} else if !setting.ODM.DisableCreateOrganization {
			setting.ApplySystemOrg(org.ID, org.Name)
		}
		return org, nil
	}

	orgs, err := listAllOrganizations(ctx)
	if err != nil {
		return nil, fmt.Errorf("读取已有组织失败：%w", err)
	}

	switch len(orgs) {
	case 0:
		return nil, fmt.Errorf("系统组织尚未绑定。当前数据库中没有组织，且 app.ini 未配置 SYSTEM_ORG_ID / SYSTEM_ORG_NAME。新安装请通过安装程序创建默认组织；已有实例请确认数据库未被重新初始化，然后在 [odm] 中填写系统组织后重启")
	case 1:
		org := orgs[0]
		if err := bindSystemOrg(org); err != nil {
			return nil, err
		}
		log.Info("Bound the only existing organization as the system organization: id=%d name=%s", org.ID, org.Name)
		return org, nil
	default:
		var b strings.Builder
		for _, org := range orgs {
			fmt.Fprintf(&b, "\n  - ID=%d 名称=%s", org.ID, org.Name)
		}
		return nil, fmt.Errorf("系统组织尚未绑定，且数据库中存在多个组织，已拒绝自动选择：%s\n请在 app.ini 的 [odm] 中明确设置 SYSTEM_ORG_ID 和 SYSTEM_ORG_NAME 后重启。不要重新初始化数据库，也不要删除或重建现有组织、用户和仓库", b.String())
	}
}

func bindSystemOrg(org *organization.Organization) error {
	if err := persistSystemOrgConfig(org); err != nil {
		return fmt.Errorf("识别到组织 %s（ID=%d），但写入 app.ini 失败：%w。请手动在 [odm] 中设置 SYSTEM_ORG_ID=%d 和 SYSTEM_ORG_NAME=%s 后重启", org.Name, org.ID, err, org.ID, org.Name)
	}
	setting.ApplySystemOrg(org.ID, org.Name)
	return nil
}

func persistSystemOrgConfig(org *organization.Organization) error {
	if setting.CfgProvider == nil {
		return fmt.Errorf("配置文件尚未加载")
	}
	saveCfg, err := setting.CfgProvider.PrepareSaving()
	if err != nil {
		return err
	}
	sec := saveCfg.Section("odm")
	sec.Key("SYSTEM_ORG_ID").SetValue(strconv.FormatInt(org.ID, 10))
	sec.Key("SYSTEM_ORG_NAME").SetValue(org.Name)
	sec.Key("DISABLE_CREATE_ORGANIZATION").SetValue("true")
	return saveCfg.Save()
}

func listAllOrganizations(ctx context.Context) ([]*organization.Organization, error) {
	orgs := make([]*organization.Organization, 0)
	err := db.GetEngine(ctx).
		Where("`type` = ?", user_model.UserTypeOrganization).
		Asc("id").
		Find(&orgs)
	if err != nil {
		return nil, err
	}
	return orgs, nil
}

// RenameSystemOrg changes the system organization's login name and display name
// through Gitea's official user rename and update paths, then writes the new
// name back to the [odm] section of app.ini. Repository owner names, redirects
// and the on-disk repository directory are updated together. The organization
// ID is unchanged.
func RenameSystemOrg(ctx context.Context, newName, newFullName string) (*organization.Organization, error) {
	newName = strings.TrimSpace(newName)
	newFullName = strings.TrimSpace(newFullName)
	if newName == "" {
		return nil, fmt.Errorf("组织代码不能为空")
	}

	org, err := GetSystemOrg(ctx)
	if err != nil {
		return nil, err
	}

	orgUser := org.AsUser()
	if newName != orgUser.Name {
		doer, err := user_model.GetAdminUser(ctx)
		if err != nil {
			return nil, fmt.Errorf("无法获取管理员账号以执行组织重命名：%w", err)
		}
		if err := user_service.RenameUser(ctx, orgUser, newName, doer); err != nil {
			return nil, fmt.Errorf("重命名系统组织失败（%s → %s）：%w", org.Name, newName, err)
		}
	}

	if newFullName != orgUser.FullName {
		if err := user_service.UpdateUser(ctx, orgUser, &user_service.UpdateOptions{
			FullName: optional.Some(newFullName),
		}); err != nil {
			return nil, fmt.Errorf("更新系统组织名称失败：%w", err)
		}
	}

	org, err = organization.GetOrgByID(ctx, org.ID)
	if err != nil {
		return nil, err
	}
	if err := bindSystemOrg(org); err != nil {
		return nil, err
	}
	return org, nil
}
