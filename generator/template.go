package generator

import (
	"embed"
	"go/types"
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

	// Aggregation generates CountByParam, SumByParam and AvgByParam.
	Aggregation bool
	// VectorSearch generates FindNearestByParam.
	VectorSearch bool
	// vectorPath gives whether the Firestore SDK stores a vector at a path. It is nil without VectorSearch.
	vectorPath func(path string) bool
	// vectorField gives whether the field of a name, such as A.B, is a vector in Go. It is nil without
	// VectorSearch or when the struct is not known.
	vectorField func(field string) bool
	// float32Field gives whether the field of a name is a firestore.Vector32. It is set with vectorField.
	float32Field func(field string) bool
	// selectedSegments gives the segments of the Firestore path that the field of a name, such as A.B, is
	// written to. It is set with vectorField.
	selectedSegments func(field string) ([]string, bool)
	// selectedRank gives the depth of the field of a name, such as A.B, in the model and whether its
	// firestore tag names it. It is set with vectorField.
	selectedRank func(field string) (depth int, tagged, ok bool)
	// storedPath gives whether the Firestore SDK stores a field at a path, and whether it stores the
	// value of the Go type there and not one of its own, such as BSONInt32, which it stores as a map. It
	// is nil when they are not known.
	storedPath func(path string) (stored, number bool)
	// selectedPath gives the Firestore path of the field of a name, such as A.B, that the generated code
	// reads and sets, and false when it is not known.
	selectedPath func(field string) (string, bool)
	// deletedAtWithoutNull is whether the DeletedAt that the generated code sets has an option in its
	// firestore tag, such as omitempty, with which the documents that are not deleted have no null in it.
	deletedAtWithoutNull bool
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

// NumericFields are the fields that SumByParam and AvgByParam take: those of a number type, pointers
// to them included. A field whose Firestore name, or that of a struct around it, has a dot is left out:
// the aggregation would read the dot as a separator of the path. FieldType is the underlying type, so a
// named number type such as time.Duration is taken, as the SDK stores it by its kind.
func (p templateParameter) NumericFields() []*FieldInfo {
	var res []*FieldInfo
	for _, fi := range p.pathFields() {
		// go-easyparser also gives the fields under a struct field tagged "-" or under a name that two
		// struct fields share, which the SDK does not store.
		if p.storedPath != nil {
			if _, number := p.storedPath(fi.FsTag); !number {
				continue
			}
		}
		name, ok := types.Universe.Lookup(strings.TrimLeft(fi.FieldType, "*")).(*types.TypeName)
		if !ok {
			continue
		}
		// The Firestore SDK stores the integers and the floats as numbers, but not uint, uint64 and uintptr.
		basic, ok := name.Type().(*types.Basic)
		if !ok || basic.Info()&(types.IsInteger|types.IsFloat) == 0 {
			continue
		}
		switch basic.Kind() {
		case types.Uint, types.Uint64, types.Uintptr:
		default:
			res = append(res, fi)
		}
	}

	return res
}

// pathFields are the FieldInfos that a path finds by their Firestore names. Fields with the same Firestore
// name, such as a field of the model and one of an embedded struct, are left out: which of them the SDK
// stores depends on rules that the generator does not follow. So are the fields with a dot in their
// Firestore name, but not between the names of nested fields.
func (p templateParameter) pathFields() []*FieldInfo {
	names := make(map[string]int, len(p.FieldInfos))
	for _, fi := range p.FieldInfos {
		names[fi.FsTag]++
	}

	var res []*FieldInfo
	for _, fi := range p.FieldInfos {
		if names[fi.FsTag] > 1 || strings.Count(fi.FsTag, ".") != strings.Count(fi.Field, ".") {
			continue
		}
		res = append(res, fi)
	}

	return res
}

// StrictSearch is whether a method checks the search param strictly, as the aggregations and the vector
// search do: buildSearchQuery then needs the strings of the index filters.
func (p templateParameter) StrictSearch() bool {
	return p.Aggregation || p.VectorSearch
}

// HasSearchedVector is whether FindNearestByParam takes a field: one of VectorPaths that is not in a nested
// struct, as the emulator finds none of those.
func (p templateParameter) HasSearchedVector() bool {
	for _, path := range p.VectorPaths() {
		if len(path.Segments) == 1 {
			return true
		}
	}

	return false
}

// VectorPaths are the fields at which the Firestore SDK stores a vector, with their paths, found as
// NumericFields are. FindNearestByParam takes those that are not in a nested struct and refuses a filter
// of any of them.
func (p templateParameter) VectorPaths() []aggregationPath {
	if p.vectorPath == nil {
		return nil
	}

	var res []aggregationPath
	for _, fi := range p.pathFields() {
		if p.vectorPath(fi.FsTag) {
			res = append(res, newAggregationPath(fi))
		}
	}

	return res
}

// UnstoredField is whether the Firestore SDK does not store fi at its Firestore name: under a struct
// field tagged "-", at a name that another field has, or for a field of the model that the field that
// the parser gives, of an embedded struct, shadows. It is known only with -aggregation or -vector-search.
// A name with a backslash or a double quote counts too, as the generated code writes it in a string
// literal without escaping it, and would query another name.
func (p templateParameter) UnstoredField(fi *FieldInfo) bool {
	if p.storedPath == nil || fi.IsDocumentID {
		return false
	}
	if strings.ContainsAny(fi.FsTag, `\"`) {
		return true
	}
	shared := 0
	for _, other := range p.FieldInfos {
		if other.FsTag == fi.FsTag {
			shared++
		}
	}

	stored, _ := p.storedPath(fi.FsTag)

	return shared > 1 || !stored || p.OtherSelected(fi)
}

// SharedIndexLabel is whether another index in use, of fi or of another field, has the label of an
// index in use of fi. The labels are kept as they are for the documents already stored, but the tokens of the two
// fields can then be the same, and a filter on one of them can find documents by the other.
func (p templateParameter) SharedIndexLabel(fi *FieldInfo) bool {
	labels := map[string]bool{}
	for _, idx := range fi.Indexes {
		if !idx.Use {
			continue
		}
		// Two indexes of fi can have the same label too, as a prefix and an equality.
		if labels[idx.Label] {
			return true
		}
		labels[idx.Label] = true
	}
	for _, other := range p.FieldInfos {
		if other == fi {
			continue
		}
		for _, idx := range other.Indexes {
			if idx.Use && labels[idx.Label] {
				return true
			}
		}
	}

	return false
}

// OtherSelected is whether fi, as the parser gives it, is at another path than the field of its name
// that the generated code reads and sets, as when an embedded struct has a field of that name too, or
// whether its name selects no field, as when two embedded structs at the same depth have it, so that
// the parser keeps one of them.
func (p templateParameter) OtherSelected(fi *FieldInfo) bool {
	if fi == nil {
		return false
	}
	if p.selectedPath == nil {
		return false
	}
	path, ok := p.selectedPath(fi.Field)

	return !ok || path != fi.FsTag
}

// DeletedAtWithoutNull is whether the DeletedAt that the generated code sets has an option in its
// firestore tag, omitempty, omitzero or serverTimestamp, with which the search for documents with a
// null DeletedAt finds none of those not deleted.
func (p templateParameter) DeletedAtWithoutNull() bool {
	return p.deletedAtWithoutNull
}

// aggregationPath is a field that SumByParam and AvgByParam take: Name is its Firestore name, which
// they take, and Segments its path, which they query, as the SDK does not parse every name as a path.
type aggregationPath struct {
	Name     string
	Segments []string
	// Field is the name of the field in Go, such as A.B, by which the search param has it.
	Field string
}

func newAggregationPath(fi *FieldInfo) aggregationPath {
	return aggregationPath{Name: fi.FsTag, Segments: strings.Split(fi.FsTag, "."), Field: fi.Field}
}

// VectorUpdates are the fields of the update param that StrictUpdate checks: those that are vectors in Go
// and those that write to a path at which the SDK stores a vector, whatever its Firestore name, also one
// that FindNearestByParam does not take. That is the path of a vector unless another field shares it that the SDK stores instead: a
// shallower one, or one of the same depth that its firestore tag names when the vector is not named so. The
// SDK drops fields that neither rule tells apart. Another field that writes there, such as one of an
// embedded struct, is checked too.
func (p templateParameter) VectorUpdates() []*FieldInfo {
	if p.vectorField == nil {
		return nil
	}

	path, stored := p.storedVectorPaths()
	var res []*FieldInfo
	for _, fi := range p.FieldInfos {
		// The update param has no unique field and no key, as GenerateUpdateParam leaves them out.
		if fi.IsUnique || fi.IsDocumentID {
			continue
		}
		// A field that is a vector in Go takes nothing else, wherever the SDK stores it.
		if s := stored[path(fi)]; p.vectorField(fi.Field) || s != nil && p.vectorField(s.Field) {
			res = append(res, fi)
		}
	}

	return res
}

// Float32Update is whether StrictUpdate may write fi to a firestore.Vector32, which reads the numbers as
// float32: fi itself, or any field at its path, which the SDK could store there. The SDK resolves fields
// with the same name at each struct level, so that any of them is taken rather than the one that
// VectorUpdates finds.
func (p templateParameter) Float32Update(fi *FieldInfo) bool {
	if p.vectorField == nil || p.float32Field == nil {
		return false
	}
	path, _ := p.storedVectorPaths()
	key := path(fi)
	for _, other := range p.FieldInfos {
		if path(other) == key && p.float32Field(other.Field) {
			return true
		}
	}

	return false
}

// storedVectorPaths gives the path of a field, by its segments, and the field that the SDK stores at each
// path, as VectorUpdates finds them.
func (p templateParameter) storedVectorPaths() (func(fi *FieldInfo) string, map[string]*FieldInfo) {
	// The paths are compared by their segments: a name with a dot is not the path of nested fields.
	path := func(fi *FieldInfo) string {
		if p.selectedSegments != nil {
			if segments, ok := p.selectedSegments(fi.Field); ok {
				return strings.Join(segments, "\x00")
			}
		}

		return fi.FsTag
	}
	type rank struct {
		depth  int
		tagged bool
	}
	rankOf := func(fi *FieldInfo) rank {
		if p.selectedRank != nil {
			if d, tagged, ok := p.selectedRank(fi.Field); ok {
				return rank{depth: d, tagged: tagged}
			}
		}

		return rank{}
	}
	// The fields of the shallowest depth at each path, of which the SDK stores the only one, or the only one
	// that its tag names.
	shallowest := map[string][]*FieldInfo{}
	depths := map[string]int{}
	for _, fi := range p.FieldInfos {
		key, r := path(fi), rankOf(fi)
		d, seen := depths[key]
		switch {
		case !seen || r.depth < d:
			depths[key], shallowest[key] = r.depth, []*FieldInfo{fi}
		case r.depth == d:
			shallowest[key] = append(shallowest[key], fi)
		}
	}
	stored := map[string]*FieldInfo{}
	for key, fields := range shallowest {
		if len(fields) == 1 {
			stored[key] = fields[0]
			continue
		}
		var named []*FieldInfo
		for _, fi := range fields {
			if rankOf(fi).tagged {
				named = append(named, fi)
			}
		}
		if len(named) == 1 {
			stored[key] = named[0]
		}
	}

	return path, stored
}

// AggregationPaths are the NumericFields with their paths. A Firestore name of them has no dot but
// between the names of nested fields.
func (p templateParameter) AggregationPaths() []aggregationPath {
	fields := p.NumericFields()
	res := make([]aggregationPath, 0, len(fields))
	for _, fi := range fields {
		res = append(res, newAggregationPath(fi))
	}

	return res
}
