// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// BusinessChangeMaxFieldChars bounds one serialized field value so a large text
// column can not fill the history table.
const BusinessChangeMaxFieldChars = 2000

// BusinessChangeMaxPayload bounds one whole record payload.
const BusinessChangeMaxPayload = 64 * 1024

// BusinessChangeRequest is one recorded change of one business record.
type BusinessChangeRequest struct {
	BusinessType string
	BusinessID   int64
	Operation    string
	Operator     *user_model.User
	TraceID      string
	// Before and After are the same struct type. A nil Before means the record
	// did not exist before (create).
	Before any
	After  any
}

// RecordBusinessChange writes the field-level diff of one record. It runs in the
// caller's transaction, so a failed business write never leaves a change record.
func RecordBusinessChange(ctx context.Context, req BusinessChangeRequest) error {
	if req.BusinessID <= 0 || strings.TrimSpace(req.BusinessType) == "" {
		return fmt.Errorf("变更历史缺少业务对象")
	}
	def, ok := BusinessObjectDefinitionByCode(req.BusinessType)
	if !ok || !def.SupportsChangeHistory {
		return nil
	}
	operation := req.Operation
	switch operation {
	case odm_model.BusinessChangeCreate, odm_model.BusinessChangeUpdate, odm_model.BusinessChangeDelete:
	default:
		return fmt.Errorf("不支持的变更类型 %q", operation)
	}

	before, err := businessChangeFields(req.Before)
	if err != nil {
		return err
	}
	after, err := businessChangeFields(req.After)
	if err != nil {
		return err
	}

	changed := make(map[string]map[string]any, len(after))
	for name, value := range after {
		old, existed := before[name]
		if existed && reflect.DeepEqual(old, value) {
			continue
		}
		entry := map[string]any{"after": value}
		if existed {
			entry["before"] = old
		}
		changed[name] = entry
	}
	if operation == odm_model.BusinessChangeUpdate && len(changed) == 0 {
		return nil
	}

	changedJSON, err := json.Marshal(changed)
	if err != nil {
		return fmt.Errorf("序列化变更字段失败: %w", err)
	}
	record := &odm_model.BusinessChangeRecord{
		BusinessType:  req.BusinessType,
		BusinessID:    req.BusinessID,
		Operation:     operation,
		ChangedFields: truncatePayload(string(changedJSON)),
		ExpireAt:      time.Now().Add(odm_model.BusinessChangeRetention),
		TraceID:       req.TraceID,
	}
	if record.ChangedFields == "" {
		// The diff alone exceeded the cap; keep the operation visible without the
		// payload instead of dropping the whole record.
		record.ChangedFields = "{}"
	}
	if beforeJSON, err := json.Marshal(before); err == nil {
		record.SnapshotBefore = truncatePayload(string(beforeJSON))
	}
	if afterJSON, err := json.Marshal(after); err == nil {
		record.SnapshotAfter = truncatePayload(string(afterJSON))
	}
	if req.Operator != nil {
		record.OperatorID = req.Operator.ID
		record.OperatorName = req.Operator.Name
	}
	return odm_model.CreateBusinessChangeRecord(ctx, record)
}

// recordBusinessCreate writes the create history of one record from the stored
// row, so the caller does not have to keep the struct around.
func recordBusinessCreate(ctx context.Context, businessType string, businessID int64, operator *user_model.User, traceID string) error {
	def, ok := BusinessObjectDefinitionByCode(businessType)
	if !ok || !def.SupportsChangeHistory {
		return nil
	}
	row, err := loadBusinessChangeRow(ctx, businessType, businessID)
	if err != nil {
		return err
	}
	return RecordBusinessChange(ctx, BusinessChangeRequest{
		BusinessType: businessType,
		BusinessID:   businessID,
		Operation:    odm_model.BusinessChangeCreate,
		Operator:     operator,
		TraceID:      traceID,
		After:        row,
	})
}

// loadBusinessChangeRow reads one row into the model registered for the object,
// so the diff uses the same field set as every other write.
func loadBusinessChangeRow(ctx context.Context, businessType string, businessID int64) (any, error) {
	def, ok := BusinessObjectDefinitionByCode(businessType)
	if !ok {
		return nil, fmt.Errorf("业务对象 %s 未注册", businessType)
	}
	proto, ok := def.Model.(interface{ TableName() string })
	if !ok {
		return nil, fmt.Errorf("业务对象 %s 没有绑定模型", businessType)
	}
	rowValue := reflect.New(reflect.TypeOf(proto).Elem())
	has, err := db.GetEngine(ctx).ID(businessID).Get(rowValue.Interface())
	if err != nil {
		return nil, fmt.Errorf("读取业务对象失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("业务记录不存在")
	}
	return rowValue.Interface(), nil
}

// businessChangeFields flattens one model into comparable field values. Field
// names come from the json tag so the history reads like the page.
func businessChangeFields(value any) (map[string]any, error) {
	fields := make(map[string]any, 32)
	if value == nil {
		return fields, nil
	}
	rv := reflect.ValueOf(value)
	for rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return fields, nil
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return nil, fmt.Errorf("变更历史只支持结构体，收到 %s", rv.Kind())
	}
	rt := rv.Type()
	for i := 0; i < rt.NumField(); i++ {
		field := rt.Field(i)
		if field.PkgPath != "" {
			continue // unexported
		}
		if field.Tag.Get("xorm") == "-" {
			continue
		}
		name := strings.Split(field.Tag.Get("json"), ",")[0]
		if name == "-" {
			continue
		}
		if name == "" {
			name = field.Name
		}
		switch field.Name {
		case "ID", "CreatedAt", "UpdatedAt", "DeletedAt":
			continue
		}
		fields[name] = normalizeBusinessChangeValue(rv.Field(i))
	}
	return fields, nil
}

func normalizeBusinessChangeValue(field reflect.Value) any {
	if field.Kind() == reflect.Ptr {
		if field.IsNil() {
			return nil
		}
		field = field.Elem()
	}
	switch field.Kind() {
	case reflect.Struct:
		if t, ok := field.Interface().(time.Time); ok {
			if t.IsZero() {
				return nil
			}
			return t.Format(time.RFC3339)
		}
		raw, err := json.Marshal(field.Interface())
		if err != nil {
			return fmt.Sprintf("%v", field.Interface())
		}
		return truncateFieldValue(string(raw))
	case reflect.String:
		return truncateFieldValue(field.String())
	case reflect.Slice, reflect.Map:
		if field.Len() == 0 {
			return nil
		}
		raw, err := json.Marshal(field.Interface())
		if err != nil {
			return fmt.Sprintf("%v", field.Interface())
		}
		return truncateFieldValue(string(raw))
	default:
		if !field.CanInterface() {
			return nil
		}
		return field.Interface()
	}
}

func truncateFieldValue(value string) string {
	runes := []rune(value)
	if len(runes) <= BusinessChangeMaxFieldChars {
		return value
	}
	return string(runes[:BusinessChangeMaxFieldChars]) + "…"
}

func truncatePayload(value string) string {
	if len(value) <= BusinessChangeMaxPayload {
		return value
	}
	return ""
}

// CleanupBusinessChangeHistory deletes the records past the retention window and
// reports how many rows were removed.
func CleanupBusinessChangeHistory(ctx context.Context) (int64, error) {
	return odm_model.DeleteExpiredBusinessChangeRecords(ctx, time.Now())
}
