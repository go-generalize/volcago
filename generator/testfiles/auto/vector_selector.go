package model

import "cloud.google.com/go/firestore"

//api-compat:since v1.17.0
//go:generate volcago -vector-search VectoredSelector

// VectoredSelector has a Detail, which Go selects, and one of an embedded struct, stored at another name,
// whose vector V the update param writes to legacy and v.
type VectoredSelector struct {
	ID     string                 `firestore:"-"       firestore_key:"auto"`
	Embed  firestore.Vector32     `firestore:"embed"`
	Detail VectoredSelectorDetail `firestore:"current"`
	VectoredSelectorLegacy
}

// VectoredSelectorDetail is the Detail of VectoredSelector.
type VectoredSelectorDetail struct {
	Label string `firestore:"label"`
}

// VectoredSelectorLegacy is embedded in VectoredSelector.
type VectoredSelectorLegacy struct {
	Detail VectoredSelectorOld `firestore:"legacy"`
}

// VectoredSelectorOld is the Detail of VectoredSelectorLegacy, with a vector.
type VectoredSelectorOld struct {
	V firestore.Vector32 `firestore:"v"`
}
