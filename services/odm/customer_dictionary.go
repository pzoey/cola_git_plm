// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/log"
)

type customerDictionaryField struct {
	key        string
	label      string
	dictionary string
	value      func(*odm_model.Customer) string
	input      func(*CustomerInput) *string
}

var customerDictionaryFields = []customerDictionaryField{
	{"customer_type", "客户类型", "customer_type", func(c *odm_model.Customer) string { return c.CustomerType }, func(i *CustomerInput) *string { return &i.CustomerType }},
	{"cooperation_status", "合作状态", "customer_cooperation_status", func(c *odm_model.Customer) string { return c.CooperationStatus }, func(i *CustomerInput) *string { return &i.CooperationStatus }},
	{"scale", "规模", "customer_scale", func(c *odm_model.Customer) string { return c.Scale }, func(i *CustomerInput) *string { return &i.Scale }},
	{"country", "国家 / 地区", "country_region", func(c *odm_model.Customer) string { return c.Country }, func(i *CustomerInput) *string { return &i.Country }},
	{"market", "所属市场", "market_region", func(c *odm_model.Customer) string { return c.Market }, func(i *CustomerInput) *string { return &i.Market }},
	{"customer_group", "客户群组", "customer_group", func(c *odm_model.Customer) string { return c.CustomerGroup }, func(i *CustomerInput) *string { return &i.CustomerGroup }},
	{"customer_grade", "客户级别", "customer_grade", func(c *odm_model.Customer) string { return c.CustomerGrade }, func(i *CustomerInput) *string { return &i.CustomerGrade }},
	{"customer_source", "客户来源", "customer_source", func(c *odm_model.Customer) string { return c.CustomerSource }, func(i *CustomerInput) *string { return &i.CustomerSource }},
	{"customer_nature", "客户性质", "customer_nature", func(c *odm_model.Customer) string { return c.CustomerNature }, func(i *CustomerInput) *string { return &i.CustomerNature }},
	{"industry", "行业", "customer_industry", func(c *odm_model.Customer) string { return c.Industry }, func(i *CustomerInput) *string { return &i.Industry }},
}

func registerCustomerDictionarySources() {
	for _, field := range customerDictionaryFields {
		code := field.dictionary
		RegisterColumnOptionSource(code, func(ctx context.Context) []SchemaOption {
			choices, err := loadDictionaryChoices(ctx, []string{code})
			if err != nil {
				log.Error("读取字典 %s: %v", code, err)
				return nil
			}
			return choices[code].options(false)
		})
	}
}

type CustomerDictionaryOption struct {
	Value  string
	Label  string
	Active bool
}

func CustomerDictionaryOptions(ctx context.Context) (map[string][]CustomerDictionaryOption, error) {
	choices, err := loadCustomerDictionaries(ctx)
	if err != nil {
		return nil, err
	}
	result := make(map[string][]CustomerDictionaryOption, len(customerDictionaryFields))
	for _, field := range customerDictionaryFields {
		set := choices[field.dictionary]
		if set == nil {
			continue
		}
		for _, item := range set.Items {
			result[field.key] = append(result[field.key], CustomerDictionaryOption{
				Value: item.Code, Label: item.Label, Active: set.Dictionary.Enabled && item.Enabled,
			})
		}
	}
	return result, nil
}

func loadCustomerDictionaries(ctx context.Context) (map[string]*dictionaryChoices, error) {
	codes := make([]string, 0, len(customerDictionaryFields))
	for _, field := range customerDictionaryFields {
		codes = append(codes, field.dictionary)
	}
	return loadDictionaryChoices(ctx, codes)
}

func LoadCustomerDictionaryLabels(ctx context.Context, customers ...*odm_model.Customer) error {
	if len(customers) == 0 {
		return nil
	}
	choices, err := loadCustomerDictionaries(ctx)
	if err != nil {
		return err
	}
	labels := make(map[string]map[string]string, len(choices))
	for code, set := range choices {
		items := make(map[string]string, len(set.Items))
		for _, item := range set.Items {
			items[item.Code] = item.Label
		}
		labels[code] = items
	}
	for _, customer := range customers {
		customer.DictionaryLabels = make(map[string]string, len(customerDictionaryFields))
		for _, field := range customerDictionaryFields {
			value := field.value(customer)
			label := labels[field.dictionary][value]
			if label == "" {
				label = value // Free-text values stored before dictionaries remain legible.
			}
			customer.DictionaryLabels[field.key] = label
		}
	}
	return nil
}

func (input *CustomerInput) validateDictionaries(ctx context.Context, previous *odm_model.Customer) error {
	var codes []string
	for _, field := range customerDictionaryFields {
		value := field.input(input)
		if *value != "" && (previous == nil || *value != field.value(previous)) {
			codes = append(codes, field.dictionary)
		}
	}
	if len(codes) == 0 {
		return nil
	}
	choices, err := loadDictionaryChoices(ctx, codes)
	if err != nil {
		return err
	}
	for _, field := range customerDictionaryFields {
		value := field.input(input)
		if *value == "" || (previous != nil && *value == field.value(previous)) {
			continue
		}
		options := choices[field.dictionary].options(true)
		code := matchingDictionaryCode(options, *value)
		if code == "" {
			return fmt.Errorf("%s请选择启用的字典选项", field.label)
		}
		*value = code
	}
	return nil
}

// Match codes before labels. A label shared by different options is ambiguous.
func matchingDictionaryCode(options []SchemaOption, value string) string {
	var labelMatch string
	ambiguous := false
	for _, option := range options {
		if strings.EqualFold(option.Value, value) {
			return option.Value
		}
		if option.Label == value {
			ambiguous = labelMatch != ""
			labelMatch = option.Value
		}
	}
	if ambiguous {
		return ""
	}
	return labelMatch
}
