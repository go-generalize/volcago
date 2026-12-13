package edge

//api-compat:since v1.15.1
//go:generate volcago -disable-meta KeyRepo

// KeyRepo has a key field named Repo: the parameter of the methods by key does not take its name from the field, so it
// cannot be given the same name as the receiver of the generated code.
type KeyRepo struct {
	Repo string `firestore:"-" firestore_key:""`
	Name string `firestore:"name"`
}
