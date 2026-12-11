package edge

//go:generate volcago Shadow

// Shadow embeds structs whose fields share names with its own and with each other. As in Go, its
// Name hides ShadowBase.Name, and ShadowBase.Both and ShadowOther.Both hide each other.
type Shadow struct {
	ShadowBase
	ShadowOther
	ID   string `firestore:"-" firestore_key:""`
	Name string
}

// ShadowBase is embedded in Shadow.
type ShadowBase struct {
	Name string
	Note string
	Both string
}

// ShadowOther is embedded in Shadow.
type ShadowOther struct {
	Both string
}
