package model

//go:generate volcago Account

// Account - a model with two unique fields
type Account struct {
	ID     string `firestore:"-" firestore_key:"auto"`
	Email  string `firestore:"email" unique:""`
	Handle string `firestore:"handle" unique:""`
}
