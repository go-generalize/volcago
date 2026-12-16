package generator

import (
	"fmt"
	gotypes "go/types"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/fatih/structtag"
	"github.com/go-generalize/volcago/pkg/fsutil"
	"github.com/go-utils/gopackages"
	"github.com/iancoleman/strcase"
	"golang.org/x/xerrors"
)

// indexesField is the name of the field that holds the indexes of the struct.
const indexesField = "Indexes"

// The packages and the names of the types that the Firestore SDK stores as one value.
const (
	timePackage      = "time"
	timeName         = "Time"
	timestampPackage = "google.golang.org/protobuf/types/known/timestamppb"
	timestampName    = "Timestamp"
	latLngPackage    = "google.golang.org/genproto/googleapis/type/latlng"
	latLngName       = "LatLng"
	firestorePackage = "cloud.google.com/go/firestore"
	bsonInt32Name    = "BSONInt32"
	documentRefName  = "DocumentRef"
	vector32Name     = "Vector32"
	vector64Name     = "Vector64"
)

// keyValueName is the name of the parameter and of the variables that hold the key in the generated code.
const keyValueName = "id"

// modelBuilder builds the template parameters of the repository of a parsed struct.
type modelBuilder struct {
	param templateParameter

	parsed     *parsedStruct
	baseDir    string
	structName string
	opt        GenerateOption
	dupMap     map[string]int
	// restored number the index labels of the restored fields, after those of the other fields, so
	// that the others keep the labels their documents are stored with.
	restored []func() error
	// usedLabels and usedConstNames are the index labels and the names of their constants given,
	// for the restored fields to avoid.
	usedLabels, usedConstNames map[string]bool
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
	g.param.Aggregation = g.opt.Aggregation
	g.param.VectorSearch = g.opt.VectorSearch
	if (g.opt.Aggregation || g.opt.VectorSearch) && g.parsed.goStruct != nil {
		stored := newStoredFields(g.parsed.goStruct)
		g.param.storedPath = stored.lookup
		if g.opt.VectorSearch {
			g.param.vectorPath = stored.vector
		}
		if g.parsed.goNamed != nil {
			g.param.selectedPath = g.selectedPath
			if g.opt.VectorSearch {
				g.param.vectorOf = g.selectedVectorName
				g.param.storedVector = g.storedVectorName
				g.param.vectorPathsOf = func(fields []string) []vectorPath {
					return vectorPathsOf(g.parsed.goStruct, fields)
				}
			}
		}
		g.param.deletedAtWithoutNull = g.selectedWithoutNull(metaDeletedAt)
		if name := taggedEmbedding(g.parsed.goStruct, map[*gotypes.Struct]bool{}); name != "" {
			flag := "-aggregation"
			if !g.opt.Aggregation {
				flag = "-vector-search"
			}
			return nil, xerrors.Errorf(
				"%s does not support the embedded field %s with a name or - in its firestore tag: "+
					"the Firestore SDK stores its fields under that name, or not at all, but volcago reads them as promoted", flag, name)
		}
	}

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

	if name := g.opt.UniqueCollectionName; name != "" && name != defaultUniqueCollectionName {
		if err := validateCollectionID(name); err != nil {
			return nil, xerrors.Errorf("invalid unique collection name %q: %w", name, err)
		}
		if name == g.param.CollectionName {
			return nil, xerrors.Errorf("invalid unique collection name %q: it is the collection of the model", name)
		}
		g.param.UniqueCollectionName = name
	}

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

		g.param.StructNameRef = "model." + g.structName
		g.param.ModelImportPath = importPath
	}

	return g, nil
}

// isSameDir returns whether the files written in outputDir are in modelDir. The two are compared as
// paths, and outputDir is also taken as the working directory when it is that as a path, as the
// generator compared it before modelDir was used. A match of the paths stands only when the files are
// written in modelDir: when both can be opened, the cleaned outputDir, which the system resolves from the
// working directory as it writes the files, must be the same directory as modelDir.
func isSameDir(modelDir, outputDir string) (bool, error) {
	same, err := fsutil.IsSamePath(modelDir, outputDir)
	if err != nil {
		return false, err
	}
	if !same {
		inWorkingDir, err := fsutil.IsSamePath("", outputDir)
		if err != nil || !inWorkingDir {
			return false, err
		}
	}

	mi, err := statOpened(modelDir)
	if err != nil {
		return same, nil
	}
	oi, err := statOpened(dirPath(outputDir))
	if err != nil {
		return same, nil
	}

	return os.SameFile(mi, oi), nil
}

// statOpened returns the FileInfo of the file opened at path. Taken from the open file, it holds the
// identity of the file, which os.SameFile on Windows otherwise reads by opening the path again, without
// the handling of long paths that os.Open has.
func statOpened(path string) (os.FileInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	return f.Stat()
}

// dirPath returns the cleaned path of the directory dir with a separator at its end, as the files are
// written to it: a name in it follows the separator, so that Windows does not trim the spaces and dots
// at the end of the name of the directory.
func dirPath(dir string) string {
	p := filepath.Clean(dir)
	if !os.IsPathSeparator(p[len(p)-1]) {
		p += string(filepath.Separator)
	}

	return p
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
		metaCreatedAt: {
			Type: timeType,
		},
		"CreatedBy": {
			Type: stringType,
		},
		metaUpdatedAt: {
			Type: timeType,
		},
		"UpdatedBy": {
			Type: stringType,
		},
		metaDeletedAt: {
			Type: "*" + timeType,
		},
		"DeletedBy": {
			Type: stringType,
		},
		metaVersion: {
			Type: intType,
		},
	}

	// The fields are checked by name, so that an error names the same field every time.
	keys := make([]string, 0, len(g.parsed.topLevel))
	for k := range g.parsed.topLevel {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	deleted := false
	for _, k := range keys {
		v := g.parsed.topLevel[k]
		matched, ok := expectedFields[v.RawName]

		if !ok {
			continue
		}

		expectedType := getGoTypeFromEPTypes(v.Type)

		if expectedType != matched.Type {
			log.Printf("%s in meta fields should be %s, but got %s", v.RawName, expectedType, matched.Type)

			continue
		}

		if err := g.checkMetaFieldType(v.RawName, matched.Type); err != nil {
			return false, err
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

// The names of the meta fields that the generated code uses on the model.
const (
	metaCreatedAt = "CreatedAt"
	metaUpdatedAt = "UpdatedAt"
	metaDeletedAt = "DeletedAt"
	metaVersion   = "Version"
)

// metaFieldsOnModel are the meta fields that the generated code reads or assigns on the model. It
// uses the others only in the params.
var metaFieldsOnModel = map[string]bool{
	metaCreatedAt: true,
	metaUpdatedAt: true,
	metaDeletedAt: true,
	metaVersion:   true,
}

// checkMetaFieldType returns an error when a value of the type want, time.Time or *time.Time, cannot
// be assigned to the field name of the struct, as the generated code does. The parser reads a defined
// type of time.Time, or of a pointer to it, as a time, as it does not tell it from time.Time or an
// alias of it, but the generated code does not compile with it. A field of a type that the value is
// assignable to, such as any, is accepted, also when it hides a promoted field that the parser sees.
// For a meta field in metaFieldsOnModel, the name must select a field of a pointer to the struct, as
// in the generated code. It checks nothing when the struct is not known in go/types.
func (g *modelBuilder) checkMetaFieldType(name, want string) error {
	if g.parsed.goStruct == nil || !metaFieldsOnModel[name] {
		return nil
	}

	// The generated code assigns to the field through a pointer to the model, so the name must
	// select a field there: not one that two embedded structs at the same depth declare, nor a
	// method of the model.
	var model gotypes.Type = g.parsed.goStruct
	if g.parsed.goNamed != nil {
		model = gotypes.NewPointer(g.parsed.goNamed)
	}
	obj, _, _ := gotypes.LookupFieldOrMethod(model, true, g.parsed.goPkg, name)
	field, ok := obj.(*gotypes.Var)
	if !ok {
		return xerrors.Errorf("meta field %s is not a field that the generated code can assign to: two embedded structs declare it at the same depth, or it is a method", name)
	}

	if !strings.HasSuffix(want, "time.Time") {
		return nil
	}

	// The time package may not be reachable, or may not have its declarations loaded.
	var timeType gotypes.Type
	if timePkg := findPackage(g.parsed.goPkg, "time", map[*gotypes.Package]bool{}); timePkg != nil {
		if timeName := timePkg.Scope().Lookup("Time"); timeName != nil {
			timeType = timeName.Type()
		}
	}

	if metaTimeAssignable(want, field.Type(), timeType) {
		return nil
	}

	return xerrors.Errorf("meta field %s must be %s, but its type is %s",
		name, want, gotypes.TypeString(field.Type(), func(p *gotypes.Package) string { return p.Name() }))
}

// metaTimeAssignable tells whether a meta field of the type field accepts the time want, time.Time
// or *time.Time. With timeType, the type of time.Time, it is whether a value of it can be assigned.
// Without it, which is nil when the declaration is not loaded, it is whether the type is time.Time
// or an alias of it, a pointer to that for *time.Time, or an interface, which may accept a time.Time.
func metaTimeAssignable(want string, field, timeType gotypes.Type) bool {
	if timeType != nil {
		value := timeType
		if strings.HasPrefix(want, "*") {
			value = gotypes.NewPointer(value)
		}

		return gotypes.AssignableTo(value, field)
	}

	t := gotypes.Unalias(field)
	if _, ok := t.Underlying().(*gotypes.Interface); ok {
		return true
	}

	if strings.HasPrefix(want, "*") {
		p, ok := t.Underlying().(*gotypes.Pointer)
		if !ok {
			return false
		}
		t = gotypes.Unalias(p.Elem())
	}

	n, ok := t.(*gotypes.Named)

	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == timePackage && n.Obj().Name() == timeName
}

// findPackage returns the package with the path, among pkg and the packages that it imports, directly
// or not, or nil when there is none.
func findPackage(pkg *gotypes.Package, path string, seen map[*gotypes.Package]bool) *gotypes.Package {
	if pkg == nil || seen[pkg] {
		return nil
	}
	seen[pkg] = true

	if pkg.Path() == path {
		return pkg
	}
	for _, imp := range pkg.Imports() {
		if found := findPackage(imp, path, seen); found != nil {
			return found
		}
	}

	return nil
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

	// Labels made from different initials can be the same, such as a13 from A and from A1. A label of
	// a restored field that is already given gets a suffix, _2, _3 and so on, until it differs.
	// The names of their constants are made from the raw keys, with dots replaced by underscores,
	// so A_B and A.B have the same; a taken name gets a number before its pattern.
	g.usedLabels = make(map[string]bool)
	g.usedConstNames = make(map[string]bool)
	for _, fi := range g.param.FieldInfos {
		for _, idx := range fi.Indexes {
			g.usedLabels[idx.Label] = true
			g.usedConstNames[idx.ConstName] = true
		}
	}

	for _, f := range g.restored {
		if err := f(); err != nil {
			return err
		}
	}

	g.param.UseLo = g.parsed.useLo

	if g.opt.VectorSearch && !g.param.HasSearchedVector() {
		return xerrors.Errorf("-vector-search needs a field of firestore.Vector32 or firestore.Vector64, or a pointer to one, in %s: "+
			"the Firestore SDK stores a slice and a type defined on a vector as an array, which FindNearest does not find, "+
			"a vector in a nested struct is not searched, and neither is a field tagged -, one under a name that another field "+
			"has or one that the parser leaves out", g.structName)
	}

	return nil
}

// numberConstName puts n before the pattern that ends the name of a label constant, such as Equal,
// which the templates read.
func numberConstName(name string, n int) string {
	for _, p := range []string{"Prefix", "Suffix", "Like", "Equal"} {
		if base, ok := strings.CutSuffix(name, p); ok {
			return fmt.Sprintf("%s_%d%s", base, n, p)
		}
	}

	return fmt.Sprintf("%s_%d", name, n)
}

// addIndexer numbers the index labels of the field, or, when it is restored, has them numbered after
// those of the other fields.
func (g *modelBuilder) addIndexer(e parsedEntry, tags *structtag.Tags, fieldInfo *FieldInfo) error {
	add := func() error {
		if _, err := g.appendIndexer(tags, fieldInfo); err != nil {
			return xerrors.Errorf("%s: %w", e.pos, err)
		}

		return nil
	}

	if e.restored {
		g.restored = append(g.restored, func() error {
			if err := add(); err != nil {
				return err
			}

			for _, idx := range fieldInfo.Indexes {
				label := idx.Label
				for n := 2; g.usedLabels[label]; n++ {
					label = fmt.Sprintf("%s_%d", idx.Label, n)
				}
				idx.Label = label
				g.usedLabels[label] = true

				name := idx.ConstName
				for n := 2; g.usedConstNames[name]; n++ {
					name = numberConstName(idx.ConstName, n)
				}
				idx.ConstName = name
				g.usedConstNames[name] = true
			}

			return nil
		})

		return nil
	}

	return add()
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
		if err := g.addIndexer(e, nil, fieldInfo); err != nil {
			return err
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
		if err := g.addIndexer(e, tags, fieldInfo); err != nil {
			return err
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

	// The name of the parameter of the methods by key is fixed, not made from the key field: a key field named Ctx, Tx
	// or Opts, for example, would give the same name to two parameters of a method.
	g.param.KeyValueName = keyValueName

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

// taggedEmbedding returns the name of an embedded field of s, or of a struct in it, that has a name or
// "-" in its firestore tag, or "" without one. go-easyparser promotes the fields of such an embedded
// struct, which the Firestore SDK stores under its name, or leaves out.
func taggedEmbedding(s *gotypes.Struct, seen map[*gotypes.Struct]bool) string {
	if seen[s] {
		return ""
	}
	seen[s] = true

	for i := 0; i < s.NumFields(); i++ {
		f := s.Field(i)
		name := strings.Split(reflect.StructTag(s.Tag(i)).Get("firestore"), ",")[0]
		if f.Embedded() && name != "" {
			return f.Name()
		}
		if name == "-" {
			continue
		}
		if inner := goStructOf(f.Type()); inner != nil {
			if found := taggedEmbedding(inner, seen); found != "" {
				return found
			}
		}
	}

	return ""
}

// selectedPath is the Firestore path of the field that name, such as A or A.B, selects on a pointer to
// the model, as the generated code reads and assigns it, and false when it selects no field or the
// struct is not known. The parser can give another field of the same name, of an embedded struct.
func (g *modelBuilder) selectedPath(name string) (string, bool) {
	segments, ok := g.selectedSegments(name)

	return strings.Join(segments, "."), ok
}

// selectedSegments are the segments of the Firestore path of selectedPath, which tell a name with a dot
// from the names of nested fields.
func (g *modelBuilder) selectedSegments(name string) ([]string, bool) {
	if g.parsed.goNamed == nil {
		return nil, false
	}

	var segments []string
	var t gotypes.Type = gotypes.NewPointer(g.parsed.goNamed)
	for _, part := range strings.Split(name, ".") {
		obj, index, _ := gotypes.LookupFieldOrMethod(t, true, g.parsed.goPkg, part)
		if _, ok := obj.(*gotypes.Var); !ok {
			return nil, false
		}
		s := goStructOf(t)
		for _, i := range index {
			if s == nil {
				return nil, false
			}
			f := s.Field(i)
			tag := strings.Split(reflect.StructTag(s.Tag(i)).Get("firestore"), ",")[0]
			t = f.Type()
			s = goStructOf(t)
			switch {
			case f.Embedded() && tag == "" && s != nil && !embeddedLeaf(t):
				// The SDK puts the fields of the embedded struct among those around it.
			case tag != "":
				segments = append(segments, tag)
			default:
				segments = append(segments, f.Name())
			}
		}
	}

	return segments, true
}

// storedVectorName is the vectorName of the field that the SDK stores at the path that the field of name,
// such as A or A.B, is written to: the field itself, or another one with the same path that the SDK takes
// instead, and empty when the SDK stores no vector there.
func (g *modelBuilder) storedVectorName(name string) string {
	segments, ok := g.selectedSegments(name)
	if !ok || g.parsed.goStruct == nil {
		return ""
	}
	t, ok := storedTypeAt(g.parsed.goStruct, segments)
	if !ok {
		return ""
	}

	return vectorName(t)
}

// storedTypeAt is the type of the field that the SDK stores at the path of segments in model, resolving
// the fields with the same name at each struct level as the SDK does, and false when it stores none
// there.
func storedTypeAt(model *gotypes.Struct, segments []string) (gotypes.Type, bool) {
	s := model
	var t gotypes.Type
	for i, segment := range segments {
		if s == nil {
			return nil, false
		}
		f, ok := dominantField(s, segment)
		if !ok {
			return nil, false
		}
		t = f.Type()
		if i < len(segments)-1 {
			if storedAsValue(t) {
				return nil, false
			}
			s = goStructOf(t)
		}
	}

	return t, true
}

// namedField is a field that the SDK could store under a name at a struct level: its depth through the
// embedded structs and whether its tag names it.
type namedField struct {
	field  *gotypes.Var
	depth  int
	tagged bool
}

// fieldsByName are the fields of s by the names that the SDK stores them under, with those of the embedded
// structs without a name in their tag among them, as listFields of its cache of fields finds them: breadth
// first, each embedded struct once at the shallowest depth that reaches it, and twice over when more than
// one embedding reaches it at that depth, so that dominantOf drops its fields as the SDK does.
func fieldsByName(s *gotypes.Struct) map[string][]namedField {
	res := map[string][]namedField{}
	next := []*gotypes.Struct{s}
	var nextCount map[*gotypes.Struct]int
	visited := map[*gotypes.Struct]bool{}
	for depth := 0; len(next) > 0; depth++ {
		current, count := next, nextCount
		next, nextCount = nil, map[*gotypes.Struct]int{}
		for _, s := range current {
			if visited[s] {
				continue
			}
			visited[s] = true
			for i := 0; i < s.NumFields(); i++ {
				f := s.Field(i)
				tag := strings.Split(reflect.StructTag(s.Tag(i)).Get("firestore"), ",")[0]
				if tag == "-" {
					continue
				}
				if inner := goStructOf(f.Type()); f.Embedded() && tag == "" && inner != nil && !embeddedLeaf(f.Type()) {
					if nextCount[inner] == 0 {
						next = append(next, inner)
					}
					nextCount[inner] += max(count[s], 1)
					continue
				}
				if !f.Exported() {
					continue
				}
				key := tag
				if key == "" {
					key = f.Name()
				}
				field := namedField{field: f, depth: depth, tagged: tag != ""}
				res[key] = append(res[key], field)
				if count[s] > 1 {
					res[key] = append(res[key], field)
				}
			}
		}
	}

	return res
}

// dominantField is the field of s that the SDK stores under name, which its cache of fields picks as
// encoding/json does: of the fields with the name, among those of the embedded structs without a name in
// their tag, the shallowest, or of the same depth the only one that its tag names. Fields that this does
// not tell apart are dropped.
func dominantField(s *gotypes.Struct, name string) (*gotypes.Var, bool) {
	return dominantOf(fieldsByName(s)[name])
}

func dominantOf(candidates []namedField) (*gotypes.Var, bool) {
	var shallowest []namedField
	for _, c := range candidates {
		switch {
		case len(shallowest) == 0 || c.depth < shallowest[0].depth:
			shallowest = []namedField{c}
		case c.depth == shallowest[0].depth:
			shallowest = append(shallowest, c)
		}
	}
	if len(shallowest) == 1 {
		return shallowest[0].field, true
	}
	var named []namedField
	for _, c := range shallowest {
		if c.tagged {
			named = append(named, c)
		}
	}
	if len(named) == 1 {
		return named[0].field, true
	}

	return nil, false
}

// vectorPathsOf are the paths that the updater of StrictUpdate writes the fields of the update param to,
// given by their Go selectors, at which the SDK stores a vector of model, with whether the vector is a
// firestore.Vector32. The updater walks the fields of the model with the names in the update param,
// through the embedded structs without a segment of their own, and writes each at the name in its tag;
// the SDK resolves the stored field at each segment level by level, as storedTypeAt does.
func vectorPathsOf(model *gotypes.Struct, fields []string) []vectorPath {
	type node map[string]node
	root := node{}
	for _, field := range fields {
		n := root
		for _, name := range strings.Split(field, ".") {
			if n[name] == nil {
				n[name] = node{}
			}
			n = n[name]
		}
	}

	// A struct is walked once with each node of the update param, by its selector, under each path, which
	// give the same paths by any route.
	type visit struct {
		s                *gotypes.Struct
		selector, prefix string
	}
	seen := map[visit]bool{}
	written := map[string][]string{}
	var walk func(s *gotypes.Struct, n node, selector string, prefix []string)
	walk = func(s *gotypes.Struct, n node, selector string, prefix []string) {
		key := visit{s, selector, strings.Join(prefix, "\x00")}
		if seen[key] {
			return
		}
		seen[key] = true
		for i := 0; i < s.NumFields(); i++ {
			f := s.Field(i)
			if f.Embedded() {
				if inner := goStructOf(f.Type()); inner != nil {
					walk(inner, n, selector, prefix)
				}
				continue
			}
			child, ok := n[f.Name()]
			if !ok {
				continue
			}
			name := f.Name()
			if tag := strings.Split(reflect.StructTag(s.Tag(i)).Get("firestore"), ",")[0]; tag != "" {
				name = tag
			}
			path := append(append([]string{}, prefix...), name)
			if inner := updaterStruct(f.Type()); len(child) > 0 && inner != nil && !updaterLeaf(f.Type()) {
				walk(inner, child, selector+"."+f.Name(), path)
				continue
			}
			written[strings.Join(path, "\x00")] = path
		}
	}
	walk(model, root, "", nil)

	keys := make([]string, 0, len(written))
	for key := range written {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var res []vectorPath
	for _, key := range keys {
		t, ok := storedTypeAt(model, written[key])
		if !ok {
			continue
		}
		if n := vectorName(t); n != "" {
			res = append(res, vectorPath{Segments: written[key], Float32: n == vector32Name})
		}
	}

	return res
}

// updaterStruct is the struct that the updater of StrictUpdate writes the fields of, for a field of t: the
// struct of t, or that t points to, through one pointer only, as the updater follows it. It is nil when the
// updater writes the field as a whole.
func updaterStruct(t gotypes.Type) *gotypes.Struct {
	if p, ok := t.Underlying().(*gotypes.Pointer); ok {
		t = p.Elem()
	}
	s, _ := t.Underlying().(*gotypes.Struct)

	return s
}

// updaterLeaf is whether the updater of StrictUpdate writes a field of t as one value, as isReservedType of
// the generated code has them: time.Time, LatLng and DocumentRef, by value or through a pointer.
func updaterLeaf(t gotypes.Type) bool {
	t = gotypes.Unalias(t)
	if p, ok := t.(*gotypes.Pointer); ok {
		t = gotypes.Unalias(p.Elem())
	}
	named, ok := t.(*gotypes.Named)
	if !ok || named.Obj().Pkg() == nil {
		return false
	}
	path, name := named.Obj().Pkg().Path(), named.Obj().Name()

	return path == timePackage && name == timeName || path == latLngPackage && name == latLngName ||
		path == firestorePackage && name == documentRefName
}

// selectedVectorName is the vectorName of the field that name selects on a pointer to the model.
func (g *modelBuilder) selectedVectorName(name string) string {
	var t gotypes.Type = gotypes.NewPointer(g.parsed.goNamed)
	for _, part := range strings.Split(name, ".") {
		obj, _, _ := gotypes.LookupFieldOrMethod(t, true, g.parsed.goPkg, part)
		v, ok := obj.(*gotypes.Var)
		if !ok {
			return ""
		}
		t = v.Type()
	}

	return vectorName(t)
}

// selectedWithoutNull is whether the field that name selects on a pointer to the model has an option in
// its firestore tag with which the SDK does not store a nil as null: omitempty and omitzero leave it
// out, and serverTimestamp stores the time of the write.
func (g *modelBuilder) selectedWithoutNull(name string) bool {
	if g.parsed.goNamed == nil {
		return false
	}
	obj, _, _ := gotypes.LookupFieldOrMethod(gotypes.NewPointer(g.parsed.goNamed), true, g.parsed.goPkg, name)
	field, ok := obj.(*gotypes.Var)
	if !ok {
		return false
	}
	tag := fieldTag(g.parsed.goStruct, field, map[*gotypes.Struct]bool{})

	return slices.ContainsFunc(strings.Split(reflect.StructTag(tag).Get("firestore"), ",")[1:], func(option string) bool {
		return option == "omitempty" || option == "omitzero" || option == "serverTimestamp"
	})
}

// fieldTag is the tag of field in s or in a struct in it, "" when it is not there.
func fieldTag(s *gotypes.Struct, field *gotypes.Var, seen map[*gotypes.Struct]bool) string {
	if s == nil || seen[s] {
		return ""
	}
	seen[s] = true
	for i := 0; i < s.NumFields(); i++ {
		if s.Field(i) == field {
			return s.Tag(i)
		}
		if tag := fieldTag(goStructOf(s.Field(i).Type()), field, seen); tag != "" {
			return tag
		}
	}

	return ""
}

// storedFields looks up the Firestore paths that the SDK stores for a struct, with the fields of each
// struct, keyed by their Firestore names, kept for the next lookup. It walks only the structs on the
// paths looked up, so that a type reused under many fields is not walked once for each of them.
type storedFields struct {
	model   *gotypes.Struct
	layouts map[*gotypes.Struct]map[string][]*gotypes.Var
}

func newStoredFields(model *gotypes.Struct) *storedFields {
	return &storedFields{model: model, layouts: map[*gotypes.Struct]map[string][]*gotypes.Var{}}
}

// lookup gives whether the SDK stores a field at path, the names of nested fields joined by dots, as it
// stores them: without the fields tagged "-" and what is under them, with the fields of an embedded
// struct without a name in its tag among those around it, and without a name that two fields share,
// as the generator does not follow the rules of the SDK for it, or a name with a dot, which a search
// reads as a separator. number is whether the SDK stores the value of the Go type there, and not a type
// of its own, such as BSONInt32, which it stores as a map.
func (l *storedFields) lookup(path string) (stored, number bool) {
	t, ok := l.leaf(path)

	return ok, ok && !firestoreType(t)
}

// vector is whether the SDK stores a vector at path, as lookup finds the fields: the value of a field of
// firestore.Vector32 or firestore.Vector64, or of a pointer to one.
func (l *storedFields) vector(path string) bool {
	t, ok := l.leaf(path)

	return ok && vectorType(t)
}

// leaf is the type of the field that the SDK stores as one value at path, as lookup finds the fields, and
// false when it stores none there.
func (l *storedFields) leaf(path string) (gotypes.Type, bool) {
	s := l.model
	segments := strings.Split(path, ".")
	for i, segment := range segments {
		fs := l.fields(s)[segment]
		if len(fs) != 1 {
			return nil, false
		}
		t := fs[0].Type()
		inner := goStructOf(t)
		leaf := inner == nil || storedAsValue(t)
		if i == len(segments)-1 {
			return t, leaf
		}
		if leaf {
			return nil, false
		}
		s = inner
	}

	return nil, false
}

// fields are the fields of s by their Firestore names, with those of the embedded structs that the SDK
// flattens, two at most for a name, as two are enough to leave it out. A struct embedded through two
// others gives its fields twice, so that they are left out, as the SDK does. The fields of each struct
// are kept, so that a struct embedded through many routes is walked once.
func (l *storedFields) fields(s *gotypes.Struct) map[string][]*gotypes.Var {
	if fields, ok := l.layouts[s]; ok {
		return fields
	}
	// An embedding cycle ends at the struct that it began with, which has no fields until it is done.
	l.layouts[s] = nil

	fields := map[string][]*gotypes.Var{}
	add := func(name string, fs ...*gotypes.Var) {
		for _, f := range fs {
			if len(fields[name]) < 2 {
				fields[name] = append(fields[name], f)
			}
		}
	}
	for i := 0; i < s.NumFields(); i++ {
		f := s.Field(i)
		name := strings.Split(reflect.StructTag(s.Tag(i)).Get("firestore"), ",")[0]
		if name == "-" {
			continue
		}
		// The SDK does not flatten an embedded leaf type, such as time.Time, but stores it as a field
		// named by its type.
		if inner := goStructOf(f.Type()); f.Embedded() && name == "" && inner != nil && !embeddedLeaf(f.Type()) {
			for name, fs := range l.fields(inner) {
				add(name, fs...)
			}

			continue
		}
		if !f.Exported() {
			continue
		}
		if name == "" {
			name = f.Name()
		}
		add(name, f)
	}
	l.layouts[s] = fields

	return fields
}

// firestoreType is whether t, or what it points to, is BSONInt32, the type of a number that the Firestore
// SDK stores as a map of its own, not as the value of the type under it. The SDK stores its other types
// of numbers, such as DocumentChangeKind, as those of any other package.
func firestoreType(t gotypes.Type) bool {
	seen := map[*gotypes.Named]bool{}
	for {
		t = gotypes.Unalias(t)
		if p, ok := t.(*gotypes.Pointer); ok {
			t = p.Elem()
			continue
		}
		named, ok := t.(*gotypes.Named)
		if !ok {
			return false
		}
		if named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == firestorePackage && named.Obj().Name() == bsonInt32Name {
			return true
		}
		// A defined pointer type, as type Ref *firestore.BSONInt32, points to what its pointer does.
		p, ok := named.Underlying().(*gotypes.Pointer)
		if !ok || seen[named] {
			return false
		}
		seen[named] = true
		t = p.Elem()
	}
}

// vectorType is whether t, or what it points to, is firestore.Vector32 or firestore.Vector64, which the
// Firestore SDK stores as a vector. It stores a type defined on one of them, such as type E
// firestore.Vector32, as an array, but follows the pointers, also of a defined pointer type.
func vectorType(t gotypes.Type) bool {
	return vectorName(t) != ""
}

// vectorName is the name of the vector type of the SDK that t is or points to, as vectorType finds it, and
// empty when t is no vector.
func vectorName(t gotypes.Type) string {
	seen := map[*gotypes.Named]bool{}
	for {
		t = gotypes.Unalias(t)
		if p, ok := t.(*gotypes.Pointer); ok {
			t = p.Elem()
			continue
		}
		named, ok := t.(*gotypes.Named)
		if !ok {
			return ""
		}
		if obj := named.Obj(); obj.Pkg() != nil && obj.Pkg().Path() == firestorePackage {
			switch obj.Name() {
			case vector32Name, vector64Name:
				return obj.Name()
			}
		}
		p, ok := named.Underlying().(*gotypes.Pointer)
		if !ok || seen[named] {
			return ""
		}
		seen[named] = true
		t = p.Elem()
	}
}

// embeddedLeaves are the types that the Firestore SDK does not flatten when they are embedded, as
// isLeafType of the SDK has them: time.Time, and pointers to the protobuf timestamp and to LatLng. Its
// cache of fields flattens the others, such as a protobuf timestamp by value.
var embeddedLeaves = []struct {
	pointer   bool
	pkg, name string
}{
	{pointer: false, pkg: timePackage, name: timeName},
	{pointer: true, pkg: timestampPackage, name: timestampName},
	{pointer: true, pkg: latLngPackage, name: latLngName},
}

// embeddedLeaf is whether t is one of embeddedLeaves.
func embeddedLeaf(t gotypes.Type) bool {
	t = gotypes.Unalias(t)
	pointer := false
	if p, ok := t.(*gotypes.Pointer); ok {
		pointer, t = true, gotypes.Unalias(p.Elem())
	}
	named, ok := t.(*gotypes.Named)
	if !ok || named.Obj().Pkg() == nil {
		return false
	}
	for _, leaf := range embeddedLeaves {
		if leaf.pointer == pointer && leaf.pkg == named.Obj().Pkg().Path() && leaf.name == named.Obj().Name() {
			return true
		}
	}

	return false
}

// firestoreStructValues are the struct types of the Firestore SDK that toProtoValue of the SDK stores as
// one value, through any pointers. It stores its other struct types as maps of their fields.
var firestoreStructValues = map[string]bool{
	"BSONRegex": true, "BSONTimestamp": true, "BSONMinKey": true, "BSONMaxKey": true, "BSONBinary": true,
}

// storedAsValue is whether the Firestore SDK stores a value of t as one value, and not as a map of its
// fields, as toProtoValue of the SDK does at each pointer it follows: time.Time, the BSON structs of the
// SDK, a value that is an Expression or an AggregateFunction of the SDK, and the protobuf timestamp,
// LatLng and DocumentRef through the pointer types themselves.
func storedAsValue(t gotypes.Type) bool {
	pointer := false
	seen := map[*gotypes.Named]bool{}
	for {
		t = gotypes.Unalias(t)
		if firestoreInterfaceValue(t) {
			return true
		}
		if p, ok := t.(*gotypes.Pointer); ok {
			pointer, t = true, p.Elem()
			continue
		}
		named, ok := t.(*gotypes.Named)
		if !ok {
			return false
		}
		if named.Obj().Pkg() != nil {
			switch path, name := named.Obj().Pkg().Path(), named.Obj().Name(); {
			case path == timePackage && name == timeName, path == firestorePackage && firestoreStructValues[name]:
				return true
			case path == timestampPackage && name == timestampName, path == latLngPackage && name == latLngName,
				path == firestorePackage && name == documentRefName:
				return pointer
			}
		}
		// A defined pointer type, as type TimeRef *time.Time, points to what its pointer does. The SDK
		// stores a protobuf timestamp, a LatLng and a DocumentRef as values only through the exact pointer
		// types, so it stores those behind a defined pointer type as maps of their fields.
		p, ok := named.Underlying().(*gotypes.Pointer)
		if !ok || seen[named] {
			return false
		}
		seen[named] = true
		pointer, t = false, p.Elem()
	}
}

// firestoreInterfaceValue is whether a value of t is an Expression or an AggregateFunction of the
// Firestore SDK, which the SDK stores as one value. Only the types of the SDK, and those that embed them,
// have their unexported methods.
func firestoreInterfaceValue(t gotypes.Type) bool {
	methods := gotypes.NewMethodSet(t)
	for i := 0; i < methods.Len(); i++ {
		obj := methods.At(i).Obj()
		if obj.Pkg() != nil && obj.Pkg().Path() == firestorePackage && (obj.Name() == "isExpr" || obj.Name() == "isAggregateFunction") {
			return true
		}
	}

	return false
}
