// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	audit_model "gitea.dev/models/audit"
	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/util"
	"gitea.dev/services/audit"
)

// IsManagementUser reports whether the account currently carries the
// management identity. The flag is read from the user row on every decision,
// so clearing it removes management-wide visibility immediately.
func IsManagementUser(doer *user_model.User) bool {
	return doer != nil && doer.ID > 0 && doer.IsManagement
}

// DataVisibilityOptions returns the four supported scopes in display order.
func DataVisibilityOptions() []string {
	return odm_model.DataVisibilityOptions
}

// DataVisibilityName returns the Chinese label of a scope.
func DataVisibilityName(visibility string) string {
	return odm_model.DataVisibilityName(visibility)
}

// defaultDataRightVisibility is the initial configuration created for existing
// main business objects. It is only a seed: initialization never rewrites a row
// an administrator already changed, and objects absent from this map get no
// configuration until one is added here in a later phase.
//
// The task's suggested list contained order (订单) and email (邮件), but the
// current source has no main order object and no email model, so they are not
// seeded. Sub objects are deliberately absent: they inherit their main object.
var defaultDataRightVisibility = map[string]string{
	"customer":        odm_model.DataVisibilityDepartment,
	"brand":           odm_model.DataVisibilityDepartment,
	"requirement":     odm_model.DataVisibilityTeam,
	"lead":            odm_model.DataVisibilityTeam,
	"project":         odm_model.DataVisibilityTeam,
	"project_task":    odm_model.DataVisibilityTeam,
	"product":         odm_model.DataVisibilityAll,
	"product_version": odm_model.DataVisibilityTeam,
	// material and supplier are base data (T33 D4): always visible, no seed.
}

// DataVisibilityChoice is one selectable scope on the data right page.
type DataVisibilityChoice struct {
	Value string
	Name  string
}

// SupportedDataVisibilities lists the scopes an object can really apply:
// management and all always, team and department only when the object has
// that relation. Base data has no selectable scope (T33 D4).
func SupportedDataVisibilities(code string) []DataVisibilityChoice {
	if IsBaseDataObject(code) {
		return nil
	}
	rule := dataScopeRules[code]
	choices := make([]DataVisibilityChoice, 0, 4)
	for _, visibility := range odm_model.DataVisibilityOptions {
		if (visibility == odm_model.DataVisibilityTeam && rule.Team == nil) ||
			(visibility == odm_model.DataVisibilityDepartment && rule.Department == nil) {
			continue
		}
		choices = append(choices, DataVisibilityChoice{Value: visibility, Name: odm_model.DataVisibilityName(visibility)})
	}
	return choices
}

func dataVisibilitySupported(code, visibility string) bool {
	for _, choice := range SupportedDataVisibilities(code) {
		if choice.Value == visibility {
			return true
		}
	}
	return false
}

// DataRightConfigView is one row of the admin data right page. Sub objects show
// the configuration they inherit; ConfigObjectCode is the main object that owns
// the actual row.
type DataRightConfigView struct {
	ID               int64
	ObjectCode       string
	ObjectName       string
	ObjectType       string
	ParentObjectCode string
	ParentObjectName string

	ConfigObjectCode string
	Inherited        bool

	Visibility     string
	VisibilityName string
	Enabled        bool

	// BaseData rows are fixed to all users and show no form (T33 D4).
	BaseData bool
	// Choices are the scopes the object supports.
	Choices []DataVisibilityChoice

	UpdatedBy     int64
	UpdatedByName string
	UpdatedAt     time.Time
}

// DataRightConfigPage is the admin page payload: configurable main objects and
// read-only sub objects that inherit from them.
type DataRightConfigPage struct {
	Main []*DataRightConfigView
	Sub  []*DataRightConfigView
}

// ListDataRightConfigs builds the admin page rows from the registration table
// and the configuration table. Only registered objects are shown.
func ListDataRightConfigs(ctx context.Context) (*DataRightConfigPage, error) {
	objects, _, err := odm_model.ListBusinessObjects(ctx, odm_model.BusinessObjectListOptions{
		Registered: "registered",
		Page:       1,
		PageSize:   1000,
	})
	if err != nil {
		return nil, err
	}
	configs, err := odm_model.ListDataRightConfigs(ctx)
	if err != nil {
		return nil, err
	}

	configByCode := make(map[string]*odm_model.DataRightConfig, len(configs))
	updatedByIDs := make([]int64, 0, len(configs))
	for _, config := range configs {
		configByCode[config.ObjectCode] = config
		if config.UpdatedBy > 0 {
			updatedByIDs = append(updatedByIDs, config.UpdatedBy)
		}
	}
	names, err := userDisplayNames(ctx, updatedByIDs)
	if err != nil {
		return nil, err
	}

	objectByCode := make(map[string]*odm_model.BusinessObject, len(objects))
	for _, object := range objects {
		objectByCode[object.Code] = object
	}

	page := &DataRightConfigPage{Main: []*DataRightConfigView{}, Sub: []*DataRightConfigView{}}
	for _, object := range objects {
		view := &DataRightConfigView{
			ObjectCode:       object.Code,
			ObjectName:       object.Name,
			ObjectType:       object.ObjectType,
			ParentObjectCode: object.ParentObjectCode,
			ConfigObjectCode: object.Code,
		}
		if parent := objectByCode[object.ParentObjectCode]; parent != nil {
			view.ParentObjectName = parent.Name
		}
		switch object.ObjectType {
		case odm_model.BusinessObjectTypeMain:
			applyDataRightConfig(view, configByCode[object.Code], names)
			view.BaseData, view.Choices = IsBaseDataObject(object.Code), SupportedDataVisibilities(object.Code)
			if view.BaseData {
				view.Visibility, view.VisibilityName = odm_model.DataVisibilityAll, "全员可见（基础资料）"
			}
			page.Main = append(page.Main, view)
		case odm_model.BusinessObjectTypeSub:
			// A sub object never owns a row: it always shows the main object's
			// configuration. A missing parent leaves it unconfigured.
			view.Inherited = true
			if parent := object.ParentObjectCode; parent != "" {
				view.ConfigObjectCode = parent
				applyDataRightConfig(view, configByCode[parent], names)
				if IsBaseDataObject(parent) {
					view.BaseData, view.Visibility, view.VisibilityName, view.Enabled = true, odm_model.DataVisibilityAll, "全员可见（基础资料）", true
				}
			}
			page.Sub = append(page.Sub, view)
		}
	}
	return page, nil
}

func applyDataRightConfig(view *DataRightConfigView, config *odm_model.DataRightConfig, names map[int64]string) {
	if config == nil {
		view.Visibility = ""
		view.VisibilityName = "未配置"
		return
	}
	view.ID = config.ID
	view.Visibility = config.Visibility
	view.VisibilityName = odm_model.DataVisibilityName(config.Visibility)
	view.Enabled = config.Enabled
	view.UpdatedBy = config.UpdatedBy
	view.UpdatedByName = names[config.UpdatedBy]
	view.UpdatedAt = config.UpdatedAt
}

func userDisplayNames(ctx context.Context, ids []int64) (map[int64]string, error) {
	result := make(map[int64]string, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	users := make([]*user_model.User, 0, len(ids))
	if err := db.GetEngine(ctx).Cols("id", "name", "full_name").In("id", ids).Find(&users); err != nil {
		return nil, fmt.Errorf("查询数据权限修改人失败: %w", err)
	}
	for _, user := range users {
		if user.FullName != "" {
			result[user.ID] = user.FullName
		} else {
			result[user.ID] = user.Name
		}
	}
	return result, nil
}

// UpdateDataRightConfig changes the visibility or enabled switch of one existing
// configuration. Administrators can only edit seeded rows: there is no create
// path, so a configuration can never point at an unregistered object.
func UpdateDataRightConfig(ctx context.Context, actor *user_model.User, id int64, visibility string, enabled bool) error {
	if actor == nil || actor.ID <= 0 || !actor.IsActive || actor.ProhibitLogin || !user_model.DoerIsSiteAdminFullAccess(actor) {
		return fmt.Errorf("仅系统管理员可以维护数据权限配置: %w", util.ErrPermissionDenied)
	}
	if id <= 0 {
		return fmt.Errorf("数据权限配置 ID 无效: %w", util.ErrInvalidArgument)
	}
	visibility = strings.TrimSpace(visibility)
	if !odm_model.IsValidDataVisibility(visibility) {
		return fmt.Errorf("数据可见范围必须为 management、team、department 或 all: %w", util.ErrInvalidArgument)
	}

	return db.WithTx(ctx, func(ctx context.Context) error {
		config := new(odm_model.DataRightConfig)
		has, err := db.GetEngine(ctx).ID(id).Get(config)
		if err != nil {
			return fmt.Errorf("查询数据权限配置失败: %w", err)
		}
		if !has {
			return fmt.Errorf("数据权限配置不存在: %w", util.ErrNotExist)
		}
		object, err := odm_model.GetBusinessObjectByCode(ctx, config.ObjectCode)
		if err != nil {
			return fmt.Errorf("数据权限配置关联的业务对象无效: %w", util.ErrInvalidArgument)
		}
		if object.ObjectType != odm_model.BusinessObjectTypeMain || !object.Registered {
			return fmt.Errorf("只能配置已注册的主业务对象: %w", util.ErrInvalidArgument)
		}
		if IsBaseDataObject(config.ObjectCode) {
			return fmt.Errorf("物料、供应商等基础资料固定全员可见，不提供可选范围: %w", util.ErrInvalidArgument)
		}
		if !dataVisibilitySupported(config.ObjectCode, visibility) {
			return fmt.Errorf("该业务对象没有对应的团队或部门归属，不支持所选可见范围: %w", util.ErrInvalidArgument)
		}

		before := map[string]any{"visibility": config.Visibility, "enabled": config.Enabled}
		if config.Visibility == visibility && config.Enabled == enabled {
			return nil
		}
		config.Visibility = visibility
		config.Enabled = enabled
		config.UpdatedBy = actor.ID
		if _, err := db.GetEngine(ctx).ID(id).
			Cols("visibility", "enabled", "updated_by").
			Update(config); err != nil {
			return fmt.Errorf("保存数据权限配置失败: %w", err)
		}
		audit.RecordAs(ctx, actor, audit_model.ODMDataRightConfigChange, nil,
			"object_code", config.ObjectCode,
			"before", before,
			"after", map[string]any{"visibility": visibility, "enabled": enabled},
		)
		return nil
	})
}

// InitializeDataRightConfigs seeds the initial configuration for registered
// main business objects. It is idempotent and never overwrites an existing row,
// so administrator changes survive restarts.
func InitializeDataRightConfigs(ctx context.Context) error {
	if !setting.InstallLock {
		return nil
	}

	codes := make([]string, 0, len(defaultDataRightVisibility))
	for code := range defaultDataRightVisibility {
		codes = append(codes, code)
	}
	sort.Strings(codes)

	created, skipped := 0, 0
	err := db.WithTx(ctx, func(ctx context.Context) error {
		for _, code := range codes {
			object, err := odm_model.GetBusinessObjectByCode(ctx, code)
			if err != nil {
				log.Warn("Data right initialization: object %s is not registered, skipped: %v", code, err)
				skipped++
				continue
			}
			if object.ObjectType != odm_model.BusinessObjectTypeMain || !object.Registered || !object.Enabled {
				skipped++
				continue
			}
			existing, err := odm_model.GetDataRightConfigByObjectCode(ctx, code)
			if err != nil {
				return err
			}
			if existing != nil {
				skipped++
				continue
			}
			if _, err := db.GetEngine(ctx).Insert(&odm_model.DataRightConfig{
				ObjectCode: code,
				Visibility: defaultDataRightVisibility[code],
				Enabled:    true,
			}); err != nil {
				return fmt.Errorf("初始化数据权限配置 %s 失败: %w", code, err)
			}
			created++
		}
		return nil
	})
	if err != nil {
		return err
	}
	if created > 0 {
		log.Info("Data right initialization: created %d, kept %d existing or unsupported objects", created, skipped)
	}
	return nil
}

// EffectiveDataRight is the configuration that applies to an object after
// inheritance. Sub objects resolve to their main object's row.
type EffectiveDataRight struct {
	ObjectCode       string
	ConfigObjectCode string
	Visibility       string
	Enabled          bool
	Inherited        bool
}

// ResolveDataRightConfig resolves the effective configuration of any registered
// object. It returns (nil, nil) when no configuration exists, leaving the
// caller free to fail closed. Sub objects can never bypass their main object.
func ResolveDataRightConfig(ctx context.Context, objectCode string) (*EffectiveDataRight, error) {
	objectCode = strings.TrimSpace(objectCode)
	if objectCode == "" {
		return nil, fmt.Errorf("业务对象编码不能为空: %w", util.ErrInvalidArgument)
	}

	object, err := odm_model.GetBusinessObjectByCode(ctx, objectCode)
	if err != nil {
		return nil, fmt.Errorf("业务对象不存在: %w", util.ErrNotExist)
	}
	if !object.Registered {
		return nil, fmt.Errorf("业务对象 %s 已取消注册: %w", objectCode, util.ErrNotExist)
	}

	configCode := object.Code
	inherited := false
	if object.ObjectType == odm_model.BusinessObjectTypeSub {
		if object.ParentObjectCode == "" {
			return nil, fmt.Errorf("子业务对象 %s 未声明所属主对象: %w", objectCode, util.ErrInvalidArgument)
		}
		configCode = object.ParentObjectCode
		inherited = true
	}

	config, err := odm_model.GetDataRightConfigByObjectCode(ctx, configCode)
	if err != nil {
		return nil, err
	}
	if config == nil {
		return nil, nil
	}
	return &EffectiveDataRight{
		ObjectCode:       object.Code,
		ConfigObjectCode: configCode,
		Visibility:       config.Visibility,
		Enabled:          config.Enabled,
		Inherited:        inherited,
	}, nil
}

// ErrDataRightConfigMissing marks an object whose visibility is not configured
// yet. Callers in the query-filtering phase must treat it as no access.
var ErrDataRightConfigMissing = errors.New("业务对象未配置数据权限")
