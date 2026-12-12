package edge

//go:generate volcago -disable-meta ShadowNames

// ShadowNames has a key of type string, and the package has types with the names of the variables that the generated
// code declares. A variable hides the type of its name from where it is declared, so the generated code must not use
// such a type after declaring the variable. The types are not used.
type ShadowNames struct {
	Key  string `firestore:"-" firestore_key:""`
	Name string `firestore:"name"`
}

type (
	afterOld      struct{}
	applied       struct{}
	afterOpts     struct{}
	afterSubjects struct{}
	afters        struct{}
	doc           struct{}
	hasAfter      struct{}
	id            struct{}
	ids           struct{}
	key           struct{}
	keys          struct{}
	old           struct{}
	requested     struct{}
	olds          struct{}
	snapShot      struct{}
	written       struct{}
	writtenOpts   struct{}
)
