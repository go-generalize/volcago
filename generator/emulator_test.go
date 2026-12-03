//go:build emulator
// +build emulator

package generator

import (
	"os/exec"
	"testing"
)

// TestGeneratedRepositories runs the tests of the generated repositories against the Firestore emulator.
// TestGolden checks that the generated files are up to date.
func TestGeneratedRepositories(t *testing.T) {
	for _, dir := range []string{"testfiles/auto", "testfiles/not_auto"} {
		t.Run(dir, func(t *testing.T) {
			cmd := exec.Command("go", "test", "./tests", "-v", "-count=1", "-tags", "internal")
			cmd.Dir = dir

			if b, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("go test failed: %+v(%s)", err, string(b))
			}
		})
	}
}
