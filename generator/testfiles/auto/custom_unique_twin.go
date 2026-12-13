package model

//api-compat:since v1.16.0
//go:generate volcago -c CustomUnique -unique-collection CustomUniqueTwinRecords CustomUniqueTwin

// CustomUniqueTwin is stored in the collection of CustomUnique and has the same unique field, so both give the same
// ID to a record of the same value. They keep their records in different collections.
type CustomUniqueTwin struct {
	ID    string `firestore:"-"     firestore_key:"auto"`
	Email string `firestore:"email" unique:""`
}
