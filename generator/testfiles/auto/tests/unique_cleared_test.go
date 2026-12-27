//go:build internal
// +build internal

package tests

import (
	"context"
	"fmt"
	"testing"
	"time"

	"cloud.google.com/go/firestore"
	model "github.com/go-generalize/volcago/generator/testfiles/auto"
)

// TestClearedUniqueValue checks that an update that leaves the document without any unique value frees the old value.
func TestClearedUniqueValue(t *testing.T) {
	client := initFirestoreClient(t)
	defer client.Close()

	ctx := context.Background()
	repo := model.NewCustomUniqueRepository(client)

	for _, tt := range []struct {
		name   string
		update func(subject *model.CustomUnique) error
	}{
		{name: "Update", update: func(subject *model.CustomUnique) error { return repo.Update(ctx, subject) }},
		{name: "UpdateWithTx", update: func(subject *model.CustomUnique) error {
			return client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
				return repo.UpdateWithTx(cx, tx, subject)
			})
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// The emulator keeps its data, so every run uses its own value.
			email := fmt.Sprintf("cleared-%s-%d@example.com", tt.name, time.Now().UnixNano())
			id, err := repo.Insert(ctx, &model.CustomUnique{Email: email})
			if err != nil {
				t.Fatalf("failed to insert: %+v", err)
			}

			if err := tt.update(&model.CustomUnique{ID: id, Name: "cleared"}); err != nil {
				t.Fatalf("failed to clear the value: %+v", err)
			}
			docs, err := client.Collection("CustomUniqueRecords").Where("Value", "==", email).Documents(ctx).GetAll()
			if err != nil {
				t.Fatalf("%+v", err)
			}
			if len(docs) != 0 {
				t.Errorf("%d records of the cleared value, want none", len(docs))
			}

			if _, err := repo.Insert(ctx, &model.CustomUnique{Email: email}); err != nil {
				t.Errorf("the cleared value is still taken: %+v", err)
			}
			// A document without a value is updated as before.
			if err := tt.update(&model.CustomUnique{ID: id, Name: "again"}); err != nil {
				t.Errorf("failed to update the document without a value: %+v", err)
			}
		})
	}
}
