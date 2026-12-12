package edge

//api-compat:since v1.15.0
//go:generate volcago -json-colliding-fields RestoredEmbedCycle

// RestoredEmbedCycle embeds RestoredEmbedCycleE, which refers back to it. The fields promoted to it
// depend on the order in which go-easyparser meets the types, so First, which shares its JSON name
// with Second, is not restored. The fields of RestoredEmbedCycleE are ignored, so that the rest is
// generated the same either way.
type RestoredEmbedCycle struct {
	ID string `firestore:"-" firestore_key:""`
	RestoredEmbedCycleE
	First  string `json:"-"`
	Second string `json:"-"`
}

// RestoredEmbedCycleE has the RestoredEmbedCycles it belongs to, ignored.
type RestoredEmbedCycleE struct {
	Ghost string               `firestore:"-"`
	Back  []RestoredEmbedCycle `firestore:"-"`
}
