package edge

//go:generate volcago -disable-meta KeyString

// KeyString has a key field named String: the parameter of the methods by key is named string, which hides the
// type, so the generated code cannot use the name of the type next to that parameter.
type KeyString struct {
	String string `firestore:"-" firestore_key:""`
	Name   string `firestore:"name"`
}
