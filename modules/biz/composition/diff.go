// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package composition

import (
	"fmt"
	"slices"
	"strings"
)

type Change struct {
	LineID      string
	Kind        string
	Description string
}

func Diff(before, after []Row) ([]Change, error) {
	before, err := Normalize(before)
	if err != nil {
		return nil, err
	}
	after, err = Normalize(after)
	if err != nil {
		return nil, err
	}
	old, next := map[string]Row{}, map[string]Row{}
	ids := map[string]bool{}
	for _, r := range before {
		old[r.LineID] = r
		ids[r.LineID] = true
	}
	for _, r := range after {
		next[r.LineID] = r
		ids[r.LineID] = true
	}
	order := make([]string, 0, len(ids))
	for id := range ids {
		order = append(order, id)
	}
	slices.Sort(order)
	changes := make([]Change, 0)
	for _, id := range order {
		a, was := old[id]
		b, now := next[id]
		if !was {
			changes = append(changes, Change{LineID: id, Kind: "add", Description: fmt.Sprintf("新增物料 %s（%s），数量 %s %s", b.MaterialCode, b.MaterialName, b.Quantity, b.Unit)})
			continue
		}
		if !now {
			changes = append(changes, Change{LineID: id, Kind: "remove", Description: fmt.Sprintf("删除物料 %s（%s），数量 %s %s", a.MaterialCode, a.MaterialName, a.Quantity, a.Unit)})
			continue
		}
		if a == b {
			continue
		}
		kind := "update"
		parts := make([]string, 0, 6)
		if a.MaterialCode != b.MaterialCode {
			kind = "replace"
			parts = append(parts, "物料 "+a.MaterialCode+" → "+b.MaterialCode)
		}
		for _, field := range []struct{ name, from, to string }{{"名称", a.MaterialName, b.MaterialName}, {"规格", a.Specification, b.Specification}, {"数量", a.Quantity, b.Quantity}, {"单位", a.Unit, b.Unit}, {"备注", a.Note, b.Note}} {
			if field.from != field.to {
				parts = append(parts, field.name+"："+field.from+" → "+field.to)
			}
		}
		changes = append(changes, Change{LineID: id, Kind: kind, Description: strings.Join(parts, "；")})
	}
	return changes, nil
}

func Summary(changes []Change) string {
	var b strings.Builder
	for _, change := range changes {
		fmt.Fprintf(&b, "[%s] %s\n", change.LineID, change.Description)
	}
	return b.String()
}
