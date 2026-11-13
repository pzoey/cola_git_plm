package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
)

var attributeCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

var supportedAttributeTypes = map[string]bool{
	"text":         true,
	"textarea":     true,
	"number":       true,
	"date":         true,
	"datetime":     true,
	"boolean":      true,
	"select":       true,
	"multi_select": true,
	"url":          true,
}

// AttributeOption defines an option for select attributes.
type AttributeOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// AttributeValidation defines attribute validation rules.
type AttributeValidation struct {
	MinValue      string `json:"min_value,omitempty"`
	MaxValue      string `json:"max_value,omitempty"`
	DecimalPlaces int    `json:"decimal_places,omitempty"`
	MinLength     int    `json:"min_length,omitempty"`
	MaxLength     int    `json:"max_length,omitempty"`
}

// AttributeInput represents attribute form input.
type AttributeInput struct {
	AttributeCode string
	AttributeName string
	DataType      string
	Description   string
	Unit          string
	DefaultValue  string
	Status        string

	Options    []AttributeOption
	Validation AttributeValidation
}

// ListAttributes returns filtered attributes.
func ListAttributes(
	ctx context.Context,
	opts odm_model.AttributeListOptions,
) ([]*odm_model.Attribute, int64, error) {
	return odm_model.ListAttributes(ctx, opts)
}

// GetAttribute returns one attribute.
func GetAttribute(
	ctx context.Context,
	id int64,
) (*odm_model.Attribute, error) {
	return odm_model.GetAttributeByID(ctx, id)
}

// CreateAttribute validates and creates an attribute.
func CreateAttribute(
	ctx context.Context,
	createdBy int64,
	input AttributeInput,
) error {
	input.normalize()

	if err := input.Validate(true); err != nil {
		return err
	}

	exists, err := attributeCodeExists(ctx, input.AttributeCode, 0)
	if err != nil {
		return err
	}
	if exists {
		return fmt.Errorf("属性编码已经存在")
	}

	optionsJSON, validationJSON, err := input.JSONValues()
	if err != nil {
		return err
	}

	attribute := &odm_model.Attribute{
		AttributeCode:  input.AttributeCode,
		AttributeName:  input.AttributeName,
		DataType:       input.DataType,
		Description:    input.Description,
		Unit:           input.Unit,
		OptionsJSON:    optionsJSON,
		DefaultValue:   input.DefaultValue,
		ValidationJSON: validationJSON,
		Status:         input.Status,
		CreatedBy:      createdBy,
	}

	return odm_model.CreateAttribute(ctx, attribute)
}

// UpdateAttribute updates an existing attribute.
// Attribute code and data type cannot be changed.
func UpdateAttribute(
	ctx context.Context,
	id int64,
	input AttributeInput,
) error {
	attribute, err := odm_model.GetAttributeByID(ctx, id)
	if err != nil {
		return err
	}

	input.normalize()

	// Preserve immutable fields.
	input.AttributeCode = attribute.AttributeCode
	input.DataType = attribute.DataType

	if err := input.Validate(false); err != nil {
		return err
	}

	optionsJSON, validationJSON, err := input.JSONValues()
	if err != nil {
		return err
	}

	attribute.AttributeName = input.AttributeName
	attribute.Description = input.Description
	attribute.Unit = input.Unit
	attribute.OptionsJSON = optionsJSON
	attribute.DefaultValue = input.DefaultValue
	attribute.ValidationJSON = validationJSON
	attribute.Status = input.Status

	return odm_model.UpdateAttribute(ctx, attribute)
}

// SetAttributeStatus enables or disables an attribute.
func SetAttributeStatus(
	ctx context.Context,
	id int64,
	status string,
) error {
	return odm_model.UpdateAttributeStatus(ctx, id, status)
}

// CountAttributes returns the number of attributes in a status.
func CountAttributes(
	ctx context.Context,
	status string,
) (int64, error) {
	return odm_model.CountAttributesByStatus(ctx, status)
}

// attributeCodeExists checks whether an attribute code is already used.
func attributeCodeExists(
	ctx context.Context,
	code string,
	excludeID int64,
) (bool, error) {
	query := db.GetEngine(ctx).
		Where("attribute_code = ?", code)

	if excludeID > 0 {
		query = query.And("id != ?", excludeID)
	}

	return query.Exist(new(odm_model.Attribute))
}

// normalize trims string inputs and applies defaults.
func (input *AttributeInput) normalize() {
	input.AttributeCode = strings.TrimSpace(input.AttributeCode)
	input.AttributeName = strings.TrimSpace(input.AttributeName)
	input.DataType = strings.TrimSpace(input.DataType)
	input.Description = strings.TrimSpace(input.Description)
	input.Unit = strings.TrimSpace(input.Unit)
	input.DefaultValue = strings.TrimSpace(input.DefaultValue)
	input.Status = strings.TrimSpace(input.Status)

	if input.Status == "" {
		input.Status = "enabled"
	}

	for i := range input.Options {
		input.Options[i].Value = strings.TrimSpace(input.Options[i].Value)
		input.Options[i].Label = strings.TrimSpace(input.Options[i].Label)
	}
}

// Validate validates attribute input.
func (input AttributeInput) Validate(isCreate bool) error {
	if input.AttributeName == "" {
		return fmt.Errorf("属性名称不能为空")
	}

	if isCreate {
		if !attributeCodePattern.MatchString(input.AttributeCode) {
			return fmt.Errorf("属性编码格式不正确")
		}

		if !supportedAttributeTypes[input.DataType] {
			return fmt.Errorf("不支持的数据类型")
		}
	}

	if input.Status != "enabled" && input.Status != "disabled" {
		return fmt.Errorf("属性状态不正确")
	}

	if input.DataType == "select" || input.DataType == "multi_select" {
		if len(input.Options) == 0 {
			return fmt.Errorf("选项型属性至少需要配置一个选项")
		}

		seen := make(map[string]bool)
		for _, option := range input.Options {
			if option.Value == "" || option.Label == "" {
				return fmt.Errorf("选项值和显示名称不能为空")
			}
			if seen[option.Value] {
				return fmt.Errorf("选项值不能重复：%s", option.Value)
			}
			seen[option.Value] = true
		}
	}

	if input.DataType == "number" {
		if input.Validation.DecimalPlaces < 0 ||
			input.Validation.DecimalPlaces > 10 {
			return fmt.Errorf("小数精度必须在0到10之间")
		}

		if input.Validation.MinValue != "" &&
			input.Validation.MaxValue != "" {
			min, err := strconv.ParseFloat(input.Validation.MinValue, 64)
			if err != nil {
				return fmt.Errorf("最小值格式不正确")
			}

			max, err := strconv.ParseFloat(input.Validation.MaxValue, 64)
			if err != nil {
				return fmt.Errorf("最大值格式不正确")
			}

			if min > max {
				return fmt.Errorf("最小值不能大于最大值")
			}
		}
	}

	if input.Validation.MinLength < 0 ||
		input.Validation.MaxLength < 0 {
		return fmt.Errorf("文本长度不能为负数")
	}

	if input.Validation.MaxLength > 0 &&
		input.Validation.MinLength > input.Validation.MaxLength {
		return fmt.Errorf("最小长度不能大于最大长度")
	}

	return nil
}

// JSONValues serializes options and validation rules.
func (input AttributeInput) JSONValues() (string, string, error) {
	optionsJSON := ""
	validationJSON := ""

	if input.DataType == "select" || input.DataType == "multi_select" {
		data, err := json.Marshal(input.Options)
		if err != nil {
			return "", "", fmt.Errorf("序列化属性选项失败: %w", err)
		}
		optionsJSON = string(data)
	}

	if input.DataType == "number" ||
		input.DataType == "text" ||
		input.DataType == "textarea" ||
		input.DataType == "url" {
		data, err := json.Marshal(input.Validation)
		if err != nil {
			return "", "", fmt.Errorf("序列化属性校验规则失败: %w", err)
		}
		validationJSON = string(data)
	}

	return optionsJSON, validationJSON, nil
}
