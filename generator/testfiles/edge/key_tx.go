package edge

//api-compat:since v1.15.1
//go:generate volcago -disable-meta KeyTx

// KeyTx has a key field named Tx: the parameter of the methods by key does not take its name from the field, so it
// cannot be given the same name as the transaction of the generated code.
type KeyTx struct {
	Tx   string `firestore:"-" firestore_key:""`
	Name string `firestore:"name"`
}
