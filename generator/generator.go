package generator

import (
	"path/filepath"
	"strings"

	"github.com/go-generalize/go-easyparser"
	"github.com/go-generalize/go-easyparser/types"
	"golang.org/x/xerrors"
)

// Generator generates firestore CRUD functions
type Generator struct {
	dir   string
	types map[string]types.Type
	// legacy holds the types keyed by JSON name, as the parser read them before KeyByFieldName. The
	// fields missing from them get their index labels after the others.
	legacy map[string]types.Type

	AppVersion string
}

func NewGenerator(dir string) (*Generator, error) {
	// go-easyparser fails with a relative dir that contains go.mod.
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, xerrors.Errorf("failed to get the absolute path of %s: %w", dir, err)
	}

	psr, err := easyparser.NewParser(dir, func(fo *easyparser.FilterOpt) bool {
		return fo.BasePackage
	})
	if err != nil {
		return nil, xerrors.Errorf("failed to initialize parser: %w", err)
	}

	psr.IgnoreOmittedJSONField = true
	// The generator reads the fields by their Go names; keyed by JSON name, fields that share one,
	// such as two tagged json:"-", would be lost.
	psr.KeyByFieldName = true
	psr.Replacer = replacer

	types, err := psr.Parse()

	if err != nil {
		return nil, xerrors.Errorf("failed to parse: %w", err)
	}

	psr.KeyByFieldName = false
	legacy, err := psr.Parse()
	if err != nil {
		return nil, xerrors.Errorf("failed to parse: %w", err)
	}

	return &Generator{
		dir:    dir,
		types:  types,
		legacy: legacy,

		AppVersion: "devel",
	}, nil
}

// GenerateOption is a parameter to generate repository
type GenerateOption struct {
	// OutputDir is the directory to write the files in. A relative path is relative to the working
	// directory, not to the directory given to NewGenerator.
	OutputDir                  string
	PackageName                string
	CollectionName             string
	MockGenPath                string
	MockOutputPath             string
	DisableMetaFieldsDetection bool
	Subcollection              bool
}

// NewDefaultGenerateOption returns a default GenerateOption
func NewDefaultGenerateOption() GenerateOption {
	return GenerateOption{
		OutputDir:                  ".",
		MockGenPath:                "mockgen",
		MockOutputPath:             "mock/mock_{{ .GeneratedFileName }}/mock_{{ .GeneratedFileName }}.go",
		DisableMetaFieldsDetection: false,
	}
}

func (g *Generator) Generate(structName string, opt GenerateOption) error {
	gen, err := g.prepare(structName, opt)
	if err != nil {
		return err
	}

	if err := gen.generate(); err != nil {
		return xerrors.Errorf("failed to generate files: %w", err)
	}

	return nil
}

// prepare finds structName and builds the renderer of its repository.
func (g *Generator) prepare(structName string, opt GenerateOption) (*renderer, error) {
	var typ *types.Object
	for k, v := range g.types {
		split := strings.Split(k, ".")
		t := split[len(split)-1]

		if t == structName {
			t, ok := v.(*types.Object)

			if !ok {
				return nil, xerrors.Errorf("Only struct is allowed")
			}
			typ = t
		}
	}

	if typ == nil {
		return nil, xerrors.Errorf("struct not found: %s", structName)
	}

	legacy, _ := g.legacy[typ.Name].(*types.Object)
	parsed := parseStruct(typ, legacy)

	gen, err := newModelBuilder(parsed, g.dir, structName, g.AppVersion, opt)

	if err != nil {
		return nil, xerrors.Errorf("failed to initialize generator: %w", err)
	}

	if err := gen.addFields(); err != nil {
		return nil, xerrors.Errorf("failed to parse type: %w", err)
	}

	return &renderer{param: gen.param, outputDir: opt.OutputDir}, nil
}
