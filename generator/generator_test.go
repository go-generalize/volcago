package generator

import (
	"bytes"
	"os"
	"path/filepath"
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
	dir := t.TempDir()

	files := map[string]string{
		"go.mod":  "module example.com/model\n\ngo 1.26\n",
		"task.go": "package model\n\ntype Task struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n}\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatalf("failed to write %s: %+v", name, err)
		}
	}

	t.Chdir(dir)

	if _, err := NewGenerator("."); err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}
}
