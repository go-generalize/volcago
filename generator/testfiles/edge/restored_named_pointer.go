package edge

//go:generate volcago RestoredNamedPointer

// RestoredNamedPointer has a Child of a named pointer type to an unnamed struct, after the Child of
// RestoredNamedPointerWrapper, which is unnamed too. The R of the Child, which shares its JSON name
// with Winner, has the Go name of the R it embeds, so it is not restored.
type RestoredNamedPointer struct {
	ID string `firestore:"-" firestore_key:""`
	RestoredNamedPointerWrapper
	Child RestoredNamedPointerChild
}

// RestoredNamedPointerWrapper has a Child of an unnamed struct.
type RestoredNamedPointerWrapper struct {
	Child struct {
		Other string
	}
}

// RestoredNamedPointerChild is a pointer to an unnamed struct.
type RestoredNamedPointerChild *struct {
	RestoredNamedPointerInner
	R      string
	Winner string `json:"R"`
}

// RestoredNamedPointerInner has an R.
type RestoredNamedPointerInner struct {
	R string
}
