package edge

//go:generate volcago -disable-meta CursorNamed

// CursorNamed has fields named as the cursor options of SearchParam: its params keep them as filters,
// as generated before the options were added, and do without the options.
type CursorNamed struct {
	ID              string `firestore:"-" firestore_key:""`
	CursorBefore    string `firestore:"cursorBefore"`
	CursorExclusive bool   `firestore:"cursorExclusive"`
}
