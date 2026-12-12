package edge

//api-compat:since v1.15.0
//go:generate volcago -json-colliding-fields RestoredCycle

// RestoredCycle embeds RestoredCycleWrap, which refers back to it. R, which shares its JSON name
// with Winner, has the Go name of the R of RestoredCycleWrap, so it is not restored, whichever of
// the two structs go-easyparser reaches first.
type RestoredCycle struct {
	ID string `firestore:"-" firestore_key:""`
	RestoredCycleWrap
	R      string `json:"-"`
	Winner string `json:"-"`
}

// RestoredCycleWrap has an R and the RestoredCycles it belongs to.
type RestoredCycleWrap struct {
	R    string          `json:"-"`
	Back []RestoredCycle `json:"-"`
}
