//go:build windows

package generator

import (
	"os"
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
