// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/optional"
	"gitea.dev/modules/util"
)

var ErrCustomerImportPermission = fmt.Errorf("无权导入客户数据")

const (
	// Preview statuses describe what the execute step will do with a row.
	CustomerImportPlanCreate  = "create"
	CustomerImportPlanExists  = "exists"
	CustomerImportPlanInvalid = "invalid"

	customerImportDefaultPageSize = 500
)

// CanImportCustomers limits the import to customer master-data administrators:
// the wizard writes customer records in bulk and must not be open to every
// user who can create a single customer.
func CanImportCustomers(actor *user_model.User) bool {
	return CanManageCustomerTeam(actor)
}

func ensureCanImport(ctx context.Context, actor *user_model.User) error {
	if actor == nil || actor.ID <= 0 {
		return ErrCustomerImportPermission
	}
	current, err := user_model.GetUserByID(ctx, actor.ID)
	if err != nil {
		if user_model.IsErrUserNotExist(err) {
			return ErrCustomerImportPermission
		}
		return err
	}
	if !CanImportCustomers(current) {
		return ErrCustomerImportPermission
	}
	return nil
}

// CustomerImportPreviewRow is one parsed source row plus the decision of the
// wizard. Nothing is written to odm_customer before the execute step.
type CustomerImportPreviewRow struct {
	RowNo        int
	Raw          map[string]string
	Values       map[string]string
	Status       string
	Message      string
	Warnings     []string
	CustomerID   int64
	CustomerCode string
	CustomerName string
	ExternalID   string
	OwnerRaw     string
	OwnerID      int64
	OwnerName    string
	ParentRaw    string
	ParentName   string
}

// CustomerImportOwner is one distinct owner value of the file. Unmatched values
// need a manual choice; the original system user id is never written.
type CustomerImportOwner struct {
	Name     string
	UserID   int64
	UserName string
}

// CustomerImportPreview is the payload of the wizard preview page.
type CustomerImportPreview struct {
	Batch        *odm_model.CustomerImportBatch
	Headers      []string
	Mapping      map[string]string
	Rows         []*CustomerImportPreviewRow
	Fields       []CustomerImportField
	Owners       []*CustomerImportOwner
	UserOptions  []*user_model.User
	CreateCount  int
	ExistsCount  int
	InvalidCount int
	TotalRows    int
}

// CustomerImportResult is the payload of the result page.
type CustomerImportResult struct {
	Batch *odm_model.CustomerImportBatch
	Rows  []*odm_model.CustomerImportRow
}

// importDictionary resolves dictionary labels to item keys so an import keeps
// using the same keys as the pages, and unmatched values stay readable.
type importDictionary struct {
	byLabel map[string]map[string]string
	keys    map[string]map[string]bool
}

func loadImportDictionary(ctx context.Context) (*importDictionary, error) {
	all, err := odm_model.ListAllDictItems(ctx)
	if err != nil {
		return nil, err
	}
	dict := &importDictionary{
		byLabel: make(map[string]map[string]string, len(all)),
		keys:    make(map[string]map[string]bool, len(all)),
	}
	for dictType, items := range all {
		labels := make(map[string]string, len(items))
		keys := make(map[string]bool, len(items))
		for _, item := range items {
			keys[strings.ToLower(item.ItemKey)] = true
			labels[normalizeImportValue(item.ItemName)] = item.ItemKey
		}
		dict.byLabel[dictType] = labels
		dict.keys[dictType] = keys
	}
	return dict, nil
}

// resolve maps a label or an item key to the stored item key. Unknown values are
// returned trimmed and reported as a warning by the caller.
func (dict *importDictionary) resolve(dictType, raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", true
	}
	if keys := dict.keys[dictType]; keys != nil && keys[strings.ToLower(raw)] {
		return raw, true
	}
	if labels := dict.byLabel[dictType]; labels != nil {
		if key, ok := labels[normalizeImportValue(raw)]; ok {
			return key, true
		}
	}
	return raw, false
}

func normalizeImportValue(raw string) string {
	raw = strings.TrimSpace(strings.ToLower(raw))
	return strings.NewReplacer(" ", "", "\u3000", "", "　", "").Replace(raw)
}

// StartCustomerImport parses an uploaded file, stores the batch and its raw rows,
// and returns the batch for the preview page. The same file may be uploaded
// again only after a completed batch is not found; a re-upload always creates a
// new batch and never writes customers before confirmation.
func StartCustomerImport(ctx context.Context, actor *user_model.User, fileName string, data []byte) (*odm_model.CustomerImportBatch, error) {
	if err := ensureCanImport(ctx, actor); err != nil {
		return nil, err
	}
	fileName = strings.TrimSpace(fileName)
	if fileName == "" {
		return nil, fmt.Errorf("请选择要导入的文件")
	}
	sum := sha256.Sum256(data)
	fileHash := hex.EncodeToString(sum[:])
	existing, err := odm_model.FindCompletedImportBatchByHash(ctx, fileHash)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, fmt.Errorf("该文件已于 %s 导入过（批次 %s），请勿重复导入", existing.CreatedAt.Format("2006-01-02 15:04"), existing.BatchNo)
	}

	headers, records, err := parseCustomerImportFile(fileName, data)
	if err != nil {
		return nil, err
	}
	mapping := autoMapCustomerHeaders(headers)
	mappingJSON, err := json.Marshal(mapping)
	if err != nil {
		return nil, err
	}

	batch := &odm_model.CustomerImportBatch{
		BatchNo:      "CI" + time.Now().Format("20060102150405") + util.CryptoRandomString(6),
		FileName:     fileName,
		FileSize:     int64(len(data)),
		FileHash:     fileHash,
		OperatorID:   actor.ID,
		OperatorName: actor.Name,
		MappingJSON:  string(mappingJSON),
		Status:       odm_model.CustomerImportStatusDraft,
		TotalRows:    len(records),
	}
	rows := make([]*odm_model.CustomerImportRow, 0, len(records))
	for index, record := range records {
		raw, err := json.Marshal(record)
		if err != nil {
			return nil, err
		}
		rows = append(rows, &odm_model.CustomerImportRow{
			RowNo:        index + 1,
			RawData:      string(raw),
			ExternalID:   fieldValueOf(record, mapping, "external_id"),
			CustomerCode: fieldValueOf(record, mapping, "customer_code"),
			CustomerName: fieldValueOf(record, mapping, "customer_name"),
			Status:       odm_model.CustomerImportRowPending,
		})
	}

	if err := db.WithTx(ctx, func(ctx context.Context) error {
		if err := odm_model.CreateCustomerImportBatch(ctx, batch); err != nil {
			return err
		}
		for _, row := range rows {
			row.BatchID = batch.ID
		}
		return odm_model.CreateCustomerImportRows(ctx, rows)
	}); err != nil {
		return nil, err
	}
	return batch, nil
}

// GetCustomerImportBatchForUser loads a batch of the caller (or any batch for a
// system administrator) and rejects the batches of other operators.
func GetCustomerImportBatchForUser(ctx context.Context, actor *user_model.User, batchNo string) (*odm_model.CustomerImportBatch, error) {
	if err := ensureCanImport(ctx, actor); err != nil {
		return nil, err
	}
	batch, err := odm_model.GetCustomerImportBatchByNo(ctx, batchNo)
	if err != nil {
		return nil, err
	}
	if batch.OperatorID != actor.ID && !actor.IsAdmin {
		return nil, fmt.Errorf("该导入批次属于其他操作人")
	}
	return batch, nil
}

// GetCustomerImportPreview rebuilds the preview from the stored file rows and the
// saved mapping. It never writes customers.
func GetCustomerImportPreview(ctx context.Context, actor *user_model.User, batchNo string) (*CustomerImportPreview, error) {
	batch, err := GetCustomerImportBatchForUser(ctx, actor, batchNo)
	if err != nil {
		return nil, err
	}
	rows, err := odm_model.ListCustomerImportRows(ctx, batch.ID, customerImportMaxRows)
	if err != nil {
		return nil, err
	}
	return buildCustomerImportPreview(ctx, batch, rows)
}

// SaveCustomerImportMapping stores the confirmed column mapping and owner
// choices and returns the recomputed preview.
func SaveCustomerImportMapping(ctx context.Context, actor *user_model.User, batchNo string, mapping map[string]string, ownerMap map[string]int64) (*CustomerImportPreview, error) {
	batch, err := GetCustomerImportBatchForUser(ctx, actor, batchNo)
	if err != nil {
		return nil, err
	}
	if batch.Status != odm_model.CustomerImportStatusDraft {
		return nil, fmt.Errorf("该批次已执行，不能修改字段匹配")
	}
	rows, err := odm_model.ListCustomerImportRows(ctx, batch.ID, customerImportMaxRows)
	if err != nil {
		return nil, err
	}
	headers := headersOfRows(rows)
	cleanMapping, err := normalizeCustomerImportMapping(headers, mapping)
	if err != nil {
		return nil, err
	}
	if err := validateOwnerMap(ctx, ownerMap); err != nil {
		return nil, err
	}

	mappingJSON, err := json.Marshal(cleanMapping)
	if err != nil {
		return nil, err
	}
	ownerJSON, err := json.Marshal(ownerMap)
	if err != nil {
		return nil, err
	}
	batch.MappingJSON = string(mappingJSON)
	batch.OwnerMapJSON = string(ownerJSON)
	if err := odm_model.UpdateCustomerImportBatch(ctx, batch); err != nil {
		return nil, err
	}
	return buildCustomerImportPreview(ctx, batch, rows)
}

// normalizeCustomerImportMapping drops headers that are not in the file and
// rejects one target field matched by two columns.
func normalizeCustomerImportMapping(headers []string, mapping map[string]string) (map[string]string, error) {
	known := make(map[string]bool, len(headers))
	for _, header := range headers {
		known[header] = true
	}
	clean := make(map[string]string, len(mapping))
	used := make(map[string]string, len(mapping))
	for header, fieldKey := range mapping {
		header, fieldKey = strings.TrimSpace(header), strings.TrimSpace(fieldKey)
		if fieldKey == "" || !known[header] {
			continue
		}
		field, ok := customerImportFieldByKey(fieldKey)
		if !ok {
			return nil, fmt.Errorf("未知的导入字段: %s", fieldKey)
		}
		if other, ok := used[fieldKey]; ok && other != header {
			return nil, fmt.Errorf("字段「%s」被「%s」和「%s」同时匹配，请只保留一个", field.Label, other, header)
		}
		used[fieldKey] = header
		clean[header] = fieldKey
	}
	if _, ok := used["customer_code"]; !ok {
		return nil, fmt.Errorf("必须为「客户编码」选择一列")
	}
	if _, ok := used["customer_name"]; !ok {
		return nil, fmt.Errorf("必须为「客户名称」选择一列")
	}
	return clean, nil
}

func validateOwnerMap(ctx context.Context, ownerMap map[string]int64) error {
	for name, userID := range ownerMap {
		if userID < 0 {
			return fmt.Errorf("负责人「%s」的选择不正确", name)
		}
		if userID == 0 {
			continue
		}
		if err := validateCustomerOwner(ctx, userID); err != nil {
			return fmt.Errorf("负责人「%s」：%w", name, err)
		}
	}
	return nil
}

func headersOfRows(rows []*odm_model.CustomerImportRow) []string {
	seen := make(map[string]bool)
	headers := make([]string, 0, 16)
	for _, row := range rows {
		raw := decodeImportRow(row)
		for header := range raw {
			if seen[header] {
				continue
			}
			seen[header] = true
			headers = append(headers, header)
		}
	}
	sortStrings(headers)
	return headers
}

func decodeImportRow(row *odm_model.CustomerImportRow) map[string]string {
	raw := make(map[string]string)
	if row == nil || row.RawData == "" {
		return raw
	}
	_ = json.Unmarshal([]byte(row.RawData), &raw)
	return raw
}

// loadImportMapping decodes the stored header -> field mapping.
func loadImportMapping(batch *odm_model.CustomerImportBatch) map[string]string {
	mapping := make(map[string]string)
	if batch == nil || batch.MappingJSON == "" {
		return mapping
	}
	_ = json.Unmarshal([]byte(batch.MappingJSON), &mapping)
	return mapping
}

func loadImportOwnerMap(batch *odm_model.CustomerImportBatch) map[string]int64 {
	ownerMap := make(map[string]int64)
	if batch == nil || batch.OwnerMapJSON == "" {
		return ownerMap
	}
	_ = json.Unmarshal([]byte(batch.OwnerMapJSON), &ownerMap)
	return ownerMap
}

func fieldValueOf(raw map[string]string, mapping map[string]string, fieldKey string) string {
	for header, key := range mapping {
		if key == fieldKey {
			return strings.TrimSpace(raw[header])
		}
	}
	return ""
}

// customerImportPlanRow is the internal decision of one row.
type customerImportPlanRow struct {
	Row        *odm_model.CustomerImportRow
	Values     map[string]string
	Input      CustomerInput
	ExternalID string
	OwnerRaw   string
	OwnerID    int64
	OwnerName  string
	ParentRaw  string
	ParentName string
	Status     string
	Message    string
	Warnings   []string
}

func buildCustomerImportPreview(ctx context.Context, batch *odm_model.CustomerImportBatch, rows []*odm_model.CustomerImportRow) (*CustomerImportPreview, error) {
	mapping := loadImportMapping(batch)
	ownerMap := loadImportOwnerMap(batch)
	plans, owners, err := buildCustomerImportPlan(ctx, rows, mapping, ownerMap)
	if err != nil {
		return nil, err
	}
	users, err := listImportUserOptions(ctx)
	if err != nil {
		return nil, err
	}

	preview := &CustomerImportPreview{
		Batch:       batch,
		Headers:     headersOfRows(rows),
		Mapping:     mapping,
		Fields:      CustomerImportFields,
		Owners:      owners,
		UserOptions: users,
		TotalRows:   len(rows),
	}
	for _, plan := range plans {
		preview.Rows = append(preview.Rows, &CustomerImportPreviewRow{
			RowNo:        plan.Row.RowNo,
			Raw:          decodeImportRow(plan.Row),
			Values:       plan.Values,
			Status:       plan.Status,
			Message:      plan.Message,
			Warnings:     plan.Warnings,
			CustomerID:   plan.Row.CustomerID,
			CustomerCode: plan.Input.CustomerCode,
			CustomerName: plan.Input.CustomerName,
			ExternalID:   plan.ExternalID,
			OwnerRaw:     plan.OwnerRaw,
			OwnerID:      plan.OwnerID,
			OwnerName:    plan.OwnerName,
			ParentRaw:    plan.ParentRaw,
			ParentName:   plan.ParentName,
		})
		switch plan.Status {
		case CustomerImportPlanCreate:
			preview.CreateCount++
		case CustomerImportPlanExists:
			preview.ExistsCount++
		default:
			preview.InvalidCount++
		}
	}
	return preview, nil
}

// buildCustomerImportPlan decides, per row, whether the import creates a
// customer, skips a duplicate or reports a validation error. It is used by both
// the preview and the execute step so the confirmation matches the write.
func buildCustomerImportPlan(ctx context.Context, rows []*odm_model.CustomerImportRow, mapping map[string]string, ownerMap map[string]int64) ([]*customerImportPlanRow, []*CustomerImportOwner, error) {
	dict, err := loadImportDictionary(ctx)
	if err != nil {
		return nil, nil, err
	}
	owners := make([]*CustomerImportOwner, 0, 8)
	ownerIndex := make(map[string]*CustomerImportOwner, 8)
	plans := make([]*customerImportPlanRow, 0, len(rows))
	seenCode := make(map[string]int, len(rows))
	seenName := make(map[string]int, len(rows))

	for _, row := range rows {
		raw := decodeImportRow(row)
		plan := &customerImportPlanRow{
			Row:      row,
			Values:   make(map[string]string, 8),
			Status:   CustomerImportPlanCreate,
			Warnings: []string{},
		}
		value := func(key string) string { return fieldValueOf(raw, mapping, key) }
		for _, field := range CustomerImportFields {
			plan.Values[field.Key] = value(field.Key)
		}

		input := CustomerInput{
			CustomerCode:      value("customer_code"),
			CustomerName:      value("customer_name"),
			CustomerShortName: value("customer_short_name"),
			CooperationStatus: value("cooperation_status"),
			Market:            value("market"),
			Scale:             value("scale"),
			Country:           value("country"),
			Province:          value("province"),
			City:              value("city"),
			Address:           value("address"),
			Website:           value("website"),
			ContactName:       value("contact_name"),
			ContactPhone:      value("contact_phone"),
			ContactEmail:      value("contact_email"),
			MajorSuppliers:    value("major_suppliers"),
			Remark:            value("remark"),
			Status:            "enabled",
		}
		plan.ExternalID = value("external_id")
		plan.OwnerRaw = value("owner")
		plan.ParentRaw = value("parent")

		input.CustomerType = dict.resolveInto(odm_model.DictCustomerType, value("customer_type"), "客户类型", &plan.Warnings)
		input.CustomerNature = dict.resolveInto(odm_model.DictCustomerNature, value("customer_nature"), "客户性质", &plan.Warnings)
		input.Industry = dict.resolveInto(odm_model.DictIndustry, value("industry"), "所属行业", &plan.Warnings)
		input.CustomerLevel = dict.resolveInto(odm_model.DictCustomerLevel, value("customer_level"), "客户等级", &plan.Warnings)
		input.EnterpriseScale = dict.resolveInto(odm_model.DictEnterpriseScale, value("enterprise_scale"), "企业规模", &plan.Warnings)
		input.Source = dict.resolveInto(odm_model.DictCustomerSource, value("source"), "客户来源", &plan.Warnings)
		input.SalesRegion = dict.resolveInto(odm_model.DictSalesRegion, value("sales_region"), "销售区域", &plan.Warnings)
		input.MajorPurchaseCategories = dict.resolveMulti(odm_model.DictProductCategory, value("major_purchase_categories"), "主要采购类别", &plan.Warnings)

		if rawStatus := strings.ToLower(value("status")); rawStatus != "" {
			switch rawStatus {
			case "启用", "正常", "合作中", "enabled", "active":
				input.Status = "enabled"
			case "停用", "禁用", "不合作", "disabled", "inactive":
				input.Status = "disabled"
			default:
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("状态「%s」无法识别，按启用导入", value("status")))
			}
		}

		if rawOwner := plan.OwnerRaw; rawOwner != "" {
			owner := ownerIndex[rawOwner]
			if owner == nil {
				owner = &CustomerImportOwner{Name: rawOwner}
				if override, ok := ownerMap[rawOwner]; ok && override >= 0 {
					owner.UserID = override
				} else if user, err := matchImportOwner(ctx, rawOwner); err != nil {
					return nil, nil, err
				} else if user != nil {
					owner.UserID, owner.UserName = user.ID, user.Name
				}
				ownerIndex[rawOwner] = owner
				owners = append(owners, owner)
			}
			plan.OwnerID = owner.UserID
			plan.OwnerName = owner.UserName
			if owner.UserID == 0 {
				plan.Warnings = append(plan.Warnings, "负责人「"+rawOwner+"」未匹配到系统用户，导入后为空，请人工补填")
			}
		}

		if plan.ParentRaw != "" {
			if parent, err := odm_model.FindCustomerByCodeOrName(ctx, plan.ParentRaw, plan.ParentRaw); err != nil {
				return nil, nil, err
			} else if parent != nil {
				input.ParentID = parent.ID
				plan.ParentName = parent.CustomerName
			} else {
				plan.Warnings = append(plan.Warnings, "上级客户「"+plan.ParentRaw+"」未找到，导入后暂不关联")
			}
		}

		var valueErr error
		if input.AnnualRevenueFen, valueErr = parseImportAmountFen(value("annual_revenue")); valueErr != nil {
			plan.Status, plan.Message = CustomerImportPlanInvalid, "年营业额："+valueErr.Error()
		}
		if plan.Status == CustomerImportPlanCreate {
			if input.AnnualPurchaseAmountFen, valueErr = parseImportAmountFen(value("annual_purchase_amount")); valueErr != nil {
				plan.Status, plan.Message = CustomerImportPlanInvalid, "年采购金额："+valueErr.Error()
			}
		}
		if plan.Status == CustomerImportPlanCreate {
			if input.EmployeeCount, valueErr = parseImportQuantity(value("employee_count")); valueErr != nil {
				plan.Status, plan.Message = CustomerImportPlanInvalid, "员工人数："+valueErr.Error()
			}
		}
		if plan.Status == CustomerImportPlanCreate {
			if input.AnnualPurchaseQuantity, valueErr = parseImportQuantity(value("annual_purchase_quantity")); valueErr != nil {
				plan.Status, plan.Message = CustomerImportPlanInvalid, "年采购数量："+valueErr.Error()
			}
		}
		if plan.Status == CustomerImportPlanCreate {
			if input.CooperationYears, valueErr = parseImportQuantity(value("cooperation_years")); valueErr != nil {
				plan.Status, plan.Message = CustomerImportPlanInvalid, "合作年限："+valueErr.Error()
			}
		}
		input.OwnerID = plan.OwnerID
		input.normalize()

		if plan.Status == CustomerImportPlanCreate {
			if err := input.Validate(true); err != nil {
				plan.Status, plan.Message = CustomerImportPlanInvalid, err.Error()
			}
		}
		if plan.Status == CustomerImportPlanCreate && len(input.CustomerCode) > 100 {
			plan.Status, plan.Message = CustomerImportPlanInvalid, "客户编码不能超过 100 个字符"
		}

		if plan.Status == CustomerImportPlanCreate {
			if firstRow, ok := seenCode[strings.ToLower(input.CustomerCode)]; ok {
				plan.Status, plan.Message = CustomerImportPlanExists, fmt.Sprintf("文件第 %d 行已有相同客户编码，本行跳过", firstRow)
			} else if firstRow, ok := seenName[strings.ToLower(input.CustomerName)]; ok {
				plan.Status, plan.Message = CustomerImportPlanExists, fmt.Sprintf("文件第 %d 行已有相同客户名称，本行跳过", firstRow)
			} else {
				seenCode[strings.ToLower(input.CustomerCode)] = row.RowNo
				seenName[strings.ToLower(input.CustomerName)] = row.RowNo
			}
		}

		if plan.Status == CustomerImportPlanCreate {
			existing, err := findImportDuplicate(ctx, plan.ExternalID, input.CustomerCode, input.CustomerName)
			if err != nil {
				return nil, nil, err
			}
			if existing != nil {
				plan.Status = CustomerImportPlanExists
				plan.Message = "系统中已存在该客户（" + existing.CustomerName + "），跳过不重复创建"
				row.CustomerID = existing.ID
				plan.Row.CustomerID = existing.ID
			}
		}

		plan.Input = input
		plans = append(plans, plan)
	}

	// Manual owner choices that were made in the preview are persisted, so the
	// result stays reproducible even if the user search changes later.
	return plans, owners, nil
}

func (dict *importDictionary) resolveInto(dictType, raw, label string, warnings *[]string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	key, ok := dict.resolve(dictType, raw)
	if !ok {
		*warnings = append(*warnings, fmt.Sprintf("%s「%s」不在字典中，已按原值保存", label, raw))
	}
	return key
}

func (dict *importDictionary) resolveMulti(dictType, raw, label string, warnings *[]string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		switch r {
		case ',', '，', '、', ';', '；', '/', '|':
			return true
		}
		return false
	})
	keys := make([]string, 0, len(parts))
	unknown := make([]string, 0, 2)
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key, ok := dict.resolve(dictType, part)
		if !ok {
			unknown = append(unknown, part)
		}
		keys = append(keys, key)
	}
	if len(unknown) > 0 {
		*warnings = append(*warnings, fmt.Sprintf("%s中的「%s」不在字典中，已按原值保存", label, strings.Join(unknown, "、")))
	}
	return odm_model.NormalizeMultiValue(strings.Join(keys, ","))
}

// findImportDuplicate looks up an existing customer by external id, then code,
// then name. The external id mapping wins because it survives renames.
func findImportDuplicate(ctx context.Context, externalID, code, name string) (*odm_model.Customer, error) {
	if externalID != "" {
		if customer, err := odm_model.GetCustomerByExternalID(ctx, odm_model.CustomerExternalSourceLegacy, externalID); err != nil {
			return nil, err
		} else if customer != nil {
			return customer, nil
		}
	}
	if code != "" {
		if customer, err := odm_model.GetCustomerByCode(ctx, code); err != nil {
			return nil, err
		} else if customer != nil {
			return customer, nil
		}
	}
	if name != "" {
		return odm_model.GetCustomerByNameIgnoreCase(ctx, name)
	}
	return nil, nil
}

// matchImportOwner matches the original owner text against PLM users by full
// name, login name or email. The original system user id is never used.
func matchImportOwner(ctx context.Context, raw string) (*user_model.User, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	users, _, err := user_model.SearchUsers(ctx, user_model.SearchUserOptions{
		Keyword:       raw,
		Types:         []user_model.UserType{user_model.UserTypeIndividual},
		IsActive:      optionalTrue(),
		SearchByEmail: true,
		ListOptions:   db.ListOptions{Page: 1, PageSize: 10},
	})
	if err != nil {
		return nil, fmt.Errorf("匹配负责人失败: %w", err)
	}
	for _, candidate := range users {
		if strings.EqualFold(candidate.Name, raw) ||
			strings.EqualFold(candidate.FullName, raw) ||
			strings.EqualFold(candidate.Email, raw) {
			return candidate, nil
		}
	}
	return nil, nil
}

// listImportUserOptions powers the manual owner dropdown of the preview page.
func listImportUserOptions(ctx context.Context) ([]*user_model.User, error) {
	users, _, err := user_model.SearchUsers(ctx, user_model.SearchUserOptions{
		Types:       []user_model.UserType{user_model.UserTypeIndividual},
		IsActive:    optionalTrue(),
		OrderBy:     db.SearchOrderByAlphabetically,
		ListOptions: db.ListOptions{Page: 1, PageSize: customerImportDefaultPageSize},
	})
	if err != nil {
		return nil, fmt.Errorf("读取用户列表失败: %w", err)
	}
	return users, nil
}

// ExecuteCustomerImport writes the confirmed preview in one transaction. Rows
// that are duplicates or invalid are recorded with their reason instead of
// aborting the whole batch; a database error rolls everything back.
func ExecuteCustomerImport(ctx context.Context, actor *user_model.User, batchNo string) (*CustomerImportResult, error) {
	batch, err := GetCustomerImportBatchForUser(ctx, actor, batchNo)
	if err != nil {
		return nil, err
	}
	if batch.Status != odm_model.CustomerImportStatusDraft {
		return nil, fmt.Errorf("该批次已执行，不能重复导入")
	}
	mapping := loadImportMapping(batch)
	if len(mapping) == 0 {
		return nil, fmt.Errorf("尚未确认字段匹配，请先预览")
	}
	rows, err := odm_model.ListCustomerImportRows(ctx, batch.ID, customerImportMaxRows)
	if err != nil {
		return nil, err
	}

	err = db.WithTx(ctx, func(ctx context.Context) error {
		claimed, err := odm_model.ClaimCustomerImportBatch(ctx, batch.ID)
		if err != nil {
			return err
		}
		if !claimed {
			return fmt.Errorf("该批次已执行，不能重复导入")
		}

		plans, _, err := buildCustomerImportPlan(ctx, rows, mapping, loadImportOwnerMap(batch))
		if err != nil {
			return err
		}

		create, skip, fail := 0, 0, 0
		parentLinks := make([]*customerImportPlanRow, 0, len(plans))
		for _, plan := range plans {
			row := plan.Row
			switch plan.Status {
			case CustomerImportPlanCreate:
				input := plan.Input
				input.SubmitToken = ""
				customer := input.toModel(0)
				if err := odm_model.CreateCustomer(ctx, customer); err != nil {
					row.Status = odm_model.CustomerImportRowFailed
					row.Message = "创建客户失败：" + friendlyImportError(err)
					fail++
					break
				}
				// The import must never approve a customer. The column defaults to
				// true at the database level, so the imported record is written back
				// as unapproved and can only be approved through the approval flow.
				if err := odm_model.SetCustomerApprovalState(ctx, customer.ID, false); err != nil {
					return err
				}
				if err := odm_model.CreateCustomerExternalIDMap(ctx, odm_model.CustomerExternalSourceLegacy, plan.ExternalID, customer.ID); err != nil {
					return err
				}
				row.Status = odm_model.CustomerImportRowSuccess
				row.Message = "已创建客户"
				row.CustomerID = customer.ID
				create++
				if plan.ParentRaw != "" {
					parentLinks = append(parentLinks, plan)
				}
			case CustomerImportPlanExists:
				row.Status = odm_model.CustomerImportRowSkipped
				row.Message = plan.Message
				skip++
			default:
				row.Status = odm_model.CustomerImportRowFailed
				row.Message = plan.Message
				fail++
			}
			if err := odm_model.UpdateCustomerImportRow(ctx, row); err != nil {
				return err
			}
		}

		// Second pass: the parent row may come later in the file, so linking runs
		// after every customer exists.
		for _, plan := range parentLinks {
			row := plan.Row
			if row.CustomerID <= 0 {
				continue
			}
			parent, err := odm_model.FindCustomerByCodeOrName(ctx, plan.ParentRaw, plan.ParentRaw)
			if err != nil {
				return err
			}
			if parent == nil || parent.ID == row.CustomerID {
				continue
			}
			if err := odm_model.SetCustomerParent(ctx, row.CustomerID, parent.ID); err != nil {
				row.Message = "已创建客户；上级客户关联失败：" + err.Error()
				if err := odm_model.UpdateCustomerImportRow(ctx, row); err != nil {
					return err
				}
			}
		}

		finished := time.Now()
		batch.Status = odm_model.CustomerImportStatusCompleted
		batch.TotalRows = len(rows)
		batch.CreateCount, batch.SkipCount, batch.FailCount = create, skip, fail
		batch.Message = fmt.Sprintf("新增 %d，跳过 %d，失败 %d", create, skip, fail)
		batch.FinishedAt = &finished
		if err := odm_model.UpdateCustomerImportBatch(ctx, batch); err != nil {
			return err
		}

		// The batch row itself is the audit record of the import: operator, file,
		// mapping, counters and per-row results.
		return nil
	})
	if err != nil {
		return nil, err
	}

	resultRows, err := odm_model.ListCustomerImportRows(ctx, batch.ID, customerImportMaxRows)
	if err != nil {
		return nil, err
	}
	reloaded, err := odm_model.GetCustomerImportBatchByID(ctx, batch.ID)
	if err != nil {
		return nil, err
	}
	return &CustomerImportResult{Batch: reloaded, Rows: resultRows}, nil
}

// ListCustomerImportHistory shows recent batches, the operator's own first.
func ListCustomerImportHistory(ctx context.Context, actor *user_model.User, limit int) ([]*odm_model.CustomerImportBatch, error) {
	if err := ensureCanImport(ctx, actor); err != nil {
		return nil, err
	}
	return odm_model.ListCustomerImportBatches(ctx, limit)
}

// ListCustomerImportResultRows returns the stored per-row results of a batch.
func ListCustomerImportResultRows(ctx context.Context, batch *odm_model.CustomerImportBatch) ([]*odm_model.CustomerImportRow, error) {
	if batch == nil {
		return nil, fmt.Errorf("导入批次不存在")
	}
	return odm_model.ListCustomerImportRows(ctx, batch.ID, customerImportMaxRows)
}

func friendlyImportError(err error) string {
	if odm_model.IsDuplicatedKeyError(err) {
		return "客户编码已存在"
	}
	return err.Error()
}

// parseImportAmountFen converts a money cell to 分. Spreadsheet exports contain
// separators and units such as "1,200万", so the parser accepts them instead of
// failing the whole row.
func parseImportAmountFen(raw string) (int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	cleaned := strings.NewReplacer(",", "", "，", "", " ", "", "¥", "", "￥", "", "元", "", "RMB", "", "rmb", "").Replace(raw)
	multiplier := 1.0
	switch {
	case strings.HasSuffix(cleaned, "亿"):
		multiplier, cleaned = 100000000, strings.TrimSuffix(cleaned, "亿")
	case strings.HasSuffix(cleaned, "万"):
		multiplier, cleaned = 10000, strings.TrimSuffix(cleaned, "万")
	case strings.HasSuffix(cleaned, "千"):
		multiplier, cleaned = 1000, strings.TrimSuffix(cleaned, "千")
	}
	value, err := strconv.ParseFloat(strings.TrimSpace(cleaned), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, fmt.Errorf("「%s」不是有效金额", raw)
	}
	fen := math.Round(value * multiplier * 100)
	if fen < 0 {
		return 0, fmt.Errorf("金额不能为负数")
	}
	if fen > math.MaxInt64/2 {
		return 0, fmt.Errorf("金额超出范围")
	}
	return int64(fen), nil
}

// parseImportQuantity converts a count cell; a trailing unit is ignored because
// exports often append "人" or "年".
func parseImportQuantity(raw string) (int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	cleaned := strings.NewReplacer(",", "", "，", "", " ", "", "人", "", "年", "", "个", "").Replace(raw)
	multiplier := 1.0
	switch {
	case strings.HasSuffix(cleaned, "亿"):
		multiplier, cleaned = 100000000, strings.TrimSuffix(cleaned, "亿")
	case strings.HasSuffix(cleaned, "万"):
		multiplier, cleaned = 10000, strings.TrimSuffix(cleaned, "万")
	}
	value, err := strconv.ParseFloat(strings.TrimSpace(cleaned), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, fmt.Errorf("「%s」不是有效数字", raw)
	}
	result := math.Round(value * multiplier)
	if result < 0 {
		return 0, fmt.Errorf("数值不能为负数")
	}
	if result > math.MaxInt64/2 {
		return 0, fmt.Errorf("数值超出范围")
	}
	return int64(result), nil
}

// optionalTrue is the common "only active users" filter of the owner pickers.
func optionalTrue() optional.Option[bool] {
	return optional.Some(true)
}
