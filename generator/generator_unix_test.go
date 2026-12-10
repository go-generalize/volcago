//go:build unix

package generator

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestOutputDirWithSpecialGoMod checks that a go.mod in the output dir that is not a regular file, here
// a named pipe nobody writes to, does not stop the generation.
func TestOutputDirWithSpecialGoMod(t *testing.T) {
	modelDir := writeModule(t, taskModelSrc)
	dest := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dest, "go.mod"), 0o600); err != nil {
		t.Skipf("named pipes are not available: %+v", err)
	}
	t.Chdir(modelDir)

	gen, err := NewGenerator(".")
	if err != nil {
		t.Fatalf("NewGenerator failed: %+v", err)
	}

	opt := NewDefaultGenerateOption()
	opt.OutputDir = dest

	done := make(chan error, 1)
	go func() {
		_, err := gen.prepare("Task", opt)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("prepare failed: %+v", err)
		}
	case <-time.After(10 * time.Second):
		// Open the pipe for writing, so that a reader blocked on it returns, then fail.
		if f, err := os.OpenFile(filepath.Join(dest, "go.mod"), os.O_WRONLY, 0); err == nil {
			_ = f.Close()
		}
		if err := <-done; err != nil {
			t.Logf("prepare failed: %+v", err)
		}
		t.Fatal("prepare blocked on the go.mod of the output dir")
	}
}
