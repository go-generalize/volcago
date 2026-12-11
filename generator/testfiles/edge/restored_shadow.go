package edge

//go:generate volcago RestoredShadow

// RestoredShadow has a Child of an unnamed struct, which replaces the Child string of
// RestoredShadowLegacy. Its First, which shares its JSON name with Second, is restored.
type RestoredShadow struct {
	ID string `firestore:"-" firestore_key:""`
	RestoredShadowLegacy
	Child struct {
		First  string `json:"-"`
		Second string `json:"-"`
	}
}

// RestoredShadowLegacy has a Child string.
type RestoredShadowLegacy struct {
	Child string
}
