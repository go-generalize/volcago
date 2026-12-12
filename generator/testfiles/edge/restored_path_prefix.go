package edge

//go:generate volcago RestoredPathPrefix

// RestoredPathPrefix has two Details of different types, one of them promoted from
// RestoredPathPrefixLegacy. The Item of one and the Item.Name of the other, which share their JSON
// names with empty structs, would be at paths one below the other, so neither is restored.
type RestoredPathPrefix struct {
	ID string `firestore:"-" firestore_key:""`
	RestoredPathPrefixLegacy
	Details RestoredPathPrefixCurrent `json:"current"`
}

// RestoredPathPrefixLegacy has a Details.
type RestoredPathPrefixLegacy struct {
	Details RestoredPathPrefixOld `json:"legacy"`
}

// RestoredPathPrefixOld has an Item string and an empty struct, with json:"-" only.
type RestoredPathPrefixOld struct {
	Item  string   `json:"-"`
	Empty struct{} `json:"-"`
}

// RestoredPathPrefixCurrent has an Item struct.
type RestoredPathPrefixCurrent struct {
	Item RestoredPathPrefixItem
}

// RestoredPathPrefixItem has a Name and an empty struct, with json:"-" only.
type RestoredPathPrefixItem struct {
	Name  string   `json:"-"`
	Empty struct{} `json:"-"`
}
