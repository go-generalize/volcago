package edge

import "time"

//go:generate volcago -disable-meta MetaDisabled

// MetaDisabled has every meta field, which -disable-meta treats as ordinary fields.
type MetaDisabled struct {
	ID        string     `firestore:"-" firestore_key:""`
	Name      string     `firestore:"name"`
	CreatedAt time.Time  `firestore:"createdAt"`
	CreatedBy string     `firestore:"createdBy"`
	UpdatedAt time.Time  `firestore:"updatedAt"`
	UpdatedBy string     `firestore:"updatedBy"`
	DeletedAt *time.Time `firestore:"deletedAt"`
	DeletedBy string     `firestore:"deletedBy"`
	Version   int        `firestore:"version"`
}
