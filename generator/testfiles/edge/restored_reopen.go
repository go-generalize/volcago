package edge

//go:generate volcago RestoredReopen

// RestoredReopen has two Details of different types, promoted from two embedded structs, with
// Divider between them. Their fields would be generated apart, which declares Details twice, so the
// A of one and the B of the other, which share their JSON names with empty structs, are not
// restored.
type RestoredReopen struct {
	ID string `firestore:"-" firestore_key:""`
	RestoredReopenFirst
	Divider string
	RestoredReopenSecond
}

// RestoredReopenFirst has a Details.
type RestoredReopenFirst struct {
	Details RestoredReopenA `json:"first"`
}

// RestoredReopenSecond has a Details.
type RestoredReopenSecond struct {
	Details RestoredReopenB `json:"second"`
}

// RestoredReopenA has an A and an empty struct, with json:"-" only.
type RestoredReopenA struct {
	A     string   `json:"-"`
	Empty struct{} `json:"-"`
}

// RestoredReopenB has a B and an empty struct, with json:"-" only.
type RestoredReopenB struct {
	B     string   `json:"-"`
	Empty struct{} `json:"-"`
}
