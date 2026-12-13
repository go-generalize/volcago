package edge

//go:generate volcago -disable-meta KeyAfterSubject

// KeyAfterSubject has a key field named AfterSubject, a name that the generated code could use for a variable of its
// own. The parameter of the methods by key does not take its name from the key field, so the generated code must still
// compile.
type KeyAfterSubject struct {
	AfterSubject string `firestore:"-" firestore_key:""`
	Name         string `firestore:"name"`
}
