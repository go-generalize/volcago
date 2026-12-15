package generator

import (
	"bytes"
	"fmt"
	"strings"
	"text/template"

	"github.com/go-utils/cont"
	"github.com/go-utils/plural"
	"github.com/iancoleman/strcase"
	"github.com/samber/lo"
)

// funcMap returns the functions of the templates.
func funcMap() template.FuncMap {
	return template.FuncMap{
		// AmbiguousPath is whether the search filters fieldInfo by a path other than the one that the
		// Firestore SDK stores it at: a map field under a struct is filtered by its Firestore name as
		// one segment, and the dot of a name such as "a.b" is read as a separator.
		"AmbiguousPath": func(fieldInfo *FieldInfo, isMap bool) bool {
			if isMap {
				return strings.Contains(fieldInfo.Field, ".")
			}

			return strings.Count(fieldInfo.FsTag, ".") != strings.Count(fieldInfo.Field, ".")
		},
		"Parse": func(fieldType string) string {
			fieldType = strings.TrimPrefix(fieldType, "[]")
			fn := "Int"
			switch fieldType {
			case typeInt:
			case typeInt64:
				fn = "Int64"
			case typeFloat64:
				fn = "Float64"
			case typeString:
				fn = "String"
			case typeBool:
				fn = "Bool"
			default:
				panic("invalid types")
			}
			return fn
		},
		"HasSuffix": func(s, suffix string) bool {
			return strings.HasSuffix(s, suffix)
		},
		"HasSlice": func(types string) bool {
			return strings.HasPrefix(types, "[]")
		},
		"HasMap": func(types string) bool {
			return strings.HasPrefix(types, typeMap)
		},
		"PrimitiveMap": func(types string) string {
			fieldType := strings.TrimPrefix(types, typeMap)
			switch fieldType {
			case typeInt, typeInt64, typeFloat64, typeString, typeBool:
				return types
			default:
				return typeInterfaceMap
			}
		},
		"PluralForm": func(word string) string {
			return plural.Convert(word)
		},
		"IndexerInfo": func(fieldInfo *FieldInfo) (comment string) {
			if fieldInfo.IndexerTag == "" {
				return
			}
			comment += fmt.Sprintf(`// The value of the "indexer" tag = "%s"`, fieldInfo.IndexerTag)
			items := make([]string, 0)
			for _, index := range fieldInfo.Indexes {
				if !index.Use {
					continue
				}
				if !cont.Contains(items, index.Method) {
					items = append(items, index.Method)
				}
			}
			if len(items) > 3 {
				comment += "\n\t\t\t// "
				comment += strings.Join(items, "/")
				comment += " is valid."
			}
			return
		},
		"GenerateUpdateParam": func(fis []*FieldInfo) string {
			buf := bytes.Buffer{}

			layers := make([]string, 0)
			for _, f := range fis {
				if f.IsUnique || f.IsDocumentID {
					continue
				}

				split := strings.Split(f.Field, ".")

				common := 0
				for common < len(split)-1 &&
					common < len(layers) &&
					split[common] == layers[common] {
					common++
				}

				for i := len(layers) - 1; i >= common; i-- {
					buf.WriteString("}\n")
				}
				for i := common; i < len(split)-1; i++ {
					fmt.Fprintf(&buf, "%s struct {\n", split[i])
				}
				layers = split[:len(split)-1]

				fmt.Fprintf(&buf, "%s interface{}\n", split[len(split)-1])
			}

			for i := len(layers) - 1; i >= 0; i-- {
				buf.WriteString("}\n")
			}

			return buf.String()
		},
		"GenerateSearchParam": func(fis []*FieldInfo) string {
			buf := bytes.Buffer{}

			layers := make([]string, 0)
			for _, f := range fis {
				split := strings.Split(f.Field, ".")

				common := 0
				for common < len(split)-1 &&
					common < len(layers) &&
					split[common] == layers[common] {
					common++
				}

				for i := len(layers) - 1; i >= common; i-- {
					buf.WriteString("}\n")
				}
				for i := common; i < len(split)-1; i++ {
					fmt.Fprintf(&buf, "%s struct {\n", split[i])
				}
				layers = split[:len(split)-1]

				fmt.Fprintf(&buf, "%s *QueryChainer\n", split[len(split)-1])
			}

			for i := len(layers) - 1; i >= 0; i-- {
				buf.WriteString("}\n")
			}

			return buf.String()
		},
		"LookUpFieldByName": func(fieldInfos []*FieldInfo, name string) *FieldInfo {
			for _, fi := range fieldInfos {
				if fi.Field == name {
					return fi
				}
			}

			return nil
		},
		"FieldValue": func(variableName string, fieldInfo *FieldInfo) string {
			names := strings.Split(fieldInfo.Field, ".")
			s := ""
			for i, name := range names {
				if i == 0 {
					s = fmt.Sprintf("%s.%s", variableName, name)
				} else {
					s = fmt.Sprintf("%s.%s", s, name)
				}
				if lo.Contains(fieldInfo.NullableFields, strings.Join(names[:i+1], ".")) {
					s = fmt.Sprintf("lo.FromPtr(%s)", s)
				}
			}
			return s
		},
		"ToLower": func(s string) string {
			return strings.ToLower(s)
		},
		"ToCamel": func(s string) string {
			return strcase.ToCamel(s)
		},
		"ToLowerCamel": func(s string) string {
			return strcase.ToLowerCamel(s)
		},
	}
}
