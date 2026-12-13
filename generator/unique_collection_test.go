package generator

import (
	"bytes"
	"strings"
	"testing"
)

const (
	uniqueTestStruct     = "Model"
	uniqueTestCollection = "Records"
)

const uniqueCollectionModel = "package model\n\n" +
	"type Model struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n\tEmail string `firestore:\"email\" unique:\"\"`\n}\n"

func contentOf(t *testing.T, files []RenderedFile, name string) []byte {
	t.Helper()

	for _, f := range files {
		if strings.HasSuffix(f.Path, name) {
			return f.Content
		}
	}
	t.Fatalf("%s is not rendered", name)

	return nil
}

// TestUniqueCollectionName checks that the collection of the unique records is set per repository and
// that unique_gen.go, which the models of a package share, does not depend on it.
func TestUniqueCollectionName(t *testing.T) {
	gen, err := NewGenerator(writeModule(t, uniqueCollectionModel))
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}

	render := func(t *testing.T, name string) []RenderedFile {
		t.Helper()

		opt := NewDefaultGenerateOption()
		opt.UniqueCollectionName = name
		files, err := gen.Render(uniqueTestStruct, opt)
		if err != nil {
			t.Fatalf("Render failed: %+v", err)
		}

		return files
	}

	def := render(t, "")
	defRepo := contentOf(t, def, "model_gen.go")
	defShared := contentOf(t, def, "unique_gen.go")

	if bytes.Contains(defRepo, []byte("repo.collectionName =")) {
		t.Error("the default output sets the collection of the unique records")
	}

	t.Run("explicit default", func(t *testing.T) {
		for i, f := range render(t, "Unique") {
			if !bytes.Equal(f.Content, def[i].Content) {
				t.Errorf("%s differs from the output without the option", f.Path)
			}
		}
	})

	t.Run("custom name", func(t *testing.T) {
		files := render(t, "ModelUniques")

		if !bytes.Contains(contentOf(t, files, "model_gen.go"), []byte(`repo.collectionName = "ModelUniques"`)) {
			t.Error("the repository does not use the given collection")
		}
		if !bytes.Equal(contentOf(t, files, "unique_gen.go"), defShared) {
			t.Error("unique_gen.go depends on the collection of the unique records")
		}
	})
}

func TestUniqueCollectionNameInvalid(t *testing.T) {
	gen, err := NewGenerator(writeModule(t, uniqueCollectionModel))
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}

	const dotErr = ". or .."

	tests := []struct {
		name  string
		value string
		want  string
	}{
		{name: "slash", value: "a/b", want: "it contains a slash"},
		{name: "dot", value: ".", want: dotErr},
		{name: "dot dot", value: "..", want: dotErr},
		{name: "reserved", value: "__name__", want: "__.*__"},
		{name: "too long", value: strings.Repeat("a", 1501), want: "1500 bytes"},
		{name: "invalid UTF-8", value: "a\xffb", want: "UTF-8"},
		{name: "model collection", value: uniqueTestStruct, want: "collection of the model"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opt := NewDefaultGenerateOption()
			opt.UniqueCollectionName = tt.value
			_, err := gen.Render(uniqueTestStruct, opt)
			checkError(t, err, tt.want)
		})
	}

	t.Run("collection of the model given with -c", func(t *testing.T) {
		opt := NewDefaultGenerateOption()
		opt.CollectionName = uniqueTestCollection
		opt.UniqueCollectionName = uniqueTestCollection
		_, err := gen.Render(uniqueTestStruct, opt)
		checkError(t, err, "collection of the model")
	})
}

func TestValidateCollectionID(t *testing.T) {
	if err := validateCollectionID(""); err == nil {
		t.Error("an empty name is accepted")
	}
	for _, name := range []string{"Unique", "__", "__a", "a__", "日本語", "a b", "a.b"} {
		if err := validateCollectionID(name); err != nil {
			t.Errorf("%q is rejected: %+v", name, err)
		}
	}
}
