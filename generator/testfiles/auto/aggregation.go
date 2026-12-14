package model

import "time"

//api-compat:since v1.17.0
//go:generate volcago -aggregation Aggregated

// Aggregated has number fields to sum and average, one of a named type, one with a slash in its name, a
// field with a dot in its name, a field with indexes of
// prefixes and bi-unigrams, and Meta to delete softly.
type Aggregated struct {
	ID       string             `firestore:"-"        firestore_key:"auto"`
	Name     string             `firestore:"name"     unique:""`
	Group    string             `firestore:"group"`
	Count    int                `firestore:"count"`
	Price    float64            `firestore:"price"`
	Discount *float64           `firestore:"discount"`
	Elapsed  time.Duration      `firestore:"elapsed"`
	Net      int                `firestore:"net/total"`
	Scores   map[string]float64 `firestore:"scores"`
	Code     string             `firestore:"code" indexer:"p,l"`
	TenantID string             `firestore:"tenant.id"`
	Indexes  map[string]bool    `firestore:"indexes"`
	Meta
}
