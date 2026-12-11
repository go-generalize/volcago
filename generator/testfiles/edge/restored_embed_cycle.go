package edge

//go:generate volcago RestoredEmbedCycle

// RestoredEmbedCycle embeds RestoredEmbedCycleE, whose Child embeds RestoredEmbedCycleE again. The
// fields promoted to the Child depend on the order in which go-easyparser meets the types, so its
// First, which shares its JSON name with Second, is not restored.
type RestoredEmbedCycle struct {
	ID string `firestore:"-" firestore_key:""`
	RestoredEmbedCycleE
}

// RestoredEmbedCycleE has an ignored Ghost and a Child.
type RestoredEmbedCycleE struct {
	Ghost string `firestore:"-"`
	Child *RestoredEmbedCycleBox
}

// RestoredEmbedCycleBox embeds RestoredEmbedCycleE, whose Child its Shadow replaces.
type RestoredEmbedCycleBox struct {
	RestoredEmbedCycleE
	Shadow string `firestore:"-" json:"Child"`
	First  string `json:"-"`
	Second string `json:"-"`
}
