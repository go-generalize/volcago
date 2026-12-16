package model

import "cloud.google.com/go/firestore"

//api-compat:since v1.17.0
//go:generate volcago -vector-search VectoredMeta

// VectoredMeta has a vector at updatedAt, the name of the UpdatedAt of Meta, which the SDK stores instead of
// it: StrictUpdate, which sets UpdatedAt, refuses to write a time there.
type VectoredMeta struct {
	ID    string             `firestore:"-"         firestore_key:"auto"`
	Embed firestore.Vector32 `firestore:"embed"`
	Stamp firestore.Vector32 `firestore:"updatedAt"`
	Meta
}
