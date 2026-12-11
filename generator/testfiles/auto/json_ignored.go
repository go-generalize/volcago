package model

//go:generate volcago JSONIgnored

// JSONIgnored has two fields tagged json:"-", which share the JSON name "-".
type JSONIgnored struct {
	ID     string `firestore:"-" firestore_key:"auto"`
	First  string `firestore:"first" json:"-"`
	Second string `firestore:"second" json:"-"`
}
