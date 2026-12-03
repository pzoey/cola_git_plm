// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"math/big"
	"strings"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/log"

	"xorm.io/builder"
)

const (
	quantityUnitDictionary = "quantity_unit"
	currencyDictionary     = "currency"
)

// Legacy spellings used before material and BOM forms stored dictionary codes.
var quantityUnitAliases = map[string]string{
	"件": "piece", "个": "piece", "pc": "piece", "pcs": "piece", "ea": "piece",
	"瓶": "bottle", "套": "set", "盒": "box", "箱": "carton", "板": "pallet",
	"g": "gram", "克": "gram", "kg": "kilogram", "公斤": "kilogram", "千克": "kilogram", "t": "tonne", "吨": "tonne",
	"ml": "millilitre", "毫升": "millilitre", "l": "litre", "升": "litre",
	"mm": "millimetre", "毫米": "millimetre", "cm": "centimetre", "厘米": "centimetre", "m": "metre", "米": "metre",
}

func quantityUnitKey(value string) string {
	key := strings.ToLower(strings.TrimSpace(value))
	if alias := quantityUnitAliases[key]; alias != "" {
		return alias
	}
	return key
}

type metricUnit struct {
	dimension string
	scale     int64
}

// Scales are relative to grams, millilitres and millimetres respectively.
var metricUnits = map[string]metricUnit{
	"gram": {"mass", 1}, "kilogram": {"mass", 1000}, "tonne": {"mass", 1000000},
	"millilitre": {"volume", 1}, "litre": {"volume", 1000},
	"millimetre": {"length", 1}, "centimetre": {"length", 10}, "metre": {"length", 1000},
}

func quantityInPriceUnit(quantity *big.Rat, from, to string) (*big.Rat, bool) {
	from, to = quantityUnitKey(from), quantityUnitKey(to)
	if from == "" || to == "" {
		return nil, false
	}
	if from == to {
		return new(big.Rat).Set(quantity), true
	}
	source, sourceOK := metricUnits[from]
	target, targetOK := metricUnits[to]
	if !sourceOK || !targetOK || source.dimension != target.dimension {
		return nil, false
	}
	return new(big.Rat).Mul(quantity, big.NewRat(source.scale, target.scale)), true
}

func activeDictionaryCode(choices *dictionaryChoices, value, previous, field string, maxLen int) (string, error) {
	if previous != "" && value == previous {
		return previous, nil
	}
	options := choices.options(true)
	code := matchingDictionaryCode(options, value)
	if code == "" && choices != nil && choices.Dictionary.Code == quantityUnitDictionary {
		code = matchingDictionaryCode(options, quantityUnitKey(value))
	}
	if code == "" || len(code) > maxLen {
		return "", fmt.Errorf("%s请选择启用的字典选项", field)
	}
	return code, nil
}

func (input *MaterialInput) validateMeasurementDictionaries(ctx context.Context, previous *odm_model.Material) error {
	choices, err := loadDictionaryChoices(ctx, []string{quantityUnitDictionary, currencyDictionary})
	if err != nil {
		return err
	}
	var oldUnit, oldCurrency string
	if previous != nil {
		oldUnit, oldCurrency = previous.Unit, previous.Currency
	}
	input.Unit, err = activeDictionaryCode(choices[quantityUnitDictionary], input.Unit, oldUnit, "计量单位", 30)
	if err != nil {
		return err
	}
	input.Currency, err = activeDictionaryCode(choices[currencyDictionary], input.Currency, oldCurrency, "币种", 10)
	return err
}

func validateBOMUnit(ctx context.Context, value, previous string) (string, error) {
	choices, err := loadDictionaryChoices(ctx, []string{quantityUnitDictionary})
	if err != nil {
		return "", err
	}
	return activeDictionaryCode(choices[quantityUnitDictionary], value, previous, "BOM 计量单位", 30)
}

type MeasurementOptions struct {
	Units      []SchemaOption
	Currencies []SchemaOption
	UnitLabels map[string]string
	// UnitCodes maps a legacy spelling to the code a new form may select.
	UnitCodes map[string]string
}

func MaterialMeasurementOptions(ctx context.Context, currentUnit, currentCurrency string) (*MeasurementOptions, error) {
	choices, err := loadDictionaryChoices(ctx, []string{quantityUnitDictionary, currencyDictionary})
	if err != nil {
		return nil, err
	}
	units, currencies := choices[quantityUnitDictionary], choices[currencyDictionary]
	options := &MeasurementOptions{
		Units:      measurementsForEdit(units, currentUnit),
		Currencies: measurementsForEdit(currencies, currentCurrency),
		UnitLabels: quantityUnitLabels(units),
		UnitCodes:  make(map[string]string),
	}
	active := units.options(true)
	for _, option := range active {
		options.UnitCodes[option.Value] = option.Value
		options.UnitCodes[option.Label] = option.Value
	}
	for alias, code := range quantityUnitAliases {
		if options.UnitCodes[code] != "" {
			options.UnitCodes[alias] = code
		}
	}
	return options, nil
}

func measurementsForEdit(choices *dictionaryChoices, current string) []SchemaOption {
	active := choices.options(true)
	if current == "" {
		return active
	}
	for _, option := range active {
		if option.Value == current {
			return active
		}
	}
	label := current
	for _, option := range choices.options(false) {
		if option.Value == current {
			label = option.Label
			break
		}
	}
	return append(active, SchemaOption{Value: current, Label: label + "（当前值）"})
}

func quantityUnitLabels(units *dictionaryChoices) map[string]string {
	labels := make(map[string]string)
	for _, option := range units.options(false) {
		labels[quantityUnitKey(option.Value)] = option.Label
	}
	return labels
}

func materialUnitFilterOptions(ctx context.Context) []SchemaOption {
	choices, err := loadDictionaryChoices(ctx, []string{quantityUnitDictionary})
	if err != nil {
		log.Error("读取物料单位选项: %v", err)
		return nil
	}
	return choices[quantityUnitDictionary].options(false)
}

func materialUnitFilter(filter *ListFilter) builder.Cond {
	expanded := *filter
	expanded.Values = append([]string(nil), filter.Values...)
	for _, value := range filter.Values {
		for alias, code := range quantityUnitAliases {
			if code == value && alias != value {
				expanded.Values = append(expanded.Values, alias)
			}
		}
	}
	return columnFilterCond("unit", &expanded)
}
