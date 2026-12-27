package generator

import (
	"bytes"
	"testing"
)

const uniqueScopeKey = "package model\n\ntype Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n"

// withParentCall is in the repository of a model with a field that is unique within its parent.
var withParentCall = []byte("uniqueRepository.withParent(")

func renderScoped(t *testing.T, src string, subcollection bool) ([]RenderedFile, error) {
	t.Helper()

	gen, err := NewGenerator(writeModule(t, src))
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}
	opt := NewDefaultGenerateOption()
	opt.Subcollection = subcollection

	return gen.Render(uniqueTestStruct, opt)
}

// TestUniqueScopeInvalid checks the uses of the unique_scope tag that would not take effect.
func TestUniqueScopeInvalid(t *testing.T) {
	const (
		scoped = "\tEmail string `unique:\"\" unique_scope:\"parent\"`\n"
		end    = "}\n"

		wantValue  = `only "parent"`
		wantUnique = "needs the unique tag"
		wantNested = "Profile.Email"
	)

	tests := []struct {
		name string
		src  string
		top  bool
		want string
	}{
		{name: "unknown value", src: "\tEmail string `unique:\"\" unique_scope:\"group\"`\n" + end, want: wantValue},
		{name: "empty value", src: "\tEmail string `unique:\"\" unique_scope:\"\"`\n" + end, want: wantValue},
		{name: "without unique", src: "\tEmail string `unique_scope:\"parent\"`\n" + end, want: wantUnique},
		{name: "not a subcollection", src: scoped + end, top: true, want: "-sub-collection"},
		{name: "struct type without unique", src: "\tProfile Profile `unique_scope:\"parent\"`\n" + end + "type Profile struct {\n\tName string\n" + end, want: wantUnique},
		{name: "not a string", src: "\tCount int `firestore:\"-\" unique:\"\" unique_scope:\"parent\"`\n" + end, want: "needs a string"},
		{name: "embedded struct", src: "\tProfile `unique:\"\" unique_scope:\"parent\"`\n" + end + "type Profile struct {\n\tName string\n" + end, want: "embedded field"},
		{name: "nested struct", src: "\tProfile Profile\n" + end + "type Profile struct {\n" + scoped + end, want: wantNested},
		{name: "pointer to a nested struct", src: "\tProfile *Profile\n" + end + "type Profile struct {\n" + scoped + end, want: wantNested},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := renderScoped(t, uniqueScopeKey+tt.src, !tt.top)
			checkError(t, err, tt.want)
		})
	}
}

// TestUniqueScopeDetected checks that every field that the generated code finds with the tag at run
// time makes the repository give its parent, the ones that the parser leaves out included.
func TestUniqueScopeDetected(t *testing.T) {
	const scopedTags = "unique:\"\" unique_scope:\"parent\"`\n"

	tests := []struct {
		name string
		src  string
	}{
		{name: "field", src: "\tEmail string `" + scopedTags + "}\n"},
		{name: "embedded", src: "\tProfile\n}\ntype Profile struct {\n\tEmail string `" + scopedTags + "}\n"},
		{name: "colliding JSON name", src: "\tEmail string `json:\"mail\" firestore:\"email\" " + scopedTags +
			"\tAlias string `json:\"mail\" firestore:\"alias\"`\n}\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files, err := renderScoped(t, uniqueScopeKey+tt.src, true)
			if err != nil {
				t.Fatalf("Render failed: %+v", err)
			}
			if !bytes.Contains(contentOf(t, files, "model_gen.go"), withParentCall) {
				t.Error("the repository does not give its parent to the unique constraints")
			}
		})
	}
}

// TestUniqueScopeOmitted checks that a model without the tag is generated as before, whatever the
// value of its unique tag, which volcago has never read.
func TestUniqueScopeOmitted(t *testing.T) {
	render := func(t *testing.T, value string) []byte {
		t.Helper()

		files, err := renderScoped(t, uniqueScopeKey+"\tEmail string `unique:\""+value+"\"`\n}\n", true)
		if err != nil {
			t.Fatalf("Render failed: %+v", err)
		}

		return contentOf(t, files, "model_gen.go")
	}

	def := render(t, "")
	if bytes.Contains(def, withParentCall) {
		t.Error("the repository gives its parent without the tag")
	}
	if !bytes.Equal(def, render(t, "parent")) {
		t.Error("the value of the unique tag changes the repository")
	}
}
