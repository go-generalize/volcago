package generator

import (
	"go/token"
	gotypes "go/types"
	"strings"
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

	if got := restorable(obj, byFieldName, goStruct); len(got) != 0 {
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

func TestRedeclared(t *testing.T) {
	const (
		left  = "Details.Left"
		right = "Details.Right"
		first = "First"
		item  = "Details.Item"
		div   = "Divider"
	)

	tests := []struct {
		keys []string
		want []string
	}{
		{keys: []string{left, right, div}},
		{keys: []string{left, div, right}, want: []string{"Details"}},
		{keys: []string{first, first}, want: []string{first}},
		{keys: []string{item, "Details.Item.Name"}, want: []string{item}},
		{keys: []string{"Outer.Inner.First", "Outer.Second", "Outer.Inner.Third"}, want: []string{"Outer.Inner"}},
	}
	for _, tt := range tests {
		got := redeclared(tt.keys)
		if len(got) != len(tt.want) {
			t.Errorf("redeclared(%v) = %v, want %v", tt.keys, got, tt.want)
			continue
		}
		for _, w := range tt.want {
			if !got[w] {
				t.Errorf("redeclared(%v) = %v, want %v", tt.keys, got, tt.want)
			}
		}
	}
}

// TestMergeRestoredByTag pins that a restored field is placed by the kept field of the same tag, when
// line directives give two fields the same position.
func TestMergeRestoredByTag(t *testing.T) {
	const (
		valueName = "Value"
		omitted   = `json:"-"`
		model     = "m.go"
	)
	value := &token.Position{Filename: "value.go", Line: 1, Column: 2}
	early := types.ObjectEntry{RawName: valueName, RawTag: `json:"early"`, Type: &types.String{}, Position: value}
	late := types.ObjectEntry{RawName: valueName, RawTag: `json:"late" firestore:"-"`, Type: &types.String{}, Position: value, FieldIndex: 2}
	r := types.ObjectEntry{RawName: "R", RawTag: omitted, Type: &types.String{}, Position: &token.Position{Filename: model, Line: 3}, FieldIndex: 1}
	s := types.ObjectEntry{RawName: "S", RawTag: omitted, Type: &types.String{}, Position: &token.Position{Filename: model, Line: 5}, FieldIndex: 3}

	byFieldName := &types.Object{Entries: map[string]types.ObjectEntry{
		"Early.Value": early, "R": r, "Late.Value": late, "S": s,
	}}

	merged, ok := mergeRestored([]types.ObjectEntry{early, s}, []types.ObjectEntry{r}, byFieldName)
	if !ok {
		t.Fatal("mergeRestored() = false, want true")
	}
	var got []string
	for _, e := range merged {
		got = append(got, e.RawName)
	}
	if strings.Join(got, ",") != "Value,R,S" {
		t.Errorf("mergeRestored() = %v, want [Value R S]", got)
	}
}

// TestRestoringNothingLost pins that a struct that lost no field is walked once, as on master: the
// first walk of parseFields keeps an entry for every field, and a model can have very many.
func TestRestoringNothingLost(t *testing.T) {
	const tag = `json:"a"`
	pos := &token.Position{Filename: "a.go", Line: 4, Column: 2}
	entry := types.ObjectEntry{RawName: "A", RawTag: tag, Type: &types.String{}, Position: pos}

	ps := &parsedStruct{
		typ:         &types.Object{Entries: map[string]types.ObjectEntry{"a": entry}},
		byFieldName: &types.Object{Entries: map[string]types.ObjectEntry{"A": entry}},
		goStruct: gotypes.NewStruct([]*gotypes.Var{
			gotypes.NewField(token.NoPos, nil, "A", gotypes.Typ[gotypes.String], false),
		}, []string{tag}),
	}
	if ps.restoring() {
		t.Error("restoring() = true, want false")
	}
}
