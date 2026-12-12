package edge

//api-compat:since v1.15.0
//go:generate volcago -json-colliding-fields RestoredSplit

// RestoredSplit has two Details of different types, promoted from two embedded structs, whose fields
// are generated together. Divider, which shares its JSON name with Winner, would come between them
// and split them, so it is not restored.
type RestoredSplit struct {
	ID string `firestore:"-" firestore_key:""`
	RestoredSplitFirst
	Divider string `json:"-"`
	RestoredSplitSecond
	Winner string `json:"-"`
}

// RestoredSplitFirst has a Details.
type RestoredSplitFirst struct {
	Details RestoredSplitLeft `json:"first"`
}

// RestoredSplitSecond has a Details.
type RestoredSplitSecond struct {
	Details RestoredSplitRight `json:"second"`
}

// RestoredSplitLeft has a Left.
type RestoredSplitLeft struct {
	Left string
}

// RestoredSplitRight has a Right.
type RestoredSplitRight struct {
	Right string
}
