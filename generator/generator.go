package generator

import (
	gotypes "go/types"
	"path/filepath"
	"strings"
	"sync"

	"github.com/go-generalize/go-easyparser"
	"github.com/go-generalize/go-easyparser/types"
	"golang.org/x/xerrors"
)

// Generator generates firestore CRUD functions
type Generator struct {
	dir   string
	types map[string]types.Type
	// psr parses the types keyed by Go field name for each struct to generate. types, keyed by JSON
	// name, lose the fields that share a JSON name; the plain ones among them are restored from those.
	psr *byFieldNameParser
	// goTypes are the named types that the parse keyed by JSON name met, by name. They are read only.
	goTypes map[string]*gotypes.Named

	AppVersion string
}

// byFieldNameParser is the parser keyed by Go field name, shared by the copies of a Generator, and
// the mutex that keeps one parse of it at a time.
type byFieldNameParser struct {
	mu  sync.Mutex
	psr *easyparser.Parser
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
	goTypes := make(map[string]*gotypes.Named)
	psr.Replacer = func(t gotypes.Type) types.Type {
		if n, ok := t.(*gotypes.Named); ok {
			goTypes[n.String()] = n
		}

		return replacer(t)
	}

	types, err := psr.Parse()
	psr.Replacer = replacer

	if err != nil {
		return nil, xerrors.Errorf("failed to parse: %w", err)
	}

	psr.KeyByFieldName = true

	return &Generator{
		dir:     dir,
		types:   types,
		psr:     &byFieldNameParser{psr: psr},
		goTypes: goTypes,

		AppVersion: "devel",
	}, nil
}

// parseByFieldName returns the struct name keyed by Go field name, or nil when it cannot be parsed,
// which restores nothing. The parse starts from the struct, so that every struct embedded in it is
// complete when its fields are promoted: a struct that is being parsed has no fields yet, and one
// that refers back to the struct it is embedded in would otherwise be parsed first at random.
func (g *Generator) parseByFieldName(name, structName string) *types.Object {
	g.psr.mu.Lock()
	defer g.psr.mu.Unlock()

	g.psr.psr.Filter = func(fo *easyparser.FilterOpt) bool {
		return fo.BasePackage && (fo.Dependency || fo.Name == structName)
	}

	parsed, err := g.psr.psr.Parse()
	if err != nil {
		return nil
	}

	obj, _ := parsed[name].(*types.Object)

	return obj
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
	// IncludeJSONCollidingFields keeps the fields whose JSON name another field of the struct also
	// has, such as two fields tagged json:"-", in the update parameters and the labels. Without
	// it, all of them but one are left out.
	IncludeJSONCollidingFields bool
	// UniqueCollectionName is the collection that holds the records of the unique constraints of the
	// repository. Empty means "Unique". It is set per repository, so models of one package may use
	// different collections. It must be a valid collection ID of Firestore and differ from the
	// collection of the model.
	UniqueCollectionName string
	// Aggregation adds CountByParam, SumByParam and AvgByParam, with their WithTx versions, to the
	// repository: they count, sum or average the documents that a search param finds. Without it the
	// interface of the repository stays as it was, so that the other implementations of it still
	// satisfy it.
	Aggregation bool
	// VectorSearch adds FindNearestByParam and FindNearestByParamWithTx to the repository: they search the
	// documents that a search param finds by the distance of a vector field to a vector. The model needs
	// a field of firestore.Vector32 or firestore.Vector64, and the generated code
	// cloud.google.com/go/firestore v1.23.0 or later. Without it the interface of the repository stays as
	// it was.
	VectorSearch bool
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

	var goStruct *gotypes.Struct
	var goPkg *gotypes.Package
	goNamed := g.goTypes[typ.Name]
	if goNamed != nil {
		goStruct, _ = goNamed.Underlying().(*gotypes.Struct)
		goPkg = goNamed.Obj().Pkg()
	}
	var byFieldName *types.Object
	if opt.IncludeJSONCollidingFields {
		byFieldName = g.parseByFieldName(typ.Name, structName)
	}
	parsed := parseStruct(typ, byFieldName, goStruct, goPkg)
	if goStruct != nil {
		parsed.goNamed = goNamed
	}

	gen, err := newModelBuilder(parsed, g.dir, structName, g.AppVersion, opt)

	if err != nil {
		return nil, xerrors.Errorf("failed to initialize generator: %w", err)
	}

	if err := gen.addFields(); err != nil {
		return nil, xerrors.Errorf("failed to parse type: %w", err)
	}

	return &renderer{param: gen.param, outputDir: opt.OutputDir}, nil
}
