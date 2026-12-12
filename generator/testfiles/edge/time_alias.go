package edge

import (
	tm "time"
)

// TimeAlias is an alias of time.Time, so it is the same type and generates the same code. An alias
// of an alias and an alias of *time.Time are the same type too.
type TimeAlias = tm.Time

// TimeAliasAgain is an alias of TimeAlias.
type TimeAliasAgain = TimeAlias

// TimeAliasPtr is an alias of *time.Time.
type TimeAliasPtr = *tm.Time

//go:generate volcago AliasedTime

// AliasedTime has the meta fields and other fields of aliases of time.Time, in the places that
// time.Time itself is accepted.
type AliasedTime struct {
	ID        string                `firestore:"-" firestore_key:""`
	Name      string                `firestore:"name"`
	CreatedAt TimeAlias             `firestore:"createdAt"`
	CreatedBy string                `firestore:"createdBy"`
	UpdatedAt TimeAliasAgain        `firestore:"updatedAt"`
	UpdatedBy string                `firestore:"updatedBy"`
	DeletedAt *TimeAlias            `firestore:"deletedAt"`
	DeletedBy string                `firestore:"deletedBy"`
	Version   int                   `firestore:"version"`
	Pointer   TimeAliasPtr          `firestore:"pointer"`
	List      []TimeAlias           `firestore:"list"`
	PtrList   []TimeAliasPtr        `firestore:"ptrList"`
	Map       map[string]*TimeAlias `firestore:"map"`
	Nested    AliasedTimeNested     `firestore:"nested"`
}

// AliasedTimeNested is a nested struct with aliases of time.Time.
type AliasedTimeNested struct {
	At  TimeAlias       `firestore:"at"`
	Ptr *TimeAliasAgain `firestore:"ptr"`
}
