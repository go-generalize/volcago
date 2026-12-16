package model

import "cloud.google.com/go/firestore"

//api-compat:since v1.17.0
//go:generate volcago -vector-search VectoredIndexed

// VectoredIndexed has a vector, a field with indexes of prefixes and bi-unigrams and one with an index of
// equality only, which the vector search takes no filter of.
type VectoredIndexed struct {
	ID      string             `firestore:"-"       firestore_key:"auto"`
	Group   string             `firestore:"group"`
	Code    string             `firestore:"code"    indexer:"p,l"`
	Tag     string             `firestore:"tag"     indexer:"e"`
	Embed   firestore.Vector32 `firestore:"embed"`
	Indexes map[string]bool    `firestore:"indexes"`
}
