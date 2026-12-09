package generator

import (
	"path/filepath"
	"text/template"

	"github.com/go-generalize/volcago/pkg/gocodegen"
	"golang.org/x/xerrors"
)

// renderer writes the files of a repository from its template parameters.
type renderer struct {
	param     templateParameter
	outputDir string
}

type generateTarget struct {
	tmplName      string
	generatedName string
}

func (g *renderer) targets() []generateTarget {
	return []generateTarget{
		{"gen.go.tmpl", g.param.GeneratedFileName + goFileExtension},
		{"label.go.tmpl", g.param.FileName + "_label_gen.go"},
		{"constant.go.tmpl", "constant_gen.go"},
		{"errors.go.tmpl", "errors_gen.go"},
		{"misc.go.tmpl", "misc_gen.go"},
		{"query_builder.go.tmpl", "query_builder_gen.go"},
		{"query_chainer.go.tmpl", "query_chain_gen.go"},
		{"unique.go.tmpl", "unique_gen.go"},
	}
}

func (g *renderer) codeGenerator() *gocodegen.GoCodeGenerator {
	templates := template.Must(
		template.New("").
			Funcs(funcMap(&g.param)).
			ParseFS(templatesFS, "templates/*.tmpl"),
	)

	return gocodegen.NewGoCodeGenerator(templates)
}

func (g *renderer) generate() error {
	gcgen := g.codeGenerator()

	for _, t := range g.targets() {
		if err := gcgen.GenerateTo(t.tmplName, g.param, filepath.Join(g.outputDir, t.generatedName)); err != nil {
			return xerrors.Errorf("failed to generate %s: %w", t.generatedName, err)
		}
	}

	return nil
}

// renderedFile is a generated file kept in memory.
type renderedFile struct {
	// Path is where generate writes the file: under GenerateOption.OutputDir.
	Path    string
	Content []byte
}

// render returns the files that generate writes, without writing them.
func (g *renderer) render() ([]renderedFile, error) {
	gcgen := g.codeGenerator()

	targets := g.targets()
	files := make([]renderedFile, 0, len(targets))
	for _, t := range targets {
		b, err := gcgen.Generate(t.tmplName, g.param)
		if err != nil {
			return nil, xerrors.Errorf("failed to generate %s: %w", t.generatedName, err)
		}

		files = append(files, renderedFile{
			Path:    filepath.Join(g.outputDir, t.generatedName),
			Content: b,
		})
	}

	return files, nil
}
