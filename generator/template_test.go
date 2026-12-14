package generator

import (
	"reflect"
	"testing"
)

// TestNumericFields checks that SumByParam and AvgByParam take the fields of the number types that the
// Firestore SDK stores as numbers, and pointers to them, unless a Firestore name on their path has a dot.
func TestNumericFields(t *testing.T) {
	var (
		p    templateParameter
		want []string
	)
	for _, tc := range []struct {
		typ     string
		numeric bool
	}{
		{"int", true}, {"*int", true}, {"int8", true}, {"int16", true}, {"int32", true}, {"int64", true},
		{"byte", true}, {"rune", true}, {"uint8", true}, {"uint16", true}, {"*uint32", true},
		{"float32", true}, {"*float64", true},
		{"uint", false}, {"uint64", false}, {"*uint64", false}, {"uintptr", false}, {"complex128", false},
		{"*string", false}, {"time.Time", false}, {"Money", false}, {"[]int", false}, {"map[string]int", false},
	} {
		p.FieldInfos = append(p.FieldInfos, &FieldInfo{Field: "F", FsTag: "f", FieldType: tc.typ})
		if tc.numeric {
			want = append(want, tc.typ)
		}
	}
	var got []string
	for _, fi := range p.NumericFields() {
		got = append(got, fi.FieldType)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("NumericFields() = %v, want %v", got, want)
	}

	// A dot in a Firestore name, but not between the names of a nested field, leaves the field out.
	const number, nested = "float64", "inner.n"
	dotted := templateParameter{FieldInfos: []*FieldInfo{
		{Field: "Inner.N", FsTag: nested, FieldType: number},
		{Field: "Dotted", FsTag: "x.y", FieldType: number},
		{Field: "Inner.Dotted", FsTag: "inner.x.y", FieldType: number},
		{Field: "Dotted.N", FsTag: "x.y.n", FieldType: number},
	}}
	if got := dotted.NumericFields(); len(got) != 1 || got[0].FsTag != nested {
		t.Errorf("NumericFields() with dots = %v, want only inner.n", got)
	}
}
