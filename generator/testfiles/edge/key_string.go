package edge

//go:generate volcago -disable-meta KeyString

// KeyString has a key field named String, the name of a type. The parameter of the methods by key does not take its
// name from the key field, so the generated code must still compile.
type KeyString struct {
	String string `firestore:"-" firestore_key:""`
	Name   string `firestore:"name"`
}
