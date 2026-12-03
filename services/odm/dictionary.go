// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
)

//go:embed dictionary_init/*.json
var dictionarySeeds embed.FS

var dictionaryCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
var dictionaryItemCodePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.+-]{0,63}$`)

type dictionarySeed struct {
	Code        string
	Name        string
	Description string
	Items       []struct {
		Code  string
		Label string
	}
}

// InitializeDictionaries inserts missing definitions and items after ORM sync.
// It preserves administrator changes, including disabled built-in items.
func InitializeDictionaries(ctx context.Context) error {
	if !setting.InstallLock {
		return nil
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		for _, file := range []string{"common.json", "odm_cosmetics.json"} {
			data, err := dictionarySeeds.ReadFile("dictionary_init/" + file)
			if err != nil {
				return err
			}
			var seeds []dictionarySeed
			if err := json.Unmarshal(data, &seeds); err != nil {
				return fmt.Errorf("读取字典初始化 %s: %w", file, err)
			}
			for _, seed := range seeds {
				if err := insertMissingDictionarySeed(ctx, seed); err != nil {
					return fmt.Errorf("初始化字典 %s: %w", seed.Code, err)
				}
			}
		}
		return nil
	})
}

func insertMissingDictionarySeed(ctx context.Context, seed dictionarySeed) error {
	engine := db.GetEngine(ctx)
	dictionary := new(odm_model.Dictionary)
	has, err := engine.Where("code = ?", seed.Code).Get(dictionary)
	if err != nil {
		return err
	}
	if !has {
		dictionary = &odm_model.Dictionary{Code: seed.Code, Name: seed.Name, Description: seed.Description, Enabled: true}
		if _, err := engine.Insert(dictionary); err != nil {
			return err
		}
	}
	items, err := odm_model.ListDictionaryItems(ctx, []int64{dictionary.ID})
	if err != nil {
		return err
	}
	known := make(map[string]bool, len(items))
	for _, item := range items {
		known[strings.ToLower(item.Code)] = true
	}
	var missing []odm_model.DictionaryItem
	for i, item := range seed.Items {
		key := strings.ToLower(item.Code)
		if !known[key] {
			missing = append(missing, odm_model.DictionaryItem{
				DictionaryID: dictionary.ID, Code: item.Code, Label: item.Label, Enabled: true, SortOrder: (i + 1) * 10,
			})
			known[key] = true
		}
	}
	if len(missing) > 0 {
		_, err = engine.Insert(&missing)
	}
	return err
}

type dictionaryChoices struct {
	Dictionary odm_model.Dictionary
	Items      []odm_model.DictionaryItem
}

func loadDictionaryChoices(ctx context.Context, codes []string) (map[string]*dictionaryChoices, error) {
	dictionaries, err := odm_model.ListDictionariesByCode(ctx, codes)
	if err != nil {
		return nil, err
	}
	byCode := make(map[string]*dictionaryChoices, len(dictionaries))
	byID := make(map[int64]*dictionaryChoices, len(dictionaries))
	ids := make([]int64, 0, len(dictionaries))
	for _, dictionary := range dictionaries {
		current := &dictionaryChoices{Dictionary: dictionary}
		byCode[dictionary.Code], byID[dictionary.ID] = current, current
		ids = append(ids, dictionary.ID)
	}
	items, err := odm_model.ListDictionaryItems(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		current := byID[item.DictionaryID]
		current.Items = append(current.Items, item)
	}
	return byCode, nil
}

func (d *dictionaryChoices) options(activeOnly bool) []SchemaOption {
	if d == nil || (activeOnly && !d.Dictionary.Enabled) {
		return nil
	}
	options := make([]SchemaOption, 0, len(d.Items))
	for _, item := range d.Items {
		if !activeOnly || item.Enabled {
			options = append(options, SchemaOption{Value: item.Code, Label: item.Label})
		}
	}
	return options
}

// SaveDictionary edits display metadata only. Codes are stable business keys.
func SaveDictionary(ctx context.Context, id int64, input odm_model.Dictionary) error {
	input.Code = strings.TrimSpace(input.Code)
	input.Name = strings.TrimSpace(input.Name)
	input.Description = strings.TrimSpace(input.Description)
	if input.Name == "" || utf8.RuneCountInString(input.Name) > 100 || utf8.RuneCountInString(input.Description) > 500 || !checkSchemaText(input.Name) {
		return fmt.Errorf("请填写有效的字典名称和说明")
	}
	engine := db.GetEngine(ctx)
	if id != 0 {
		existing, err := odm_model.GetDictionaryByID(ctx, id)
		if err != nil {
			return err
		}
		if existing == nil {
			return fmt.Errorf("字典不存在")
		}
		_, err = engine.ID(id).Cols("name", "description", "enabled").Update(&input)
		return err
	}
	if !dictionaryCodePattern.MatchString(input.Code) {
		return fmt.Errorf("字典编码以小写字母开头，仅使用小写字母、数字和下划线，最多 64 个字符")
	}
	exists, err := engine.Where("code = ?", input.Code).Exist(new(odm_model.Dictionary))
	if err != nil {
		return err
	}
	if exists {
		return fmt.Errorf("字典编码已存在")
	}
	_, err = engine.Insert(&input)
	return err
}

func SaveDictionaryItem(ctx context.Context, dictionaryID, id int64, input odm_model.DictionaryItem) error {
	dictionary, err := odm_model.GetDictionaryByID(ctx, dictionaryID)
	if err != nil {
		return err
	}
	if dictionary == nil {
		return fmt.Errorf("字典不存在")
	}
	input.DictionaryID = dictionaryID
	input.Code = strings.TrimSpace(input.Code)
	input.Label = strings.TrimSpace(input.Label)
	if input.Label == "" || utf8.RuneCountInString(input.Label) > 100 || !checkSchemaText(input.Label) || input.SortOrder < 0 || input.SortOrder > 1000000 {
		return fmt.Errorf("请填写有效的选项名称和排序")
	}
	engine := db.GetEngine(ctx)
	if id != 0 {
		exists, err := engine.ID(id).Where("dictionary_id = ?", dictionaryID).Exist(new(odm_model.DictionaryItem))
		if err != nil {
			return err
		}
		if !exists {
			return fmt.Errorf("选项不存在")
		}
		_, err = engine.ID(id).Where("dictionary_id = ?", dictionaryID).Cols("label", "sort_order", "enabled").Update(&input)
		return err
	}
	if !dictionaryItemCodePattern.MatchString(input.Code) {
		return fmt.Errorf("选项编码以字母或数字开头，仅使用字母、数字及 _ . + -，最多 64 个字符")
	}
	exists, err := engine.Where("dictionary_id = ? AND LOWER(code) = ?", dictionaryID, strings.ToLower(input.Code)).Exist(new(odm_model.DictionaryItem))
	if err != nil {
		return err
	}
	if exists {
		return fmt.Errorf("该字典下的选项编码已存在")
	}
	_, err = engine.Insert(&input)
	return err
}
