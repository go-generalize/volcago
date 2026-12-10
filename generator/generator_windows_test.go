//go:build windows

package generator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestOutputDirWithTrailingSpace checks that an output dir whose name ends with a space is not taken for
// the model dir without the space, which Windows names the same when the space ends the path.
func TestOutputDirWithTrailingSpace(t *testing.T) {
	modelDir := writeModule(t, taskModelSrc)
	// The prefix \\?\ keeps the space at the end of the name.
	sibling := modelDir + " "
	if err := os.Mkdir(`\\?\`+sibling, 0o700); err != nil {
		t.Skipf("a directory whose name ends with a space cannot be made: %+v", err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(`\\?\` + sibling); err != nil {
			t.Errorf("failed to remove %q: %+v", sibling, err)
		}
	})
	t.Chdir(modelDir)

	gen, err := NewGenerator(".")
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}

	opt := NewDefaultGenerateOption()
	opt.OutputDir = sibling + `\`

	r, err := gen.prepare("Task", opt)
	if err != nil {
		t.Fatalf("prepare failed: %+v", err)
	}
	if r.param.ModelImportPath == "" || r.param.StructNameRef == r.param.StructName {
		t.Errorf("the model is not imported (%q, %s), but the files are written in %q", r.param.ModelImportPath, r.param.StructNameRef, sibling)
	}
}

// TestModelDirWithLongPathFromLink checks that the output dir is in the package of the model when the
// working directory is a short link to the model dir and the path of the model dir is longer than
// MAX_PATH: its identity is read from the opened directory, not by opening the long path again.
func TestModelDirWithLongPathFromLink(t *testing.T) {
	root := writeModule(t, taskModelSrc)
	modelDir := root
	for len(modelDir) <= 300 {
		modelDir = filepath.Join(modelDir, strings.Repeat("d", 60))
	}
	if err := os.MkdirAll(modelDir, 0o700); err != nil {
		t.Skipf("a directory with a long path cannot be made: %+v", err)
	}
	src, err := os.ReadFile(filepath.Join(root, "model.go"))
	if err != nil {
		t.Fatalf("failed to read model.go: %+v", err)
	}
	if err := os.WriteFile(filepath.Join(modelDir, "model.go"), src, 0o600); err != nil {
		t.Fatalf("failed to write model.go: %+v", err)
	}
	if err := os.Remove(filepath.Join(root, "model.go")); err != nil {
		t.Fatalf("failed to remove model.go: %+v", err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(modelDir, link); err != nil {
		t.Skipf("symbolic links are not available: %+v", err)
	}
	t.Chdir(link)

	gen, err := NewGenerator(modelDir)
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}

	r, err := gen.prepare("Task", NewDefaultGenerateOption())
	if err != nil {
		t.Fatalf("prepare failed: %+v", err)
	}
	if r.param.ModelImportPath != "" || r.param.StructNameRef != r.param.StructName {
		t.Errorf("the model is imported as %q (%s), want it in the same package", r.param.ModelImportPath, r.param.StructNameRef)
	}
}
