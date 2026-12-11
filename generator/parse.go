package generator

import (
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

	typ *types.Object
	// visiting holds the names of the structs that walk is in.
	visiting map[string]bool
	// legacyKeys are the raw keys of the fields that were generated before KeyByFieldName, when the
	// fields that shared a JSON name were lost. Nil when they are not known.
	legacyKeys map[string]bool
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
	// recovered tells whether the field was lost before KeyByFieldName, as it shared its JSON name.
	recovered bool
}

// parseStruct reads the name, the file and the fields of typ itself. parseFields reads the rest.
// legacy is the struct keyed by JSON name, nil when it is not known.
func parseStruct(typ, legacy *types.Object) *parsedStruct {
	ps := &parsedStruct{
		pkgName:  typ.PkgName,
		fileName: strings.TrimSuffix(filepath.Base(typ.Position.Filename), goFileExtension),
		topLevel: typ.Entries,
		typ:      typ,
	}

	if legacy != nil {
		ps.legacyKeys = make(map[string]bool)
		addRawKeys(ps.legacyKeys, "", legacy, map[string]bool{legacy.Name: true})
	}

	return ps
}

// addRawKeys adds the raw keys of the fields of obj and of the structs nested in it, as walk makes
// them, to keys. It does not enter again the structs in visiting, the ones it is already in.
func addRawKeys(keys map[string]bool, rawKey string, obj *types.Object, visiting map[string]bool) {
	for _, e := range obj.Entries {
		fieldRawKey := strings.Join(sliceutil.RemoveEmpty([]string{rawKey, e.RawName}), ".")
		keys[fieldRawKey] = true

		o := nestedObject(e.Type)
		if o == nil || o.Name != "" && visiting[o.Name] {
			continue
		}

		if o.Name != "" {
			visiting[o.Name] = true
		}
		addRawKeys(keys, fieldRawKey, o, visiting)
		delete(visiting, o.Name)
	}
}

// nestedObject returns the struct that t holds, by value or by pointer, or nil when t is not a
// nested struct.
func nestedObject(t types.Type) *types.Object {
	if !isNestedStruct(t) {
		return nil
	}

	switch t := t.(type) {
	case *types.Object:
		return t
	case *types.Nullable:
		o, _ := t.Inner.(*types.Object)
		return o
	}

	return nil
}

// namedField is a field of a struct, under its key in the struct, to compare with the fields of the
// same name.
type namedField struct {
	key   string
	entry types.ObjectEntry
	// updated tells whether the field is updated: neither ignored nor the document key.
	updated, documentKey bool
}

// selectField returns the field that Go selects among fields, which have the same Go name, or nil
// when it selects none, and whether they can be generated together: none of them is updated, and
// when a document key is among them, the field Go selects is a document key.
func selectField(fields []namedField) (*namedField, bool) {
	var top *namedField
	shallowest, atShallowest, hasKey := -1, 0, false
	for i := range fields {
		f := &fields[i]
		if f.updated {
			return nil, false
		}
		hasKey = hasKey || f.documentKey

		d := strings.Count(f.key, ".")
		switch {
		case shallowest < 0 || d < shallowest:
			top, shallowest, atShallowest = f, d, 1
		case d == shallowest:
			atShallowest++
		}
	}

	if atShallowest > 1 {
		return nil, !hasKey
	}

	return top, !hasKey || top.documentKey
}

// parseFields walks the struct and the structs nested in it, and calls visit with each field that is
// not a nested struct, in order. It stops at the first error of visit and returns it, wrapped with
// the names of the fields that hold the nested structs around the field.
func (ps *parsedStruct) parseFields(visit func(parsedEntry) error) error {
	ps.visiting = map[string]bool{ps.typ.Name: true}

	return ps.walk("", "", ps.typ, []string{}, visit)
}

func (ps *parsedStruct) walk(rawKey, fsKey string, obj *types.Object, nullableFields []string, visit func(parsedEntry) error) error {
	// A field promoted from an embedded struct is keyed by its path, such as Meta.ID. The generated
	// code names the fields by their Go names, and updates them by name at run time, so two fields
	// of the same name cannot be generated. Fields ignored with firestore:"-" and the document key
	// are not updated, so they may share a name; only the one Go selects is generated. The
	// generated code reads the document key by its name, so it must be the one Go selects.
	keys := make([]string, 0, len(obj.Entries))
	for k := range obj.Entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	byName := make(map[string][]namedField, len(keys))
	names := make([]string, 0, len(keys))
	for _, k := range keys {
		e := obj.Entries[k]
		this := namedField{key: k, entry: e, updated: true}
		if tags, err := structtag.Parse(e.RawTag); err == nil {
			_, keyErr := tags.Get("firestore_key")
			this.documentKey = keyErr == nil
			this.updated = !this.documentKey && !isIgnoredField(tags)
		}

		if _, ok := byName[e.RawName]; !ok {
			names = append(names, e.RawName)
		}
		byName[e.RawName] = append(byName[e.RawName], this)
	}

	entries := make([]types.ObjectEntry, 0, len(keys))
	for _, name := range names {
		fields := byName[name]
		if len(fields) == 1 {
			entries = append(entries, fields[0].entry)
			continue
		}

		selected, ok := selectField(fields)
		if !ok {
			return xerrors.Errorf("fields with the same name cannot be used: %s and %s", fields[0].key, fields[1].key)
		}
		if selected != nil {
			entries = append(entries, selected.entry)
		}
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].FieldIndex < entries[j].FieldIndex
	})

	for _, e := range entries {
		typeName := getGoTypeFromEPTypes(e.Type)
		pos := e.Position.String()

		fieldRawKey := strings.Join(sliceutil.RemoveEmpty([]string{rawKey, e.RawName}), ".")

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

		// An anonymous struct has no name, and cannot hold itself.
		if o := nestedObject(e.Type); o != nil && o.Name != "" && ps.visiting[o.Name] {
			// Walking it again would not end. An ignored field is left out as it would be.
			if isIgnoredField(tags) {
				continue
			}

			return xerrors.Errorf("%s: %s holds the struct %s around it, which is not supported", pos, e.RawName, o.Name)
		}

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

			if o.Name != "" {
				ps.visiting[o.Name] = true
			}
			err := ps.walk(fieldRawKey, fieldFsKey, o, nullableFields, visit)
			delete(ps.visiting, o.Name)
			if err != nil {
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
			recovered:      ps.legacyKeys != nil && !ps.legacyKeys[fieldRawKey],
		}); err != nil {
			return err
		}
	}

	return nil
}
