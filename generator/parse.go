package generator

import (
	"errors"
	gotypes "go/types"
	"path/filepath"
	"sort"
	"strings"

	"github.com/fatih/structtag"
	"github.com/go-generalize/go-easyparser/types"
	"github.com/go-generalize/volcago/pkg/sliceutil"
	"golang.org/x/xerrors"
)

const (
	goFileExtension = ".go"
)

// parsedStruct is a struct of the model as the parser found it, independent of the templates.
type parsedStruct struct {
	pkgName string
	// fileName is the name of the file that declares the struct, without its extension.
	fileName string
	// topLevel holds the fields of the struct itself, not of the structs nested in it, by their keys.
	// It is the map of easyparser itself, so that it is iterated as before.
	topLevel map[string]types.ObjectEntry
	// useLo tells whether a nested struct is held by a pointer.
	useLo bool
	// leftOut holds the Go paths of the restored fields that parseFields leaves out.
	leftOut map[string]bool
	// preflight tells walk that it runs as the first walk of parseFields, which stops at
	// maxRestoreDepth.
	preflight bool

	typ *types.Object
	// byFieldName is typ keyed by Go field name, nil when it is not known.
	byFieldName *types.Object
	// goStruct is the struct of typ in go/types, nil when it is not known.
	goStruct *gotypes.Struct
	// goPkg is the package of goStruct, nil when it is not known.
	goPkg *gotypes.Package
	// goNamed is the named type of goStruct, nil when it is not known.
	goNamed *gotypes.Named
}

type entryKind int

const (
	// leafEntry is a field that is not a nested struct.
	leafEntry entryKind = iota
	// badTagEntry is a field whose tag cannot be parsed, which is skipped.
	badTagEntry
)

// parsedEntry is a field of the struct, or of a struct nested in it.
type parsedEntry struct {
	kind    entryKind
	rawName string
	// rawKey and fsKey are the paths of the field in Go and in Firestore, joined with dots.
	rawKey   string
	fsKey    string
	typeName string
	rawTag   string
	tags     *structtag.Tags
	// nullableFields are the raw keys of the nested structs on the path that are held by pointers.
	nullableFields []string
	pos            string
	// nested tells whether the field belongs to a nested struct.
	nested bool
	// restored tells whether the field was lost by the parser, as it shared its JSON name, and is
	// restored.
	restored bool
}

// byFieldName is typ keyed by Go field name, goStruct is its struct in go/types and goPkg the package
// of that, each nil when it is not known.
func parseStruct(typ, byFieldName *types.Object, goStruct *gotypes.Struct, goPkg *gotypes.Package) *parsedStruct {
	ps := &parsedStruct{
		pkgName:     typ.PkgName,
		fileName:    strings.TrimSuffix(filepath.Base(typ.Position.Filename), goFileExtension),
		topLevel:    typ.Entries,
		typ:         typ,
		byFieldName: byFieldName,
		goStruct:    goStruct,
		goPkg:       goPkg,
	}

	return ps
}

// searchParamFields are the fields that SearchParam declares besides those of the struct.
var searchParamFields = map[string]bool{
	"IncludeSoftDeleted": true,
	"CursorKey":          true,
	"CursorLimit":        true,
}

// fieldID identifies a field by its Go name and the position of its declaration, which an embedded
// struct with a JSON name does not have.
func fieldID(e types.ObjectEntry) string {
	if e.Position == nil {
		return e.RawName
	}

	return e.RawName + "@" + e.Position.String()
}

// restorable returns the fields of byFieldName that obj, the struct to generate, lost because they
// shared a JSON name with another field, and that are plain: declared in the struct itself, not
// promoted from an embedded one, at a known position, the only field of their Go name, of a type the
// generator supports, not named as a field that SearchParam declares for itself, and none of a
// nested struct, a document key, a field ignored with firestore:"-", the Indexes field and a field
// with a unique or an indexer tag, which change what the repository writes and searches. Documents
// saved before have no index entries for a restored field. The others stay lost, so that every
// struct is generated as before, but for its restored fields. Fields of nested structs stay lost
// too: the params hold a nested struct in a member of an unnamed struct type, which a field added to
// it would change.
// The Go names are counted in goStruct, the struct in go/types, as go-easyparser promotes nothing
// from a struct that it is still parsing, and nothing is restored in a struct with an embedding
// cycle, whose fields depend on the order in which go-easyparser meets the types.
func restorable(obj, byFieldName *types.Object, goStruct *gotypes.Struct) []types.ObjectEntry {
	if byFieldName == nil || goStruct == nil || embeddingCycle(goStruct) {
		return nil
	}

	// keptNames covers a field promoted from a struct that byFieldName, parsed on its own, may not have
	// had the fields of yet, while a recursive reference to it was being parsed.
	kept := make(map[string]bool, len(obj.Entries))
	keptNames := make(map[string]bool, len(obj.Entries))
	for _, e := range obj.Entries {
		kept[fieldID(e)] = true
		keptNames[e.RawName] = true
	}

	names := make(map[string]int, len(byFieldName.Entries))
	countGoNames(goStruct, names, map[*gotypes.Struct]bool{})

	restored := make([]types.ObjectEntry, 0)
	for k, e := range byFieldName.Entries {
		if strings.Contains(k, ".") || e.Position == nil || kept[fieldID(e)] || keptNames[e.RawName] || names[e.RawName] != 1 || isNestedStruct(e.Type) ||
			e.RawName == indexesField || searchParamFields[e.RawName] {
			continue
		}
		if _, ok := typeKey(e.Type); !ok {
			continue
		}

		tags, err := structtag.Parse(e.RawTag)
		if err != nil || isIgnoredField(tags) {
			continue
		}
		if _, err := tags.Get("firestore_key"); err == nil {
			continue
		}
		if _, err := tags.Get("unique"); err == nil {
			continue
		}
		if _, err := tags.Get("indexer"); err == nil {
			continue
		}

		restored = append(restored, e)
	}

	sort.Slice(restored, func(i, j int) bool {
		return restored[i].FieldIndex < restored[j].FieldIndex
	})

	return restored
}

// embeddingCycle tells whether a struct embedded in st, or in the structs embedded in it, refers back
// to the struct that embeds it through the types that go-easyparser follows: exported fields,
// pointers, slices, arrays and maps, not interfaces, functions or channels. go-easyparser promotes nothing from a struct
// that it is still parsing, so the fields of such a struct depend on the order in which
// go-easyparser meets the types.
func embeddingCycle(st *gotypes.Struct) bool {
	type edge struct{ from, to *gotypes.Struct }
	var edges []edge
	members := map[*gotypes.Struct]bool{}
	var collect func(s *gotypes.Struct)
	collect = func(s *gotypes.Struct) {
		if members[s] {
			return
		}
		members[s] = true

		for i := 0; i < s.NumFields(); i++ {
			f := s.Field(i)
			if es := goStructOf(f.Type()); f.Embedded() && es != nil {
				edges = append(edges, edge{from: s, to: es})
				collect(es)
			}
		}
	}
	collect(st)

	for _, e := range edges {
		seen := map[gotypes.Type]bool{}
		var reaches func(t gotypes.Type) bool
		reaches = func(t gotypes.Type) bool {
			t = gotypes.Unalias(t)
			if seen[t] {
				return false
			}
			seen[t] = true

			switch u := t.(type) {
			case *gotypes.Named:
				return reaches(u.Underlying())
			case *gotypes.Struct:
				if u == e.from {
					return true
				}
				for i := 0; i < u.NumFields(); i++ {
					if f := u.Field(i); f.Exported() && reaches(f.Type()) {
						return true
					}
				}
			case *gotypes.Pointer:
				return reaches(u.Elem())
			case *gotypes.Slice:
				return reaches(u.Elem())
			case *gotypes.Array:
				return reaches(u.Elem())
			case *gotypes.Map:
				return reaches(u.Key()) || reaches(u.Elem())
			}

			return false
		}
		if reaches(e.to) {
			return true
		}
	}

	return false
}

// countGoNames counts the names of the fields of st and of the structs embedded in it, whatever their
// tags, as StrictUpdate takes the fields of every embedded struct as its own.
func countGoNames(st *gotypes.Struct, names map[string]int, seen map[*gotypes.Struct]bool) {
	if seen[st] {
		return
	}
	seen[st] = true

	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		names[f.Name()]++
		if s := goStructOf(f.Type()); f.Embedded() && s != nil {
			countGoNames(s, names, seen)
		}
	}
}

// goStructOf returns the struct that t holds, by value or through pointers, or nil.
func goStructOf(t gotypes.Type) *gotypes.Struct {
	seen := map[gotypes.Type]bool{}
	for !seen[t] {
		seen[t] = true
		switch u := t.Underlying().(type) {
		case *gotypes.Pointer:
			t = u.Elem()
		case *gotypes.Struct:
			return u
		default:
			return nil
		}
	}

	return nil
}

// mergeRestored puts the restored fields among the kept ones in the order they are declared, which
// the field indexes of byFieldName give, and keeps the order of the kept ones. It is false, with the
// kept fields alone, when a kept field is not found in byFieldName, which go-easyparser leaves out
// when it promotes it from a struct that it is still parsing.
func mergeRestored(kept, restored []types.ObjectEntry, byFieldName *types.Object) ([]types.ObjectEntry, bool) {
	if len(restored) == 0 {
		return kept, true
	}

	// A field of a struct embedded twice, or of two instances of a generic struct, is declared once,
	// so its position alone does not tell where it is. Among those of its type, the JSON-keyed parse
	// keeps the last, as later fields replace earlier ones of the same JSON name. Fields that line
	// directives give the same position are told apart by their tags.
	indexes := make(map[string][]types.ObjectEntry, len(byFieldName.Entries))
	for _, e := range byFieldName.Entries {
		indexes[fieldID(e)] = append(indexes[fieldID(e)], e)
	}
	indexOf := func(e types.ObjectEntry) (int, bool) {
		key, ok := typeKey(e.Type)
		if !ok {
			return 0, false
		}

		found := -1
		for _, f := range indexes[fieldID(e)] {
			if k, ok := typeKey(f.Type); ok && k == key && f.RawTag == e.RawTag && f.FieldIndex > found {
				found = f.FieldIndex
			}
		}

		return found, found >= 0
	}

	merged := make([]types.ObjectEntry, 0, len(kept)+len(restored))
	next := 0
	for _, e := range kept {
		index, ok := indexOf(e)
		if !ok {
			return kept, false
		}
		for next < len(restored) && restored[next].FieldIndex < index {
			merged = append(merged, restored[next])
			next++
		}
		merged = append(merged, e)
	}

	return append(merged, restored[next:]...), true
}

// typeKey tells types apart: the name of a struct, or the Go type of anything else. It is false for
// a type that the generator does not support, which a field replaced by another one can have.
func typeKey(t types.Type) (key string, ok bool) {
	if o := nestedObject(t); o != nil {
		return o.Name, true
	}

	defer func() {
		if recover() != nil {
			key, ok = "", false
		}
	}()

	return getGoTypeFromEPTypes(t), true
}

// nestedObject returns the struct that t holds, by value or by pointer, or nil.
func nestedObject(t types.Type) *types.Object {
	switch t := t.(type) {
	case *types.Object:
		return t
	case *types.Nullable:
		o, _ := t.Inner.(*types.Object)
		return o
	}

	return nil
}

// restoring tells whether a field of the struct is to be restored, which walk would merge.
func (ps *parsedStruct) restoring() (ok bool) {
	// A type that the generator does not support panics here as it does in walk, which reports it.
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	restored := restorable(ps.typ, ps.byFieldName, ps.goStruct)
	if len(restored) == 0 {
		return false
	}
	entries := make([]types.ObjectEntry, 0, len(ps.typ.Entries))
	for _, e := range ps.typ.Entries {
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].FieldIndex < entries[j].FieldIndex
	})
	_, ok = mergeRestored(entries, restored, ps.byFieldName)

	return ok
}

// maxRestoreDepth is the depth of nested structs from which nothing is restored in a model. The first
// walk of parseFields goes past the errors of visit, so a struct that refers to itself, which visit
// would stop at with an error, would make it descend for ever.
const maxRestoreDepth = 64

// errTooDeep stops the first walk of parseFields before a nested struct at maxRestoreDepth.
var errTooDeep = xerrors.New("nested structs too deep to restore fields in")

// parseFields walks the struct and the structs nested in it, and calls visit with each field that is
// not a nested struct, in order. It stops at the first error of visit and returns it, wrapped with
// the names of the fields that hold the nested structs around the field.
//
// A restored field is left out when another field has its Go path or one below it, and when it comes
// between two fields of a nested struct: two nested structs of different types with the same path
// share their fields in the generated params, which declare the path again when a field of another
// path comes between them.
func (ps *parsedStruct) parseFields(visit func(parsedEntry) error) error {
	if !ps.restoring() {
		return ps.walk("", "", ps.typ, nil, nil, []string{}, visit)
	}

	// The first walk only collects the paths. It goes on past the fields that visit would stop at, up
	// to one that cannot be walked, which the second walk then stops before or panics at as well.
	kept := map[string]bool{}
	restored := map[string]int{}
	var order []parsedEntry
	tooDeep := false
	func() {
		ps.preflight = true
		defer func() {
			ps.preflight = false
			_ = recover()
		}()
		err := ps.walk("", "", ps.typ, ps.byFieldName, ps.goStruct, []string{}, func(e parsedEntry) error {
			// An ignored field is in no generated param, and a model can have very many of them.
			if e.kind != leafEntry || (!e.restored && isIgnoredField(e.tags)) {
				return nil
			}
			if e.restored {
				restored[e.rawKey]++
			} else {
				kept[e.rawKey] = true
			}
			order = append(order, e)
			return nil
		})
		tooDeep = errors.Is(err, errTooDeep)
	}()
	if tooDeep {
		return ps.walk("", "", ps.typ, nil, nil, []string{}, visit)
	}

	// first and last hold the positions in order of the first and the last kept field below each
	// path, between which a restored field of another path would split the fields of the path.
	first := map[string]int{}
	last := map[string]int{}
	for i, e := range order {
		if e.restored {
			continue
		}
		for _, p := range parentPaths(e.rawKey) {
			if _, ok := first[p]; !ok {
				first[p] = i
			}
			last[p] = i
		}
	}

	// above holds the paths of the nested structs around the kept fields.
	above := map[string]bool{}
	for k := range kept {
		for _, p := range parentPaths(k) {
			above[p] = true
		}
	}

	ps.leftOut = map[string]bool{}
	for k, n := range restored {
		if n > 1 || kept[k] || above[k] {
			ps.leftOut[k] = true
		}
	}
	for i, e := range order {
		if !e.restored {
			continue
		}
		for p, f := range first {
			if f < i && i < last[p] && !strings.HasPrefix(e.rawKey, p+".") {
				ps.leftOut[e.rawKey] = true
			}
		}
	}

	// Whatever the checks above miss, the restored fields must not declare a name twice in the
	// generated params where the kept fields alone do not.
	var keptKeys, finalKeys []string
	for _, e := range order {
		if !e.restored {
			keptKeys = append(keptKeys, e.rawKey)
		}
		if !e.restored || !ps.leftOut[e.rawKey] {
			finalKeys = append(finalKeys, e.rawKey)
		}
	}
	before := redeclared(keptKeys)
	for k := range redeclared(finalKeys) {
		if !before[k] {
			for r := range restored {
				ps.leftOut[r] = true
			}
			break
		}
	}

	return ps.walk("", "", ps.typ, ps.byFieldName, ps.goStruct, []string{}, visit)
}

// redeclared returns the Go paths that the params generated for the fields at the Go paths keys, in
// order, declare twice in one struct. The params declare a struct for each run of fields under a
// path, as GenerateUpdateParam and GenerateSearchParam do.
func redeclared(keys []string) map[string]bool {
	dups := map[string]bool{}
	type frame struct {
		path     string
		declared map[string]bool
	}
	stack := []frame{{declared: map[string]bool{}}}
	declare := func(name string) {
		top := stack[len(stack)-1]
		path := strings.Join(sliceutil.RemoveEmpty([]string{top.path, name}), ".")
		if top.declared[name] {
			dups[path] = true
		}
		top.declared[name] = true
	}

	var layers []string
	for _, key := range keys {
		split := strings.Split(key, ".")
		common := 0
		for common < len(split)-1 && common < len(layers) && split[common] == layers[common] {
			common++
		}
		stack = stack[:common+1]
		for i := common; i < len(split)-1; i++ {
			declare(split[i])
			stack = append(stack, frame{path: strings.Join(split[:i+1], "."), declared: map[string]bool{}})
		}
		layers = split[:len(split)-1]
		declare(split[len(split)-1])
	}

	return dups
}

// parentPaths returns the paths above the Go path key, such as A and A.B for A.B.C.
func parentPaths(key string) []string {
	var paths []string
	for i := strings.Index(key, "."); i >= 0; {
		paths = append(paths, key[:i])
		j := strings.Index(key[i+1:], ".")
		if j < 0 {
			break
		}
		i += j + 1
	}

	return paths
}

// byFieldName is obj keyed by Go field name and goStruct is its struct in go/types, each nil when it
// is not known or obj is a nested struct. The fields restored from byFieldName are put among the
// others.
func (ps *parsedStruct) walk(rawKey, fsKey string, obj, byFieldName *types.Object, goStruct *gotypes.Struct, nullableFields []string, visit func(parsedEntry) error) error {
	entries := make([]types.ObjectEntry, 0, len(obj.Entries))
	for _, e := range obj.Entries {
		entries = append(entries, e)
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].FieldIndex < entries[j].FieldIndex
	})

	restored := restorable(obj, byFieldName, goStruct)
	entries, ok := mergeRestored(entries, restored, byFieldName)
	isRestored := make(map[string]bool, len(restored))
	for _, e := range restored {
		isRestored[fieldID(e)] = ok
	}

	for _, e := range entries {
		// go-easyparser gives no position to an embedded field that it does not promote: one with a
		// name in its json tag, "-" included, a pointer, or a type that it does not parse as a struct,
		// such as time.Time. It reports the field as a named one, while the Firestore SDK ignores the
		// json tag, flattens an embedded struct or pointer to one, and stores another type under its
		// type name. None of these is supported, even when firestore:"-" leaves the field out: the meta
		// fields are detected from the same named field before the walk.
		if e.Position == nil {
			return xerrors.Errorf("embedded field %s is not supported: only a struct embedded by value, with no name in its json tag (not even \"-\"), can be generated", e.RawName)
		}

		typeName := getGoTypeFromEPTypes(e.Type)
		pos := e.Position.String()

		fieldRawKey := strings.Join(sliceutil.RemoveEmpty([]string{rawKey, e.RawName}), ".")
		if isRestored[fieldID(e)] && ps.leftOut[fieldRawKey] {
			continue
		}

		tags, err := structtag.Parse(e.RawTag)
		if err != nil {
			if err := visit(parsedEntry{
				kind:    badTagEntry,
				rawName: e.RawName,
				rawTag:  e.RawTag,
				pos:     pos,
				nested:  rawKey != "",
			}); err != nil {
				return err
			}
			continue
		}

		fsTag, fsTagErr := tags.Get("firestore")
		fieldFsKey := func() string {
			if fsTagErr != nil || fsTag.Name == "" {
				return strings.Join(sliceutil.RemoveEmpty([]string{fsKey, e.RawName}), ".")
			}
			return strings.Join(sliceutil.RemoveEmpty([]string{fsKey, fsTag.Name}), ".")
		}()

		if isNestedStruct(e.Type) {
			isNullable := false
			var o *types.Object
			switch entry := e.Type.(type) {
			case *types.Object:
				o = entry
			case *types.Nullable:
				o = entry.Inner.(*types.Object)
				isNullable = true
			default:
				panic("unreachable")
			}

			if isNullable {
				ps.useLo = true
				nullableFields = append(nullableFields, fieldRawKey)
			}

			if ps.preflight && strings.Count(fieldRawKey, ".") >= maxRestoreDepth {
				return errTooDeep
			}
			if err := ps.walk(fieldRawKey, fieldFsKey, o, nil, nil, nullableFields, visit); err != nil {
				return xerrors.Errorf("failed to parse %s: %w", e.RawName, err)
			}
			continue
		}

		if err := visit(parsedEntry{
			kind:           leafEntry,
			rawName:        e.RawName,
			rawKey:         fieldRawKey,
			fsKey:          fieldFsKey,
			typeName:       typeName,
			rawTag:         e.RawTag,
			tags:           tags,
			nullableFields: nullableFields,
			pos:            pos,
			nested:         rawKey != "",
			restored:       isRestored[fieldID(e)],
		}); err != nil {
			return err
		}
	}

	return nil
}
