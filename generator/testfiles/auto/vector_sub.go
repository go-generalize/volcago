package model

import "cloud.google.com/go/firestore"

//api-compat:since v1.17.0
//go:generate volcago -sub-collection -vector-search VectoredSub

// VectoredSub is a subcollection with a vector.
type VectoredSub struct {
	ID    string             `firestore:"-"     firestore_key:"auto"`
	Group string             `firestore:"group"`
	Embed firestore.Vector32 `firestore:"embed"`
}
