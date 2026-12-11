package edge

//go:generate volcago RestoredDoublePointer

// RestoredDoublePointer has a Child of a pointer to a pointer, which go-easyparser takes for a nested
// struct, after the Child of RestoredDoublePointerWrapper. The R of the Child, which shares its JSON
// name with Winner, has the Go name of the R it embeds, so it is not restored.
type RestoredDoublePointer struct {
	ID string `firestore:"-" firestore_key:""`
	RestoredDoublePointerWrapper
	Child **struct {
		RestoredDoublePointerInner
		R      string
		Winner string `json:"R"`
	} `json:",omitempty"`
}

// RestoredDoublePointerWrapper has a Child of an unnamed struct.
type RestoredDoublePointerWrapper struct {
	Child struct {
		R string
	}
}

// RestoredDoublePointerInner has an R.
type RestoredDoublePointerInner struct {
	R string
}
