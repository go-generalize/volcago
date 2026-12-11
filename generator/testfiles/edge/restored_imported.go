package edge

import "github.com/go-generalize/volcago/generator/testfiles/edge/shared"

//go:generate volcago RestoredImported

// RestoredImported holds a struct of another package. Its First, which shares its JSON name with
// Second, is restored.
type RestoredImported struct {
	ID    string `firestore:"-" firestore_key:""`
	Child shared.Details
}
