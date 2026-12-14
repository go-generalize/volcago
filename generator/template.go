package generator

import (
	"embed"
	"strings"
)

var (
	//go:embed templates
	templatesFS embed.FS
)

type IndexesInfo struct {
	Comment   string
	ConstName string
	Label     string
	Method    string
	Use       bool
}

type FieldInfo struct {
	FsTag          string
	Field          string
	FieldType      string
	IsUnique       bool
	IsDocumentID   bool
	IndexerTag     string
	Indexes        []*IndexesInfo
	NullableFields []string
}

type UniqueInfo struct {
	Field string
	FsTag string
}

type templateParameter struct {
	AppVersion     string
	PackageName    string
	CollectionName string
	// UniqueCollectionName is empty for the default collection, which unique_gen.go names.
	UniqueCollectionName string
	ImportName           string
	GeneratedFileName    string
	FileName             string
	StructName           string
	StructNameRef        string
	ModelImportPath      string
	MockGenPath          string
	MockOutputPath       string

	RepositoryStructName    string
	RepositoryInterfaceName string

	KeyFieldName string
	KeyFieldType string
	KeyValueName string // always keyValueName, whatever the name of the key field

	FieldInfos  []*FieldInfo
	UniqueInfos []*UniqueInfo

	EnableIndexes       bool
	FieldInfoForIndexes *FieldInfo
	BoolCriteriaCnt     int
	SliceExist          bool
	UseLo               bool

	AutomaticGeneration bool
	IsSubCollection     bool

	MetaFieldsEnabled bool
}

// CursorDirection is whether SearchParam declares CursorBefore and CursorExclusive. A model with a
// top-level field of either name keeps its field in SearchParam, as generated before, without them.
func (p templateParameter) CursorDirection() bool {
	for _, fi := range p.FieldInfos {
		switch strings.SplitN(fi.Field, ".", 2)[0] {
		case "CursorBefore", "CursorExclusive":
			return false
		}
	}

	return true
}
