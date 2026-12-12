package edge

//api-compat:since v1.15.0
//go:generate volcago -json-colliding-fields RestoredLabels

// RestoredLabels has A, which shares its JSON name with A12B and is restored. Labeled after the
// others, A would get a label of A12B, made from another initial.
type RestoredLabels struct {
	ID      string          `firestore:"-" firestore_key:""`
	A       string          `json:"A12B"`
	A1      string          `firestore:"a1"`
	Aad     string          `firestore:"aad"`
	A12B    string          `firestore:"a12b" indexer:"e"`
	Indexes map[string]bool `firestore:"indexes"`
}
