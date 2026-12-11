package edge

//go:generate volcago Ignored

// Ignored has fields with firestore:"-", which the generator leaves out, and fields with json:"-"
// only. JSONOnly and JSONOnly2 share their JSON name, and NameJSON has the one of Name.
type Ignored struct {
	ID        string        `firestore:"-" firestore_key:""`
	Name      string        `firestore:"name"`
	Skipped   string        `firestore:"-"`
	SkippedTo string        `firestore:"-,omitempty"`
	JSONOnly  string        `json:"-"`
	JSONOnly2 string        `json:"-"`
	NameJSON  string        `json:"Name"`
	Nested    IgnoredNested `firestore:"nested"`
}

// IgnoredNested has an ignored field, and two fields with json:"-" only.
type IgnoredNested struct {
	Kept    string `firestore:"kept"`
	Dropped string `firestore:"-"`
	Note    string `firestore:"note" json:"-"`
	Memo    string `firestore:"memo" json:"-"`
}
