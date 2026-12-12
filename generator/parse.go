package generator

import (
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
	// walks counts the walks of the structs at each Go path.
	walks map[string]int

	typ *types.Object
	// byFieldName is typ keyed by Go field name, nil when it is not known.
	byFieldName *types.Object
	// goStruct is the struct of typ in go/types, nil when it is not known, and goPkg its package.
	goStruct *gotypes.Struct
	goPkg    *gotypes.Package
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

// byFieldName is typ keyed by Go field name and goStruct is its struct in go/types, each nil when it
// is not known, and goPkg is the package of goStruct.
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

// restorable returns the fields of byFieldName that obj lost because they shared a JSON name with
// another field, and that are plain: declared in the struct itself, not promoted from an embedded
// one, at a known position, the only field of their Go name, of a type the generator supports, and
// none of a nested struct, a document key, a field ignored with firestore:"-", the Indexes field and
// a field with a unique or an indexer tag, which change what the repository writes and searches. Documents saved before have no index entries for a restored field. The others stay lost, so
// that every struct is generated as before, but for its restored fields.
// At the top level, the names of the fields that SearchParam declares for itself are not restored.
// The Go names are counted in goStruct, the struct in go/types, as go-easyparser promotes nothing
// from a struct that it is still parsing, and nothing is restored in a struct with an embedding
// cycle, whose fields depend on the order in which go-easyparser meets the types.
func restorable(obj, byFieldName *types.Object, goStruct *gotypes.Struct, top bool) []types.ObjectEntry {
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
			e.RawName == indexesField || top && searchParamFields[e.RawName] {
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

// goTypeName returns the name of the struct that t holds, as go-easyparser names it: a named struct
// type of pkg, the package of the struct to generate, has its name, and any other struct, even
// through a named pointer type, has none.
func goTypeName(t gotypes.Type, pkg *gotypes.Package) string {
	seen := map[*gotypes.Named]bool{}
	for {
		switch u := gotypes.Unalias(t).(type) {
		case *gotypes.Pointer:
			t = u.Elem()
		case *gotypes.Named:
			if _, ok := u.Underlying().(*gotypes.Struct); ok {
				if u.Obj().Pkg() != pkg {
					return ""
				}

				return u.String()
			}
			if seen[u] {
				return ""
			}
			seen[u] = true
			t = u.Underlying()
		default:
			return ""
		}
	}
}

// nestedGoStruct returns the struct in go/types of the field name of st or of a struct embedded in
// it that holds a struct with the name typeName in goTypeName, or nil when there is not exactly one
// such field.
func nestedGoStruct(st *gotypes.Struct, pkg *gotypes.Package, name, typeName string) *gotypes.Struct {
	if st == nil {
		return nil
	}

	var found []*gotypes.Var
	seen := map[*gotypes.Struct]bool{}
	var find func(st *gotypes.Struct)
	find = func(st *gotypes.Struct) {
		if seen[st] {
			return
		}
		seen[st] = true

		for i := 0; i < st.NumFields(); i++ {
			f := st.Field(i)
			if f.Name() == name && goStructOf(f.Type()) != nil && goTypeName(f.Type(), pkg) == typeName {
				found = append(found, f)
			}
			if s := goStructOf(f.Type()); f.Embedded() && s != nil {
				find(s)
			}
		}
	}
	find(st)

	if len(found) != 1 {
		return nil
	}

	return goStructOf(found[0].Type())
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

// nestedByFieldName returns the nested struct o that the field e of obj holds, from byFieldName, the
// same struct keyed by Go field name. It is nil when it is not known for certain: the fields of two
// instances of a generic struct have the same position, so the struct must be the only match.
func nestedByFieldName(e types.ObjectEntry, o, byFieldName *types.Object) *types.Object {
	if byFieldName == nil || e.Position == nil {
		return nil
	}

	var found *types.Object
	for _, f := range byFieldName.Entries {
		if f.Position == nil || fieldID(f) != fieldID(e) {
			continue
		}

		n := nestedObject(f.Type)
		if n == nil || n.Name != o.Name {
			continue
		}
		if found != nil {
			return nil
		}
		found = n
	}

	return found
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

// parseFields walks the struct and the structs nested in it, and calls visit with each field that is
// not a nested struct, in order. It stops at the first error of visit and returns it, wrapped with
// the names of the fields that hold the nested structs around the field.
//
// A restored field is left out when another field, restored or not, has its Go path, or one above or
// below it, when it is in a struct at a Go path that another struct has, and when it comes between
// two fields of a struct that it is not in: two nested structs of different types with the same
// path share their fields in the generated params, which declare the path again when a field of
// another path comes between them.
func (ps *parsedStruct) parseFields(visit func(parsedEntry) error) error {
	// The first walk only collects the paths. It goes on past the fields that visit would stop at, up
	// to one that cannot be walked, which the second walk then stops before or panics at as well.
	kept := map[string]bool{}
	restored := map[string]int{}
	var order []parsedEntry
	ps.walks = map[string]int{}
	func() {
		defer func() { _ = recover() }()
		_ = ps.walk("", "", ps.typ, ps.byFieldName, ps.goStruct, []string{}, func(e parsedEntry) error {
			if e.kind != leafEntry {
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
	}()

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

	// above holds the paths of the nested structs around the fields.
	above := map[string]bool{}
	for _, keys := range []map[string]bool{kept, keysOf(restored)} {
		for k := range keys {
			for _, p := range parentPaths(k) {
				above[p] = true
			}
		}
	}

	ps.leftOut = map[string]bool{}
	for k, n := range restored {
		if n > 1 || kept[k] || above[k] {
			ps.leftOut[k] = true
			continue
		}
		for _, p := range parentPaths(k) {
			if kept[p] || restored[p] > 0 || ps.walks[p] > 1 {
				ps.leftOut[k] = true
			}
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

// keysOf returns the keys of m.
func keysOf(m map[string]int) map[string]bool {
	keys := make(map[string]bool, len(m))
	for k := range m {
		keys[k] = true
	}

	return keys
}

// byFieldName is obj keyed by Go field name and goStruct is its struct in go/types, each nil when it
// is not known. The fields restored from byFieldName are put among the others.
func (ps *parsedStruct) walk(rawKey, fsKey string, obj, byFieldName *types.Object, goStruct *gotypes.Struct, nullableFields []string, visit func(parsedEntry) error) error {
	if ps.walks != nil {
		ps.walks[rawKey]++
	}

	entries := make([]types.ObjectEntry, 0, len(obj.Entries))
	for _, e := range obj.Entries {
		entries = append(entries, e)
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].FieldIndex < entries[j].FieldIndex
	})

	restored := restorable(obj, byFieldName, goStruct, rawKey == "")
	entries, ok := mergeRestored(entries, restored, byFieldName)
	isRestored := make(map[string]bool, len(restored))
	for _, e := range restored {
		isRestored[fieldID(e)] = ok
	}

	for _, e := range entries {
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

			if err := ps.walk(fieldRawKey, fieldFsKey, o, nestedByFieldName(e, o, byFieldName), nestedGoStruct(goStruct, ps.goPkg, e.RawName, o.Name), nullableFields, visit); err != nil {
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
