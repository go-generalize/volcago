package generator

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/fatih/structtag"
	"golang.org/x/xerrors"
)

var (
	valueCheck = regexp.MustCompile("^[0-9a-zA-Z_]+$")
)

// defaultUniqueCollectionName is the collection that unique_gen.go names.
const defaultUniqueCollectionName = "Unique"

// validateCollectionID checks name against the rules of Firestore for the ID of a collection:
// https://cloud.google.com/firestore/quotas#collections_documents_and_fields
func validateCollectionID(name string) error {
	switch {
	case name == "":
		return xerrors.New("it is empty")
	case !utf8.ValidString(name):
		return xerrors.New("it is not valid UTF-8")
	case len(name) > 1500:
		return xerrors.New("it is longer than 1500 bytes")
	case strings.Contains(name, "/"):
		return xerrors.New("it contains a slash")
	case name == "." || name == "..":
		return xerrors.New("it is . or ..")
	case len(name) >= 4 && strings.HasPrefix(name, "__") && strings.HasSuffix(name, "__"):
		return xerrors.New("it matches __.*__, which Firestore reserves")
	}

	return nil
}

func validateFirestoreTag(tags *structtag.Tags) (string, error) {
	fsTag, err := tags.Get("firestore")
	if err != nil {
		return "", nil
	}

	tag := strings.Split(fsTag.Value(), ",")[0]
	if !valueCheck.MatchString(tag) {
		return "", xerrors.New("key field for firestore should have other than blanks and symbols tag")
	}

	if unicode.IsDigit(rune(tag[0])) {
		return "", xerrors.New("key field for firestore should have indexerPrefix other than numbers required")
	}

	return tag, nil
}
