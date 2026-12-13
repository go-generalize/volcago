package edge

//go:generate volcago -disable-meta KeyDeleted

// KeyDeleted has a key field named Deleted, a name that the generated code could use for a variable of its own. The
// parameter of the methods by key does not take its name from the key field, so the generated code must still compile.
type KeyDeleted struct {
	Deleted string `firestore:"-" firestore_key:""`
	Name    string `firestore:"name"`
}
