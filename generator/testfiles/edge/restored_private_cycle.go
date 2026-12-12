package edge

//api-compat:since v1.15.0
//go:generate volcago -json-colliding-fields RestoredPrivateCycle

// RestoredPrivateCycle embeds RestoredPrivateCycleState, which refers back to it only through an
// unexported field, which go-easyparser does not follow. First, which shares its JSON name with
// Second, is restored.
type RestoredPrivateCycle struct {
	ID string `firestore:"-" firestore_key:""`
	RestoredPrivateCycleState
	First  string `json:"-"`
	Second string `json:"-"`
}

// RestoredPrivateCycleState has an unexported channel of RestoredPrivateCycle.
type RestoredPrivateCycleState struct {
	Status  string
	updates chan *RestoredPrivateCycle
}

// Updates returns the channel, so that it is used.
func (s *RestoredPrivateCycleState) Updates() chan *RestoredPrivateCycle {
	return s.updates
}
