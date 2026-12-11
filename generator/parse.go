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
		addRawKeys(ps.legacyKeys, "", legacy)
	}

	return ps
}

// addRawKeys adds the raw keys of the fields of obj and of the structs nested in it, as walk makes
// them, to keys.
func addRawKeys(keys map[string]bool, rawKey string, obj *types.Object) {
	for _, e := range obj.Entries {
		fieldRawKey := strings.Join(sliceutil.RemoveEmpty([]string{rawKey, e.RawName}), ".")
		keys[fieldRawKey] = true

		switch t := e.Type.(type) {
		case *types.Object:
			if isNestedStruct(t) {
				addRawKeys(keys, fieldRawKey, t)
			}
		case *types.Nullable:
			if o, ok := t.Inner.(*types.Object); ok && isNestedStruct(t) {
				addRawKeys(keys, fieldRawKey, o)
			}
		}
	}
}

// parseFields walks the struct and the structs nested in it, and calls visit with each field that is
// not a nested struct, in order. It stops at the first error of visit and returns it, wrapped with
// the names of the fields that hold the nested structs around the field.
func (ps *parsedStruct) parseFields(visit func(parsedEntry) error) error {
	return ps.walk("", "", ps.typ, []string{}, visit)
}

func (ps *parsedStruct) walk(rawKey, fsKey string, obj *types.Object, nullableFields []string, visit func(parsedEntry) error) error {
	// A field promoted from an embedded struct is keyed by its path, such as Meta.ID. The generated
	// code names the fields by their Go names, and updates them by name at run time, so two fields
	// of the same name cannot be generated, unless both are ignored with firestore:"-".
	keys := make([]string, 0, len(obj.Entries))
	for k := range obj.Entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	type named struct {
		key     string
		ignored bool
	}
	byName := make(map[string]named, len(keys))
	entries := make([]types.ObjectEntry, 0, len(keys))
	for _, k := range keys {
		e := obj.Entries[k]
		tags, err := structtag.Parse(e.RawTag)
		ignored := err == nil && isIgnoredField(tags)
		if other, ok := byName[e.RawName]; ok && (!ignored || !other.ignored) {
			return xerrors.Errorf("fields with the same name cannot be used: %s and %s", other.key, k)
		} else if !ok || !ignored {
			byName[e.RawName] = named{key: k, ignored: ignored}
		}
		entries = append(entries, e)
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

			if err := ps.walk(fieldRawKey, fieldFsKey, o, nullableFields, visit); err != nil {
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
