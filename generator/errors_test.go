package generator

import (
	"go/token"
	gotypes "go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestErrors pins the errors for models that the generator rejects. Each case is a module of its
// own, as a fixture that fails would stop TestGolden and make gen_samples.
func TestErrors(t *testing.T) {
	const (
		key       = "ID string `firestore:\"-\" firestore_key:\"\"`"
		uniqueErr = "The only field type that uses the `unique` tag is a string"
		intKey    = "ID int `firestore:\"-\" firestore_key:\"\"`"
		keyErr    = "supported key types are string"
		defTime   = "type DefTime time.Time"
		detailsOf = "type Details struct {\n\tNote string\n}"
		embedErr  = "embedded field Details is not supported"
	)

	// metaFields declares the meta fields, with the types of CreatedAt and UpdatedAt, and of DeletedAt.
	const createdAtErr = "meta field CreatedAt is not a field that the generated code can assign to"

	metaFields := func(at, deletedAt string) string {
		return "\n\tCreatedAt " + at + "\n\tCreatedBy string\n\tUpdatedAt " + at + "\n\tUpdatedBy string" +
			"\n\tDeletedAt " + deletedAt + "\n\tDeletedBy string\n\tVersion int"
	}

	tests := []struct {
		name string
		// fields are the fields of the struct Model.
		fields string
		// decls are other declarations of the package.
		decls string
		// structName is the struct to generate, Model when empty.
		structName string
		// atParse is whether NewGenerator fails, before Render.
		atParse bool
		// want is a part of the error; empty when only the failure is pinned.
		want string
		// colliding sets IncludeJSONCollidingFields.
		colliding bool
		// useTime imports time.
		useTime bool
	}{
		{
			name:    "unsupported type",
			fields:  key + "\n\tC chan int `firestore:\"c\"`",
			atParse: true,
			want:    "unsupported type: *types.Chan",
		},
		{
			name:       "struct not found",
			fields:     key,
			structName: "Missing",
			want:       "struct not found: Missing",
		},
		{
			name:       "not a struct",
			fields:     key,
			decls:      "type Name string",
			structName: "Name",
			want:       "Only struct is allowed",
		},
		{
			name:       "alias of a type that is not a struct",
			fields:     key,
			decls:      "type Label = string",
			structName: "Label",
			want:       "struct not found: Label",
		},
		{
			name:   "incomplete meta fields",
			fields: key + "\n\tCreatedBy string\n\tVersion int",
			want:   "meta fields are incomplete",
		},
		{
			// time.Time is a struct, so the parser reads a defined type of it as a time too, and the
			// generated code would assign a time.Time to it.
			name:    "meta field of a defined type of time.Time",
			fields:  key + metaFields("DefTime", "*time.Time"),
			decls:   defTime,
			want:    "meta field CreatedAt must be time.Time, but its type is model.DefTime",
			useTime: true,
		},
		{
			name:    "meta field of a pointer to a defined type of time.Time",
			fields:  key + metaFields("time.Time", "*DefTime"),
			decls:   defTime,
			want:    "meta field DeletedAt must be *time.Time, but its type is *model.DefTime",
			useTime: true,
		},
		{
			// The parser reads a defined type of a pointer to time.Time as *time.Time.
			name:    "meta field of a defined pointer type to a defined type of time.Time",
			fields:  key + metaFields("time.Time", "DeletedTime"),
			decls:   defTime + "\n\ntype DeletedTime *DefTime",
			want:    "meta field DeletedAt must be *time.Time, but its type is model.DeletedTime",
			useTime: true,
		},
		{
			// The parser keeps one of the two CreatedAt, while Go finds the selector ambiguous.
			name: "meta field declared by two embedded structs",
			fields: key + "\n\tStampA\n\tStampB\n\tCreatedBy string\n\tUpdatedAt time.Time\n\tUpdatedBy string" +
				"\n\tDeletedAt *time.Time\n\tDeletedBy string\n\tVersion int",
			decls:   "type StampA struct {\n\tCreatedAt time.Time\n}\n\ntype StampB struct {\n\tCreatedAt time.Time\n}",
			want:    createdAtErr,
			useTime: true,
		},
		{
			name: "meta Version declared by two embedded structs",
			fields: key + "\n\tVersionA\n\tVersionB\n\tCreatedAt time.Time\n\tCreatedBy string\n\tUpdatedAt time.Time" +
				"\n\tUpdatedBy string\n\tDeletedAt *time.Time\n\tDeletedBy string",
			decls:   "type VersionA struct {\n\tVersion int\n}\n\ntype VersionB struct {\n\tVersion int\n}",
			want:    "meta field Version is not a field that the generated code can assign to",
			useTime: true,
		},
		{
			// The method of the model hides the field promoted from Stamp.
			name:    "meta field hidden by a method of the model",
			fields:  key + "\n\tStamp\n\tCreatedBy string\n\tUpdatedAt time.Time\n\tUpdatedBy string\n\tDeletedAt *time.Time\n\tDeletedBy string\n\tVersion int",
			decls:   "type Stamp struct {\n\tCreatedAt time.Time\n}\n\nfunc (m *Model) CreatedAt() {}",
			want:    createdAtErr,
			useTime: true,
		},
		{
			name:   "unique on a field that is not a string",
			fields: key + "\n\tN int `firestore:\"n\" unique:\"\"`",
			want:   uniqueErr,
		},
		{
			// The generator cannot walk a pointer to a pointer to a struct. The fields are handled
			// in order, so the error of the field before it is returned first.
			name:   "error before a field that cannot be walked",
			fields: key + "\n\tN int `firestore:\"n\" unique:\"\"`\n\tP **Inner",
			decls:  "type Inner struct {\n\tS string\n}",
			want:   uniqueErr,
		},
		{
			name:   "error in a nested struct",
			fields: key + "\n\tOuter Outer",
			decls:  "type Outer struct {\n\tInner Inner\n}\n\ntype Inner struct {\n\tN int `unique:\"\"`\n}",
			want:   "failed to parse type: failed to parse struct: failed to parse Outer: failed to parse Inner: ",
		},
		{
			name:   "invalid firestore_key",
			fields: "ID string `firestore:\"-\" firestore_key:\"manual\"`",
			want:   `The contents of the firestore_key tag should be "" or "auto"`,
		},
		{
			name:   "key field stored in the document",
			fields: "ID string `firestore:\"id\" firestore_key:\"\"`",
			want:   `key field for firestore should have firestore:"-" tag`,
		},
		{
			name:   "key field that is not a string",
			fields: intKey,
			want:   keyErr,
		},
		{
			name:   "key field that is not a string, before a field of the struct itself",
			fields: intKey + "\n\tNext *Model",
			want:   keyErr,
		},
		{
			name:      "key field that is not a string, before a field of the struct itself, restoring",
			fields:    intKey + "\n\tNext *Model",
			want:      keyErr,
			colliding: true,
		},
		{
			name:      "key field that is not a string, before a struct that refers to itself, restoring",
			fields:    intKey + "\n\tLoop *Loop",
			decls:     "type Loop struct {\n\tNext *Loop\n}",
			want:      keyErr,
			colliding: true,
		},
		{
			// go-easyparser takes an embedded struct with a JSON name as a named field and gives it
			// no position, while the Firestore SDK ignores the json tag and flattens the struct.
			name:   "embedded struct with a JSON name",
			fields: key + "\n\tDetails `json:\"details\"`",
			decls:  detailsOf,
			want:   embedErr,
		},
		{
			name:   "embedded pointer to a struct",
			fields: key + "\n\t*Details",
			decls:  detailsOf,
			want:   embedErr,
		},
		{
			name:   "embedded type that is not a struct",
			fields: key + "\n\tLabel",
			decls:  "type Label string",
			want:   "embedded field Label is not supported",
		},
		{
			name:   "embedded struct left out of Firestore",
			fields: key + "\n\tDetails `json:\"-\" firestore:\"-\"`",
			decls:  detailsOf,
			want:   embedErr,
		},
		{
			name:   "embedded struct with a JSON name, in a nested struct",
			fields: key + "\n\tOuter Outer",
			decls:  "type Outer struct {\n\tDetails `json:\"details\"`\n}\n\ntype Details struct {\n\tNote string\n}",
			want:   "failed to parse Outer: embedded field Details is not supported",
		},
		{
			name:   "invalid firestore tag of Indexes",
			fields: key + "\n\tIndexes map[string]bool `firestore:\"1indexes\"`",
			want:   "failed to parse indexes field",
		},
		{
			// The generated code does not compile. The positions in the error are those of the
			// template, so only the stage is pinned.
			name:   "no key field",
			fields: "Name string `firestore:\"name\"`",
			want:   "failed to format source",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "package model\n\n"
			if tt.useTime {
				src += "import \"time\"\n\n"
			}
			src += "type Model struct {\n\t" + tt.fields + "\n}\n"
			if tt.decls != "" {
				src += "\n" + tt.decls + "\n"
			}
			dir := writeModule(t, src)

			gen, err := NewGenerator(dir)
			if tt.atParse {
				checkError(t, err, tt.want)
				return
			}
			if err != nil {
				t.Fatalf("NewGenerator failed: %+v", err)
			}

			structName := tt.structName
			if structName == "" {
				structName = "Model"
			}
			opt := NewDefaultGenerateOption()
			opt.IncludeJSONCollidingFields = tt.colliding
			_, err = gen.Render(structName, opt)
			checkError(t, err, tt.want)
		})
	}
}

// TestMetaFieldsAccepted checks that the meta fields are accepted when a time.Time can be assigned
// to them, as the generated code does.
func TestMetaFieldsAccepted(t *testing.T) {
	const meta = "\n\tCreatedAt time.Time\n\tCreatedBy string\n\tUpdatedAt time.Time\n\tUpdatedBy string" +
		"\n\tDeletedAt *time.Time\n\tDeletedBy string\n\tVersion int"

	tests := []struct {
		name   string
		fields string
		decls  string
	}{
		{
			// The field of the struct hides the timestamp that the embedded struct promotes, and a
			// time.Time is assigned to it.
			name:   "field of an interface type that hides a promoted field",
			fields: "CreatedAt any\n\tMeta",
			decls:  "type Meta struct {" + meta + "\n}",
		},
		{
			name:   "defined pointer type to time.Time",
			fields: "CreatedAt time.Time\n\tCreatedBy string\n\tUpdatedAt time.Time\n\tUpdatedBy string\n\tDeletedAt DeletedTime\n\tDeletedBy string\n\tVersion int",
			decls:  "type DeletedTime *time.Time",
		},
		{
			// The generated code uses CreatedBy only in the params, never on the model.
			name:   "method of the model with the name of CreatedBy",
			fields: "Meta",
			decls:  "type Meta struct {" + meta + "\n}\n\nfunc (m *Model) CreatedBy() string { return \"\" }",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "package model\n\nimport \"time\"\n\ntype Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n\t" +
				tt.fields + "\n}\n\n" + tt.decls + "\n"

			gen, err := NewGenerator(writeModule(t, src))
			if err != nil {
				t.Fatalf("NewGenerator failed: %+v", err)
			}

			if _, err := gen.prepare("Model", NewDefaultGenerateOption()); err != nil {
				t.Errorf("prepare failed: %+v", err)
			}
		})
	}
}

// TestMetaFieldsDisabled checks that the types of the meta fields are not checked when the meta
// fields are not detected.
func TestMetaFieldsDisabled(t *testing.T) {
	src := "package model\n\nimport \"time\"\n\ntype DefTime time.Time\n\ntype Model struct {\n" +
		"\tID string `firestore:\"-\" firestore_key:\"\"`\n\tCreatedAt DefTime\n}\n"

	gen, err := NewGenerator(writeModule(t, src))
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}

	opt := NewDefaultGenerateOption()
	opt.DisableMetaFieldsDetection = true
	if _, err := gen.prepare("Model", opt); err != nil {
		t.Errorf("prepare failed: %+v", err)
	}
}

// TestMetaFieldsOtherPackage checks the meta fields of types that another package declares, which the
// model does not import time for.
func TestMetaFieldsOtherPackage(t *testing.T) {
	tests := []struct {
		name string
		// deletedAt is the type of DeletedAt.
		deletedAt string
		// want is a part of the error, empty when there is none.
		want string
	}{
		{name: "alias of time.Time", deletedAt: "*stamp.Alias"},
		{name: "defined type of time.Time", deletedAt: "*stamp.Stamp", want: "meta field DeletedAt must be *time.Time, but its type is *stamp.Stamp"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "package model\n\nimport \"example.com/model/stamp\"\n\ntype Model struct {\n" +
				"\tID string `firestore:\"-\" firestore_key:\"\"`\n\tCreatedAt stamp.Alias\n\tCreatedBy string\n" +
				"\tUpdatedAt stamp.Alias\n\tUpdatedBy string\n\tDeletedAt " + tt.deletedAt + "\n\tDeletedBy string\n\tVersion int\n}\n"
			dir := writeModule(t, src)

			sub := filepath.Join(dir, "stamp")
			if err := os.Mkdir(sub, 0o700); err != nil {
				t.Fatalf("failed to create %s: %+v", sub, err)
			}
			decls := "package stamp\n\nimport \"time\"\n\ntype Alias = time.Time\n\ntype Stamp time.Time\n"
			if err := os.WriteFile(filepath.Join(sub, "stamp.go"), []byte(decls), 0o600); err != nil {
				t.Fatalf("failed to write stamp.go: %+v", err)
			}

			gen, err := NewGenerator(dir)
			if err != nil {
				t.Fatalf("NewGenerator failed: %+v", err)
			}

			_, err = gen.prepare("Model", NewDefaultGenerateOption())
			if tt.want == "" {
				if err != nil {
					t.Errorf("prepare failed: %+v", err)
				}
				return
			}
			checkError(t, err, tt.want)
		})
	}
}

// writeModule writes a module example.com/model with src as its only file, and returns its
// directory. A Go workspace, flags such as -modfile, a go/packages driver or cgo from the
// environment would load something else, so the environment is set as for TestGolden.
func writeModule(t *testing.T, src string) string {
	t.Helper()

	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", "-mod=readonly")
	t.Setenv("GOPACKAGESDRIVER", "off")
	t.Setenv("CGO_ENABLED", "0")

	dir := t.TempDir()
	files := map[string]string{
		"go.mod":   "module example.com/model\n\ngo 1.26\n",
		"model.go": src,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatalf("failed to write %s: %+v", name, err)
		}
	}

	return dir
}

func checkError(t *testing.T, err error, want string) {
	t.Helper()

	if err == nil {
		t.Fatal("no error")
	}
	if !strings.Contains(err.Error(), want) {
		t.Errorf("error %q does not contain %q", err, want)
	}
}

// TestMetaTimeAssignableWithoutTime checks the types that are accepted when the declaration of
// time.Time is not loaded, as it may not be for a package that is read from export data.
func TestMetaTimeAssignableWithoutTime(t *testing.T) {
	const (
		val = "time.Time"
		ptr = "*time.Time"
	)

	timePkg := gotypes.NewPackage("time", "time")
	timeType := gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, timePkg, "Time", nil), gotypes.NewStruct(nil, nil), nil)

	other := gotypes.NewPackage("example.com/stamp", "stamp")
	defined := func(name string, underlying gotypes.Type) gotypes.Type {
		return gotypes.NewNamed(gotypes.NewTypeName(token.NoPos, other, name, nil), underlying, nil)
	}
	stamp := defined("Stamp", timeType.Underlying())
	anyType := gotypes.NewInterfaceType(nil, nil)
	anyType.Complete()

	tests := []struct {
		name  string
		want  string
		field gotypes.Type
		ok    bool
	}{
		{val, val, timeType, true},
		{"time.Time alias", val, gotypes.NewAlias(gotypes.NewTypeName(token.NoPos, other, "Alias", nil), timeType), true},
		{"time.Time defined type", val, stamp, false},
		{"interface", val, anyType, true},
		{"named interface", val, defined("Any", anyType), true},
		{"string", val, gotypes.Typ[gotypes.String], false},
		{ptr, ptr, gotypes.NewPointer(timeType), true},
		{"pointer to an alias of time.Time", ptr, gotypes.NewPointer(gotypes.NewAlias(gotypes.NewTypeName(token.NoPos, other, "Alias", nil), timeType)), true},
		{"pointer to a defined type of time.Time", ptr, gotypes.NewPointer(stamp), false},
		{"defined type of *time.Time", ptr, defined("Deleted", gotypes.NewPointer(timeType)), true},
		{"defined type of a pointer to a defined type", ptr, defined("Deleted", gotypes.NewPointer(stamp)), false},
		{"interface for a pointer", ptr, anyType, true},
		{"time.Time for a pointer", ptr, timeType, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := metaTimeAssignable(tt.want, tt.field, nil); got != tt.ok {
				t.Errorf("metaTimeAssignable(%s, %s) = %v, want %v", tt.want, tt.field, got, tt.ok)
			}
		})
	}
}
