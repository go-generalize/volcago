package model

//go:generate volcago Booking

// Booking - a model whose key is named like a local variable of the generated code
type Booking struct {
	Reservation string `firestore:"-" firestore_key:"auto"`
	Note        string `firestore:"note"`
}
