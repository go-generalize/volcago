package model

//api-compat:since v1.18.0
//go:generate volcago -sub-collection ParentUnique

// ParentUnique has an Email that is unique among the documents of one parent, and a Code that is unique among those of
// every parent.
type ParentUnique struct {
	ID    string `firestore:"-"     firestore_key:"auto"`
	Email string `firestore:"email" unique:""            unique_scope:"parent"`
	Code  string `firestore:"code"  unique:""`
}
