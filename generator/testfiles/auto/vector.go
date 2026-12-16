package model

import "cloud.google.com/go/firestore"

// Embedding is a vector type of its own, which the Firestore SDK stores as an array, not as a vector.
type Embedding firestore.Vector32

// VectorRef is a defined pointer type, which the Firestore SDK stores as the vector that it points to.
type VectorRef *firestore.Vector32

//api-compat:since v1.17.0
//go:generate volcago -vector-search Vectored

// Vectored has vectors to search by: one of float32, a pointer to one of float64 and one through a defined
// pointer type, besides one in a nested struct, which is not searched, an array and a vector type of its
// own, which the SDK stores as arrays, two with a dot in their Firestore names, which are not searched but
// checked in StrictUpdate, and Meta to delete softly.
type Vectored struct {
	ID     string              `firestore:"-"      firestore_key:"auto"`
	Name   string              `firestore:"name"   unique:""`
	Group  string              `firestore:"group"`
	Embed  firestore.Vector32  `firestore:"embed"`
	Wide   *firestore.Vector64 `firestore:"wide"`
	Ref    VectorRef           `firestore:"ref"`
	Detail VectoredDetail      `firestore:"detail"`
	Floats []float32           `firestore:"floats"`
	Own    Embedding           `firestore:"own"`
	Dotted firestore.Vector32  `firestore:"embed.v2"`
	Shared firestore.Vector32  `firestore:"shared"`
	Titled firestore.Vector32  `firestore:"detail.title"`
	Note   string              `firestore:"note"`
	// Named is stored at Plain, the name of the field Plain, which has no tag: the SDK stores the one that
	// its tag names.
	Named firestore.Vector32 `firestore:"Plain"`
	Plain string
	VectoredLegacy
	Meta
}

// VectoredLegacy is an embedded struct with a field of the Firestore name of Shared, which the SDK stores
// from Shared, but StrictUpdate would write to.
type VectoredLegacy struct {
	LegacyShared string `firestore:"shared"`
	// LegacyNote is a vector at the name of Note, which the SDK stores from Note, the shallower.
	LegacyNote firestore.Vector32 `firestore:"note"`
	// LegacyWide is a Vector64 at the name of Shared, a Vector32, which the SDK stores.
	LegacyWide firestore.Vector64 `firestore:"shared"`
}

// VectoredDetail is a nested struct with a vector.
type VectoredDetail struct {
	Embed firestore.Vector32 `firestore:"embed"`
	// Title is at detail and title, another path than detail.title of Titled.
	Title string `firestore:"title"`
}
