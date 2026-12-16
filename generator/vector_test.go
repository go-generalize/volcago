package generator

import (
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
// also those with a dot in their Firestore name, which the search does not take, but not a unique field,
// which the update param does not have.
func TestVectorUpdates(t *testing.T) {
	const (
		emb   = "emb"
		title = "title"
		pair  = "pair"
	)
	// The fields of vectors in Go end with Vec.
	p := templateParameter{
		FieldInfos: []*FieldInfo{
			{Field: "EmbVec", FsTag: emb},
			{Field: "DotVec", FsTag: "emb.v2"},
			{Field: "UniqueVec", FsTag: "uniqueVec", IsUnique: true},
			{Field: "Title", FsTag: title},
			// A deeper field of another type that writes to the path of a vector is checked too.
			{Field: "DeepLegacy", FsTag: emb},
			// A deeper vector at the path of a field of another type is not stored there by the SDK, which
			// leaves the field unchecked, but is checked itself.
			{Field: "DeepShadowVec", FsTag: title},
			// Two vectors of the same depth at one path are dropped by the SDK, but are checked.
			{Field: "PairVec", FsTag: pair},
			{Field: "Pair2Vec", FsTag: pair},
		},
		vectorField: func(field string) bool { return strings.HasSuffix(field, "Vec") },
		// The fields from embedded structs, which start with Deep, are deeper. All are named by their tags.
		selectedRank: func(field string) (int, bool, bool) {
			if strings.HasPrefix(field, "Deep") {
				return 2, true, true
			}
			return 1, true, true
		},
	}
	// A vector in Go is checked even where the SDK stores another field or none.
	want := []*FieldInfo{p.FieldInfos[0], p.FieldInfos[1], p.FieldInfos[4], p.FieldInfos[5], p.FieldInfos[6], p.FieldInfos[7]}
	if got := p.VectorUpdates(); !reflect.DeepEqual(got, want) {
		t.Errorf("VectorUpdates() = %v, want %v", got, want)
	}

	// A vector with a dot in its name is not at the path of nested fields with the same dotted name.
	const (
		dotted      = "detail.title"
		nestedTitle = "Detail.Title"
	)
	nested := templateParameter{
		FieldInfos: []*FieldInfo{
			{Field: "TitleVec", FsTag: dotted},
			{Field: nestedTitle, FsTag: dotted},
		},
		vectorField: p.vectorField,
		selectedSegments: func(field string) ([]string, bool) {
			if field == nestedTitle {
				return strings.Split(strings.ToLower(nestedTitle), "."), true
			}
			return []string{dotted}, true
		},
	}
	if got, want := nested.VectorUpdates(), nested.FieldInfos[:1]; !reflect.DeepEqual(got, want) {
		t.Errorf("VectorUpdates() with a dotted name = %v, want %v", got, want)
	}

	// Of two fields of the same depth, the SDK stores the one that its tag names: a vector named by its tag
	// over a field named after itself, which is checked too, but not a field over a vector named after
	// itself, which is checked alone.
	const (
		legacy      = "Legacy"
		other       = "Other"
		untaggedVec = "UntaggedVec"
	)
	untagged := map[string]bool{legacy: true, untaggedVec: true}
	named := templateParameter{
		FieldInfos: []*FieldInfo{
			{Field: "NamedVec", FsTag: legacy},
			{Field: legacy, FsTag: legacy},
			{Field: untaggedVec, FsTag: other},
			{Field: other, FsTag: other},
		},
		vectorField:  p.vectorField,
		selectedRank: func(field string) (int, bool, bool) { return 1, !untagged[field], true },
	}
	if got, want := named.VectorUpdates(), named.FieldInfos[:3]; !reflect.DeepEqual(got, want) {
		t.Errorf("VectorUpdates() of the same depth = %v, want %v", got, want)
	}

	if got := (templateParameter{FieldInfos: p.FieldInfos}).VectorUpdates(); len(got) != 0 {
		t.Errorf("VectorUpdates() without vectorField = %v, want none", got)
	}
}

// TestFloat32Update checks that StrictUpdate checks the range of float32 for a firestore.Vector32 field and
// for a field that writes to the path of one, but not for a firestore.Vector64 field.
func TestFloat32Update(t *testing.T) {
	const (
		emb  = "emb"
		wide = "wide"
		even = "even"
	)
	p := templateParameter{
		FieldInfos: []*FieldInfo{
			{Field: "Emb32", FsTag: emb},
			{Field: "Wide64", FsTag: wide},
			{Field: "DeepEmb", FsTag: emb},
			{Field: "DeepWide", FsTag: wide},
			// A Vector64 at the path of a Vector32, which the SDK stores and reads its numbers as float32.
			{Field: "DeepEmb64", FsTag: emb},
			// Two vectors that the leaves do not tell apart, as the SDK resolves them at a parent: the
			// Vector64 is checked as a Vector32 too.
			{Field: "Even32", FsTag: even},
			{Field: "Even64", FsTag: even},
		},
		vectorField:  func(field string) bool { return strings.HasSuffix(field, "32") || strings.HasSuffix(field, "64") },
		float32Field: func(field string) bool { return strings.HasSuffix(field, "32") },
		selectedRank: func(field string) (int, bool, bool) {
			if strings.HasPrefix(field, "Deep") {
				return 2, true, true
			}
			return 1, true, true
		},
	}
	for i, want := range []bool{true, false, true, false, true, true, true} {
		if got := p.Float32Update(p.FieldInfos[i]); got != want {
			t.Errorf("Float32Update(%s) = %v, want %v", p.FieldInfos[i].Field, got, want)
		}
	}
}
