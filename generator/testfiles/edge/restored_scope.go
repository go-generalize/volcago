package edge

//api-compat:since v1.15.0
//go:generate volcago -json-colliding-fields RestoredScope

// RestoredScope has Secret, which is promoted from an ignored struct and is not restored, and A_B,
// which is restored and whose label constants would have the names of those of A.B. CursorKey shares
// its JSON name with Note, and SearchParam has a CursorKey of its own, so it is not restored.
type RestoredScope struct {
	ID                   string `firestore:"-" firestore_key:""`
	RestoredScopePrivate `firestore:"-"`
	Public               string         `json:"-"`
	A                    RestoredScopeA `firestore:"a"`
	A_B                  string         `firestore:"a_b" json:"C"`
	C                    string         `firestore:"c"`
	CursorKey            string         `firestore:"cursor_key" json:"-"`
	Note                 string         `firestore:"note" json:"-"`
}

// RestoredScopePrivate is embedded in RestoredScope and ignored.
type RestoredScopePrivate struct {
	Secret string `json:"-"`
}

// RestoredScopeA is held by RestoredScope.A.
type RestoredScopeA struct {
	B string `firestore:"b"`
}
