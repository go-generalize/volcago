package edge

//api-compat:since v1.15.0
//go:generate volcago -json-colliding-fields RestoredUnsupported

// RestoredUnsupported has Callback and R, which share their JSON name with S. R is restored and
// Callback, of a type the generator does not support, is not. The Value of the
// RestoredUnsupportedBox[func()] in RestoredUnsupportedWrapper is replaced by the one of
// RestoredUnsupportedBox[string], and is not compared when R is placed.
type RestoredUnsupported struct {
	ID string `firestore:"-" firestore_key:""`
	RestoredUnsupportedWrapper
	RestoredUnsupportedBox[string]
	Callback func() `json:"-"`
	R        string `json:"-"`
	S        string `json:"-"`
}

// RestoredUnsupportedWrapper embeds a RestoredUnsupportedBox of a function.
type RestoredUnsupportedWrapper struct {
	RestoredUnsupportedBox[func()]
}

// RestoredUnsupportedBox has a Value of any type, ignored.
type RestoredUnsupportedBox[T any] struct {
	Value T `firestore:"-"`
}
