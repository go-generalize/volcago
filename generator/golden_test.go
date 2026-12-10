package generator_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/build"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/go-generalize/volcago/generator"
	"github.com/go-generalize/volcago/internal/cliflags"
)

var (
	validateOnly = flag.Bool("validate-only", false, "only check the directives and where they write")
	outputsFile  = flag.String("outputs-file", "", "write the paths of the rendered files to this file")
	mocksFile    = flag.String("mocks-file", "", "write the paths of the mocks that the rendered files generate to this file")
	requireMocks = flag.Bool("require-mocks", false, "fail instead of skipping the mock comparison when bin/mockgen is missing")
)

// goldenAppVersion is the version that a local build of cmd/volcago (make build) writes in the header.
const goldenAppVersion = "(devel)"

// commandName is the command of the directives that TestGolden renders.
const commandName = "volcago"

// goldenRoots hold the go:generate directives that are the source of truth for the generated files.
var goldenRoots = []string{"testfiles", examplesRoot}

// goldenPlatforms are the platforms that must render the same files as the one that runs the test.
// scripts/gen_samples.sh regenerates only on the Linux and macOS ones; keep the two lists together.
var goldenPlatforms = []string{"linux/amd64", "linux/arm64", "linux/386", "darwin/amd64", "darwin/arm64", "windows/amd64"}

// examplesRoot holds the examples, which do not commit their mocks.
const examplesRoot = "../examples"

type directive struct {
	pos        string // file:line
	dir        string // absolute directory of the source file; go generate runs there
	args       []string
	binDir     string // the directory with the tools the directive may run
	mockOutput string // the -mock-output value, set by renderDirective
}

// TestGolden renders every `//go:generate volcago` directive of the fixtures and compares the result with the
// files in the repository. make gen_samples regenerates them.
func TestGolden(t *testing.T) {
	// The generator loads the fixtures with go/packages; a driver would load them from elsewhere.
	t.Setenv("GOPACKAGESDRIVER", "off")
	// The same module mode as make gen_samples: a go.work file could leave the fixture modules out,
	// and GOFLAGS could change what the go commands below do.
	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", "-mod=readonly")
	// The platforms below need no C toolchain, and cgo can select other files.
	t.Setenv("CGO_ENABLED", "0")

	// The roots are resolved before rendering changes the working directory.
	roots := make([]string, 0, len(goldenRoots))
	for _, root := range goldenRoots {
		if _, err := os.Stat(root); os.IsNotExist(err) {
			t.Skipf("%s is not available (outside the repository)", root)
		}

		abs, err := filepath.Abs(root)
		if err != nil {
			t.Fatalf("failed to resolve %s: %+v", root, err)
		}
		roots = append(roots, abs)
	}

	// The tools that the directives may run: make gen_samples puts them in ./bin.
	binDir, err := filepath.Abs(filepath.Join("..", "bin"))
	if err != nil {
		t.Fatalf("failed to resolve bin: %+v", err)
	}

	var directives []directive
	for _, root := range roots {
		ds, err := findDirectives(root, binDir, roots)
		if err != nil {
			t.Fatalf("failed to read directives in %s: %+v", root, err)
		}
		directives = append(directives, ds...)
	}

	rendered := make(map[string][]byte) // absolute path -> content
	writers := make(map[string]string)  // absolute path -> the first directive that rendered it

	for i := range directives {
		d := &directives[i]
		files, err := renderDirective(t, d)
		if err != nil {
			t.Fatalf("%s: %+v", d.pos, err)
		}

		for _, f := range files {
			path := f.Path
			if !filepath.IsAbs(path) {
				path = filepath.Join(d.dir, path)
			}
			path = filepath.Clean(path)

			if !insideAny(path, roots) {
				t.Fatalf("%s writes %s, outside %v", d.pos, path, goldenRoots)
			}
			if err := checkPathChars(path, roots); err != nil {
				t.Fatalf("%s: %+v", d.pos, err)
			}
			// The CLI follows symbolic links when it writes, also dangling ones.
			if link := symlinkBelow(path, roots); link != "" {
				t.Fatalf("%s writes %s through the symbolic link %s", d.pos, path, link)
			}
			// The mockgen directive in the generated code writes the mock relative to the output dir.
			if mock := filepath.Join(filepath.Dir(path), d.mockOutput); !insideAny(mock, roots) {
				t.Fatalf("%s writes a mock to %s, outside %v", d.pos, mock, goldenRoots)
			}

			if prev, ok := rendered[path]; ok {
				if !bytes.Equal(prev, f.Content) {
					t.Errorf("%s and %s render different contents for %s", writers[path], d.pos, path)
				}
				continue
			}
			rendered[path] = f.Content
			writers[path] = d.pos
		}
	}

	// The generator expands the fields of imported types, which can differ between platforms,
	// syscall.Stat_t for example. Every platform must render the same files.
	t.Run("platforms", func(t *testing.T) {
		for _, platform := range goldenPlatforms {
			goos, goarch, _ := strings.Cut(platform, "/")
			t.Setenv("GOOS", goos)
			t.Setenv("GOARCH", goarch)
			for i := range directives {
				d := &directives[i]
				files, err := renderDirective(t, d)
				if err != nil {
					t.Fatalf("%s for %s: %+v", d.pos, platform, err)
				}
				for _, f := range files {
					path := f.Path
					if !filepath.IsAbs(path) {
						path = filepath.Join(d.dir, path)
					}
					if want, ok := rendered[filepath.Clean(path)]; !ok || !bytes.Equal(f.Content, want) {
						t.Errorf("%s renders %s differently for %s", d.pos, path, platform)
					}
				}
			}
		}
	})
	if t.Failed() {
		return
	}

	paths := make([]string, 0, len(rendered))
	for path := range rendered {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	// The mockgen directives in the rendered files must write distinct files that volcago does not.
	mocks := make(map[string]mockRun) // absolute path -> the mockgen directive that writes it
	for _, path := range paths {
		runs, err := mockDirectives(path, rendered[path], binDir, roots)
		if err != nil {
			t.Fatalf("%s (from %s): %+v", path, writers[path], err)
		}
		for _, run := range runs {
			mock := run.dest
			if _, ok := rendered[mock]; ok {
				t.Errorf("%s writes a mock to %s, which volcago generates", path, mock)
			}
			if prev, ok := mocks[mock]; ok {
				t.Errorf("%s and %s both write a mock to %s", prev.from, path, mock)
			}
			mocks[mock] = run
		}
	}

	// On a file system that ignores case, paths that differ only in case are the same file.
	folded := make(map[string]string) // lower-case path -> path
	all := slices.Clone(paths)
	for mock := range mocks {
		all = append(all, mock)
	}
	sort.Strings(all)
	for _, path := range all {
		// Directories too: Foo/a and foo/b would share one directory.
		for p := path; insideAny(p, roots); p = filepath.Dir(p) {
			key := strings.ToLower(p)
			if prev, ok := folded[key]; ok && prev != p {
				t.Errorf("%s and %s differ only in case", prev, p)
			}
			folded[key] = p
		}
	}

	if *outputsFile != "" {
		writePaths(t, *outputsFile, paths)
	}
	if *mocksFile != "" {
		list := make([]string, 0, len(mocks))
		for mock := range mocks {
			list = append(list, mock)
		}
		writePaths(t, *mocksFile, list)
	}

	// make gen_samples validates before it removes the orphans, with the lists written above.
	if *validateOnly {
		return
	}

	for _, root := range roots {
		existing, err := findGeneratedFiles(root, generatedHeader)
		if err != nil {
			t.Fatalf("failed to list generated files in %s: %+v", root, err)
		}
		for _, path := range existing {
			if _, ok := rendered[path]; !ok {
				t.Errorf("%s is not generated by any go:generate volcago directive", path)
			}
		}
		existing, err = findGeneratedFiles(root, mockgenHeader)
		if err != nil {
			t.Fatalf("failed to list mocks in %s: %+v", root, err)
		}
		for _, path := range existing {
			if _, ok := mocks[path]; !ok {
				t.Errorf("%s is not generated by any mockgen directive in the generated files", path)
			}
		}
	}

	if t.Failed() {
		return
	}

	for _, path := range paths {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("%s (from %s): %+v", path, writers[path], err)
			continue
		}
		if !bytes.Equal(b, rendered[path]) {
			t.Errorf("%s is out of date (from %s); run make gen_samples", path, writers[path])
		}
	}

	if !t.Failed() {
		compareMocks(t, roots, roots[slices.Index(goldenRoots, examplesRoot)], mocks, binDir)
	}
}

// compareMocks regenerates each mock that exists, with mockgen from binDir, in a copy of its
// module, where the command line that mockgen records and the paths that it resolves are the same,
// and compares it with the file. The examples do not commit their mocks, so one that is missing
// there is not compared. Elsewhere a missing mock fails with -require-mocks; without it, it is not
// compared, for make gen_samples, which checks before it writes the mocks.
func compareMocks(t *testing.T, roots []string, examples string, mocks map[string]mockRun, binDir string) {
	t.Helper()

	var existing []string
	for path := range mocks {
		_, err := os.Lstat(path)
		switch {
		case err == nil:
			existing = append(existing, path)
		case !errors.Is(err, fs.ErrNotExist):
			t.Errorf("%s: %+v", path, err)
		case *requireMocks && !insideAny(path, []string{examples}):
			t.Errorf("%s is missing (from %s); run make gen_samples and commit it", path, mocks[path].from)
		}
	}
	if len(existing) == 0 {
		return
	}
	sort.Strings(existing)

	mockgen := filepath.Join(binDir, mockgenName)
	if runtime.GOOS == "windows" {
		mockgen += ".exe"
	}
	if _, err := os.Stat(mockgen); err != nil {
		if *requireMocks {
			t.Fatalf("%s is missing; run make bootstrap", mockgen)
		}
		t.Logf("not comparing the mocks: %s is missing; run make bootstrap", mockgen)

		return
	}

	// The fixture modules, at the same places relative to each other. They replace no module
	// locally, which make gen_samples checks, so nothing else is read.
	root := filepath.Dir(binDir)
	dst := t.TempDir()
	// The temporary directory can be inside a fixture module, and must not be copied into itself.
	dstReal, err := filepath.EvalSymlinks(dst)
	if err != nil {
		t.Fatalf("failed to resolve %s: %+v", dst, err)
	}
	for _, r := range roots {
		rel, err := filepath.Rel(root, r)
		if err != nil {
			t.Fatalf("%s: %+v", r, err)
		}
		// Walk the physical path, so that the paths below compare with dstReal.
		src, err := filepath.EvalSymlinks(r)
		if err != nil {
			t.Fatalf("failed to resolve %s: %+v", r, err)
		}
		if err := copyTree(src, filepath.Join(dst, rel), dst, dstReal); err != nil {
			t.Fatalf("failed to copy %s: %+v", r, err)
		}
	}
	for _, path := range existing {
		run := mocks[path]
		rel, err := filepath.Rel(root, run.dir)
		if err != nil {
			t.Fatalf("%s: %+v", run.dir, err)
		}
		relMock, err := filepath.Rel(root, path)
		if err != nil {
			t.Fatalf("%s: %+v", path, err)
		}
		// The copy holds the committed mock, which mockgen must write anew.
		if err := os.Remove(filepath.Join(dst, relMock)); err != nil {
			t.Fatalf("%s: %+v", path, err)
		}
		cmd := exec.Command(mockgen, run.args...)
		cmd.Dir = filepath.Join(dst, rel)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("mockgen for %s (from %s) failed: %+v\n%s", path, run.from, err, out)
			continue
		}
		want, err := os.ReadFile(filepath.Join(dst, relMock))
		if err != nil {
			t.Errorf("%s (from %s): %+v", path, run.from, err)
			continue
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("%s: %+v", path, err)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s is out of date (from %s); run make gen_samples", path, run.from)
		}
	}
}

// copyTree copies the directories and regular files below src to dst, except the paths in skip.
func copyTree(src, dst string, skip ...string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if slices.Contains(skip, path) {
			if d.IsDir() {
				return filepath.SkipDir
			}

			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(target, 0o755)
		case d.Type().IsRegular():
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}

			return os.WriteFile(target, b, 0o644)
		default:
			return fmt.Errorf("%s is not a regular file or a directory", path)
		}
	})
}

// checkPathChars rejects a path that make gen_samples cannot pass on, one path per line.
// Below the root that holds it, the path must be ASCII: a file system that ignores case or
// normalizes names would match spellings that make gen_samples cannot tell apart.
func checkPathChars(path string, roots []string) error {
	// On Windows, a backslash is the separator; make gen_samples does not run there.
	if i := strings.IndexFunc(filepath.ToSlash(path), func(r rune) bool { return r < 0x20 || r == 0x7f || r == '\\' }); i >= 0 {
		return fmt.Errorf("%q contains a control character or a backslash", path)
	}
	for _, root := range roots {
		rel, err := filepath.Rel(root, path)
		if err != nil || rel == parentDir || strings.HasPrefix(rel, parentDir+string(filepath.Separator)) {
			continue
		}
		if i := strings.IndexFunc(rel, func(r rune) bool { return r > 0x7e }); i >= 0 {
			return fmt.Errorf("%q contains a character that is not ASCII", path)
		}
	}

	return nil
}

// writePaths writes the paths, sorted, one per line, to file.
func writePaths(t *testing.T, file string, paths []string) {
	t.Helper()

	paths = slices.Clone(paths)
	sort.Strings(paths)
	paths = slices.Compact(paths)

	var b strings.Builder
	for _, p := range paths {
		b.WriteString(p + "\n")
	}
	if err := os.WriteFile(file, []byte(b.String()), 0o644); err != nil {
		t.Fatalf("failed to write %s: %+v", file, err)
	}
}

// findDirectives returns the `//go:generate` directives in the Go files that `go generate ./...`,
// run in root, reads.
func findDirectives(root, binDir string, roots []string) ([]directive, error) {
	files, err := generateFiles(root)
	if err != nil {
		return nil, err
	}

	// make gen_samples removes what the directives do not write, so they must write the same
	// files on every platform: every directive must be one that go generate runs, and the files
	// that a build can read, of which the generator takes the models, their file names and the
	// types that they use, must be the same everywhere. Test files do not declare models.
	selected := make(map[string]bool, len(files))
	for _, path := range files {
		selected[path] = true
	}
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// go generate ./... skips vendored packages but not a package named vendor, and a build
		// in vendor mode reads them. make gen_samples does not support them.
		if d.IsDir() && strings.EqualFold(d.Name(), "vendor") {
			return fmt.Errorf("%s: vendor directories are not supported in the fixtures", path)
		}
		if !strings.HasSuffix(path, ".go") || d.IsDir() {
			return nil
		}
		// go generate and the build follow a symbolic link to a Go file, so it would escape the
		// checks here, on any platform.
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file", path)
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		hasDirective := hasGenerateDirective(src)
		if hasDirective && !selected[path] {
			return fmt.Errorf("%s: go generate ./... does not read this file here (build constraints, or a name or directory that it skips); move the directive", path)
		}
		if hasDirective || !strings.HasSuffix(path, "_test.go") {
			return checkPortable(path, src)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	var directives []directive
	for _, path := range files {
		// go generate follows a symbolic link to a Go file, so its directives would escape the
		// checks here.
		fi, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if !fi.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not a regular file", path)
		}

		ds, err := readDirectives(path, binDir, roots)
		if err != nil {
			return nil, err
		}
		directives = append(directives, ds...)
	}

	return directives, nil
}

// checkPortable fails if some platform or build tags would leave the Go file path, with the
// contents src, out.
func checkPortable(path string, src []byte) error {
	f, err := parser.ParseFile(token.NewFileSet(), path, src, parser.ImportsOnly|parser.ParseComments)
	if err != nil {
		return err
	}
	portable := true
	for _, g := range f.Comments {
		if g.Pos() > f.Package {
			break
		}
		for _, c := range g.List {
			if constraint.IsGoBuild(c.Text) || constraint.IsPlusBuild(c.Text) {
				portable = false
			}
		}
	}
	for _, imp := range f.Imports {
		if path, err := strconv.Unquote(imp.Path.Value); err != nil || path == "C" {
			portable = false
		}
	}
	// A GOOS or GOARCH suffix in the name does not match a platform that does not exist.
	ctx := build.Default
	ctx.GOOS, ctx.GOARCH = "nosuchos", "nosucharch"
	if match, err := ctx.MatchFile(filepath.Dir(path), filepath.Base(path)); err != nil || !match {
		portable = false
	}
	if !portable {
		return fmt.Errorf("%s: fixture files, other than tests without go:generate, must have no build constraints, platform suffix or cgo, as every platform must generate the same files", path)
	}

	return nil
}

// isGenerateLine reports whether go generate takes line as a directive.
func isGenerateLine(line []byte) bool {
	return bytes.HasPrefix(line, []byte("//go:generate ")) || bytes.HasPrefix(line, []byte("//go:generate\t"))
}

// hasGenerateDirective reports whether src has a line that go generate takes as a directive.
func hasGenerateDirective(src []byte) bool {
	for line := range bytes.Lines(src) {
		if isGenerateLine(line) {
			return true
		}
	}

	return false
}

// checkDirectiveLines fails on a directive that go generate does not run: one without a newline
// at the end of the file, or one longer than the 4096 bytes that go generate reads at once.
func checkDirectiveLines(src []byte) error {
	n := 0
	for line := range bytes.Lines(src) {
		n++
		if !isGenerateLine(line) {
			continue
		}
		if !bytes.HasSuffix(line, []byte("\n")) {
			return fmt.Errorf("line %d: go generate needs a newline after the directive", n)
		}
		if len(line) > 4096 {
			return fmt.Errorf("line %d: the directive is longer than go generate reads", n)
		}
	}

	return nil
}

// generateFiles returns the Go files that `go generate ./...`, run in root, reads: the files of the
// packages that go list selects, with the generate build tag that go generate sets.
func generateFiles(root string) ([]string, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.Command("go", "list", "-e", "-tags=generate", "-json=Dir,GoFiles,CgoFiles,TestGoFiles,XTestGoFiles", "./...")
	cmd.Dir = root
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("go list in %s: %w: %s", root, err, stderr.String())
	}

	var files []string
	for dec := json.NewDecoder(&stdout); ; {
		var pkg struct {
			Dir                                          string
			GoFiles, CgoFiles, TestGoFiles, XTestGoFiles []string
		}
		if err := dec.Decode(&pkg); err == io.EOF {
			break
		} else if err != nil {
			return nil, fmt.Errorf("go list in %s: %w", root, err)
		}
		for _, names := range [][]string{pkg.GoFiles, pkg.CgoFiles, pkg.TestGoFiles, pkg.XTestGoFiles} {
			for _, name := range names {
				files = append(files, filepath.Join(pkg.Dir, name))
			}
		}
	}

	return files, nil
}

func readDirectives(path, binDir string, roots []string) ([]directive, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	dir, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return nil, err
	}

	var (
		directives []directive
		pkg        = packageName(path, src)
		generated  bool // whether the file starts with the volcago header
	)
	generated = hasGeneratedHeader(src, generatedHeader)
	if err := checkDirectiveLines(src); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	sc := bufio.NewScanner(bytes.NewReader(src))
	sc.Buffer(nil, len(src)+1) // a line may be as long as the file
	for line := 1; sc.Scan(); line++ {
		// go generate takes a directive followed by a space or a tab.
		text, ok := strings.CutPrefix(sc.Text(), "//go:generate")
		if !ok || text == "" || (text[0] != ' ' && text[0] != '\t') {
			continue
		}

		fields, err := splitDirective(text, generateEnv(path, line, pkg))
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}

		// make gen_samples runs every directive, so only the expected commands may appear:
		// mockgen in the files that volcago generated and volcago in every other file, both from ./bin.
		want := commandName
		if generated {
			want = mockgenName
		}
		if len(fields) == 0 || !isToolCommand(fields[0], want, dir, binDir) || !plainCommand(text, fields[0]) {
			return nil, fmt.Errorf("%s:%d: only %s from %s, written without quotes or variables, is allowed here: %q", path, line, want, binDir, text)
		}
		if want != commandName {
			if _, err := checkMockgenDestination(fields[1:], path, roots); err != nil {
				return nil, fmt.Errorf("%s:%d: %w", path, line, err)
			}
			continue
		}

		directives = append(directives, directive{
			pos:    fmt.Sprintf("%s:%d", path, line),
			dir:    dir,
			args:   fields[1:],
			binDir: binDir,
		})
	}

	return directives, sc.Err()
}

// renderDirective renders a directive the way cmd/volcago does when go generate runs it in d.dir.
func renderDirective(t *testing.T, d *directive) ([]generator.RenderedFile, error) {
	t.Helper()

	fs := flag.NewFlagSet(commandName, flag.ContinueOnError)
	flags := cliflags.Register(fs)
	if err := fs.Parse(d.args); err != nil {
		return nil, err
	}
	// make gen_samples runs the directives in a copy of the tree, so they must not write outside it.
	if filepath.IsAbs(*flags.OutputDir) || filepath.IsAbs(*flags.MockOutputPath) {
		return nil, fmt.Errorf("output paths must be relative: %q", d.args)
	}
	d.mockOutput = *flags.MockOutputPath
	// The generated code runs -mockgen from the output dir.
	outputDir := filepath.Join(d.dir, *flags.OutputDir)
	if !isToolCommand(*flags.MockGenPath, mockgenName, outputDir, d.binDir) {
		return nil, fmt.Errorf("-mockgen must be mockgen from ./bin: %q", d.args)
	}
	if *flags.ShowVersion {
		return nil, fmt.Errorf("-v prints the version and generates nothing: %q", d.args)
	}
	if fs.NArg() < 1 {
		return nil, fmt.Errorf("no struct name in %q", d.args)
	}

	// Generate resolves a relative output dir from the working directory, as go generate runs it.
	t.Chdir(d.dir)

	gen, err := generator.NewGenerator(".")
	if err != nil {
		return nil, err
	}
	gen.AppVersion = goldenAppVersion

	return gen.Render(fs.Arg(0), flags.GenerateOption())
}

// parentDir is the path element that names the parent directory.
const parentDir = ".."

const generatedHeader = "// Code generated by volcago. DO NOT EDIT."

// mockgenName is the command that the generated files run to generate their mocks.
const mockgenName = "mockgen"

// mockgenHeader is the first line of a mock that mockgen generates.
const mockgenHeader = "// Code generated by MockGen. DO NOT EDIT."

// hasGeneratedHeader reports whether b starts with the volcago header as a whole line: followed by
// LF, CRLF, or the end of b, also after a CR. b may hold only the first len(generatedHeader)+2
// bytes of a file.
func hasGeneratedHeader(b []byte, header string) bool {
	rest, ok := bytes.CutPrefix(b, []byte(header))
	if !ok {
		return false
	}

	return len(rest) == 0 || rest[0] == '\n' || string(rest) == "\r" || bytes.HasPrefix(rest, []byte("\r\n"))
}

// findGeneratedFiles returns the files under root that start with the volcago header, of any name.
func findGeneratedFiles(root, header string) ([]string, error) {
	var files []string

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// make gen_samples owns a file by its header, whatever its name.
		if !d.Type().IsRegular() {
			return nil
		}

		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()

		// The header and its line ending decide; the rest of the file, however long, does not.
		buf := make([]byte, len(header)+2)
		n, err := io.ReadFull(f, buf)
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return err
		}
		if hasGeneratedHeader(buf[:n], header) {
			abs, err := filepath.Abs(path)
			if err != nil {
				return err
			}
			files = append(files, abs)
		}

		return nil
	})

	return files, err
}

// packageName returns the package name of the Go source src, which go generate passes as
// $GOPACKAGE, or "" if src has no valid package clause.
func packageName(path string, src []byte) string {
	f, err := parser.ParseFile(token.NewFileSet(), path, src, parser.PackageClauseOnly)
	if err != nil {
		return ""
	}

	return f.Name.Name
}

// generateEnv returns the variables that go generate expands in a directive. Only those whose
// value the test knows and that are the same on every platform are allowed: go generate sets
// others, GOROOT and PWD for example, to values that can differ from those of the test, and
// GOOS and GOARCH would make the outputs depend on the platform.
func generateEnv(path string, line int, pkg string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		switch name {
		case "GOFILE":
			return filepath.Base(path), true
		case "GOLINE":
			return strconv.Itoa(line), true
		case "GOPACKAGE":
			return pkg, true
		case "DOLLAR":
			return "$", true
		default:
			return "", false
		}
	}
}

// splitDirective splits the arguments of a go:generate directive the way go generate does:
// fields are separated by spaces and tabs, a field may be a double-quoted Go string,
// and $NAME is expanded with env in each field. A name that env does not know is an error.
func splitDirective(text string, env func(string) (string, bool)) ([]string, error) {
	var (
		fields  []string
		unknown string
	)
	expand := func(field string) string {
		return os.Expand(field, func(name string) string {
			v, ok := env(name)
			if !ok && unknown == "" {
				unknown = name
			}
			return v
		})
	}

	for {
		text = strings.TrimLeft(text, " \t")
		if text == "" {
			if unknown != "" {
				return nil, fmt.Errorf("$%s is not supported in fixture directives", unknown)
			}
			return fields, nil
		}

		if text[0] == '"' {
			end := 1
			for ; end < len(text); end++ {
				if text[end] == '\\' {
					end++
					continue
				}
				if text[end] == '"' {
					break
				}
			}
			if end >= len(text) {
				return nil, fmt.Errorf("unterminated quoted string in %q", text)
			}

			field, err := strconv.Unquote(text[:end+1])
			if err != nil {
				return nil, fmt.Errorf("bad quoted string in %q: %w", text, err)
			}
			fields = append(fields, expand(field))
			text = text[end+1:]
			if text != "" && text[0] != ' ' && text[0] != '\t' {
				return nil, fmt.Errorf("expect space after quoted argument in %q", text)
			}
			continue
		}

		end := strings.IndexAny(text, " \t")
		if end < 0 {
			end = len(text)
		}
		fields = append(fields, expand(text[:end]))
		text = text[end:]
	}
}

func TestSplitDirective(t *testing.T) {
	env := generateEnv("dir/task.go", 7, "model")

	const plain = "volcago -c histories History"

	// want is split on spaces; fields with spaces or quotes are written with \x00 between them.
	tests := []struct {
		in   string
		want string
	}{
		{in: plain, want: plain},
		{in: `volcago -c "histories" History`, want: plain},
		{in: "volcago\t-c  \"a b\"\tHistory", want: "volcago\x00-c\x00a b\x00History"},
		{in: `mockgen -source $GOFILE -destination "mock/$GOPACKAGE.go"`, want: "mockgen -source task.go -destination mock/model.go"},
		{in: `echo $DOLLAR$GOLINE "\"q\""`, want: "echo $7 \"q\""},
	}

	for _, tt := range tests {
		want := strings.Fields(tt.want)
		if strings.Contains(tt.want, "\x00") {
			want = strings.Split(tt.want, "\x00")
		}

		got, err := splitDirective(tt.in, env)
		if err != nil {
			t.Fatalf("splitDirective(%q) failed: %+v", tt.in, err)
		}
		if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
			t.Errorf("splitDirective(%q) = %q, want %q", tt.in, got, want)
		}
	}

	for _, in := range []string{`volcago -c "histories`, `volcago -c "histories"History`, `volcago -o $GOROOT/x Task`, `volcago -o repository/$GOOS Task`, `volcago -o x/$GOARCH Task`} {
		if _, err := splitDirective(in, env); err == nil {
			t.Errorf("splitDirective(%q) succeeded, want an error", in)
		}
	}
}

// insideAny reports whether path is in one of the directories in roots, after resolving the
// symbolic links in the part of path that exists.
func insideAny(path string, roots []string) bool {
	resolved, err := resolveExisting(path)
	if err != nil {
		return false
	}

	for _, root := range roots {
		root, err := filepath.EvalSymlinks(root)
		if err != nil {
			continue
		}

		rel, err := filepath.Rel(root, resolved)
		if err == nil && rel != parentDir && !strings.HasPrefix(rel, parentDir+string(filepath.Separator)) {
			return true
		}
	}

	return false
}

// symlinkBelow returns the first symbolic link, dangling or not, among the components of path
// below the root that holds it, or "" if there is none.
func symlinkBelow(path string, roots []string) string {
	path = filepath.Clean(path)
	for _, root := range roots {
		rel, err := filepath.Rel(root, path)
		if err != nil || rel == parentDir || strings.HasPrefix(rel, parentDir+string(filepath.Separator)) {
			continue
		}

		p := root
		for _, elem := range strings.Split(rel, string(filepath.Separator)) {
			p = filepath.Join(p, elem)
			if fi, err := os.Lstat(p); err == nil && fi.Mode()&os.ModeSymlink != 0 {
				return p
			}
		}

		return ""
	}

	return ""
}

// resolveExisting resolves the symbolic links in the longest existing prefix of path and
// appends the rest.
func resolveExisting(path string) (string, error) {
	path = filepath.Clean(path)

	var rest []string
	for {
		resolved, err := filepath.EvalSymlinks(path)
		if err == nil {
			return filepath.Join(append([]string{resolved}, rest...)...), nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}

		parent := filepath.Dir(path)
		if parent == path {
			return "", err
		}
		rest = append([]string{filepath.Base(path)}, rest...)
		path = parent
	}
}

// isToolCommand reports whether command, run by go generate in dir, is the tool name: either
// the bare name, which make gen_samples resolves to binDir through PATH, or a path to it in binDir.
func isToolCommand(command, name, dir, binDir string) bool {
	if !strings.ContainsRune(command, '/') {
		return command == name
	}
	// The system resolves the components in turn, so a symbolic link before ".." would lead to
	// another directory than the cleaned path names.
	p := dir
	if filepath.IsAbs(command) {
		p = ""
	}
	for _, c := range strings.Split(command, "/") {
		p += "/" + c
		if c == "" || c == "." || c == parentDir {
			continue
		}
		if fi, err := os.Lstat(p); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	if !filepath.IsAbs(command) {
		command = filepath.Join(dir, command)
	}

	return filepath.Clean(command) == filepath.Join(binDir, name)
}

// plainCommand reports whether the directive text, after //go:generate, starts with command as
// written: make gen_samples tells the mockgen directives from the others by the text.
func plainCommand(text, command string) bool {
	raw := strings.TrimLeft(text, " \t")
	if i := strings.IndexAny(raw, " \t"); i >= 0 {
		raw = raw[:i]
	}

	return raw == command
}

// checkMockgenDestination checks that a mockgen directive in file reads that file and writes
// inside roots.
func checkMockgenDestination(args []string, file string, roots []string) (string, error) {
	dir := filepath.Dir(file)
	// Parse the arguments the way mockgen does, with package flag. Only the flags that the
	// generated code passes are accepted, each once, so the destination checked here is the one
	// that mockgen uses.
	fs := flag.NewFlagSet(mockgenName, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var source, dest onceString
	fs.Var(&source, "source", "")
	fs.Var(&dest, "destination", "")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || !source.set || !dest.set {
		return "", fmt.Errorf("mockgen directive must be -source FILE -destination FILE: %q", args)
	}
	// The source is the generated file itself, which the run checks; any other file would be read
	// from wherever it is.
	if filepath.Join(dir, source.value) != filepath.Clean(file) {
		return "", fmt.Errorf("mockgen reads %s, not the file of the directive", source.value)
	}

	// mockgen opens the destination as written. Without "..", cleaning the path keeps every
	// component, so the symbolic links that insideAny resolves are the ones that mockgen follows.
	if filepath.IsAbs(dest.value) || slices.Contains(strings.Split(filepath.ToSlash(dest.value), "/"), parentDir) ||
		!insideAny(filepath.Join(dir, dest.value), roots) {
		return "", fmt.Errorf("mockgen writes %s, outside the fixtures", dest.value)
	}
	if err := checkPathChars(filepath.Join(dir, dest.value), roots); err != nil {
		return "", err
	}
	// A symbolic link, even one whose target does not exist, could lead mockgen elsewhere.
	if link := symlinkBelow(filepath.Join(dir, dest.value), roots); link != "" {
		return "", fmt.Errorf("mockgen writes %s through the symbolic link %s", dest.value, link)
	}

	return filepath.Join(dir, dest.value), nil
}

// onceString is a flag value that may be set only once.
type onceString struct {
	value string
	set   bool
}

func (s *onceString) String() string { return s.value }

func (s *onceString) Set(v string) error {
	if s.set {
		return fmt.Errorf("set more than once")
	}
	s.value, s.set = v, true

	return nil
}

// mockRun is a mockgen directive in a generated file.
type mockRun struct {
	from string   // the generated file
	dir  string   // the directory that go generate runs it in
	args []string // the arguments after mockgen
	dest string   // the absolute path of the mock
}

// mockDirectives returns the mockgen directives in content, the generated file path.
func mockDirectives(path string, content []byte, binDir string, roots []string) ([]mockRun, error) {
	var (
		runs []mockRun
		pkg  = packageName(path, content)
	)
	dir := filepath.Dir(path)
	if err := checkDirectiveLines(content); err != nil {
		return nil, err
	}
	sc := bufio.NewScanner(bytes.NewReader(content))
	sc.Buffer(nil, len(content)+1) // a line may be as long as the file
	for line := 1; sc.Scan(); line++ {
		text, ok := strings.CutPrefix(sc.Text(), "//go:generate")
		if !ok || text == "" || (text[0] != ' ' && text[0] != '\t') {
			continue
		}

		fields, err := splitDirective(text, generateEnv(path, line, pkg))
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		if len(fields) == 0 || !isToolCommand(fields[0], mockgenName, dir, binDir) || !plainCommand(text, fields[0]) {
			return nil, fmt.Errorf("line %d: only mockgen from %s, written without quotes or variables, is allowed here: %q", line, binDir, text)
		}

		dest, err := checkMockgenDestination(fields[1:], path, roots)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		runs = append(runs, mockRun{from: path, dir: dir, args: fields[1:], dest: dest})
	}

	return runs, sc.Err()
}

func TestHasGeneratedHeader(t *testing.T) {
	for in, want := range map[string]bool{
		generatedHeader:                  true,
		generatedHeader + "\n":           true,
		generatedHeader + "\r\n":         true,
		generatedHeader + "\r":           true,
		generatedHeader + "\rx":          false,
		generatedHeader + "x":            false,
		generatedHeader[:10]:             false,
		"\xef\xbb\xbf" + generatedHeader: false,
		"// Code generated by other.":    false,
	} {
		if got := hasGeneratedHeader([]byte(in), generatedHeader); got != want {
			t.Errorf("hasGeneratedHeader(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestFindGeneratedFilesLongLine(t *testing.T) {
	dir := t.TempDir()
	long := strings.Repeat("x", 1<<20)
	if err := os.WriteFile(filepath.Join(dir, "data.json"), []byte(long), 0o644); err != nil {
		t.Fatal(err)
	}
	gen := filepath.Join(dir, "renamed.txt")
	if err := os.WriteFile(gen, []byte(generatedHeader+"\n"+long), 0o644); err != nil {
		t.Fatal(err)
	}

	files, err := findGeneratedFiles(dir, generatedHeader)
	if err != nil {
		t.Fatalf("findGeneratedFiles: %+v", err)
	}
	if !slices.Equal(files, []string{gen}) {
		t.Errorf("findGeneratedFiles = %q, want %q", files, []string{gen})
	}
}

func TestCheckPathChars(t *testing.T) {
	bad := []string{"a\nb/x_gen.go", "a\tb.go", "a\rb.go", "a\x7fb.go"}
	if filepath.Separator == '/' {
		bad = append(bad, `a\b.go`)
	}
	bad = append(bad, filepath.Join("examples", "日本語", "x_gen.go"), filepath.Join("examples", "re\u0301sume\u0301.go"))
	roots := []string{"examples"}
	for _, path := range bad {
		if checkPathChars(path, roots) == nil {
			t.Errorf("checkPathChars(%q) = nil, want an error", path)
		}
	}
	// Above the roots, the path may be anything that make gen_samples can pass on.
	root := filepath.Join("日本語", "examples")
	if err := checkPathChars(filepath.Join(root, "x_gen.go"), []string{root}); err != nil {
		t.Errorf("checkPathChars: %+v", err)
	}
}

func TestCheckDirectiveLines(t *testing.T) {
	long := "//go:generate volcago -c " + strings.Repeat("x", 4096) + " Task\n"
	for _, src := range []string{"package x\n\n//go:generate volcago Task", "package x\n\n" + long} {
		if checkDirectiveLines([]byte(src)) == nil {
			t.Errorf("checkDirectiveLines(%.40q...) = nil, want an error", src)
		}
	}
	if err := checkDirectiveLines([]byte("package x\n\n//go:generate volcago Task\n// no newline")); err != nil {
		t.Errorf("checkDirectiveLines: %+v", err)
	}
}

func TestPlainCommand(t *testing.T) {
	for _, c := range []struct {
		text, command string
		want          bool
	}{
		{" mockgen -source a.go", mockgenName, true},
		{"\tmockgen\t-source a.go", mockgenName, true},
		{" ../bin/mockgen -source a.go", "../bin/mockgen", true},
		{` "mockgen" -source a.go`, mockgenName, false},
		{" mock$DOLLAR -source a.go", "mock$", false},
	} {
		if got := plainCommand(c.text, c.command); got != c.want {
			t.Errorf("plainCommand(%q, %q) = %v, want %v", c.text, c.command, got, c.want)
		}
	}
}
