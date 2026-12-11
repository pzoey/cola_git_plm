// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// Submission snapshot (APR-01). When a business record enters approval, the
// service freezes what the submitter sent: common fields with display labels,
// extension fields, sub tables and the attachment list. The approval detail
// renders this frozen document instead of the live row, so an edit after the
// submit never changes what the approvers read.
//
// The envelope is versioned. document_type plus schema_version select a
// renderer from a fixed whitelist on the page; an unknown pair is not
// rendered. Attachments record id, uuid, name and size only. File versions and
// content hashes are a known gap until the unified file service (FILE-01).
const (
	ApprovalSnapshotSchemaVersion = 1
	// ApprovalSnapshotDocumentSections is the shared document type: a title, a
	// code and ordered sections of label/value fields or a small table.
	ApprovalSnapshotDocumentSections = "business_sections"

	approvalSnapshotFieldLimit = 4000
	approvalSnapshotTableLimit = 200
)

// ApprovalSnapshot is the stored envelope.
type ApprovalSnapshot struct {
	DocumentType  string                        `json:"document_type"`
	SchemaVersion int                           `json:"schema_version"`
	CapturedAt    string                        `json:"captured_at"`
	Subject       ApprovalSnapshotSubject       `json:"subject"`
	Document      ApprovalSnapshotDocument      `json:"document"`
	Attachments   []*ApprovalSnapshotAttachment `json:"attachments"`
	// Data keeps the raw stored values of the registered columns, so an audit
	// can tell the label from the value that was actually saved.
	Data map[string]string `json:"data,omitempty"`
}

type ApprovalSnapshotSubject struct {
	BusinessType string `json:"business_type"`
	BusinessID   int64  `json:"business_id"`
}

type ApprovalSnapshotDocument struct {
	Title    string                     `json:"title"`
	Code     string                     `json:"code"`
	Subtitle string                     `json:"subtitle"`
	Sections []*ApprovalSnapshotSection `json:"sections"`
}

type ApprovalSnapshotSection struct {
	Title  string                   `json:"title"`
	Fields []*ApprovalSnapshotField `json:"fields,omitempty"`
	Table  *ApprovalSnapshotTable   `json:"table,omitempty"`
}

type ApprovalSnapshotField struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Wide  bool   `json:"wide,omitempty"`
	Link  string `json:"link,omitempty"`
}

type ApprovalSnapshotTable struct {
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
	// Truncated is set when more rows existed than the snapshot keeps.
	Truncated bool `json:"truncated,omitempty"`
}

type ApprovalSnapshotAttachment struct {
	ID     int64  `json:"id"`
	UUID   string `json:"uuid"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Source string `json:"source,omitempty"`
}

// approvalSnapshotBuilder builds the document of one business record. It runs
// inside the submit transaction and must only read.
type approvalSnapshotBuilder func(ctx context.Context, businessID int64) (*ApprovalSnapshot, error)

// newApprovalSnapshot starts an envelope with the shared document type.
func newApprovalSnapshot(businessType string, businessID int64) *ApprovalSnapshot {
	return &ApprovalSnapshot{
		DocumentType:  ApprovalSnapshotDocumentSections,
		SchemaVersion: ApprovalSnapshotSchemaVersion,
		CapturedAt:    time.Now().Format("2006-01-02 15:04:05"),
		Subject:       ApprovalSnapshotSubject{BusinessType: businessType, BusinessID: businessID},
		Attachments:   []*ApprovalSnapshotAttachment{},
	}
}

func (s *ApprovalSnapshot) addSection(section *ApprovalSnapshotSection) {
	if section == nil || (len(section.Fields) == 0 && section.Table == nil) {
		return
	}
	s.Document.Sections = append(s.Document.Sections, section)
}

// captureApprovalBusinessSnapshot freezes the submission of one instance. It
// runs in the submit transaction after the business row and the records an
// AfterCreate hook writes, so the snapshot holds what was actually submitted.
func captureApprovalBusinessSnapshot(ctx context.Context, instance *odm_model.ApprovalInstance) error {
	if instance == nil || instance.ID <= 0 {
		return errors.New("审批实例不正确")
	}
	adapter := ApprovalBusinessAdapterOf(instance.BusinessType)
	if adapter == nil || adapter.BuildSnapshot == nil {
		return fmt.Errorf("业务对象 %s 未登记送审快照，不能提交审批", instance.BusinessType)
	}
	if adapter.ValidateSubmission != nil {
		if err := adapter.ValidateSubmission(ctx, instance.BusinessID); err != nil {
			return err
		}
	}
	var snapshot *ApprovalSnapshot
	var err error
	if flow := codeFlowOf(instance); flow != nil && flow.BuildSnapshot != nil {
		// A code-generated sheet (T34) freezes the whole submission.
		snapshot, err = flow.BuildSnapshot(ctx, instance)
	} else {
		snapshot, err = adapter.BuildSnapshot(ctx, instance.BusinessID)
	}
	if err != nil {
		return fmt.Errorf("生成送审快照失败: %w", err)
	}
	if snapshot == nil {
		return errors.New("生成送审快照失败: 快照为空")
	}
	snapshot.DocumentType = strings.TrimSpace(snapshot.DocumentType)
	if snapshot.DocumentType == "" {
		snapshot.DocumentType = ApprovalSnapshotDocumentSections
	}
	if snapshot.SchemaVersion <= 0 {
		snapshot.SchemaVersion = ApprovalSnapshotSchemaVersion
	}
	snapshot.Subject = ApprovalSnapshotSubject{BusinessType: instance.BusinessType, BusinessID: instance.BusinessID}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return fmt.Errorf("保存送审快照失败: %w", err)
	}
	instance.BusinessSnapshotJSON = string(raw)
	instance.BusinessSnapshotVersion = snapshot.SchemaVersion
	return odm_model.UpdateApprovalInstanceSnapshot(ctx, instance.ID, instance.BusinessSnapshotJSON, instance.BusinessSnapshotVersion)
}

// ApprovalSnapshotRendererSectionsV1 is the only registered page renderer: it
// draws document sections, field grids, tables and the attachment list.
const ApprovalSnapshotRendererSectionsV1 = "sections_v1"

// ApprovalSnapshotRenderer maps (document_type, schema_version) to a renderer of
// the whitelist. An unknown pair returns "" and the page shows a notice
// instead of guessing, so a newer or foreign envelope is never mis-drawn.
func ApprovalSnapshotRenderer(snapshot *ApprovalSnapshot) string {
	if snapshot == nil {
		return ""
	}
	switch {
	case snapshot.DocumentType == ApprovalSnapshotDocumentSections && snapshot.SchemaVersion == ApprovalSnapshotSchemaVersion:
		return ApprovalSnapshotRendererSectionsV1
	}
	return ""
}

// DecodeApprovalBusinessSnapshot reads the stored envelope. It returns nil and
// no error for an instance submitted before snapshots existed.
func DecodeApprovalBusinessSnapshot(instance *odm_model.ApprovalInstance) (*ApprovalSnapshot, error) {
	if instance == nil || instance.BusinessSnapshotVersion <= 0 || strings.TrimSpace(instance.BusinessSnapshotJSON) == "" {
		return nil, nil
	}
	snapshot := new(ApprovalSnapshot)
	if err := json.Unmarshal([]byte(instance.BusinessSnapshotJSON), snapshot); err != nil {
		return nil, fmt.Errorf("送审快照无法读取: %w", err)
	}
	return snapshot, nil
}

/* ------------------------------------------------------------------ */
/* Shared field formatting                                             */
/* ------------------------------------------------------------------ */

// snapshotRow reads one business row as raw strings. Table names come from the
// business object registry only, never from a request.
func snapshotRow(ctx context.Context, businessType string, businessID int64) (map[string]string, error) {
	table, err := approvalTableName(businessType)
	if err != nil {
		return nil, err
	}
	if businessID <= 0 {
		return nil, errors.New("业务记录 ID 不正确")
	}
	rows, err := db.GetEngine(ctx).SQL("SELECT * FROM "+table+" WHERE id = ?", businessID).QueryString()
	if err != nil {
		return nil, fmt.Errorf("读取业务记录失败: %w", err)
	}
	if len(rows) == 0 {
		return nil, errors.New("业务记录不存在")
	}
	return rows[0], nil
}

// snapshotColumnSkip lists columns that describe the row itself rather than
// what was submitted.
var snapshotColumnSkip = map[string]bool{
	"id": true, "created_at": true, "updated_at": true, "updated_by": true, "is_approved": true,
}

// snapshotRegisteredFields formats the registered columns of one object from
// the raw row: users by display name, options by label, amounts in yuan,
// booleans as 是/否 and times in a fixed layout. Empty values are kept so the
// approver sees that a field was left blank.
func snapshotRegisteredFields(ctx context.Context, businessType string, row map[string]string, skip ...string) ([]*ApprovalSnapshotField, map[string]string) {
	skipped := make(map[string]bool, len(skip))
	for _, key := range skip {
		skipped[key] = true
	}
	cols := ObjectColumns(businessType)
	userIDs := make([]int64, 0, 4)
	for _, col := range cols {
		if col.FieldType != odm_model.ColumnFieldUser {
			continue
		}
		if id, err := strconv.ParseInt(strings.TrimSpace(row[col.Key]), 10, 64); err == nil && id > 0 {
			userIDs = append(userIDs, id)
		}
	}
	users := snapshotUsers(ctx, userIDs)

	fields := make([]*ApprovalSnapshotField, 0, len(cols))
	data := make(map[string]string, len(cols))
	for _, col := range cols {
		if snapshotColumnSkip[col.Key] || skipped[col.Key] {
			continue
		}
		raw, ok := row[col.Key]
		if !ok {
			continue // a field key that is not a table column
		}
		data[col.Key] = raw
		fields = append(fields, &ApprovalSnapshotField{
			Label: col.Label,
			Value: snapshotFormatValue(ctx, col, raw, users),
			Wide:  col.FieldType == odm_model.ColumnFieldTextarea,
		})
	}
	return fields, data
}

func snapshotUsers(ctx context.Context, ids []int64) map[int64]string {
	names := make(map[int64]string, len(ids))
	if len(ids) == 0 {
		return names
	}
	users, err := user_model.GetUsersMapByIDs(ctx, ids)
	if err != nil {
		return names
	}
	for id, user := range users {
		if user != nil {
			names[id] = user.DisplayName()
		}
	}
	return names
}

func snapshotUserName(users map[int64]string, raw string) string {
	id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || id <= 0 {
		return ""
	}
	if name := users[id]; name != "" {
		return name
	}
	return fmt.Sprintf("用户 #%d", id)
}

func snapshotFormatValue(ctx context.Context, col *ObjectColumn, raw string, users map[int64]string) string {
	raw = strings.TrimSpace(raw)
	switch col.FieldType {
	case odm_model.ColumnFieldUser:
		return snapshotUserName(users, raw)
	case odm_model.ColumnFieldEnum:
		return snapshotOptionLabel(col.OptionList(ctx), raw)
	case odm_model.ColumnFieldMultiEnum:
		options := col.OptionList(ctx)
		values := snapshotSplitValues(raw)
		labels := make([]string, 0, len(values))
		for _, value := range values {
			labels = append(labels, snapshotOptionLabel(options, value))
		}
		return strings.Join(labels, "、")
	case odm_model.ColumnFieldBool:
		switch strings.ToLower(raw) {
		case "1", "true", "t", "y", "yes":
			return "是"
		case "":
			return ""
		}
		return "否"
	case odm_model.ColumnFieldNumber:
		return snapshotFormatNumber(col.Key, raw)
	case odm_model.ColumnFieldDate:
		return snapshotFormatTime(raw, "2006-01-02")
	case odm_model.ColumnFieldDatetime:
		return snapshotFormatTime(raw, "2006-01-02 15:04")
	}
	return snapshotTrimText(raw)
}

func snapshotOptionLabel(options []SchemaOption, value string) string {
	if value == "" {
		return ""
	}
	for _, option := range options {
		if option.Value == value {
			if option.Label != "" {
				return option.Label
			}
			break
		}
	}
	return value
}

func snapshotSplitValues(raw string) []string {
	if raw == "" {
		return nil
	}
	if strings.HasPrefix(raw, "[") {
		var list []string
		if err := json.Unmarshal([]byte(raw), &list); err == nil {
			return list
		}
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '，' || r == ';' || r == '；' })
	values := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			values = append(values, part)
		}
	}
	return values
}

func snapshotFormatNumber(key, raw string) string {
	if raw == "" {
		return ""
	}
	switch {
	case strings.HasSuffix(key, "_fen"):
		if fen, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return FormatFenAsYuan(fen)
		}
	case strings.HasSuffix(key, "_bp"):
		if bp, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return strconv.FormatFloat(float64(bp)/100, 'f', 2, 64) + "%"
		}
	}
	if value, err := strconv.ParseFloat(raw, 64); err == nil {
		return strconv.FormatFloat(value, 'f', -1, 64)
	}
	return raw
}

// FormatFenAsYuan shows an amount stored in fen with two decimals.
func FormatFenAsYuan(fen int64) string {
	sign := ""
	if fen < 0 {
		sign = "-"
		fen = -fen
	}
	return fmt.Sprintf("%s%d.%02d", sign, fen/100, fen%100)
}

// Zoned layouts come from PostgreSQL and SQLite drivers; local layouts from
// MySQL, which stores the server local time.
var (
	snapshotZonedTimeLayouts = []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05-07:00", "2006-01-02 15:04:05Z07:00"}
	snapshotLocalTimeLayouts = []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02 15:04", "2006-01-02"}
)

func snapshotFormatTime(raw, layout string) string {
	if raw == "" {
		return ""
	}
	for _, candidate := range snapshotZonedTimeLayouts {
		if parsed, err := time.Parse(candidate, raw); err == nil {
			return snapshotTime(parsed.In(time.Local), layout)
		}
	}
	for _, candidate := range snapshotLocalTimeLayouts {
		if parsed, err := time.ParseInLocation(candidate, raw, time.Local); err == nil {
			return snapshotTime(parsed, layout)
		}
	}
	if len(raw) > len(layout) {
		return raw[:len(layout)]
	}
	return raw
}

// snapshotTime formats a model time field the same way.
func snapshotTime(value time.Time, layout string) string {
	if value.IsZero() || value.Year() <= 1 {
		return ""
	}
	return value.Format(layout)
}

func snapshotTrimText(value string) string {
	runes := []rune(value)
	if len(runes) > approvalSnapshotFieldLimit {
		return string(runes[:approvalSnapshotFieldLimit]) + "…"
	}
	return value
}

// snapshotExtFields turns the read-only extension block of a record into
// snapshot fields.
func snapshotExtFields(labels, values, links []string) []*ApprovalSnapshotField {
	fields := make([]*ApprovalSnapshotField, 0, len(labels))
	for i := range labels {
		field := &ApprovalSnapshotField{Label: labels[i], Value: snapshotTrimText(values[i])}
		if i < len(links) {
			field.Link = links[i]
		}
		fields = append(fields, field)
	}
	return fields
}

func snapshotRequirementExt(view *RequirementExtView) *ApprovalSnapshotSection {
	if view == nil || len(view.Fields) == 0 {
		return nil
	}
	labels := make([]string, 0, len(view.Fields))
	values := make([]string, 0, len(view.Fields))
	links := make([]string, 0, len(view.Fields))
	for _, field := range view.Fields {
		if field == nil {
			continue
		}
		labels = append(labels, field.Label)
		values = append(values, field.Value)
		links = append(links, field.Link)
	}
	return &ApprovalSnapshotSection{Title: "扩展字段", Fields: snapshotExtFields(labels, values, links)}
}

func snapshotCatalogExt(view *CatalogExtView) *ApprovalSnapshotSection {
	if view == nil || len(view.Fields) == 0 {
		return nil
	}
	labels := make([]string, 0, len(view.Fields))
	values := make([]string, 0, len(view.Fields))
	links := make([]string, 0, len(view.Fields))
	for _, field := range view.Fields {
		if field == nil {
			continue
		}
		labels = append(labels, field.Label)
		values = append(values, field.Value)
		links = append(links, field.Link)
	}
	return &ApprovalSnapshotSection{Title: "扩展字段", Fields: snapshotExtFields(labels, values, links)}
}

// snapshotTable builds a sub table, keeping at most approvalSnapshotTableLimit rows.
func snapshotTable(title string, columns []string, rows [][]string) *ApprovalSnapshotSection {
	table := &ApprovalSnapshotTable{Columns: columns, Rows: rows}
	if len(rows) > approvalSnapshotTableLimit {
		table.Rows = rows[:approvalSnapshotTableLimit]
		table.Truncated = true
	}
	if table.Rows == nil {
		table.Rows = [][]string{}
	}
	return &ApprovalSnapshotSection{Title: title, Table: table}
}

// snapshotGenericDocument is the common part of every builder: the title and
// code columns and the registered fields of the row.
func snapshotGenericDocument(ctx context.Context, businessType string, businessID int64, titleKey, codeKey string, skip ...string) (*ApprovalSnapshot, map[string]string, error) {
	row, err := snapshotRow(ctx, businessType, businessID)
	if err != nil {
		return nil, nil, err
	}
	snapshot := newApprovalSnapshot(businessType, businessID)
	snapshot.Document.Title = row[titleKey]
	snapshot.Document.Code = row[codeKey]
	fields, data := snapshotRegisteredFields(ctx, businessType, row, skip...)
	snapshot.Data = data
	snapshot.addSection(&ApprovalSnapshotSection{Title: "基本信息", Fields: fields})
	return snapshot, row, nil
}

// snapshotExtraTextFields adds long text columns that are not in the column
// registry but belong to the submission (descriptions, criteria).
func snapshotExtraTextFields(businessType string, row map[string]string, labels [][2]string) []*ApprovalSnapshotField {
	registered := make(map[string]bool, 16)
	for _, col := range ObjectColumns(businessType) {
		registered[col.Key] = true
	}
	fields := make([]*ApprovalSnapshotField, 0, len(labels))
	for _, pair := range labels {
		if registered[pair[0]] {
			continue
		}
		value, ok := row[pair[0]]
		if !ok {
			continue
		}
		fields = append(fields, &ApprovalSnapshotField{Label: pair[1], Value: snapshotTrimText(strings.TrimSpace(value)), Wide: true})
	}
	return fields
}

/* ------------------------------------------------------------------ */
/* Builders: customer and requirement                                  */
/* ------------------------------------------------------------------ */

func buildCustomerApprovalSnapshot(ctx context.Context, businessID int64) (*ApprovalSnapshot, error) {
	snapshot, _, err := snapshotGenericDocument(ctx, "customer", businessID, "customer_name", "customer_code")
	if err != nil {
		return nil, err
	}
	contacts, err := odm_model.ListCustomerContacts(ctx, businessID)
	if err != nil {
		return nil, err
	}
	rows := make([][]string, 0, len(contacts))
	for _, contact := range contacts {
		primary := ""
		if contact.IsPrimary {
			primary = "主联系人"
		}
		rows = append(rows, []string{contact.Name, contact.Title, contact.Email, contact.Phone, primary, contact.Remark})
	}
	if len(rows) > 0 {
		snapshot.addSection(snapshotTable("联系人", []string{"姓名", "职务", "邮箱", "电话", "标记", "备注"}, rows))
	}
	return snapshot, nil
}

func buildRequirementApprovalSnapshot(ctx context.Context, businessID int64) (*ApprovalSnapshot, error) {
	snapshot, row, err := snapshotGenericDocument(ctx, "requirement", businessID, "title", "requirement_code")
	if err != nil {
		return nil, err
	}
	snapshot.addSection(&ApprovalSnapshotSection{Title: "需求内容", Fields: snapshotExtraTextFields("requirement", row, [][2]string{
		{"description", "需求描述"}, {"expected_result", "期望结果"}, {"acceptance_criteria", "验收标准"},
	})})

	item, err := odm_model.GetProjectRequirementByID(ctx, businessID)
	if err != nil {
		return nil, err
	}
	snapshot.Document.Subtitle = item.NatureLabel()
	snapshot.addSection(snapshotRequirementExt(RequirementExtForDisplay(ctx, item)))

	leadIDs, err := odm_model.ListLeadIDsByRequirement(ctx, businessID)
	if err != nil {
		return nil, err
	}
	leadRows := make([][]string, 0, len(leadIDs))
	for _, id := range leadIDs {
		lead, err := odm_model.GetLeadByID(ctx, id)
		if err != nil {
			leadRows = append(leadRows, []string{fmt.Sprintf("#%d", id), "（已不可读）"})
			continue
		}
		leadRows = append(leadRows, []string{lead.LeadCode, lead.Name})
	}
	if len(leadRows) > 0 {
		snapshot.addSection(snapshotTable("关联线索", []string{"线索编号", "线索名称"}, leadRows))
	}

	boms, err := odm_model.ListRequirementBOMs(ctx, businessID)
	if err != nil {
		return nil, err
	}
	if len(boms) > 0 {
		materialIDs := make([]int64, 0, len(boms))
		for _, bom := range boms {
			materialIDs = append(materialIDs, bom.MaterialID)
		}
		materials, err := odm_model.GetMaterialsByIDs(ctx, materialIDs)
		if err != nil {
			return nil, err
		}
		bomRows := make([][]string, 0, len(boms))
		for _, bom := range boms {
			code, name := fmt.Sprintf("#%d", bom.MaterialID), ""
			if material := materials[bom.MaterialID]; material != nil {
				code, name = material.MaterialCode, material.MaterialName
			}
			bomRows = append(bomRows, []string{code, name, bom.Quantity, bom.Unit})
		}
		snapshot.addSection(snapshotTable("报价 BOM 明细", []string{"物料编码", "物料名称", "数量", "单位"}, bomRows))
	}

	tasks := make([]*odm_model.ProjectTask, 0, 8)
	if err := db.GetEngine(ctx).Where("work_item_id = ?", businessID).OrderBy("id ASC").Find(&tasks); err != nil {
		return nil, fmt.Errorf("读取行动项失败: %w", err)
	}
	if len(tasks) > 0 {
		assigneeIDs := make([]int64, 0, len(tasks))
		for _, task := range tasks {
			assigneeIDs = append(assigneeIDs, task.AssigneeID)
		}
		users := snapshotUsers(ctx, assigneeIDs)
		taskRows := make([][]string, 0, len(tasks))
		for _, task := range tasks {
			taskRows = append(taskRows, []string{
				task.TaskCode, task.TaskTitle,
				snapshotUserName(users, strconv.FormatInt(task.AssigneeID, 10)),
				snapshotTime(task.StartedAt, "2006-01-02"), snapshotTime(task.DueAt, "2006-01-02"),
			})
		}
		snapshot.addSection(snapshotTable("生成的行动项", []string{"编号", "行动项", "负责人", "开始", "截止"}, taskRows))
	}

	attachments, err := odm_model.ListRequirementAttachments(ctx, businessID)
	if err != nil {
		return nil, err
	}
	for _, file := range attachments {
		snapshot.Attachments = append(snapshot.Attachments, &ApprovalSnapshotAttachment{ID: file.ID, UUID: file.UUID, Name: file.Name, Size: file.Size, Source: "requirement"})
	}
	return snapshot, nil
}
