package odm

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestBuildProductTeamSyncTargetCanonical(t *testing.T) {
	first, firstHash, err := buildProductTeamSyncTarget([]int64{9, 2, 5}, 2)
	if err != nil { t.Fatal(err) }
	second, secondHash, err := buildProductTeamSyncTarget([]int64{5, 9, 2}, 2)
	if err != nil { t.Fatal(err) }
	if first != second || firstHash != secondHash {
		t.Fatalf("member ordering must not change target: %q/%q != %q/%q", first, firstHash, second, secondHash)
	}
	changed, changedHash, err := buildProductTeamSyncTarget([]int64{2, 5, 9}, 5)
	if err != nil { t.Fatal(err) }
	if changed != first || changedHash == firstHash {
		t.Fatalf("leader change must produce a distinct target hash")
	}
	var ids []int64
	if err := json.Unmarshal([]byte(first), &ids); err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(ids, []int64{2, 5, 9}) {
		t.Fatalf("unexpected canonical member order: %#v", ids)
	}
}
