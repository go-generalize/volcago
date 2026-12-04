package edge

//go:generate volcago Ignored

// Ignored has fields with firestore:"-", which the generator leaves out, and one with json:"-" only.
type Ignored struct {
	ID        string        `firestore:"-" firestore_key:""`
	Name      string        `firestore:"name"`
	Skipped   string        `firestore:"-"`
	SkippedTo string        `firestore:"-,omitempty"`
	JSONOnly  string        `json:"-"`
	Nested    IgnoredNested `firestore:"nested"`
}

// IgnoredNested has an ignored field too.
type IgnoredNested struct {
	Kept    string `firestore:"kept"`
	Dropped string `firestore:"-"`
}
