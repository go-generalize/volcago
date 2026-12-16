package generator

import (
	"fmt"
	"go/token"
	gotypes "go/types"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// The nested vector of vectorModel.
const (
	nestedVectorField = "Detail.Embed"
	nestedVectorName  = "detail.embed"
)

// vectorModel is a model with the fields that the Firestore SDK stores as vectors and those that it does
// not, with their Firestore names, and the names of the vectors.
func vectorModel() (*gotypes.Struct, []*FieldInfo, []string) {
	field := func(name string, typ gotypes.Type) *gotypes.Var {
		return gotypes.NewField(token.NoPos, nil, name, typ, false)
	}
	firestore := gotypes.NewPackage(firestorePackage, "firestore")
	model := gotypes.NewPackage("example.com/model", "model")
	named := func(pkg *gotypes.Package, name string, under gotypes.Type) *gotypes.Named {
		return gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, pkg, name, nil), under, nil)
	}
	vector32 := named(firestore, vector32Name, gotypes.NewSlice(gotypes.Typ[gotypes.Float32]))
	vector64 := named(firestore, vector64Name, gotypes.NewSlice(gotypes.Typ[gotypes.Float64]))
	inner := gotypes.NewStruct([]*gotypes.Var{field("Embed", vector32)}, []string{`firestore:"embed"`})

	const twin = "twin"
	fields := []struct {
		name, tag string
		typ       gotypes.Type
		vector    bool
	}{
		{"V32", "v32", vector32, true},
		{"V64", "v64", vector64, true},
		{"Ptr", "ptr", gotypes.NewPointer(vector64), true},
		{"PtrPtr", "ptrptr", gotypes.NewPointer(gotypes.NewPointer(vector32)), true},
		// A defined pointer type, as type Ref *firestore.Vector32, is stored as the vector it points to.
		{"Ref", "ref", named(model, "Ref", gotypes.NewPointer(vector32)), true},
		{"Detail", "detail", inner, false},
		// A type defined on a vector, as type E firestore.Vector32, is stored as an array.
		{"Own", "own", named(model, "Own", vector32.Underlying()), false},
		{"Floats", "floats", gotypes.NewSlice(gotypes.Typ[gotypes.Float32]), false},
		{"Any", "any", gotypes.NewInterfaceType(nil, nil), false},
		// Another package of the same name is not the SDK.
		{"Fake", "fake", named(gotypes.NewPackage("example.com/firestore", "firestore"), vector32Name, vector32.Underlying()), false},
		{"Skipped", "-", vector32, false},
		{"Twin", twin, vector32, false},
		{"Twin2", twin, vector32, false},
	}
	vars := make([]*gotypes.Var, 0, len(fields))
	tags := make([]string, 0, len(fields))
	infos := make([]*FieldInfo, 0, len(fields))
	vectors := []string{nestedVectorName}
	for _, f := range fields {
		vars = append(vars, field(f.name, f.typ))
		tags = append(tags, `firestore:"`+f.tag+`"`)
		infos = append(infos, &FieldInfo{Field: f.name, FsTag: f.tag})
		if f.vector {
			vectors = append(vectors, f.tag)
		}
	}
	infos = append(infos, &FieldInfo{Field: nestedVectorField, FsTag: nestedVectorName})

	return gotypes.NewStruct(vars, tags), infos, vectors
}

// TestVectorPaths checks that FindNearestByParam takes the fields that the Firestore SDK stores as vectors:
// firestore.Vector32 and firestore.Vector64 and pointers to them, also through a defined pointer type, but
// not a type defined on one, a slice, an interface or a field that the SDK does not store at its name.
func TestVectorPaths(t *testing.T) {
	model, infos, want := vectorModel()
	p := templateParameter{FieldInfos: infos, vectorPath: newStoredFields(model).vector}

	var got []string
	for _, path := range p.VectorPaths() {
		got = append(got, path.Name)
		if strings.Join(path.Segments, ".") != path.Name {
			t.Errorf("path %+v does not match its name", path)
		}
	}
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("VectorPaths() = %v, want %v", got, want)
	}
	if !p.HasSearchedVector() {
		t.Error("HasSearchedVector() = false, want true")
	}

	// A vector in a nested struct alone is not searched.
	nested := templateParameter{FieldInfos: []*FieldInfo{{Field: nestedVectorField, FsTag: nestedVectorName}}, vectorPath: p.vectorPath}
	if len(nested.VectorPaths()) != 1 || nested.HasSearchedVector() {
		t.Errorf("a nested vector: VectorPaths() = %v, HasSearchedVector() = %v, want it and false",
			nested.VectorPaths(), nested.HasSearchedVector())
	}

	// Without -vector-search there are none.
	if got := (templateParameter{FieldInfos: infos}).VectorPaths(); len(got) != 0 {
		t.Errorf("VectorPaths() without vectorPath = %v, want none", got)
	}
}

// TestVectorSearchWithoutVector checks that -vector-search refuses a model without a vector to search by,
// which would give a method that finds nothing, and the embedded struct that -aggregation refuses.
func TestVectorSearchWithoutVector(t *testing.T) {
	for _, tc := range []struct {
		name, src, want string
	}{
		{
			name: "no vector",
			src:  "package model\n\ntype Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n\tFloats []float32 `firestore:\"floats\"`\n}\n",
			want: "-vector-search needs a field of firestore.Vector32 or firestore.Vector64",
		},
		{
			name: "tagged embedding",
			src: "package model\n\ntype Stats struct {\n\tAmount int `firestore:\"amount\"`\n}\n\n" +
				"type Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n\tStats `firestore:\"stats\"`\n}\n",
			want: "-vector-search does not support the embedded field Stats",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gen, err := NewGenerator(writeModule(t, tc.src))
			if err != nil {
				t.Fatalf("NewGenerator failed: %+v", err)
			}
			opt := NewDefaultGenerateOption()
			opt.VectorSearch = true
			_, err = gen.Render("Model", opt)
			checkError(t, err, tc.want)

			// Without -vector-search the model is generated as before.
			if _, err := gen.Render("Model", NewDefaultGenerateOption()); err != nil {
				t.Fatalf("Render without -vector-search failed: %+v", err)
			}
		})
	}
}

// TestVectorUpdates checks that StrictUpdate checks the fields of the update param that are vectors in Go,
// wherever the SDK stores them, and those that write to a path at which it stores a vector, but not a
// unique field, which the update param does not have, nor a field at a path where it stores another type.
func TestVectorUpdates(t *testing.T) {
	fields := []struct {
		fi      FieldInfo
		own     string // the vector type in Go
		stored  string // the vector type at the path that the field writes to
		checked bool
		narrow  bool
	}{
		{FieldInfo{Field: "Emb"}, vector32Name, vector32Name, true, true},
		// A vector in Go stored under another field, which is checked itself.
		{FieldInfo{Field: "Shadowed"}, vector32Name, "", true, true},
		// A field of another type at the path of a vector.
		{FieldInfo{Field: "Old"}, "", vector32Name, true, true},
		{FieldInfo{Field: "Wide"}, "", vector64Name, true, false},
		{FieldInfo{Field: "Uniq", IsUnique: true}, vector64Name, vector64Name, false, false},
		{FieldInfo{Field: "Caption"}, "", "", false, false},
	}
	own, stored := map[string]string{}, map[string]string{}
	p := templateParameter{
		vectorOf:     func(field string) string { return own[field] },
		storedVector: func(field string) string { return stored[field] },
	}
	var want []*FieldInfo
	for i := range fields {
		f := &fields[i]
		own[f.fi.Field], stored[f.fi.Field] = f.own, f.stored
		p.FieldInfos = append(p.FieldInfos, &f.fi)
		if f.checked {
			want = append(want, &f.fi)
		}
	}
	if got := p.VectorUpdates(); !reflect.DeepEqual(got, want) {
		t.Errorf("VectorUpdates() = %v, want %v", got, want)
	}
	// The range of float32 is checked for a Vector32 in Go or at the path.
	for i := range fields {
		if got := p.Float32Update(&fields[i].fi); got != fields[i].narrow {
			t.Errorf("Float32Update(%s) = %v, want %v", fields[i].fi.Field, got, fields[i].narrow)
		}
	}

	if got := (templateParameter{FieldInfos: p.FieldInfos}).VectorUpdates(); len(got) != 0 {
		t.Errorf("VectorUpdates() without vectorOf = %v, want none", got)
	}
}

// TestStoredTypeAt checks that the field that the SDK stores at a path is resolved at each struct level as
// its cache of fields does: the shallowest of the fields with the name, through the embedded structs, or of
// the same depth the only one that its tag names, and none when neither tells them apart.
func TestStoredTypeAt(t *testing.T) {
	firestore := gotypes.NewPackage(firestorePackage, "firestore")
	pkg := gotypes.NewPackage("example.com/model", "model")
	named := func(p *gotypes.Package, name string, under gotypes.Type) *gotypes.Named {
		return gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, p, name, nil), under, nil)
	}
	vector32 := named(firestore, vector32Name, gotypes.NewSlice(gotypes.Typ[gotypes.Float32]))
	vector64 := named(firestore, vector64Name, gotypes.NewSlice(gotypes.Typ[gotypes.Float64]))
	str := gotypes.Typ[gotypes.String]
	// A field is given by its name, type and firestore tag, and is embedded when its name is empty.
	type field struct {
		name, tag string
		typ       gotypes.Type
	}
	structOf := func(fields ...field) *gotypes.Struct {
		vars := make([]*gotypes.Var, 0, len(fields))
		tags := make([]string, 0, len(fields))
		for _, f := range fields {
			name, embedded := f.name, f.name == ""
			if embedded {
				name = f.typ.(*gotypes.Named).Obj().Name()
			}
			vars = append(vars, gotypes.NewField(token.NoPos, nil, name, f.typ, embedded))
			tag := ""
			if f.tag != "" {
				tag = `firestore:"` + f.tag + `"`
			}
			tags = append(tags, tag)
		}
		return gotypes.NewStruct(vars, tags)
	}
	const (
		note, shared, plain, twin, parent, value = "note", "shared", "Plain", "twin", "Parent", "value"
		dotted, info, title, hidden, wide        = "info.title", "info", "title", "Hid", "wide"
		broad                                    = "Broad"
	)

	// Embedded is one level deeper than the fields of root.
	embedded := named(pkg, "Embedded", structOf(field{"OldNote", note, vector32}, field{"OldCommon", shared, str}))
	root := structOf(
		// The shallower string Memo wins over the vector of Embedded at note.
		field{"Memo", note, str},
		// The shallower vector Common wins over the string of Embedded at shared.
		field{"Common", shared, vector32},
		field{"", "", embedded},
		// Named, tagged Plain, wins over Plain, named after itself, of the same depth.
		field{"Named", plain, vector32},
		field{plain, "", str},
		// Two tagged fields of the same depth are dropped.
		field{"TwinA", twin, vector32},
		field{"TwinB", twin, str},
		// The parent Live, tagged Parent, wins over Parent at its level, though both leaves are named value.
		field{"Live", parent, structOf(field{"Vec", value, vector32})},
		field{parent, "", structOf(field{"Array", value, gotypes.NewSlice(gotypes.Typ[gotypes.Float32])})},
		// A name with a dot is not the path of nested fields.
		field{"DotVec", dotted, vector32},
		field{"Info", info, structOf(field{"Title", title, str})},
		field{hidden, "-", vector32},
		field{broad, wide, gotypes.NewPointer(vector64)},
	)

	for _, tc := range []struct {
		path           []string
		vector, stored bool
	}{
		{[]string{note}, false, true},
		{[]string{shared}, true, true},
		{[]string{plain}, true, true},
		{[]string{twin}, false, false},
		{[]string{parent, value}, true, true},
		{[]string{dotted}, true, true},
		{[]string{info, title}, false, true},
		{[]string{hidden}, false, false},
	} {
		typ, ok := storedTypeAt(root, tc.path)
		if ok != tc.stored || ok && vectorType(typ) != tc.vector {
			t.Errorf("storedTypeAt(%q) = %v, %v, want a vector %v, stored %v", tc.path, typ, ok, tc.vector, tc.stored)
		}
	}

	// StrictUpdate looks the paths up in the layout, which has the vectors that the SDK stores, not the
	// fields that the names select in Go.
	layout := vectorLayoutOf(root)
	for _, tc := range []struct {
		path []string
		want string
	}{
		{[]string{note}, ""},
		{[]string{shared}, vector32Name},
		{[]string{plain}, vector32Name},
		{[]string{twin}, ""},
		{[]string{parent, value}, vector32Name},
		{[]string{parent}, ""},
		{[]string{dotted}, vector32Name},
		{[]string{info, title}, ""},
		{[]string{hidden}, ""},
		{[]string{wide}, vector64Name},
	} {
		if got := layoutVector(layout, tc.path); got != tc.want {
			t.Errorf("layoutVector(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

// TestPointerCycle checks that the functions that follow the pointers of a field type end at a defined
// pointer type that points to itself, such as type loop *loop, which Go compiles and a model can hold
// through a struct that go-easyparser does not parse.
func TestPointerCycle(t *testing.T) {
	loop := gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, gotypes.NewPackage("example.com/model", "model"), "loop", nil), nil, nil)
	loop.SetUnderlying(gotypes.NewPointer(loop))

	for _, tc := range []struct {
		name string
		f    func(gotypes.Type) bool
	}{
		{"vectorType", vectorType},
		{"firestoreType", firestoreType},
		{"storedAsValue", storedAsValue},
	} {
		for _, typ := range []gotypes.Type{loop, gotypes.NewPointer(loop)} {
			if tc.f(typ) {
				t.Errorf("%s(%v) = true, want false", tc.name, typ)
			}
		}
	}
}

// TestDiamondEmbedding checks that the fields of a struct that embeddings reach by many routes are found
// once per depth, as the SDK finds them, and not once per route, which grows twice over at each level.
func TestDiamondEmbedding(t *testing.T) {
	pkg := gotypes.NewPackage("example.com/model", "model")
	firestore := gotypes.NewPackage(firestorePackage, "firestore")
	vector := gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, firestore, vector32Name, nil), gotypes.NewSlice(gotypes.Typ[gotypes.Float32]), nil)
	embed := func(name string, under *gotypes.Struct) *gotypes.Var {
		return gotypes.NewField(token.NoPos, pkg, name, gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, pkg, name, nil), under, nil), true)
	}

	// Both structs of a level embed the two of the level below, so 2^levels routes reach the leaf.
	const levels, top = 40, "Top"
	pair := []*gotypes.Struct{
		gotypes.NewStruct([]*gotypes.Var{gotypes.NewField(token.NoPos, pkg, "Leaf", vector, false)}, nil),
		gotypes.NewStruct([]*gotypes.Var{gotypes.NewField(token.NoPos, pkg, "Other", vector, false)}, nil),
	}
	for i := 0; i < levels; i++ {
		fields := []*gotypes.Var{embed(fmt.Sprintf("A%d", i), pair[0]), embed(fmt.Sprintf("B%d", i), pair[1])}
		pair = []*gotypes.Struct{gotypes.NewStruct(fields, nil), gotypes.NewStruct(fields, nil)}
	}
	root := gotypes.NewStruct([]*gotypes.Var{
		gotypes.NewField(token.NoPos, pkg, top, vector, false),
		embed("Left", pair[0]),
		embed("Right", pair[1]),
	}, nil)

	// More than one route of the same depth reaches Leaf and Other, so the SDK drops them.
	want := [][]vectorEntry{{{Name: top, Next: -1, Float32: true}}}
	if got := vectorLayoutOf(root); !reflect.DeepEqual(got, want) {
		t.Errorf("vectorLayoutOf() = %+v, want %+v", got, want)
	}
}

// TestSharedNestedTypes checks that the layout of the vectors lists each type once, and not every path of
// the model, which doubles at each level when a struct holds two fields of the same type.
func TestSharedNestedTypes(t *testing.T) {
	pkg := gotypes.NewPackage("example.com/model", "model")
	firestore := gotypes.NewPackage(firestorePackage, "firestore")
	vector := gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, firestore, vector32Name, nil), gotypes.NewSlice(gotypes.Typ[gotypes.Float32]), nil)

	// Each level holds the next one as First at "a" and Second at "b".
	const levels = 40
	inner := gotypes.NewStruct([]*gotypes.Var{gotypes.NewField(token.NoPos, pkg, "Deep", vector, false)}, []string{`firestore:"deep"`})
	segments := []string{"deep"}
	for i := 0; i < levels; i++ {
		typ := gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, pkg, fmt.Sprintf("Level%d", i), nil), inner, nil)
		inner = gotypes.NewStruct([]*gotypes.Var{
			gotypes.NewField(token.NoPos, pkg, "First", typ, false),
			gotypes.NewField(token.NoPos, pkg, "Second", typ, false),
		}, []string{`firestore:"a"`, `firestore:"b"`})
		segments = append([]string{"a"}, segments...)
	}

	// Each type is listed once, though 2^levels paths reach the vector.
	layout := vectorLayoutOf(inner)
	if len(layout) != levels+1 {
		t.Errorf("len(vectorLayoutOf()) = %d, want %d", len(layout), levels+1)
	}
	if got := layoutVector(layout, segments); got != vector32Name {
		t.Errorf("layoutVector(%q) = %q, want %q", segments, got, vector32Name)
	}
	segments[0] = "b"
	if got := layoutVector(layout, segments); got != vector32Name {
		t.Errorf("layoutVector(%q) = %q, want %q", segments, got, vector32Name)
	}
}

// TestShallowEmbeddingLayout checks that the layout has the vector at the path of the field that the SDK
// stores: shared is Early of the shallower embedding, whose V is a vector, which an update of Late.V of
// the deeper one, or of the update param, writes to.
func TestShallowEmbeddingLayout(t *testing.T) {
	pkg := gotypes.NewPackage("example.com/model", "model")
	firestore := gotypes.NewPackage(firestorePackage, "firestore")
	newNamed := func(p *gotypes.Package, name string, under gotypes.Type) *gotypes.Named {
		return gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, p, name, nil), under, nil)
	}
	newField := func(name string, typ gotypes.Type) *gotypes.Var {
		return gotypes.NewField(token.NoPos, pkg, name, typ, false)
	}
	embedOf := func(typ *gotypes.Named) *gotypes.Var {
		return gotypes.NewField(token.NoPos, pkg, typ.Obj().Name(), typ, true)
	}
	const early, late, label, vec, sharedName = "Early", "Late", "Label", "V", "shared"
	vector := newNamed(firestore, vector32Name, gotypes.NewSlice(gotypes.Typ[gotypes.Float32]))
	pair := newNamed(pkg, "Pair", gotypes.NewStruct([]*gotypes.Var{
		newField(label, gotypes.Typ[gotypes.String]), newField(vec, vector),
	}, nil))
	sharedTag := []string{`firestore:"` + sharedName + `"`}
	shallow := newNamed(pkg, "Shallow", gotypes.NewStruct([]*gotypes.Var{newField(early, pair)}, sharedTag))
	inner := newNamed(pkg, "Inner", gotypes.NewStruct([]*gotypes.Var{newField(late, pair)}, sharedTag))
	deep := newNamed(pkg, "Deep", gotypes.NewStruct([]*gotypes.Var{embedOf(inner)}, nil))
	root := gotypes.NewStruct([]*gotypes.Var{
		embedOf(shallow),
		embedOf(deep),
		newField(early, gotypes.NewStruct([]*gotypes.Var{newField(label, gotypes.Typ[gotypes.String])}, nil)),
		newField(late, gotypes.NewStruct([]*gotypes.Var{newField(vec, gotypes.NewSlice(gotypes.Typ[gotypes.Float32]))}, nil)),
	}, []string{"", "", `firestore:"early"`, `firestore:"late"`})

	path := []string{sharedName, vec}
	if got := layoutVector(vectorLayoutOf(root), path); got != vector32Name {
		t.Errorf("layoutVector(%q) = %q, want %q", path, got, vector32Name)
	}
}

// TestWholeFieldLayout checks that the layout has the vector that the SDK stores at legacy, where the
// updater writes a field of two pointers to a struct of another embedding as a whole, and nothing below.
func TestWholeFieldLayout(t *testing.T) {
	pkg := gotypes.NewPackage("example.com/model", "model")
	firestore := gotypes.NewPackage(firestorePackage, "firestore")
	const detail, legacyName, labelName = "Detail", "legacy", "Label"
	vector := gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, firestore, vector32Name, nil), gotypes.NewSlice(gotypes.Typ[gotypes.Float32]), nil)
	fields := gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, pkg, "DetailFields", nil), gotypes.NewStruct([]*gotypes.Var{
		gotypes.NewField(token.NoPos, pkg, labelName, gotypes.Typ[gotypes.String], false),
	}, nil), nil)
	old := gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, pkg, "Old", nil), gotypes.NewStruct([]*gotypes.Var{
		gotypes.NewField(token.NoPos, pkg, detail, gotypes.NewPointer(gotypes.NewPointer(fields)), false),
	}, []string{`firestore:"` + legacyName + `"`}), nil)
	root := gotypes.NewStruct([]*gotypes.Var{
		gotypes.NewField(token.NoPos, pkg, "Old", old, true),
		gotypes.NewField(token.NoPos, pkg, detail, fields, false),
		gotypes.NewField(token.NoPos, pkg, "Embedding", vector, false),
	}, []string{"", `firestore:"current"`, `firestore:"` + legacyName + `"`})

	layout := vectorLayoutOf(root)
	if got := layoutVector(layout, []string{legacyName}); got != vector32Name {
		t.Errorf("layoutVector(legacy) = %q, want %q", got, vector32Name)
	}
	if got := layoutVector(layout, []string{legacyName, labelName}); got != "" {
		t.Errorf("layoutVector(legacy.Label) = %q, want none", got)
	}
}

// layoutVector looks path up in layout as the generated checkVectorPaths does, and is the name of the
// vector type that the SDK stores there, or empty.
func layoutVector(layout [][]vectorEntry, path []string) string {
	at := 0
	for i, name := range path {
		var entry *vectorEntry
		for j := range layout[at] {
			if layout[at][j].Name == name {
				entry = &layout[at][j]
			}
		}
		switch {
		case entry == nil:
			return ""
		case entry.Next >= 0:
			at = entry.Next
		case i < len(path)-1:
			return ""
		case entry.Float32:
			return vector32Name
		default:
			return vector64Name
		}
	}

	return ""
}
