package edge

//api-compat:since v1.15.1
//go:generate volcago -disable-meta KeyOpts

// KeyOpts has a key field named Opts: the parameter of the methods by key does not take its name from the field, so it
// cannot be given the same name as the options of the generated code.
type KeyOpts struct {
	Opts string `firestore:"-" firestore_key:""`
	Name string `firestore:"name"`
}
