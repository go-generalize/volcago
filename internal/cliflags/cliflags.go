// Package cliflags defines the flags of the volcago command.
// It is shared with the tests that read the go:generate directives of the fixtures.
package cliflags

import (
	"errors"
	"flag"

	"github.com/go-generalize/volcago/generator"
)

// Flags holds the values of the volcago flags.
type Flags struct {
	ShowVersion      *bool
	SubCollection    *bool
	DisableMeta      *bool
	JSONColliding    *bool
	Aggregation      *bool
	VectorSearch     *bool
	OutputDir        *string
	PackageName      *string
	CollectionName   *string
	UniqueCollection *string
	MockGenPath      *string
	MockOutputPath   *string
}

// nonEmptyString is a string flag that rejects an empty value, so that an empty name does not fall back
// to the default silently.
type nonEmptyString string

func (s *nonEmptyString) String() string {
	if s == nil {
		return ""
	}
	return string(*s)
}

func (s *nonEmptyString) Set(v string) error {
	if v == "" {
		return errors.New("must not be empty")
	}
	*s = nonEmptyString(v)
	return nil
}

// Register defines the volcago flags on fs.
func Register(fs *flag.FlagSet) *Flags {
	uniqueCollection := new(string)
	fs.Var((*nonEmptyString)(uniqueCollection), "unique-collection", "Specify the collection name that holds the records of unique constraints, default is Unique")

	return &Flags{
		UniqueCollection: uniqueCollection,
		ShowVersion:      fs.Bool("v", false, "print version"),
		SubCollection:    fs.Bool("sub-collection", false, "is SubCollection"),
		DisableMeta:      fs.Bool("disable-meta", false, "Disable meta fields detection"),
		JSONColliding:    fs.Bool("json-colliding-fields", false, "Generate the fields whose JSON name another field also has, such as fields tagged json:\"-\""),
		Aggregation:      fs.Bool("aggregation", false, "Generate CountByParam, SumByParam and AvgByParam"),
		VectorSearch:     fs.Bool("vector-search", false, "Generate FindNearestByParam, a search by the distance of a vector field"),
		OutputDir:        fs.String("o", "./", "Specify directory to generate code in"),
		PackageName:      fs.String("p", "", "Specify the package name, default is the same as the original package"),
		CollectionName:   fs.String("c", "", "Specify the collection name, default is the same as the struct name"),
		MockGenPath:      fs.String("mockgen", "mockgen", "Specify mockgen path"),
		MockOutputPath:   fs.String("mock-output", "mock/mock_{{ .GeneratedFileName }}/mock_{{ .GeneratedFileName }}.go", "Specify directory to generate mock code in"),
	}
}

// GenerateOption returns the generator options set by the flags.
func (f *Flags) GenerateOption() generator.GenerateOption {
	return generator.GenerateOption{
		OutputDir:                  *f.OutputDir,
		PackageName:                *f.PackageName,
		CollectionName:             *f.CollectionName,
		MockGenPath:                *f.MockGenPath,
		MockOutputPath:             *f.MockOutputPath,
		DisableMetaFieldsDetection: *f.DisableMeta,
		Subcollection:              *f.SubCollection,
		IncludeJSONCollidingFields: *f.JSONColliding,
		UniqueCollectionName:       *f.UniqueCollection,
		Aggregation:                *f.Aggregation,
		VectorSearch:               *f.VectorSearch,
	}
}
