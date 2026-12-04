package generator

import (
	"bytes"
	"os"
	"testing"
)

// TestGenerateWritesRenderedFiles checks that Generate writes what render returns.
func TestGenerateWritesRenderedFiles(t *testing.T) {
	t.Chdir("testfiles/auto")

	gen, err := NewGenerator(".")
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}

	opt := NewDefaultGenerateOption()
	opt.OutputDir = t.TempDir()

	sg, err := gen.prepare("Task", opt)
	if err != nil {
		t.Fatalf("prepare failed: %+v", err)
	}
	want, err := sg.render()
	if err != nil {
		t.Fatalf("render failed: %+v", err)
	}

	if err := gen.Generate("Task", opt); err != nil {
		t.Fatalf("Generate failed: %+v", err)
	}

	for _, f := range want {
		got, err := os.ReadFile(f.Path)
		if err != nil {
			t.Fatalf("failed to read %s: %+v", f.Path, err)
		}
		if !bytes.Equal(got, f.Content) {
			t.Errorf("%s differs from the rendered content", f.Path)
		}
	}
}

func TestNewGeneratorInModuleRoot(t *testing.T) {
	t.Chdir(writeModule(t, "package model\n\ntype Task struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n}\n"))

	if _, err := NewGenerator("."); err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}
}
