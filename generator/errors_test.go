package generator

import (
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
		detailsOf = "type Details struct {\n\tNote string\n}"
		embedErr  = "embedded field Details is not supported"
	)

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
			src := "package model\n\ntype Model struct {\n\t" + tt.fields + "\n}\n"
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
