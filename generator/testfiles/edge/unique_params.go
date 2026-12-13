package edge

//api-compat:since v1.15.1
//go:generate volcago -disable-meta UniqueParams

// UniqueParams has unique fields whose firestore tags are the names of the parameters and of the receiver of the
// generated methods: the parameter of GetBy<Field> does not take its name from the tag, so it cannot be given the same
// name as another parameter.
type UniqueParams struct {
	ID    string `firestore:"-" firestore_key:""`
	Ctx   string `firestore:"ctx" unique:""`
	Tx    string `firestore:"tx" unique:""`
	Opts  string `firestore:"opts" unique:""`
	Repo  string `firestore:"repo" unique:""`
	Value string `firestore:"value" unique:""`
}
