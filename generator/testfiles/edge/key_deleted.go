package edge

//go:generate volcago -disable-meta KeyDeleted

// KeyDeleted has a key field named Deleted: the parameter of the methods by key is named deleted, so the generated
// code cannot use that name for a variable of its own next to it.
type KeyDeleted struct {
	Deleted string `firestore:"-" firestore_key:""`
	Name    string `firestore:"name"`
}
