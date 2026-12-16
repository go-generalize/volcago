package edge

import "cloud.google.com/go/firestore"

//api-compat:since v1.17.0
//go:generate volcago -disable-meta -vector-search CursorNamedVector

// CursorNamedVector has fields named as the cursor options of SearchParam, as CursorNamed has, and a vector
// to search by: FindNearestByParam does without the options too.
type CursorNamedVector struct {
	ID              string             `firestore:"-"               firestore_key:""`
	CursorBefore    string             `firestore:"cursorBefore"`
	CursorExclusive bool               `firestore:"cursorExclusive"`
	Embed           firestore.Vector32 `firestore:"embed"`
}
