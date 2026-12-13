package model

//api-compat:since v1.16.0
//go:generate volcago -unique-collection CustomUniqueRecords CustomUnique

// CustomUnique keeps the records of its unique constraints in the collection CustomUniqueRecords, not in Unique.
type CustomUnique struct {
	ID    string `firestore:"-"     firestore_key:"auto"`
	Email string `firestore:"email" unique:""`
	Name  string `firestore:"name"`
}
