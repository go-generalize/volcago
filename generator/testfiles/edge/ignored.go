package edge

//go:generate volcago Ignored

// Ignored has fields with firestore:"-", which the generator leaves out, two with json:"-" only and
// one with the JSON name of Name, which it keeps, an ignored field that holds Ignored itself, and
// ignored fields and document keys of the same name as each other and as the document key, which
// hides them. LegacyID, a document key with the JSON name of Label, does not replace ID.
// Anonymous nests two anonymous structs.
type Ignored struct {
	ID        string        `firestore:"-" firestore_key:""`
	Name      string        `firestore:"name"`
	Skipped   string        `firestore:"-"`
	SkippedTo string        `firestore:"-,omitempty"`
	Next      *Ignored      `json:"-" firestore:"-"`
	JSONOnly  string        `json:"-"`
	JSONOnly2 string        `json:"-"`
	NameJSON  string        `json:"Name"`
	Nested    IgnoredNested `firestore:"nested"`
	IgnoredScratchA
	IgnoredScratchB
	LegacyID  string `json:"Label" firestore:"-" firestore_key:""`
	Label     string
	Anonymous struct {
		Inner struct {
			Value string `firestore:"value"`
		} `firestore:"inner"`
	} `firestore:"anonymous"`
}

// IgnoredScratchA and IgnoredScratchB are embedded in Ignored. Their fields share a name, but both
// are ignored.
type IgnoredScratchA struct {
	ID      string `firestore:"-" firestore_key:""`
	Scratch string `firestore:"-"`
}

// IgnoredScratchB is embedded in Ignored.
type IgnoredScratchB struct {
	ID      string `firestore:"-"`
	Scratch string `firestore:"-"`
}

// IgnoredNested has an ignored field too.
type IgnoredNested struct {
	Kept    string `firestore:"kept"`
	Dropped string `firestore:"-"`
}
