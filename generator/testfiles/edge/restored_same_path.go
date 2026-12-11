package edge

//go:generate volcago RestoredSamePath

// RestoredSamePath has two Details of different types, one of them promoted from
// RestoredSamePathLegacy. Their fields share the Go path Details in the generated params, so the
// First of each, which shares its JSON name with another field, is not restored.
type RestoredSamePath struct {
	ID string `firestore:"-" firestore_key:""`
	RestoredSamePathLegacy
	Details RestoredSamePathCurrent `json:"current"`
}

// RestoredSamePathLegacy has a Details.
type RestoredSamePathLegacy struct {
	Details RestoredSamePathOld `json:"legacy"`
}

// RestoredSamePathOld has First and Left, with json:"-" only.
type RestoredSamePathOld struct {
	First string `json:"-"`
	Left  string `json:"-"`
}

// RestoredSamePathCurrent has First and Right, with json:"-" only.
type RestoredSamePathCurrent struct {
	First string `json:"-"`
	Right string `json:"-"`
}
