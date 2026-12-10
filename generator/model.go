package generator

import (
	"log"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/fatih/structtag"
	"github.com/go-generalize/volcago/pkg/fsutil"
	"github.com/go-utils/gopackages"
	"github.com/iancoleman/strcase"
	"golang.org/x/mod/modfile"
	"golang.org/x/xerrors"
)

// indexesField is the name of the field that holds the indexes of the struct.
const indexesField = "Indexes"

// modelBuilder builds the template parameters of the repository of a parsed struct.
type modelBuilder struct {
	param templateParameter

	parsed     *parsedStruct
	baseDir    string
	structName string
	opt        GenerateOption
	dupMap     map[string]int
}

// newModelBuilder starts the template parameters of the struct in the package in modelDir.
func newModelBuilder(parsed *parsedStruct, modelDir, structName, appVersion string, opt GenerateOption) (*modelBuilder, error) {
	g := &modelBuilder{
		parsed:     parsed,
		baseDir:    modelDir,
		structName: structName,
		opt:        opt,
		dupMap:     make(map[string]int),
	}

	sameDir, err := isSameDir(g.baseDir, g.opt.OutputDir)

	if err != nil {
		return nil, xerrors.Errorf("failed to call IsSamePath: %w", err)
	}

	var hasMetaFields bool
	if !opt.DisableMetaFieldsDetection {
		hasMetaFields, err = g.hasMetaFields()

		if err != nil {
			return nil, xerrors.Errorf("meta fields are invalid: %w", err)
		}
	}

	g.param.FileName = g.parsed.fileName
	g.param.GeneratedFileName = g.param.FileName + "_gen"
	g.param.MetaFieldsEnabled = hasMetaFields
	g.param.IsSubCollection = g.opt.Subcollection

	g.param.AppVersion = appVersion
	g.param.RepositoryInterfaceName = structName + "Repository"
	g.param.RepositoryStructName = strcase.ToLowerCamel(g.param.RepositoryInterfaceName)

	g.param.StructName = g.structName
	g.param.StructNameRef = g.structName
	g.param.PackageName = func() string {
		pn := g.opt.PackageName
		if pn == "" {
			return g.parsed.pkgName
		}
		return pn
	}()
	g.param.CollectionName = func() string {
		cn := g.opt.CollectionName
		if cn == "" {
			return g.structName
		}
		return cn
	}()

	g.param.MockGenPath = g.opt.MockGenPath
	g.param.MockOutputPath = func() string {
		mop := g.opt.MockOutputPath

		mop = strings.ReplaceAll(mop, "{{ .GeneratedFileName }}", g.param.GeneratedFileName)
		if !strings.HasSuffix(mop, goFileExtension) {
			mop += goFileExtension
		}
		return mop
	}()

	if !sameDir {
		mod, err := gopackages.NewModule(g.baseDir)

		if err != nil {
			return nil, xerrors.Errorf("failed to initialize gopackages.Module: %w", err)
		}

		importPath, err := mod.GetImportPath(g.baseDir)

		if err != nil {
			return nil, xerrors.Errorf("failed to get import path for current directory: %w", err)
		}

		// Convert backslash into slash for Windows
		importPath = filepath.ToSlash(importPath)

		// A package cannot import itself: the output dir can be the package of the model in another
		// copy of its module.
		if packagePath(g.opt.OutputDir) != importPath {
			g.param.StructNameRef = "model." + g.structName
			g.param.ModelImportPath = importPath
		}
	}

	return g, nil
}

// isSameDir returns whether the files written in outputDir are in modelDir. When both exist, they are
// compared as files, so that another spelling of a directory, such as through a symbolic link, is the
// same directory. outputDir is taken as the files are written to it: cleaned, and relative to the
// working directory as the system resolves it.
func isSameDir(modelDir, outputDir string) (bool, error) {
	same, err := fsutil.IsSamePath(modelDir, outputDir)
	if err != nil {
		return false, err
	}

	mi, err := os.Stat(modelDir)
	if err != nil {
		return same, nil
	}
	oi, err := os.Stat(filepath.Clean(outputDir))
	if err != nil {
		return same, nil
	}

	return os.SameFile(mi, oi), nil
}

// packagePath returns the import path of the package in dir as the go command sees it where the files
// are written: from the go.mod above the directory, after following symbolic links. It returns ""
// when it is not found.
func packagePath(dir string) string {
	abs, err := physicalPath(dir)
	if err != nil {
		return ""
	}

	for d := abs; ; d = filepath.Dir(d) {
		goMod := filepath.Join(d, "go.mod")
		if _, err := os.Stat(goMod); err == nil {
			mod := modulePath(goMod)
			if mod == "" {
				return ""
			}
			rel, err := filepath.Rel(d, abs)
			if err != nil {
				return ""
			}
			return path.Join(mod, filepath.ToSlash(rel))
		}
		if filepath.Dir(d) == d {
			return ""
		}
	}
}

// physicalPath returns the absolute path of p with its symbolic links followed. A relative p is
// relative to the working directory as the system resolves it, and the part of p that does not exist
// yet is kept as it is. A path from the root of a volume, or with a volume name, is made absolute by
// filepath.Abs.
func physicalPath(p string) (string, error) {
	switch {
	case filepath.IsAbs(p):
	case filepath.VolumeName(p) != "" || strings.HasPrefix(p, string(filepath.Separator)) || strings.HasPrefix(p, "/"):
		abs, err := filepath.Abs(p)
		if err != nil {
			return "", err
		}
		p = abs
	default:
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		wd, err = filepath.EvalSymlinks(wd)
		if err != nil {
			return "", err
		}
		p = filepath.Join(wd, p)
	}
	p = filepath.Clean(p)

	rest := ""
	for {
		resolved, err := filepath.EvalSymlinks(p)
		if err == nil {
			return filepath.Join(resolved, rest), nil
		}
		parent := filepath.Dir(p)
		if parent == p {
			return "", err
		}
		rest = filepath.Join(filepath.Base(p), rest)
		p = parent
	}
}

// modulePath returns the path of the module directive of the go.mod file at name, or "" when it has
// none or is not a regular file that can be read and parsed.
func modulePath(name string) string {
	fi, err := os.Stat(name)
	if err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	b, err := os.ReadFile(name)
	if err != nil {
		return ""
	}
	f, err := modfile.ParseLax(name, b, nil)
	if err != nil || f.Module == nil {
		return ""
	}

	return f.Module.Mod.Path
}

func isIgnoredField(tags *structtag.Tags) bool {
	fsTag, err := tags.Get("firestore")
	if err != nil {
		return false
	}

	if _, err = tags.Get("firestore_key"); err == nil {
		return false
	}

	return strings.Split(fsTag.Value(), ",")[0] == "-"
}

func (g *modelBuilder) hasMetaFields() (bool, error) {
	const (
		stringType = "string"
		timeType   = "time.Time"
		intType    = "int"
	)

	expectedFields := map[string]struct {
		Type string
	}{
		"CreatedAt": {
			Type: timeType,
		},
		"CreatedBy": {
			Type: stringType,
		},
		"UpdatedAt": {
			Type: timeType,
		},
		"UpdatedBy": {
			Type: stringType,
		},
		"DeletedAt": {
			Type: "*" + timeType,
		},
		"DeletedBy": {
			Type: stringType,
		},
		"Version": {
			Type: intType,
		},
	}

	deleted := false
	for _, v := range g.parsed.topLevel {
		matched, ok := expectedFields[v.RawName]

		if !ok {
			continue
		}

		expectedType := getGoTypeFromEPTypes(v.Type)

		if expectedType != matched.Type {
			log.Printf("%s in meta fields should be %s, but got %s", v.RawName, expectedType, matched.Type)

			continue
		}

		delete(expectedFields, v.RawName)
		deleted = true
	}

	if len(expectedFields) == 0 {
		return true, nil
	}

	if deleted {
		return false, xerrors.Errorf("meta fields are incomplete")
	}

	return false, nil
}

func (g *modelBuilder) parseIndexesField(tags *structtag.Tags) error {
	g.param.EnableIndexes = true
	fieldInfo := &FieldInfo{
		FsTag:     indexesField,
		Field:     indexesField,
		FieldType: typeBoolMap,
	}

	tag, err := validateFirestoreTag(tags)
	if err != nil {
		return xerrors.Errorf("firestore tag(%s) is invalid: %w", tag, err)
	} else if tag != "" {
		fieldInfo.FsTag = tag
	}

	g.param.FieldInfoForIndexes = fieldInfo

	return nil
}

// addFields adds the fields of the parsed struct to the template parameters, in their order.
func (g *modelBuilder) addFields() error {
	if err := g.parsed.parseFields(g.addEntry); err != nil {
		return xerrors.Errorf("failed to parse struct: %w", err)
	}

	g.param.UseLo = g.parsed.useLo

	return nil
}

func (g *modelBuilder) addEntry(e parsedEntry) error {
	if e.kind == badTagEntry {
		log.Printf(
			"%s: tag for %s in struct %s in %s",
			e.pos, e.rawTag, g.structName, g.param.GeneratedFileName+goFileExtension,
		)
		return nil
	}

	typeName := e.typeName
	pos := e.pos
	tags := e.tags
	fieldRawKey := e.rawKey
	fieldFsKey := e.fsKey
	nullableFields := e.nullableFields

	if strings.HasPrefix(typeName, "[]") {
		g.param.SliceExist = true
	}

	if isIgnoredField(tags) {
		return nil
	}

	if !e.nested && e.rawName == indexesField && typeName == typeBoolMap {
		if err := g.parseIndexesField(tags); err != nil {
			return xerrors.Errorf("failed to parse indexes field: %w", err)
		}

		return nil
	}

	if e.rawTag == "" {
		fieldInfo := &FieldInfo{
			FsTag:          fieldFsKey,
			Field:          fieldRawKey,
			FieldType:      typeName,
			Indexes:        make([]*IndexesInfo, 0),
			NullableFields: nullableFields,
		}
		if _, err := g.appendIndexer(nil, fieldInfo); err != nil {
			return xerrors.Errorf("%s: %w", pos, err)
		}
		g.param.FieldInfos = append(g.param.FieldInfos, fieldInfo)
		return nil
	}

	tag, err := tags.Get("firestore_key")
	if err != nil {
		fieldInfo := &FieldInfo{
			FsTag:          fieldFsKey,
			Field:          fieldRawKey,
			FieldType:      typeName,
			Indexes:        make([]*IndexesInfo, 0),
			NullableFields: nullableFields,
		}
		if _, err := tags.Get("unique"); err == nil {
			if typeName != typeString {
				return xerrors.Errorf("%s: The only field type that uses the `unique` tag is a string", pos)
			}
			fieldInfo.IsUnique = true
			if g.param.UniqueInfos == nil {
				g.param.UniqueInfos = make([]*UniqueInfo, 0)
			}
			ui := &UniqueInfo{
				Field: fieldInfo.Field,
				FsTag: fieldInfo.FsTag,
			}
			g.param.UniqueInfos = append(g.param.UniqueInfos, ui)
		}
		if fieldInfo, err = g.appendIndexer(tags, fieldInfo); err != nil {
			return xerrors.Errorf("%s: %w", pos, err)
		}
		g.param.FieldInfos = append(g.param.FieldInfos, fieldInfo)
		return nil
	}

	switch tag.Value() {
	case "":
		// ok
	case "auto":
		g.param.AutomaticGeneration = true
	default:
		return xerrors.Errorf(`%s: The contents of the firestore_key tag should be "" or "auto"`, pos)
	}

	// firestore タグが存在しないか-になっていない
	if fsTag, fsTagErr := tags.Get("firestore"); fsTagErr != nil || fsTag.Name != "-" {
		return xerrors.New("key field for firestore should have firestore:\"-\" tag")
	}

	g.param.KeyFieldName = e.rawName
	g.param.KeyFieldType = typeName

	if g.param.KeyFieldType != typeString {
		return xerrors.New("supported key types are string")
	}

	g.param.KeyValueName = strcase.ToLowerCamel(e.rawName)

	// NOTE: DocumentID検索用
	fieldInfo := &FieldInfo{
		Field:          fieldRawKey,
		FieldType:      typeName,
		IsDocumentID:   true,
		NullableFields: nullableFields,
	}
	g.param.FieldInfos = append(g.param.FieldInfos, fieldInfo)

	return nil
}
