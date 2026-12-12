package model

//api-compat:since v1.15.0
//go:generate volcago -json-colliding-fields JSONIgnored

// JSONIgnored has two fields tagged json:"-", which share the JSON name "-".
type JSONIgnored struct {
	ID     string `firestore:"-" firestore_key:"auto"`
	First  string `firestore:"first" json:"-"`
	Second string `firestore:"second" json:"-"`
}
