package edge

//go:generate volcago Labels

// Labels has indexed fields whose labels, made of the initials, collide.
type Labels struct {
	ID       string          `firestore:"-" firestore_key:""`
	UserName string          `firestore:"userName" indexer:"e"`
	UserNote string          `firestore:"userNote" indexer:"e"`
	UsedName string          `firestore:"usedName" indexer:"e,p"`
	Nested   LabelsSub       `firestore:"nested"`
	Indexes  map[string]bool `firestore:"indexes"`
}

// LabelsSub is a nested struct whose indexed field collides with the fields above.
type LabelsSub struct {
	UserName string `firestore:"userName" indexer:"e"`
}
