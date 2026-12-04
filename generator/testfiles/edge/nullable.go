package edge

//go:generate volcago Nullable

// Nullable has several nullable nested structs on one level, with plain fields after them, and
// two nullable nested structs under one of them. Their fields are indexed, so the generated code
// reads each through the pointers on its path.
type Nullable struct {
	ID      string          `firestore:"-" firestore_key:""`
	First   *Inner          `firestore:"first"`
	Second  *Inner          `firestore:"second"`
	Third   *Outer          `firestore:"third"`
	Plain   string          `firestore:"plain" indexer:"e"`
	Value   *Inner          `firestore:"value"`
	Last    string          `firestore:"last" indexer:"e"`
	Indexes map[string]bool `firestore:"indexes"`
}

// Outer holds two nullable nested structs and a plain field.
type Outer struct {
	Left  *Inner `firestore:"left"`
	Right *Inner `firestore:"right"`
	Note  string `firestore:"note" indexer:"e"`
}

// Inner is a nested struct with one indexed field.
type Inner struct {
	Name string `firestore:"name" indexer:"e"`
}
