package edge

//go:generate volcago Ignored

// Ignored has fields with firestore:"-", which the generator leaves out, two with json:"-" only and
// one with the JSON name of Name, which it keeps.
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

// IgnoredNested has an ignored field too.
type IgnoredNested struct {
	Kept    string `firestore:"kept"`
	Dropped string `firestore:"-"`
}
