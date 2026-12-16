package model

import "cloud.google.com/go/firestore"

//api-compat:since v1.17.0
//go:generate volcago -vector-search VectoredIndexed

// VectoredIndexed has a vector and a field with indexes of prefixes and bi-unigrams.
type VectoredIndexed struct {
	ID      string             `firestore:"-"       firestore_key:"auto"`
	Group   string             `firestore:"group"`
	Code    string             `firestore:"code"    indexer:"p,l"`
	Embed   firestore.Vector32 `firestore:"embed"`
	Indexes map[string]bool    `firestore:"indexes"`
}
