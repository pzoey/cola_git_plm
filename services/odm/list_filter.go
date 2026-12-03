// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	odm_model "gitea.dev/models/odm"

	"xorm.io/builder"
)

// URL format of the column header filters and the sort (one list, one URL):
//
//	f_<key>=v1&f_<key>=v2  enum / user / bool values, or the text to contain
//	f_<key>=__empty__      also (or only) rows where the value is empty
//	f_<key>=__nempty__     rows where the value is not empty
//	f_<key>=__all__        no filter, also not the column default
//	fmin_<key>=a&fmax_<key>=b  number or date range, either side optional
//	sort=<key> / sort=-<key>   single column sort, ascending / descending
//
// <key> is always a list column key; the SQL column comes from the column
// definitions. Unknown keys, values and operators are ignored.
const (
	ListFilterParam   = "f_"
	ListMinParam      = "fmin_"
	ListMaxParam      = "fmax_"
	ListSortParam     = "sort"
	ListEmptyValue    = "__empty__"
	ListNotEmptyValue = "__nempty__"
	ListAllValue      = "__all__"

	listFilterMaxValues = 50
	listFilterMaxText   = 100
)

// ListOperatorsForFieldType returns the list filter operators of a column
// field type. They are the Schema operators of the matching control
// (OperatorsForFieldType); a list also matches text by containment, and a
// user column, which has no Schema control, uses the select operators.
func ListOperatorsForFieldType(fieldType string) []string {
	switch fieldType {
	case odm_model.ColumnFieldUser:
		return OperatorsForFieldType(SchemaControlSelect)
	case odm_model.ColumnFieldText, odm_model.ColumnFieldTextarea:
		return append([]string{OperatorContains}, OperatorsForFieldType(SchemaControlForColumnType(fieldType))...)
	}
	return OperatorsForFieldType(SchemaControlForColumnType(fieldType))
}

func listOperatorAllowed(fieldType, op string) bool {
	return slices.Contains(ListOperatorsForFieldType(fieldType), op)
}

// ListFilter is one parsed column filter.
type ListFilter struct {
	Key, Label, Type string
	Values           []string
	Empty, NotEmpty  bool
	Min, Max         string
	// Default marks a filter applied because the URL did not name the column.
	Default bool
	Scale   float64
	Loc     *time.Location
}

// Active reports whether the filter restricts anything.
func (f *ListFilter) Active() bool {
	return f != nil && (len(f.Values) > 0 || f.Empty || f.NotEmpty || f.Min != "" || f.Max != "")
}

// ListParam is one hidden query field kept by a panel or the search form.
type ListParam struct{ Name, Value string }

// ListHeadOption is one choice of an enum, user or bool panel.
type ListHeadOption struct {
	Value, Label string
	Checked      bool
}

// ListHead is the column header of one list column.
type ListHead struct {
	Key, Label, Type string
	Filterable       bool
	Sortable         bool
	Nullable         bool
	Active           bool
	SortDir          string // "asc", "desc" or ""
	AscURL, DescURL  string
	SortClearURL     string
	ClearURL         string
	Action           string
	Keep             []ListParam
	Options          []*ListHeadOption
	Text             string
	Min, Max         string
	Empty, NotEmpty  bool
	InputType        string // number, date or datetime-local for range panels
	Panel            string // text, options or range
	// HasDefault marks a column with a default filter; its panel sends
	// __all__ so clearing every choice shows all rows instead of the default.
	HasDefault bool
}

// ListChip is one active filter or the sort shown in the toolbar.
type ListChip struct {
	Label, Text, RemoveURL string
	Sort                   bool
}

// ListGridOptions describes one list request.
type ListGridOptions struct {
	Code     string
	Action   string // list URL without query, AppSubURL included
	Query    url.Values
	Columns  []*ListColumn // the columns the caller may see
	Defaults map[string][]string
	// Alias qualifies plain field columns, e.g. "odm_project" in a join.
	Alias string
	Loc   *time.Location
}

// ListGrid is the parsed header state of one list request.
type ListGrid struct {
	Code         string
	Action       string
	Keyword      string
	KeywordKeep  []ListParam
	Heads        map[string]*ListHead
	Chips        []*ListChip
	ClearAllURL  string
	filters      map[string]*ListFilter
	conds        []builder.Cond
	sortCol      string
	sortExpr     string
	sortDesc     bool
	query        url.Values
	defaultsUsed map[string]bool
}

// Head returns the header of a column, or nil for a plain header.
func (g *ListGrid) Head(key string) *ListHead {
	if g == nil {
		return nil
	}
	return g.Heads[key]
}

// Filter returns the parsed filter of a column, or nil.
func (g *ListGrid) Filter(key string) *ListFilter {
	if g == nil {
		return nil
	}
	return g.filters[key]
}

// HasFilter reports whether any column filter (default ones excluded) or the
// keyword restricts the list; empty states use it.
func (g *ListGrid) HasFilter() bool {
	if g == nil {
		return false
	}
	if g.Keyword != "" {
		return true
	}
	for key, f := range g.filters {
		if f.Active() && !g.defaultsUsed[key] {
			return true
		}
	}
	return false
}

// Spec returns the conditions and the sort for the model query.
func (g *ListGrid) Spec() odm_model.ListSpec {
	if g == nil {
		return odm_model.ListSpec{}
	}
	spec := odm_model.ListSpec{SortCol: g.sortCol, SortExpr: g.sortExpr, SortDesc: g.sortDesc}
	if len(g.conds) > 0 {
		spec.Filter = builder.And(g.conds...)
	}
	return spec
}

func (g *ListGrid) urlWith(change func(url.Values)) string {
	q := url.Values{}
	for k, vs := range g.query {
		q[k] = append([]string(nil), vs...)
	}
	q.Del("page")
	change(q)
	if enc := q.Encode(); enc != "" {
		return g.Action + "?" + enc
	}
	return g.Action
}

func (g *ListGrid) keep(skip func(name string) bool) []ListParam {
	params := make([]ListParam, 0, len(g.query))
	for name, vs := range g.query {
		if name == "page" || skip(name) {
			continue
		}
		for _, v := range vs {
			params = append(params, ListParam{Name: name, Value: v})
		}
	}
	slices.SortFunc(params, func(a, b ListParam) int { return strings.Compare(a.Name, b.Name) })
	return params
}

func columnFilterParams(key string) []string {
	return []string{ListFilterParam + key, ListMinParam + key, ListMaxParam + key}
}

// BuildListGrid parses the column filters and the sort of one list request
// and prepares the header panels and the toolbar chips.
func BuildListGrid(ctx context.Context, opts ListGridOptions) *ListGrid {
	g := &ListGrid{
		Code: opts.Code, Action: opts.Action, Heads: map[string]*ListHead{},
		filters: map[string]*ListFilter{}, query: opts.Query, defaultsUsed: map[string]bool{},
	}
	if g.query == nil {
		g.query = url.Values{}
	}
	loc := opts.Loc
	if loc == nil {
		loc = time.Local
	}
	g.Keyword = strings.TrimSpace(g.query.Get("q"))
	g.KeywordKeep = g.keep(func(name string) bool { return name == "q" })
	g.ClearAllURL = g.urlWith(func(q url.Values) {
		for name := range q {
			if strings.HasPrefix(name, ListFilterParam) || strings.HasPrefix(name, ListMinParam) ||
				strings.HasPrefix(name, ListMaxParam) || name == ListSortParam || name == "q" {
				q.Del(name)
			}
		}
	})

	objectCode := ListObjectCode(opts.Code)
	sortKey := strings.TrimSpace(g.query.Get(ListSortParam))
	sortDesc := strings.HasPrefix(sortKey, "-")
	sortKey = strings.TrimPrefix(sortKey, "-")
	var userOptions []SchemaOption
	userOptionsLoaded := false

	for _, col := range opts.Columns {
		var def *ObjectColumn
		if col.Field != "" {
			def = ObjectColumnByKey(objectCode, col.Field)
		}
		fieldType := col.FilterType
		filterable := col.Filter != nil && fieldType != ""
		sortable := col.SortExpression != ""
		sqlCol := ""
		nullable := false
		if def != nil {
			fieldType = def.FieldType
			filterable = def.Filterable
			sortable = def.Sortable
			nullable = def.Nullable
			sqlCol = def.Key
			if opts.Alias != "" {
				sqlCol = opts.Alias + "." + def.Key
			}
		}
		if !filterable && !sortable {
			continue
		}
		label := col.Label
		if label == "" && def != nil {
			label = def.Label
		}
		head := &ListHead{
			Key: col.Key, Label: label, Type: fieldType, Filterable: filterable, Sortable: sortable,
			Nullable: nullable || col.Filter != nil, Action: g.Action,
		}
		g.Heads[col.Key] = head

		if sortable {
			head.AscURL = g.urlWith(func(q url.Values) { q.Set(ListSortParam, col.Key) })
			head.DescURL = g.urlWith(func(q url.Values) { q.Set(ListSortParam, "-"+col.Key) })
			if sortKey == col.Key {
				head.SortDir = "asc"
				if sortDesc {
					head.SortDir = "desc"
				}
				g.sortCol, g.sortExpr, g.sortDesc = sqlCol, col.SortExpression, sortDesc
				head.SortClearURL = g.urlWith(func(q url.Values) { q.Del(ListSortParam) })
				text := "升序"
				if sortDesc {
					text = "降序"
				}
				g.Chips = append(g.Chips, &ListChip{Label: label, Text: text, RemoveURL: head.SortClearURL, Sort: true})
			}
		}
		if !filterable {
			continue
		}

		var options []SchemaOption
		switch {
		case col.FilterOptions != nil:
			options = col.FilterOptions(ctx)
		case fieldType == odm_model.ColumnFieldUser:
			if !userOptionsLoaded {
				userOptions, userOptionsLoaded = ColumnUserOptions(ctx), true
			}
			options = userOptions
		case fieldType == odm_model.ColumnFieldBool:
			options = []SchemaOption{{Value: "true", Label: "是"}, {Value: "false", Label: "否"}}
		case def != nil:
			options = def.OptionList(ctx)
		}

		f := parseListFilter(g.query, col.Key, fieldType, options, loc)
		f.Label, f.Scale = label, col.Scale
		if !f.explicit && opts.Defaults[col.Key] != nil {
			f = parseListFilter(url.Values{ListFilterParam + col.Key: opts.Defaults[col.Key]}, col.Key, fieldType, options, loc)
			f.Label, f.Scale, f.Default = label, col.Scale, true
			g.defaultsUsed[col.Key] = true
		}
		g.filters[col.Key] = f.ListFilter

		head.Keep = g.keep(func(name string) bool { return slices.Contains(columnFilterParams(col.Key), name) })
		head.ClearURL = g.urlWith(func(q url.Values) {
			for _, name := range columnFilterParams(col.Key) {
				q.Del(name)
			}
			if opts.Defaults[col.Key] != nil {
				q.Set(ListFilterParam+col.Key, ListAllValue)
			}
		})
		head.Active = f.Active()
		head.HasDefault = opts.Defaults[col.Key] != nil
		head.Empty, head.NotEmpty, head.Min, head.Max = f.Empty, f.NotEmpty, f.Min, f.Max
		switch fieldType {
		case odm_model.ColumnFieldText, odm_model.ColumnFieldTextarea:
			head.Panel = "text"
			if len(f.Values) > 0 {
				head.Text = f.Values[0]
			}
		case odm_model.ColumnFieldNumber:
			head.Panel, head.InputType = "range", "number"
		case odm_model.ColumnFieldDate:
			head.Panel, head.InputType = "range", "date"
		case odm_model.ColumnFieldDatetime:
			head.Panel, head.InputType = "range", "datetime-local"
		default:
			head.Panel = "options"
			for _, o := range options {
				head.Options = append(head.Options, &ListHeadOption{Value: o.Value, Label: o.Label, Checked: slices.Contains(f.Values, o.Value)})
			}
		}

		if !f.Active() {
			continue
		}
		var cond builder.Cond
		if col.Filter != nil {
			cond = col.Filter(f.ListFilter)
		} else if sqlCol != "" {
			filter := f.ListFilter
			if col.IncludeLegacyOptionLabels && len(filter.Values) > 0 {
				expanded := *filter
				expanded.Values = slices.Clone(filter.Values)
				for _, option := range options {
					if option.Label != option.Value && slices.Contains(filter.Values, option.Value) {
						expanded.Values = append(expanded.Values, option.Label)
					}
				}
				filter = &expanded
			}
			cond = columnFilterCond(sqlCol, filter)
		}
		if cond != nil && cond.IsValid() {
			g.conds = append(g.conds, cond)
		}
		g.Chips = append(g.Chips, &ListChip{Label: label, Text: listFilterText(f.ListFilter, options), RemoveURL: head.ClearURL})
	}
	return g
}

// explicit is set by parseListFilter when the URL names the column.
func parseListFilter(q url.Values, key, fieldType string, options []SchemaOption, loc *time.Location) *listFilterParse {
	f := &listFilterParse{ListFilter: &ListFilter{Key: key, Type: fieldType, Loc: loc}}
	raw := q[ListFilterParam+key]
	minRaw, maxRaw := strings.TrimSpace(q.Get(ListMinParam+key)), strings.TrimSpace(q.Get(ListMaxParam+key))
	f.explicit = len(raw) > 0 || minRaw != "" || maxRaw != ""
	if slices.Contains(raw, ListAllValue) {
		// The panel of a column with a default always sends __all__, so
		// unticking every choice means "all"; picked values still win.
		rest := slices.DeleteFunc(slices.Clone(raw), func(v string) bool { return v == ListAllValue || strings.TrimSpace(v) == "" })
		if len(rest) == 0 && minRaw == "" && maxRaw == "" {
			return f
		}
		raw = rest
	}
	known := map[string]bool{}
	for _, o := range options {
		known[o.Value] = true
	}
	for _, v := range raw {
		v = strings.TrimSpace(v)
		switch v {
		case "":
			continue
		case ListEmptyValue:
			f.Empty = true
			continue
		case ListNotEmptyValue:
			f.NotEmpty = true
			continue
		}
		if len(f.Values) >= listFilterMaxValues {
			break
		}
		switch fieldType {
		case odm_model.ColumnFieldText, odm_model.ColumnFieldTextarea:
			if len(f.Values) == 0 {
				if utf8.RuneCountInString(v) > listFilterMaxText {
					v = string([]rune(v)[:listFilterMaxText])
				}
				f.Values = append(f.Values, v)
			}
		case odm_model.ColumnFieldUser:
			if id, err := strconv.ParseInt(v, 10, 64); err == nil && id > 0 && !slices.Contains(f.Values, v) {
				f.Values = append(f.Values, v)
			}
		case odm_model.ColumnFieldBool:
			if (v == "true" || v == "false") && !slices.Contains(f.Values, v) {
				f.Values = append(f.Values, v)
			}
		case odm_model.ColumnFieldEnum, odm_model.ColumnFieldMultiEnum:
			if (len(known) == 0 || known[v]) && !slices.Contains(f.Values, v) {
				f.Values = append(f.Values, v)
			}
		}
	}
	if f.Empty && f.NotEmpty {
		// Both ticked means every row: no filter.
		f.Empty, f.NotEmpty = false, false
		if len(f.Values) > 0 {
			f.Values = nil
		}
	}
	switch fieldType {
	case odm_model.ColumnFieldNumber:
		if _, err := strconv.ParseFloat(minRaw, 64); err == nil {
			f.Min = minRaw
		}
		if _, err := strconv.ParseFloat(maxRaw, 64); err == nil {
			f.Max = maxRaw
		}
	case odm_model.ColumnFieldDate, odm_model.ColumnFieldDatetime:
		if _, ok := parseListTime(minRaw, fieldType, loc); ok {
			f.Min = minRaw
		}
		if _, ok := parseListTime(maxRaw, fieldType, loc); ok {
			f.Max = maxRaw
		}
	}
	return f
}

type listFilterParse struct {
	*ListFilter
	explicit bool
}

func parseListTime(raw, fieldType string, loc *time.Location) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, false
	}
	layouts := []string{"2006-01-02"}
	if fieldType == odm_model.ColumnFieldDatetime {
		layouts = []string{"2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02"}
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, raw, loc); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// columnFilterCond builds the condition of a plain field column. The column
// name comes from the field definitions; values are bound parameters.
func columnFilterCond(col string, f *ListFilter) builder.Cond {
	emptyCond := builder.Or(builder.IsNull{col}, builder.Eq{col: ""})
	notEmptyCond := builder.And(builder.NotNull{col}, builder.Neq{col: ""})
	switch f.Type {
	case odm_model.ColumnFieldUser:
		emptyCond = builder.Or(builder.IsNull{col}, builder.Eq{col: 0})
		notEmptyCond = builder.Gt{col: 0}
	case odm_model.ColumnFieldNumber:
		emptyCond = builder.IsNull{col}
		notEmptyCond = builder.NotNull{col}
	case odm_model.ColumnFieldDate, odm_model.ColumnFieldDatetime:
		floor := time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)
		emptyCond = builder.Or(builder.IsNull{col}, builder.Lt{col: floor})
		notEmptyCond = builder.And(builder.NotNull{col}, builder.Gte{col: floor})
	case odm_model.ColumnFieldBool:
		emptyCond = builder.IsNull{col}
		notEmptyCond = builder.NotNull{col}
	}

	conds := make([]builder.Cond, 0, 3)
	var values builder.Cond
	switch f.Type {
	case odm_model.ColumnFieldText, odm_model.ColumnFieldTextarea:
		if len(f.Values) > 0 && listOperatorAllowed(f.Type, OperatorContains) {
			values = builder.Expr("LOWER("+col+") LIKE ?", "%"+strings.ToLower(f.Values[0])+"%")
		}
	case odm_model.ColumnFieldEnum, odm_model.ColumnFieldUser:
		if len(f.Values) > 0 && listOperatorAllowed(f.Type, OperatorEq) {
			values = builder.In(col, stringsToAny(f.Values, f.Type == odm_model.ColumnFieldUser)...)
		}
	case odm_model.ColumnFieldMultiEnum:
		if len(f.Values) > 0 && listOperatorAllowed(f.Type, OperatorContains) {
			picked := make([]builder.Cond, 0, len(f.Values))
			for _, v := range f.Values {
				picked = append(picked, builder.Like{col, `"` + v + `"`})
			}
			values = builder.Or(picked...)
		}
	case odm_model.ColumnFieldBool:
		if len(f.Values) == 1 && listOperatorAllowed(f.Type, OperatorEq) {
			values = builder.Eq{col: f.Values[0] == "true"}
		}
	case odm_model.ColumnFieldNumber:
		rng := make([]builder.Cond, 0, 2)
		if v, err := strconv.ParseFloat(f.Min, 64); err == nil && listOperatorAllowed(f.Type, OperatorGte) {
			rng = append(rng, builder.Gte{col: scaleNumber(v, f.Scale)})
		}
		if v, err := strconv.ParseFloat(f.Max, 64); err == nil && listOperatorAllowed(f.Type, OperatorLte) {
			rng = append(rng, builder.Lte{col: scaleNumber(v, f.Scale)})
		}
		if len(rng) > 0 {
			values = builder.And(rng...)
		}
	case odm_model.ColumnFieldDate, odm_model.ColumnFieldDatetime:
		rng := make([]builder.Cond, 0, 2)
		if t, ok := parseListTime(f.Min, f.Type, f.Loc); ok && listOperatorAllowed(f.Type, OperatorGte) {
			rng = append(rng, builder.Gte{col: t})
		}
		if t, ok := parseListTime(f.Max, f.Type, f.Loc); ok && listOperatorAllowed(f.Type, OperatorLt) {
			// The end is inclusive: the whole day, or the whole minute.
			if f.Type == odm_model.ColumnFieldDate || len(f.Max) == len("2006-01-02") {
				t = t.AddDate(0, 0, 1)
			} else {
				t = t.Add(time.Minute)
			}
			rng = append(rng, builder.Lt{col: t})
		}
		if len(rng) > 0 {
			values = builder.And(rng...)
		}
	}
	if values != nil {
		conds = append(conds, values)
	}
	if f.Empty && listOperatorAllowed(f.Type, OperatorIsEmpty) {
		conds = append(conds, emptyCond)
	}
	if len(conds) > 1 {
		// Picked values or the empty value: either matches.
		return builder.Or(conds...)
	}
	if f.NotEmpty && listOperatorAllowed(f.Type, OperatorIsNotEmpty) {
		conds = append(conds, notEmptyCond)
		return builder.And(conds...)
	}
	if len(conds) == 1 {
		return conds[0]
	}
	return nil
}

func scaleNumber(v, scale float64) any {
	if scale > 0 {
		return int64(v*scale + 0.5)
	}
	return v
}

func stringsToAny(values []string, asInt bool) []any {
	out := make([]any, 0, len(values))
	for _, v := range values {
		if asInt {
			id, _ := strconv.ParseInt(v, 10, 64)
			out = append(out, id)
			continue
		}
		out = append(out, v)
	}
	return out
}

func listFilterText(f *ListFilter, options []SchemaOption) string {
	parts := make([]string, 0, len(f.Values)+2)
	switch f.Type {
	case odm_model.ColumnFieldText, odm_model.ColumnFieldTextarea:
		if len(f.Values) > 0 {
			parts = append(parts, "包含“"+f.Values[0]+"”")
		}
	case odm_model.ColumnFieldNumber:
		switch {
		case f.Min != "" && f.Max != "":
			parts = append(parts, fmt.Sprintf("%s ~ %s", f.Min, f.Max))
		case f.Min != "":
			parts = append(parts, "≥ "+f.Min)
		case f.Max != "":
			parts = append(parts, "≤ "+f.Max)
		}
	case odm_model.ColumnFieldDate, odm_model.ColumnFieldDatetime:
		minText, maxText := strings.Replace(f.Min, "T", " ", 1), strings.Replace(f.Max, "T", " ", 1)
		switch {
		case f.Min != "" && f.Max != "":
			parts = append(parts, fmt.Sprintf("从%s到%s", minText, maxText))
		case f.Min != "":
			parts = append(parts, "从"+minText+"起")
		case f.Max != "":
			parts = append(parts, "到"+maxText+"止")
		}
	default:
		labels := map[string]string{}
		for _, o := range options {
			labels[o.Value] = o.Label
		}
		for _, v := range f.Values {
			if label := labels[v]; label != "" {
				parts = append(parts, label)
			} else {
				parts = append(parts, v)
			}
		}
	}
	if f.Empty {
		parts = append(parts, "空(未填写)")
	}
	if f.NotEmpty {
		parts = append(parts, "不为空")
	}
	text := strings.Join(parts, "、")
	if f.Default {
		text += "（默认）"
	}
	return text
}

// RelatedTextFilter builds the condition of a column that shows the name of
// a referenced row: fkCol IN (SELECT id FROM table WHERE LOWER(nameCol) LIKE ?).
// Empty means no reference (fkCol = 0). All identifiers are source constants.
func RelatedTextFilter(fkCol, table, nameCol string) func(f *ListFilter) builder.Cond {
	return func(f *ListFilter) builder.Cond {
		conds := make([]builder.Cond, 0, 2)
		if len(f.Values) > 0 && listOperatorAllowed(odm_model.ColumnFieldText, OperatorContains) {
			sub := builder.Select("id").From(table).Where(builder.Expr("LOWER("+nameCol+") LIKE ?", "%"+strings.ToLower(f.Values[0])+"%"))
			conds = append(conds, builder.In(fkCol, sub))
		}
		if f.Empty {
			conds = append(conds, builder.Eq{fkCol: 0})
		}
		if len(conds) > 0 {
			return builder.Or(conds...)
		}
		if f.NotEmpty {
			return builder.Gt{fkCol: 0}
		}
		return nil
	}
}

// SubqueryTextFilter builds the condition of a column whose value lives in
// another table keyed by this row: idCol IN (SELECT keyCol FROM table WHERE
// LOWER(valueCol) LIKE ?). Empty means no such row.
func SubqueryTextFilter(idCol, table, keyCol, valueCol string) func(f *ListFilter) builder.Cond {
	return func(f *ListFilter) builder.Cond {
		has := builder.Select(keyCol).From(table).Where(builder.And(builder.NotNull{valueCol}, builder.Neq{valueCol: ""}))
		conds := make([]builder.Cond, 0, 2)
		if len(f.Values) > 0 && listOperatorAllowed(odm_model.ColumnFieldText, OperatorContains) {
			sub := builder.Select(keyCol).From(table).Where(builder.Expr("LOWER("+valueCol+") LIKE ?", "%"+strings.ToLower(f.Values[0])+"%"))
			conds = append(conds, builder.In(idCol, sub))
		}
		if f.Empty {
			conds = append(conds, builder.NotIn(idCol, has))
		}
		if len(conds) > 0 {
			return builder.Or(conds...)
		}
		if f.NotEmpty {
			return builder.In(idCol, has)
		}
		return nil
	}
}

// ColumnFilter builds the condition of a source-declared column of the list
// table that has no business object field, e.g. a legacy name column. col is
// a constant of the caller, never a request value.
func ColumnFilter(col string) func(f *ListFilter) builder.Cond {
	return func(f *ListFilter) builder.Cond { return columnFilterCond(col, f) }
}
