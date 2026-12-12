package edge

//api-compat:since v1.16.0
//go:generate volcago IgnoredEmbedding

// IgnoredEmbedding embeds a struct that the json and firestore tags both leave out. go-easyparser
// reports it as a named field with no position, and the generator leaves it out as Firestore does.
type IgnoredEmbedding struct {
	ID                      string `firestore:"-" firestore_key:""`
	IgnoredEmbeddingDetails `json:"-" firestore:"-"`
	Name                    string `firestore:"name"`
}

// IgnoredEmbeddingDetails is embedded in IgnoredEmbedding.
type IgnoredEmbeddingDetails struct {
	Note string
}
