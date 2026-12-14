package model

//api-compat:since v1.17.0
//go:generate volcago -aggregation Aggregated

// Aggregated has number fields to sum and average, and Meta to delete softly.
type Aggregated struct {
	ID       string   `firestore:"-"        firestore_key:"auto"`
	Name     string   `firestore:"name"     unique:""`
	Group    string   `firestore:"group"`
	Count    int      `firestore:"count"`
	Price    float64  `firestore:"price"`
	Discount *float64 `firestore:"discount"`
	Meta
}
