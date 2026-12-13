package edge

//api-compat:since v1.15.1
//go:generate volcago -disable-meta KeyCtx

// KeyCtx has a key field named Ctx: the parameter of the methods by key does not take its name from the field, so it
// cannot be given the same name as the context of the generated code.
type KeyCtx struct {
	Ctx  string `firestore:"-" firestore_key:""`
	Name string `firestore:"name"`
}
