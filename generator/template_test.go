package generator

import (
	"fmt"
	"go/token"
	gotypes "go/types"
	"path"
	"reflect"
	"strings"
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
		{"float32", true}, {"*float64", true}, {"**int64", true},
		{"uint", false}, {"uint64", false}, {"*uint64", false}, {"uintptr", false}, {"complex128", false},
		{"*string", false}, {"time.Time", false}, {"Money", false}, {"[]int", false}, {"map[string]int", false},
	} {
		p.FieldInfos = append(p.FieldInfos, &FieldInfo{Field: "F" + tc.typ, FsTag: "f" + tc.typ, FieldType: tc.typ})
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

	// Two fields with the same Firestore name are left out, whichever the SDK stores.
	const total, note, price = "total", "note", "price"
	shadowed := templateParameter{FieldInfos: []*FieldInfo{
		{Field: "Total", FsTag: total, FieldType: number},
		{Field: "OldTotal", FsTag: total, FieldType: number},
		{Field: "Note", FsTag: note, FieldType: "*bool"},
		{Field: "Count", FsTag: note, FieldType: number},
		{Field: "Price", FsTag: price, FieldType: number},
	}}
	if got := shadowed.NumericFields(); len(got) != 1 || got[0].FsTag != price {
		t.Errorf("NumericFields() with the same names = %v, want only price", got)
	}
}

// TestAggregationTaggedEmbedding checks that -aggregation refuses an embedded struct with a name in its
// firestore tag, at the top or in a nested struct, whose fields volcago would sum by the wrong path.
func TestAggregationTaggedEmbedding(t *testing.T) {
	const (
		head    = "package model\n\ntype Stats struct {\n\tAmount int `firestore:\"amount\"`\n}\n\n"
		refused = "embedded field Stats"
	)
	for _, tc := range []struct {
		name, src, want string
	}{
		{
			name: "top",
			src:  head + "type Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n\tStats `firestore:\"stats\"`\n}\n",
			want: refused,
		},
		{
			name: "nested",
			src: head + "type Inner struct {\n\tStats `firestore:\"stats\"`\n}\n\n" +
				"type Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n\tInner Inner `firestore:\"inner\"`\n}\n",
			want: refused,
		},
		{
			name: "left out",
			src:  head + "type Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n\tStats `firestore:\"-\"`\n}\n",
			want: refused,
		},
		{
			name: "promoted",
			src:  head + "type Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n\tStats\n}\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gen, err := NewGenerator(writeModule(t, tc.src))
			if err != nil {
				t.Fatalf("NewGenerator failed: %+v", err)
			}
			opt := NewDefaultGenerateOption()
			opt.Aggregation = true
			_, err = gen.Render("Model", opt)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("Render failed: %+v", err)
				}
				return
			}
			checkError(t, err, tc.want)

			// Without -aggregation the model is generated as before.
			if _, err := gen.Render("Model", NewDefaultGenerateOption()); err != nil {
				t.Fatalf("Render without -aggregation failed: %+v", err)
			}
		})
	}
}

// TestAggregationStoredPaths checks that SumByParam and AvgByParam do not take the fields that the
// Firestore SDK does not store: under a struct field tagged "-", or under a name that two struct
// fields share.
// casePrice is the case of the field price in the switch of aggregateByParam.
const casePrice = `case "price":`

func TestAggregationStoredPaths(t *testing.T) {
	const src = "package model\n\n" +
		"type Amount struct {\n\tAmount int `firestore:\"amount\"`\n}\n\n" +
		"type Fee struct {\n\tFee int `firestore:\"fee\"`\n}\n\n" +
		"type Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n\tPrice int `firestore:\"price\"`\n" +
		"\tHidden Amount `firestore:\"-\"`\n\tFirst Amount `firestore:\"stats\"`\n\tSecond Fee `firestore:\"stats\"`\n" +
		"\tKept Fee `firestore:\"kept\"`\n}\n"
	gen, err := NewGenerator(writeModule(t, src))
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}
	opt := NewDefaultGenerateOption()
	opt.Aggregation = true
	files, err := gen.Render("Model", opt)
	if err != nil {
		t.Fatalf("Render failed: %+v", err)
	}

	var cases []string
	for _, line := range strings.Split(string(contentOf(t, files, "model_gen.go")), "\n") {
		if strings.HasPrefix(line, "\t\tcase \"") {
			cases = append(cases, strings.TrimSpace(line))
		}
	}
	if want := []string{casePrice, `case "kept.fee":`}; !reflect.DeepEqual(cases, want) {
		t.Errorf("the number fields of SumByParam are %q, want %q", cases, want)
	}
}

// TestAggregationDiamondEmbedding checks that a field of a struct embedded through two others is left
// out, as the Firestore SDK drops it as ambiguous, and that a filter on it is refused.
func TestAggregationDiamondEmbedding(t *testing.T) {
	const src = "package model\n\n" +
		"type Metric struct {\n\tAmount int\n}\n\n" +
		"type Left struct {\n\tMetric\n}\n\n" +
		"type Right struct {\n\tMetric\n}\n\n" +
		"type Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n\tPrice int `firestore:\"price\"`\n" +
		"\tLeft\n\tRight\n}\n"
	gen, err := NewGenerator(writeModule(t, src))
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}
	opt := NewDefaultGenerateOption()
	opt.Aggregation = true
	files, err := gen.Render("Model", opt)
	if err != nil {
		t.Fatalf("Render failed: %+v", err)
	}
	got := string(contentOf(t, files, "model_gen.go"))

	var cases []string
	for _, line := range strings.Split(got, "\n") {
		if strings.HasPrefix(line, "\t\tcase \"") {
			cases = append(cases, strings.TrimSpace(line))
		}
	}
	if want := []string{casePrice}; !reflect.DeepEqual(cases, want) {
		t.Errorf("the number fields of SumByParam are %q, want %q", cases, want)
	}
	if strings.Contains(got, "param.Amount") &&
		!strings.Contains(got, "invalid filter of Amount: the search would read another path than the one of the field") {
		t.Error("a filter on Amount, which the SDK drops, is not refused")
	}
}

// TestAggregationLiteralDottedName checks that a field stored at a name with a dot does not make the
// nested path of the same name look stored, also when go-easyparser does not see the field.
func TestAggregationLiteralDottedName(t *testing.T) {
	const src = "package model\n\n" +
		"type literal struct {\n\tTenant int `firestore:\"scope.tenant\"`\n}\n\n" +
		"type Scope struct {\n\tTenant int `firestore:\"tenant\"`\n}\n\n" +
		"type Other struct {\n\tName string\n}\n\n" +
		"type Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n\tPrice int `firestore:\"price\"`\n" +
		"\tScope Scope `firestore:\"scope\"`\n\tOther Other `firestore:\"scope\"`\n\tliteral\n}\n"
	gen, err := NewGenerator(writeModule(t, src))
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}
	opt := NewDefaultGenerateOption()
	opt.Aggregation = true
	files, err := gen.Render("Model", opt)
	if err != nil {
		t.Fatalf("Render failed: %+v", err)
	}
	got := string(contentOf(t, files, "model_gen.go"))
	if strings.Contains(got, `case "scope.tenant":`) {
		t.Error("SumByParam takes scope.tenant, which the SDK does not store as a nested field")
	}
}

// TestAggregationUnstoredIndexes checks that the aggregations of a model whose index map shares its
// name with another field, which the SDK then does not store, return an error.
func TestAggregationUnstoredIndexes(t *testing.T) {
	const src = "package model\n\n" +
		"type Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n\tName string `indexer:\"p\"`\n" +
		"\tIndexes map[string]bool\n\tOther string `firestore:\"Indexes\"`\n}\n"
	const refused = "the SDK does not store Indexes at Indexes"
	for _, aggregation := range []bool{false, true} {
		gen, err := NewGenerator(writeModule(t, src))
		if err != nil {
			t.Fatalf("NewGenerator failed: %+v", err)
		}
		opt := NewDefaultGenerateOption()
		opt.Aggregation = aggregation
		files, err := gen.Render("Model", opt)
		if err != nil {
			t.Fatalf("Render failed: %+v", err)
		}
		generated := string(contentOf(t, files, "model_gen.go"))
		if got := strings.Contains(generated, refused); got != aggregation {
			t.Errorf("with -aggregation %v: refused = %v, want %v", aggregation, got, aggregation)
		}
		// Without -aggregation, the repository imports no other package than before, whose name could
		// be declared in the package of the model.
		if got := strings.Contains(generated, `"reflect"`); got != aggregation {
			t.Errorf("with -aggregation %v: imports reflect = %v, want %v", aggregation, got, aggregation)
		}
	}
}

// TestAggregationEscapedName checks that a filter on a field whose Firestore name has a backslash,
// which the generated code would read as an escape and query another name by, is refused.
func TestAggregationEscapedName(t *testing.T) {
	const src = "package model\n\n" +
		"type Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n" +
		"\tEscaped string `firestore:\"tenant\\\\u0049d\"`\n\tTenantID string `firestore:\"tenantId\"`\n}\n"
	gen, err := NewGenerator(writeModule(t, src))
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}
	opt := NewDefaultGenerateOption()
	opt.Aggregation = true
	files, err := gen.Render("Model", opt)
	if err != nil {
		t.Fatalf("Render failed: %+v", err)
	}
	got := string(contentOf(t, files, "model_gen.go"))
	const refused = ": the search would read another path than the one of the field"
	if !strings.Contains(got, "invalid filter of Escaped"+refused) {
		t.Error("a filter on Escaped, whose name has a backslash, is not refused")
	}
	if strings.Contains(got, "invalid filter of TenantID"+refused) {
		t.Error("a filter on TenantID is refused")
	}
}

// TestAggregationSharedIndexLabel checks that a filter on a field whose index label another field has
// too is refused, and one on a field with a label of its own is not.
func TestAggregationSharedIndexLabel(t *testing.T) {
	const src = "package model\n\n" +
		"type Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n" +
		"\tAardvark string `indexer:\"p\"`\n\tAbacus string `indexer:\"p\"`\n\tAcorn string `indexer:\"p\"`\n" +
		"\tA1 string `indexer:\"e\"`\n\tName string `indexer:\"e\"`\n\tIndexes map[string]bool\n}\n"
	gen, err := NewGenerator(writeModule(t, src))
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}
	opt := NewDefaultGenerateOption()
	opt.Aggregation = true
	files, err := gen.Render("Model", opt)
	if err != nil {
		t.Fatalf("Render failed: %+v", err)
	}
	got := string(contentOf(t, files, "model_gen.go"))
	const refused = ": another index has the label of its index"
	if !strings.Contains(got, "invalid filter of A1"+refused) {
		t.Error("a filter on A1, whose label another field has, is not refused")
	}
	if strings.Contains(got, "invalid filter of Name"+refused) {
		t.Error("a filter on Name, with a label of its own, is refused")
	}
}

// TestAggregationSharedIndexLabelInField checks that a filter on a field whose own indexes in use have
// the same label, as the prefix and the equality of A1 after three fields of A, is refused.
func TestAggregationSharedIndexLabelInField(t *testing.T) {
	const src = "package model\n\n" +
		"type Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n" +
		"\tAardvark string\n\tAbacus string\n\tAcorn string\n" +
		"\tA1 string `indexer:\"e,p\"`\n\tIndexes map[string]bool\n}\n"
	gen, err := NewGenerator(writeModule(t, src))
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}
	opt := NewDefaultGenerateOption()
	opt.Aggregation = true
	files, err := gen.Render("Model", opt)
	if err != nil {
		t.Fatalf("Render failed: %+v", err)
	}
	if got := string(contentOf(t, files, "model_gen.go")); !strings.Contains(got, "invalid filter of A1: another index has the label of its index") {
		t.Error("a filter on A1, whose prefix and equality have the same label, is not refused")
	}
}

// TestAggregationEmbeddedTime checks that an embedded time.Time, which the SDK stores as a field named
// Time, makes a deeper number field of that name not taken.
func TestAggregationEmbeddedTime(t *testing.T) {
	const src = "package model\n\nimport \"time\"\n\n" +
		"type wrapper struct {\n\ttime.Time\n}\n\n" +
		"type Inner struct {\n\tMetric int `firestore:\"Time\"`\n}\n\n" +
		"type Outer struct {\n\tInner\n}\n\n" +
		"type Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n\tPrice int `firestore:\"price\"`\n" +
		"\twrapper\n\tOuter\n}\n"
	gen, err := NewGenerator(writeModule(t, src))
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}
	opt := NewDefaultGenerateOption()
	opt.Aggregation = true
	files, err := gen.Render("Model", opt)
	if err != nil {
		t.Fatalf("Render failed: %+v", err)
	}
	if got := string(contentOf(t, files, "model_gen.go")); strings.Contains(got, `case "Time":`) {
		t.Error("SumByParam takes Time, at which the SDK stores the embedded time.Time")
	}
}

// TestAggregationOtherIndexes checks that the aggregations of a model whose parser gives the Indexes of
// an embedded struct, while the generated code writes those of the model, return an error.
func TestAggregationOtherIndexes(t *testing.T) {
	const src = "package model\n\n" +
		"type Legacy struct {\n\tIndexes map[string]bool `firestore:\"legacy_indexes\"`\n}\n\n" +
		"type Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n\tName string `indexer:\"e\"`\n" +
		"\tIndexes map[string]bool `firestore:\"indexes\"`\n\tLegacy\n}\n"
	gen, err := NewGenerator(writeModule(t, src))
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}
	opt := NewDefaultGenerateOption()
	opt.Aggregation = true
	files, err := gen.Render("Model", opt)
	if err != nil {
		t.Fatalf("Render failed: %+v", err)
	}
	if got := string(contentOf(t, files, "model_gen.go")); !strings.Contains(got, "the SDK does not store Indexes at") {
		t.Error("the aggregations read the Indexes of Legacy, which the repository does not write")
	}
}

// storedOf looks up paths in model, and gives those that the SDK stores, with whether it stores a number
// there.
func storedOf(model *gotypes.Struct, paths ...string) map[string]bool {
	l := newStoredFields(model)
	res := map[string]bool{}
	for _, path := range paths {
		if stored, number := l.lookup(path); stored {
			res[path] = number
		}
	}

	return res
}

// TestAggregationReusedTypes checks that a model with a type reused under many fields renders without
// walking every path through them: 12 levels of 4 fields would give 4^12 paths.
func TestAggregationReusedTypes(t *testing.T) {
	const levels = 12
	var src strings.Builder
	src.WriteString("package model\n\n")
	for i := 0; i < levels; i++ {
		fmt.Fprintf(&src, "type L%d struct {\n", i)
		for _, name := range []string{"A", "B", "C", "D"} {
			fmt.Fprintf(&src, "\t%s *L%d `firestore:\"%s\" json:\"x\"`\n", name, i+1, strings.ToLower(name))
		}
		src.WriteString("}\n\n")
	}
	fmt.Fprintf(&src, "type L%d struct {\n\tN int `firestore:\"n\"`\n}\n\n", levels)
	src.WriteString("type Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n\tRoot L0 `firestore:\"root\"`\n}\n")
	gen, err := NewGenerator(writeModule(t, src.String()))
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}
	opt := NewDefaultGenerateOption()
	opt.Aggregation = true
	if _, err := gen.Render("Model", opt); err != nil {
		t.Fatalf("Render failed: %+v", err)
	}
}

// TestStoredFieldsRepeatedDiamonds checks that the stored fields of a chain of diamond embeddings are
// found without walking every route through them: 30 diamonds would give 2^30 routes. The Go toolchain
// itself is slow to load such a model, so it is built in go/types.
func TestStoredFieldsRepeatedDiamonds(t *testing.T) {
	const diamonds, price = 30, "Price"
	pkg := gotypes.NewPackage("example.com/model", "model")
	named := func(name string) *gotypes.Named {
		return gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, pkg, name, nil), nil, nil)
	}
	embed := func(typ *gotypes.Named) *gotypes.Var {
		return gotypes.NewField(token.NoPos, pkg, typ.Obj().Name(), gotypes.NewPointer(typ), true)
	}
	next := named(fmt.Sprintf("d%d", diamonds))
	next.SetUnderlying(gotypes.NewStruct([]*gotypes.Var{
		gotypes.NewField(token.NoPos, pkg, "Leaf", gotypes.Typ[gotypes.Int], false),
	}, nil))
	for i := diamonds - 1; i >= 0; i-- {
		left, right, d := named(fmt.Sprintf("l%d", i)), named(fmt.Sprintf("r%d", i)), named(fmt.Sprintf("d%d", i))
		left.SetUnderlying(gotypes.NewStruct([]*gotypes.Var{embed(next)}, nil))
		right.SetUnderlying(gotypes.NewStruct([]*gotypes.Var{embed(next)}, nil))
		d.SetUnderlying(gotypes.NewStruct([]*gotypes.Var{embed(left), embed(right)}, nil))
		next = d
	}
	model := gotypes.NewStruct([]*gotypes.Var{
		gotypes.NewField(token.NoPos, pkg, price, gotypes.Typ[gotypes.Int], false), embed(next),
	}, nil)

	if got, want := storedOf(model, price, "Leaf"), map[string]bool{price: true}; !reflect.DeepEqual(got, want) {
		t.Errorf("stored paths = %v, want %v, as the diamonds give Leaf twice", got, want)
	}
}

// TestFirestorePathsOfSDKTypes checks that a field of a type of the Firestore SDK, such as BSONInt32,
// which it stores as a map, is stored but not taken as a number.
func TestFirestorePathsOfSDKTypes(t *testing.T) {
	const small, count, int32Type = "Small", "Count", "int32"
	pkg := gotypes.NewPackage("cloud.google.com/go/firestore", "firestore")
	bson := gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, pkg, "BSONInt32", nil), gotypes.Typ[gotypes.Int32], nil)
	// A defined pointer type to it, as type Ref *firestore.BSONInt32.
	local := gotypes.NewPackage("example.com/model", "model")
	ref := gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, local, "Ref", nil), gotypes.NewPointer(bson), nil)
	// The SDK stores its other types of numbers as numbers.
	kind := gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, pkg, "DocumentChangeKind", nil), gotypes.Typ[gotypes.Int], nil)
	model := gotypes.NewStruct([]*gotypes.Var{
		gotypes.NewField(token.NoPos, nil, small, bson, false),
		gotypes.NewField(token.NoPos, nil, count, gotypes.Typ[gotypes.Int32], false),
		gotypes.NewField(token.NoPos, nil, "Referred", ref, false),
		gotypes.NewField(token.NoPos, nil, "Kind", kind, false),
		gotypes.NewField(token.NoPos, nil, "KindRef", gotypes.NewPointer(kind), false),
	}, nil)
	got := storedOf(model, small, count, "Referred", "Kind", "KindRef")
	want := map[string]bool{small: false, count: true, "Referred": false, "Kind": true, "KindRef": true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("stored paths = %v, want %v", got, want)
	}

	p := templateParameter{storedPath: newStoredFields(model).lookup, FieldInfos: []*FieldInfo{
		{Field: small, FsTag: small, FieldType: int32Type},
		{Field: count, FsTag: count, FieldType: int32Type},
	}}
	if got := p.NumericFields(); len(got) != 1 || got[0].Field != count {
		t.Errorf("NumericFields() = %v, want Count only", got)
	}
	if p.UnstoredField(p.FieldInfos[0]) {
		t.Error("UnstoredField() of Small is true, but the SDK stores it")
	}
}

// TestAggregationShadowedField checks that a filter on a field that the parser takes from an embedded
// struct, while Go selects a field of the model with another Firestore name, is refused.
func TestAggregationShadowedField(t *testing.T) {
	const src = "package model\n\n" +
		"type Legacy struct {\n\tTenant string `firestore:\"legacy_tenant\"`\n}\n\n" +
		"type Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n" +
		"\tTenant string `firestore:\"tenant\"`\n\tName string\n\tLegacy\n}\n"
	gen, err := NewGenerator(writeModule(t, src))
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}
	opt := NewDefaultGenerateOption()
	opt.Aggregation = true
	files, err := gen.Render("Model", opt)
	if err != nil {
		t.Fatalf("Render failed: %+v", err)
	}
	got := string(contentOf(t, files, "model_gen.go"))
	const refused = ": the search would read another path than the one of the field"
	if !strings.Contains(got, "invalid filter of Tenant"+refused) {
		t.Error("a filter on Tenant, which the parser takes from Legacy, is not refused")
	}
	if strings.Contains(got, "invalid filter of Name"+refused) {
		t.Error("a filter on Name is refused")
	}
}

// TestAggregationAmbiguousField checks that the aggregations refuse a filter on a field that two
// embedded structs at the same depth have, which Go selects neither of and the parser takes one of.
func TestAggregationAmbiguousField(t *testing.T) {
	const src = "package model\n\n" +
		"type Home struct {\n\tTenant string `firestore:\"home_tenant\"`\n}\n\n" +
		"type Work struct {\n\tTenant string `firestore:\"work_tenant\"`\n}\n\n" +
		"type Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n\tName string\n\tHome\n\tWork\n}\n"
	gen, err := NewGenerator(writeModule(t, src))
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}
	opt := NewDefaultGenerateOption()
	opt.Aggregation = true
	files, err := gen.Render("Model", opt)
	if err != nil {
		t.Fatalf("Render failed: %+v", err)
	}
	got := string(contentOf(t, files, "model_gen.go"))
	const refused = ": the search would read another path than the one of the field"
	if !strings.Contains(got, "invalid filter of Tenant"+refused) {
		t.Error("a filter on Tenant, which two embedded structs have, is not refused")
	}
	if strings.Contains(got, "invalid filter of Name"+refused) {
		t.Error("a filter on Name is refused")
	}
}

// TestFirestorePathsOfValues checks that the paths end at a struct that the Firestore SDK stores as one
// value, such as a pointer to a protobuf timestamp, and go on through another struct and through a
// protobuf timestamp by value.
func TestFirestorePathsOfValues(t *testing.T) {
	field := func(name string, typ gotypes.Type) *gotypes.Var {
		return gotypes.NewField(token.NoPos, nil, name, typ, false)
	}
	named := func(pkg, name string, under *gotypes.Struct) *gotypes.Named {
		p := gotypes.NewPackage(pkg, path.Base(pkg))
		return gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, p, name, nil), under, nil)
	}
	numbers := gotypes.NewStruct([]*gotypes.Var{
		field("Seconds", gotypes.Typ[gotypes.Int64]), field("Nanos", gotypes.Typ[gotypes.Int32]),
	}, nil)
	model := gotypes.NewStruct([]*gotypes.Var{
		field("When", gotypes.NewPointer(named("google.golang.org/protobuf/types/known/timestamppb", "Timestamp", numbers))),
		field("Span", named("example.com/model", "Span", numbers)),
		field("Stamp", named("google.golang.org/protobuf/types/known/timestamppb", "Timestamp", numbers)),
		// A defined pointer type, as type TimeRef *time.Time, is stored as what it points to.
		field("At", gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, gotypes.NewPackage("example.com/model", "model"), "TimeRef", nil),
			gotypes.NewPointer(named("time", "Time", numbers)), nil)),
		// The SDK stores a protobuf timestamp as a value only through *timestamppb.Timestamp itself, so one
		// behind a defined pointer type is a map of its fields, and one behind two pointers is a value.
		field("Ref", gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, gotypes.NewPackage("example.com/model", "model"), "StampRef", nil),
			gotypes.NewPointer(named("google.golang.org/protobuf/types/known/timestamppb", "Timestamp", numbers)), nil)),
		field("Twice", gotypes.NewPointer(gotypes.NewPointer(named("google.golang.org/protobuf/types/known/timestamppb", "Timestamp", numbers)))),
	}, []string{`firestore:"when"`, `firestore:"span"`, `firestore:"stamp"`, `firestore:"at"`, `firestore:"ref"`, `firestore:"twice"`})

	got := storedOf(model, "when", "when.Seconds", "span", "span.Seconds", "span.Nanos", "stamp", "stamp.Seconds", "at", "at.Seconds",
		"ref", "ref.Seconds", "twice", "twice.Seconds")
	// The SDK stores a protobuf timestamp by value as a map of its fields.
	want := map[string]bool{
		"when": true, "span.Seconds": true, "span.Nanos": true, "stamp.Seconds": true, "at": true,
		"ref.Seconds": true, "twice": true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("stored paths = %v, want %v", got, want)
	}
}

// TestFirestorePathsOfFirestoreStructs checks that the paths end at the struct types that the Firestore
// SDK stores as one value, and go on through its other struct types, which it stores as maps.
func TestFirestorePathsOfFirestoreStructs(t *testing.T) {
	const statsOps, bsonSeconds, refPath = "stats.ReadOperations", "bson.Seconds", "docv.Path"
	pkg := gotypes.NewPackage("cloud.google.com/go/firestore", "firestore")
	named := func(name string, fields ...*gotypes.Var) *gotypes.Named {
		return gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, pkg, name, nil), gotypes.NewStruct(fields, nil), nil)
	}
	field := func(name string, typ gotypes.Type) *gotypes.Var {
		return gotypes.NewField(token.NoPos, pkg, name, typ, false)
	}
	stats := named("ExecutionStats", field("ReadOperations", gotypes.Typ[gotypes.Int64]))
	bson := named("BSONTimestamp", field("Seconds", gotypes.Typ[gotypes.Uint32]))
	ref := named("DocumentRef", field("Path", gotypes.Typ[gotypes.String]))
	// A type with the unexported method of an Expression of the SDK.
	expr := named("constant", field("Value", gotypes.Typ[gotypes.Int64]))
	expr.AddMethod(gotypes.NewFunc(token.NoPos, pkg, "isExpr", gotypes.NewSignatureType(nil, nil, nil, nil, nil, false)))
	model := gotypes.NewStruct([]*gotypes.Var{
		field("Stats", stats), field("BSON", gotypes.NewPointer(bson)), field("Ref", ref), field("Doc", gotypes.NewPointer(ref)),
		field("Expr", expr),
	}, []string{`firestore:"stats"`, `firestore:"bson"`, `firestore:"docv"`, `firestore:"doc"`, `firestore:"expr"`})

	got := storedOf(model, "stats", statsOps, "bson", bsonSeconds, "docv", refPath, "doc", "doc.Path", "expr", "expr.Value")
	want := map[string]bool{statsOps: true, "bson": true, refPath: true, "doc": true, "expr": true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("stored paths = %v, want %v", got, want)
	}
}

// TestFirestorePathsOfEmbeddedLeaves checks that an embedded protobuf timestamp is flattened by value,
// as the SDK does, and kept as a field named Timestamp through a pointer.
func TestFirestorePathsOfEmbeddedLeaves(t *testing.T) {
	numbers := gotypes.NewStruct([]*gotypes.Var{
		gotypes.NewField(token.NoPos, nil, "Seconds", gotypes.Typ[gotypes.Int64], false),
		gotypes.NewField(token.NoPos, nil, "Nanos", gotypes.Typ[gotypes.Int32], false),
	}, nil)
	pkg := gotypes.NewPackage("google.golang.org/protobuf/types/known/timestamppb", "timestamppb")
	timestamp := gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, pkg, "Timestamp", nil), numbers, nil)

	for _, tc := range []struct {
		typ  gotypes.Type
		want map[string]bool
	}{
		{typ: timestamp, want: map[string]bool{"Seconds": true, "Nanos": true}},
		{typ: gotypes.NewPointer(timestamp), want: map[string]bool{"Timestamp": true}},
	} {
		model := gotypes.NewStruct([]*gotypes.Var{gotypes.NewField(token.NoPos, nil, "Timestamp", tc.typ, true)}, nil)
		if got := storedOf(model, "Timestamp", "Seconds", "Nanos"); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("stored paths of an embedded %s = %v, want %v", tc.typ, got, tc.want)
		}
	}
}

// TestAggregationRefusedFilters checks that the aggregations refuse a filter on a field that the SDK
// stores elsewhere, and a filter by document ID in a collection group.
func TestAggregationRefusedFilters(t *testing.T) {
	const src = "package model\n\n" +
		"type Inner struct {\n\tTenant string `firestore:\"scope\"`\n}\n\n" +
		"type Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n\tRegion string `firestore:\"scope\"`\n" +
		"\tName string `firestore:\"name\"`\n\tInner\n}\n"
	gen, err := NewGenerator(writeModule(t, src))
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}
	opt := NewDefaultGenerateOption()
	opt.Aggregation = true
	opt.Subcollection = true
	files, err := gen.Render("Model", opt)
	if err != nil {
		t.Fatalf("Render failed: %+v", err)
	}
	got := string(contentOf(t, files, "model_gen.go"))

	const refused = ": the search would read another path than the one of the field"
	for _, field := range []string{"Region", "Tenant"} {
		if !strings.Contains(got, "invalid filter of "+field+refused) {
			t.Errorf("a filter on %s, at a name that another field has, is not refused", field)
		}
	}
	if strings.Contains(got, "invalid filter of Name"+refused) {
		t.Error("a filter on Name is refused")
	}
	if !strings.Contains(got, "a collection group has no document references to filter by") {
		t.Error("a filter by document ID in a collection group is not refused")
	}
	if !strings.Contains(got, "the aggregation needs a parent document or a collection group") {
		t.Error("the aggregations of a repository without a parent document do not return an error")
	}
}

func TestAggregationRefusedSoftDelete(t *testing.T) {
	const meta = "type Meta struct {\n\tCreatedAt time.Time\n\tCreatedBy string\n\tUpdatedAt time.Time\n\tUpdatedBy string\n" +
		"\tDeletedAt *time.Time %s\n\tDeletedBy string\n\tVersion int\n}\n\n"
	const refused = "deleted documents cannot be left out"
	for _, tc := range []struct {
		tag     string
		field   string // a field of the model before Meta
		refused bool
	}{
		{tag: "", refused: false},
		{tag: "`firestore:\"retention.deleted\"`", refused: true},
		{tag: "`firestore:\"deleted_at,omitempty\"`", refused: true},
		{tag: "`firestore:\"deleted_at,omitzero\"`", refused: true},
		{tag: "`firestore:\"deleted_at,serverTimestamp\"`", refused: true},
		// The generated code sets the DeletedAt of the model, but the parser gives that of Meta.
		{
			tag:     "`firestore:\"legacy_deleted_at\"`",
			field:   "\tDeletedAt *time.Time `firestore:\"deleted_at\"`\n",
			refused: true,
		},
	} {
		src := "package model\n\nimport \"time\"\n\n" + fmt.Sprintf(meta, tc.tag) +
			"type Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n\tCount int\n" + tc.field + "\tMeta\n}\n"
		gen, err := NewGenerator(writeModule(t, src))
		if err != nil {
			t.Fatalf("NewGenerator failed: %+v", err)
		}
		opt := NewDefaultGenerateOption()
		opt.Aggregation = true
		files, err := gen.Render("Model", opt)
		if err != nil {
			t.Fatalf("Render failed: %+v", err)
		}
		if got := strings.Contains(string(contentOf(t, files, "model_gen.go")), refused); got != tc.refused {
			t.Errorf("DeletedAt with the tag %q: refused = %v, want %v", tc.tag, got, tc.refused)
		}
	}
}
