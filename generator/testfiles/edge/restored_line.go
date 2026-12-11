package edge

//go:generate volcago RestoredLine

// RestoredLine embeds two structs whose Value fields line directives give the same position. R,
// which shares its JSON name with S, is restored after the Value of RestoredLineEarly, which is
// generated; the Value of RestoredLineLate is ignored.
type RestoredLine struct {
	ID string `firestore:"-" firestore_key:""`
	RestoredLineEarly
	R string `json:"-"`
	RestoredLineLate
	S string `json:"-"`
}

// RestoredLineEarly has a Value.
type RestoredLineEarly struct {
//line restored_line_value.go:1
	Value string `json:"early"`
}

// RestoredLineLate has a Value, ignored.
type RestoredLineLate struct {
//line restored_line_value.go:1
	Value string `json:"late" firestore:"-"`
}
