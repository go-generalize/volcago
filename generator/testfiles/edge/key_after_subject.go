package edge

//go:generate volcago -disable-meta KeyAfterSubject

// KeyAfterSubject has a key field named AfterSubject: the name that is made from it for a variable, such as
// afterSubjects, can be the name of a variable of the generated code, so the generated code does not use names made
// from the key for variables of its own.
type KeyAfterSubject struct {
	AfterSubject string `firestore:"-" firestore_key:""`
	Name         string `firestore:"name"`
}
