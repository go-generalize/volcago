package edge

//api-compat:since v1.15.0
//go:generate volcago -json-colliding-fields RestoredLabelsSpill

// RestoredLabelsSpill has A1, which shares its JSON name with Acorn and is restored after the a
// labels of the others reached a9, where a1 repeats.
type RestoredLabelsSpill struct {
	ID       string          `firestore:"-" firestore_key:""`
	Aardvark string          `firestore:"aardvark"`
	Abacus   string          `firestore:"abacus"`
	A1       string          `json:"Acorn"`
	Acorn    string          `firestore:"acorn"`
	Indexes  map[string]bool `firestore:"indexes"`
}
