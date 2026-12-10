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
	t.Chdir(writeModule(t, "package model\n\ntype Task struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n}\n"))

	if _, err := NewGenerator("."); err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}
}

// TestModelDirOtherThanWorkingDir checks that the model package is found from the directory given to
// NewGenerator, and the output dir from the working directory, when the two are not the same.
func TestModelDirOtherThanWorkingDir(t *testing.T) {
	const (
		modelImport = "example.com/model"
		modelRef    = "model.Task"
	)

	tests := []struct {
		name string
		// outputDir returns GenerateOption.OutputDir for the model directory.
		outputDir func(modelDir string) string
		// wantImport is the import path of the model, empty when the output is in its package.
		wantImport string
		wantRef    string
	}{
		{
			name:      "output dir of the model given as an absolute path",
			outputDir: func(modelDir string) string { return modelDir },
			wantRef:   "Task",
		},
		{
			name:       "output dir relative to the working directory",
			outputDir:  func(string) string { return "out" },
			wantImport: modelImport,
			wantRef:    modelRef,
		},
		{
			name: "output dir in the module of the model relative to the working directory",
			outputDir: func(modelDir string) string {
				wd, err := os.Getwd()
				if err != nil {
					t.Fatalf("failed to get the working directory: %+v", err)
				}
				rel, err := filepath.Rel(wd, filepath.Join(modelDir, "repository"))
				if err != nil {
					t.Fatalf("failed to make a relative path: %+v", err)
				}
				return rel
			},
			wantImport: modelImport,
			wantRef:    modelRef,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			modelDir := writeModule(t, "package model\n\ntype Task struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n}\n")
			t.Chdir(t.TempDir())

			gen, err := NewGenerator(modelDir)
			if err != nil {
				t.Fatalf("NewGenerator failed: %+v", err)
			}

			opt := NewDefaultGenerateOption()
			opt.OutputDir = tt.outputDir(modelDir)

			r, err := gen.prepare("Task", opt)
			if err != nil {
				t.Fatalf("prepare failed: %+v", err)
			}
			if r.param.ModelImportPath != tt.wantImport {
				t.Errorf("ModelImportPath = %q, want %q", r.param.ModelImportPath, tt.wantImport)
			}
			if r.param.StructNameRef != tt.wantRef {
				t.Errorf("StructNameRef = %q, want %q", r.param.StructNameRef, tt.wantRef)
			}

			files, err := r.render()
			if err != nil {
				t.Fatalf("render failed: %+v", err)
			}
			for _, f := range files {
				if filepath.Dir(f.Path) != filepath.Clean(opt.OutputDir) {
					t.Errorf("%s is not written in %s", f.Path, opt.OutputDir)
				}
			}
		})
	}
}

// TestModelDirUnderAnotherSpelling checks that the output dir is in the package of the model when the
// two name the same directory differently, here through a symbolic link.
func TestModelDirUnderAnotherSpelling(t *testing.T) {
	modelDir := writeModule(t, "package model\n\ntype Task struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n}\n")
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

// TestOutputDirThroughLinkAndParent checks that the output dir is compared with the model dir as it
// is written to, with .. removed from the path before a symbolic link before it is followed.
func TestOutputDirThroughLinkAndParent(t *testing.T) {
	modelDir := writeModule(t, "package model\n\ntype Task struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n}\n")
	for _, d := range []string{"child", "repo"} {
		if err := os.Mkdir(filepath.Join(modelDir, d), 0o700); err != nil {
			t.Fatalf("failed to make %s: %+v", d, err)
		}
	}
	if err := os.Symlink(filepath.Join(modelDir, "child"), filepath.Join(modelDir, "repo", "link")); err != nil {
		t.Skipf("symbolic links are not available: %+v", err)
	}
	t.Chdir(modelDir)

	gen, err := NewGenerator(".")
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}

	opt := NewDefaultGenerateOption()
	// The files are written in repo, which is not the model dir, though the link leads back to it.
	opt.OutputDir = filepath.FromSlash("repo/link/..")

	r, err := gen.prepare("Task", opt)
	if err != nil {
		t.Fatalf("prepare failed: %+v", err)
	}
	if r.param.ModelImportPath == "" || r.param.StructNameRef == r.param.StructName {
		t.Errorf("the model is not imported (%q, %s), but the files are written in another package", r.param.ModelImportPath, r.param.StructNameRef)
	}
}

// TestOutputDirFromLinkedWorkingDir checks that a relative output dir is compared with the model dir as
// the files are written to it: from the directory the working directory is, not from the path of its
// link.
func TestOutputDirFromLinkedWorkingDir(t *testing.T) {
	modelDir := writeModule(t, "package model\n\ntype Task struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n}\n")
	parent := filepath.Dir(modelDir)
	if err := os.Mkdir(filepath.Join(parent, "dest"), 0o700); err != nil {
		t.Fatalf("failed to make dest: %+v", err)
	}
	// alias/model and alias/dest both lead to the model dir, but ../dest from it is the dest next to it.
	alias := t.TempDir()
	for _, name := range []string{"model", "dest"} {
		if err := os.Symlink(modelDir, filepath.Join(alias, name)); err != nil {
			t.Skipf("symbolic links are not available: %+v", err)
		}
	}
	t.Chdir(filepath.Join(alias, "model"))

	gen, err := NewGenerator(".")
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}

	opt := NewDefaultGenerateOption()
	opt.OutputDir = filepath.FromSlash("../dest")

	r, err := gen.prepare("Task", opt)
	if err != nil {
		t.Fatalf("prepare failed: %+v", err)
	}
	if r.param.ModelImportPath == "" || r.param.StructNameRef == r.param.StructName {
		t.Errorf("the model is not imported (%q, %s), but the files are written in another package", r.param.ModelImportPath, r.param.StructNameRef)
	}
}

// TestOutputDirInPackageOfSameImportPath checks that the model is not imported in a package of the same
// import path, such as the package in another checkout of the module, which cannot import itself.
func TestOutputDirInPackageOfSameImportPath(t *testing.T) {
	const src = "package model\n\ntype Task struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n}\n"
	modelDir := writeModule(t, src)
	t.Chdir(writeModule(t, src))

	gen, err := NewGenerator(modelDir)
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}

	r, err := gen.prepare("Task", NewDefaultGenerateOption())
	if err != nil {
		t.Fatalf("prepare failed: %+v", err)
	}
	if r.param.ModelImportPath != "" || r.param.StructNameRef != r.param.StructName {
		t.Errorf("the model is imported as %q (%s) in a package of the same import path", r.param.ModelImportPath, r.param.StructNameRef)
	}
}

// TestOutputDirOfSamePathThroughLink checks that the package of the output dir is found where the
// files are written, after a symbolic link, not from the path of the link.
func TestOutputDirOfSamePathThroughLink(t *testing.T) {
	const goMod = "module example.com/app\n\ngo 1.26\n"
	a, b := t.TempDir(), t.TempDir()
	for _, d := range []string{filepath.Join(a, "model"), filepath.Join(a, "dest")} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatalf("failed to make %s: %+v", d, err)
		}
	}
	files := map[string]string{
		filepath.Join(a, "go.mod"):            goMod,
		filepath.Join(b, "go.mod"):            goMod,
		filepath.Join(a, "model", "model.go"): "package model\n\ntype Task struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n}\n",
	}
	for name, body := range files {
		if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
			t.Fatalf("failed to write %s: %+v", name, err)
		}
	}
	// b/model has the path of the model package, example.com/app/model, but it is a/dest.
	if err := os.Symlink(filepath.Join(a, "dest"), filepath.Join(b, "model")); err != nil {
		t.Skipf("symbolic links are not available: %+v", err)
	}
	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", "-mod=readonly")
	t.Setenv("GOPACKAGESDRIVER", "off")
	t.Setenv("CGO_ENABLED", "0")
	t.Chdir(filepath.Join(a, "model"))

	gen, err := NewGenerator(".")
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}

	opt := NewDefaultGenerateOption()
	opt.OutputDir = filepath.Join(b, "model")

	r, err := gen.prepare("Task", opt)
	if err != nil {
		t.Fatalf("prepare failed: %+v", err)
	}
	if r.param.ModelImportPath == "" || r.param.StructNameRef == r.param.StructName {
		t.Errorf("the model is not imported (%q, %s), but the files are written in another package", r.param.ModelImportPath, r.param.StructNameRef)
	}
}

// TestOutputDirWithEmptyGoMod checks that a go.mod without a module path in the output dir does not
// stop the generation.
func TestOutputDirWithEmptyGoMod(t *testing.T) {
	modelDir := writeModule(t, "package model\n\ntype Task struct {\n\tID string `firestore:\"-\" firestore_key:\"\"`\n}\n")
	dest := t.TempDir()
	if err := os.WriteFile(filepath.Join(dest, "go.mod"), nil, 0o600); err != nil {
		t.Fatalf("failed to write go.mod: %+v", err)
	}
	t.Chdir(modelDir)

	gen, err := NewGenerator(".")
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}

	opt := NewDefaultGenerateOption()
	opt.OutputDir = dest

	r, err := gen.prepare("Task", opt)
	if err != nil {
		t.Fatalf("prepare failed: %+v", err)
	}
	if r.param.ModelImportPath == "" {
		t.Errorf("the model is not imported in another directory")
	}
}
