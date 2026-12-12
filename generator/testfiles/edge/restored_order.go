package edge

//api-compat:since v1.15.0
//go:generate volcago -json-colliding-fields RestoredOrder

// RestoredOrder embeds RestoredOrderBox twice. R, which shares its JSON name with S, is restored
// between them, before the Value that is generated, which is the one of the second embedding.
type RestoredOrder struct {
	ID string `firestore:"-" firestore_key:""`
	RestoredOrderWrapper
	R string `json:"-"`
	RestoredOrderBox
	S string `json:"-"`
}

// RestoredOrderWrapper embeds RestoredOrderBox.
type RestoredOrderWrapper struct {
	RestoredOrderBox
}

// RestoredOrderBox has a Value.
type RestoredOrderBox struct {
	Value string
}
