package generator

import (
	"go/token"
	gotypes "go/types"
	"testing"

	"github.com/go-generalize/go-easyparser/types"
)

// TestRestorableKeptName pins that a lost field is not restored when a kept field has its Go name.
// The parse keyed by Go field name can miss the kept one: a struct that refers back to the model
// has no fields yet while the reference is parsed, and which of them is parsed first varies.
func TestRestorableKeptName(t *testing.T) {
	promoted := &token.Position{Filename: "b.go", Line: 2, Column: 2}
	direct := &token.Position{Filename: "restored.go", Line: 5, Column: 2}

	obj := &types.Object{Entries: map[string]types.ObjectEntry{
		"R": {RawName: "R", Type: &types.String{}, Position: promoted},
	}}
	byFieldName := &types.Object{Entries: map[string]types.ObjectEntry{
		"R": {RawName: "R", RawTag: `json:"Winner"`, Type: &types.String{}, Position: direct, FieldIndex: 1},
	}}

	goStruct := gotypes.NewStruct([]*gotypes.Var{
		gotypes.NewField(token.NoPos, nil, "R", gotypes.Typ[gotypes.String], false),
	}, nil)

	if got := restorable(obj, byFieldName, goStruct, true); len(got) != 0 {
		t.Errorf("restorable() = %v, want none", got)
	}
}

func TestParentPaths(t *testing.T) {
	tests := map[string][]string{
		"A":       nil,
		"X.Y":     {"X"},
		"A.B.C":   {"A", "A.B"},
		"Ab.Cd.E": {"Ab", "Ab.Cd"},
	}
	for key, want := range tests {
		got := parentPaths(key)
		if len(got) != len(want) {
			t.Errorf("parentPaths(%q) = %v, want %v", key, got, want)
			continue
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("parentPaths(%q) = %v, want %v", key, got, want)
			}
		}
	}
}
