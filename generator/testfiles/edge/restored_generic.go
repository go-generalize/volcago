package edge

//go:generate volcago RestoredGeneric

// RestoredGeneric embeds two instances of Box, whose fields have the same positions. X, which shares
// its JSON name with Y, is restored in the instance that is generated, and R, which shares its JSON
// name with S, between the two instances.
type RestoredGeneric struct {
	ID string `firestore:"-" firestore_key:""`
	RestoredGenericDeep
	R string `json:"-"`
	Box[RestoredGenericP1]
	S string `json:"-"`
}

// Box holds a payload of any type.
type Box[T any] struct {
	Payload T
}

// RestoredGenericDeep embeds Box deeper than RestoredGeneric.
type RestoredGenericDeep struct {
	Box[RestoredGenericP2]
}

// RestoredGenericP1 has two fields with json:"-" only.
type RestoredGenericP1 struct {
	Value string
	X     string `json:"-"`
	Y     string `json:"-"`
}

// RestoredGenericP2 has a Value on another line than RestoredGenericP1.
type RestoredGenericP2 struct {
	Other string
	Value string
}
