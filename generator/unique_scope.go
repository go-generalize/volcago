package generator

import (
	gotypes "go/types"
	"reflect"
	"strings"

	"golang.org/x/xerrors"
)

const (
	uniqueTag      = "unique"
	uniqueScopeTag = "unique_scope"
	// uniqueScopeParent is the only value of uniqueScopeTag: the field is unique among the documents of
	// the collection under one parent document. The template unique.go.tmpl reads it too.
	uniqueScopeParent = "parent"
)

// hasUniqueParentScope tells whether st, a model, has a field that is unique within its parent. It
// reads the fields that the generated code finds by reflection, those of st and of the structs
// embedded in it, in go/types: the parser leaves out one of two fields with the same JSON name. It
// returns an error for a tag that would not take effect.
func hasUniqueParentScope(st *gotypes.Struct, subcollection bool) (bool, error) {
	found := false
	type visit struct {
		st     *gotypes.Struct
		nested bool
	}
	seen := map[visit]bool{}

	var walk func(s *gotypes.Struct, path string, nested bool) error
	walk = func(s *gotypes.Struct, path string, nested bool) error {
		if seen[visit{s, nested}] {
			return nil
		}
		seen[visit{s, nested}] = true

		for i := 0; i < s.NumFields(); i++ {
			f, tag := s.Field(i), reflect.StructTag(s.Tag(i))
			name := path + f.Name()
			inner := goStructOf(f.Type())
			scope, scoped := tag.Lookup(uniqueScopeTag)

			if scoped && f.Embedded() {
				return xerrors.Errorf("%s: unique_scope is not supported on an embedded field: add it to the fields of its struct", name)
			}
			if inner != nil && f.Embedded() {
				if err := walk(inner, name+".", nested); err != nil {
					return err
				}
				continue
			}

			if scoped {
				if err := checkUniqueScope(f.Type(), tag, scope, nested, subcollection); err != nil {
					return xerrors.Errorf("%s: %w", name, err)
				}
				found = true
			}

			if inner != nil && f.Exported() && strings.Split(tag.Get("firestore"), ",")[0] != "-" {
				if err := walk(inner, name+".", true); err != nil {
					return err
				}
			}
		}

		return nil
	}

	err := walk(st, "", false)

	return found, err
}

// checkUniqueScope returns an error when the tag of a field, whose unique_scope is scope, does not take effect.
func checkUniqueScope(typ gotypes.Type, tag reflect.StructTag, scope string, nested, subcollection bool) error {
	if scope != uniqueScopeParent {
		return xerrors.Errorf("unique_scope takes only %q, not %q", uniqueScopeParent, scope)
	}
	if _, ok := tag.Lookup(uniqueTag); !ok {
		return xerrors.New("unique_scope needs the unique tag")
	}
	// As the generated code reads it, by its kind.
	if b, ok := typ.Underlying().(*gotypes.Basic); !ok || b.Kind() != gotypes.String {
		return xerrors.New("unique_scope needs a string")
	}
	if nested {
		return xerrors.New("unique_scope is not supported in a nested struct, whose fields the unique constraints do not cover")
	}
	if !subcollection {
		return xerrors.Errorf("unique_scope:%q needs -sub-collection, as the documents of a top-level collection have no parent", uniqueScopeParent)
	}

	return nil
}
