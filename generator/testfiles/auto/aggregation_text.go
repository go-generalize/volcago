package model

//api-compat:since v1.17.0
//go:generate volcago -aggregation AggregatedText

// AggregatedText has no number field, so its repository has CountByParam but neither SumByParam nor AvgByParam.
type AggregatedText struct {
	ID   string `firestore:"-"    firestore_key:"auto"`
	Text string `firestore:"text"`
}
