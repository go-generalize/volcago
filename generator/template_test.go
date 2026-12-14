package generator

import (
	"reflect"
	"testing"
)

// TestNumericFields checks that SumByParam and AvgByParam take the fields of the number types that the
// Firestore SDK stores as numbers, and pointers to them.
func TestNumericFields(t *testing.T) {
	var p templateParameter
	for _, typ := range []string{
		"int", "*int", "int8", "int16", "int32", "int64", "byte", "rune",
		"uint8", "uint16", "*uint32", "float32", "*float64",
		"uint", "uint64", "*uint64", "uintptr", "complex128",
		"string", "bool", "time.Time", "Money", "[]int", "map[string]int",
	} {
		p.FieldInfos = append(p.FieldInfos, &FieldInfo{FsTag: typ, FieldType: typ})
	}

	var got []string
	for _, fi := range p.NumericFields() {
		got = append(got, fi.FieldType)
	}
	want := []string{
		"int", "*int", "int8", "int16", "int32", "int64", "byte", "rune",
		"uint8", "uint16", "*uint32", "float32", "*float64",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("NumericFields() = %v, want %v", got, want)
	}
}
