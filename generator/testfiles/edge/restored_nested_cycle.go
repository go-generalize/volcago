package edge

//go:generate volcago RestoredNestedCycle

// RestoredNestedCycle holds a RestoredNestedCycleChild, which embeds it. The R of the child, which
// shares its JSON name with Winner, has the Go name of the R it embeds, so it is not restored,
// although go-easyparser is still parsing RestoredNestedCycle when it embeds it in the child.
type RestoredNestedCycle struct {
	ID    string `firestore:"-" firestore_key:""`
	R     string
	Child *RestoredNestedCycleChild
}

// RestoredNestedCycleChild embeds RestoredNestedCycle, whose promoted fields its own replace.
type RestoredNestedCycleChild struct {
	RestoredNestedCycle
	R       string
	Winner  string `json:"R"`
	IDShade string `firestore:"-" json:"ID"`
	CShade  string `firestore:"-" json:"Child"`
}
