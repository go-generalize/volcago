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
	"golang.org/x/xerrors"
)

// TestRestoredUniqueValue checks that a unique value that a transaction takes away from a document and gives back to
// it is still taken after the transaction.
func TestRestoredUniqueValue(t *testing.T) {
	client := initFirestoreClient(t)
	defer client.Close()

	ctx := context.Background()
	repo := model.NewCustomUniqueRepository(client)

	for _, tt := range []struct {
		name  string
		write func(cx context.Context, tx *firestore.Transaction, id, email, other string) error
	}{
		{name: "changed", write: func(cx context.Context, tx *firestore.Transaction, id, email, other string) error {
			if err := repo.UpdateWithTx(cx, tx, &model.CustomUnique{ID: id, Email: other}); err != nil {
				return err
			}
			return repo.UpdateWithTx(cx, tx, &model.CustomUnique{ID: id, Email: email})
		}},
		{name: "cleared", write: func(cx context.Context, tx *firestore.Transaction, id, email, _ string) error {
			if err := repo.UpdateWithTx(cx, tx, &model.CustomUnique{ID: id}); err != nil {
				return err
			}
			return repo.UpdateWithTx(cx, tx, &model.CustomUnique{ID: id, Email: email})
		}},
		{name: "deleted", write: func(cx context.Context, tx *firestore.Transaction, id, email, _ string) error {
			if err := repo.DeleteWithTx(cx, tx, &model.CustomUnique{ID: id, Email: email}); err != nil {
				return err
			}
			return repo.UpdateWithTx(cx, tx, &model.CustomUnique{ID: id, Email: email})
		}},
		{name: "UpdateMultiWithTx", write: func(cx context.Context, tx *firestore.Transaction, id, email, other string) error {
			if err := repo.UpdateMultiWithTx(cx, tx, []*model.CustomUnique{{ID: id, Email: other}}); err != nil {
				return err
			}
			return repo.UpdateMultiWithTx(cx, tx, []*model.CustomUnique{{ID: id, Email: email}})
		}},
		{name: "UpdateMultiWithTx once", write: func(cx context.Context, tx *firestore.Transaction, id, email, other string) error {
			return repo.UpdateMultiWithTx(cx, tx, []*model.CustomUnique{{ID: id, Email: other}, {ID: id, Email: email}})
		}},
		{name: "unchanged", write: func(cx context.Context, tx *firestore.Transaction, id, email, _ string) error {
			return repo.UpdateWithTx(cx, tx, &model.CustomUnique{ID: id, Email: email, Name: "renamed"})
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// The emulator keeps its data, so every run uses its own values.
			email := fmt.Sprintf("restored-%s-%d@example.com", tt.name, time.Now().UnixNano())
			id, err := repo.Insert(ctx, &model.CustomUnique{Email: email})
			if err != nil {
				t.Fatalf("failed to insert: %+v", err)
			}

			if err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
				return tt.write(cx, tx, id, email, "other-"+email)
			}); err != nil {
				t.Fatalf("failed to write in the transaction: %+v", err)
			}

			got, err := repo.Get(ctx, id)
			if err != nil {
				t.Fatalf("failed to get: %+v", err)
			}
			if got.Email != email {
				t.Fatalf("the document has %q, want %q", got.Email, email)
			}
			if _, err := repo.Insert(ctx, &model.CustomUnique{Email: email}); !xerrors.Is(err, model.ErrUniqueConstraint) {
				t.Errorf("another document with the value: %v, want ErrUniqueConstraint", err)
			}

			// The record is still the one of the document: a later update frees the value.
			if err := repo.Update(ctx, &model.CustomUnique{ID: id, Email: "last-" + email}); err != nil {
				t.Fatalf("failed to update: %+v", err)
			}
			if _, err := repo.Insert(ctx, &model.CustomUnique{Email: email}); err != nil {
				t.Errorf("the value is still taken after an update: %+v", err)
			}
		})
	}
}

// TestReplacedUniqueValue checks that a unique value is free after a call that updates the document twice, first with
// the value and then with another one.
func TestReplacedUniqueValue(t *testing.T) {
	client := initFirestoreClient(t)
	defer client.Close()

	ctx := context.Background()
	repo := model.NewCustomUniqueRepository(client)

	email := fmt.Sprintf("replaced-%d@example.com", time.Now().UnixNano())
	id, err := repo.Insert(ctx, &model.CustomUnique{Email: email})
	if err != nil {
		t.Fatalf("failed to insert: %+v", err)
	}
	if err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
		return repo.UpdateMultiWithTx(cx, tx, []*model.CustomUnique{{ID: id, Email: email}, {ID: id, Email: "other-" + email}})
	}); err != nil {
		t.Fatalf("failed to update: %+v", err)
	}
	if _, err := repo.Insert(ctx, &model.CustomUnique{Email: email}); err != nil {
		t.Errorf("the replaced value is still taken: %+v", err)
	}
	if _, err := repo.Insert(ctx, &model.CustomUnique{Email: "other-" + email}); !xerrors.Is(err, model.ErrUniqueConstraint) {
		t.Errorf("another document with the new value: %v, want ErrUniqueConstraint", err)
	}
}

// callInUpdate is a middleware that calls a function before each document is updated.
type callInUpdate struct {
	model.CustomUniqueRepositoryMiddleware
	call func(ctx context.Context, id string) error
}

func (m *callInUpdate) BeforeUpdate(ctx context.Context, _, subject *model.CustomUnique) (bool, error) {
	return true, m.call(ctx, subject.ID)
}

// TestUniqueMiddlewareReadsInTx checks that a before middleware can read in the transaction when the unique values do
// not change: Firestore refuses a read after a write.
func TestUniqueMiddlewareReadsInTx(t *testing.T) {
	client := initFirestoreClient(t)
	defer client.Close()

	ctx := context.Background()
	plain := model.NewCustomUniqueRepository(client)

	subjects := make([]*model.CustomUnique, 2)
	for i := range subjects {
		subjects[i] = &model.CustomUnique{Email: fmt.Sprintf("read-%d-%d@example.com", i, time.Now().UnixNano())}
		id, err := plain.Insert(ctx, subjects[i])
		if err != nil {
			t.Fatalf("failed to insert: %+v", err)
		}
		subjects[i].ID = id
	}

	for name, update := range map[string]func(context.Context, *firestore.Transaction, model.CustomUniqueRepository) error{
		"UpdateWithTx": func(cx context.Context, tx *firestore.Transaction, repo model.CustomUniqueRepository) error {
			return repo.UpdateWithTx(cx, tx, subjects[0])
		},
		"UpdateMultiWithTx": func(cx context.Context, tx *firestore.Transaction, repo model.CustomUniqueRepository) error {
			return repo.UpdateMultiWithTx(cx, tx, subjects)
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
				return update(cx, tx, model.NewCustomUniqueRepository(client, &callInUpdate{call: func(_ context.Context, id string) error {
					_, err := plain.GetWithTx(tx, id)
					return err
				}}))
			}); err != nil {
				t.Errorf("failed to update: %+v", err)
			}
		})
	}
}

// TestUniqueMiddlewareUpdatesAnother checks that the value of a document that a before middleware updates and then
// deletes is free: the call that runs the middleware writes only the records of its own documents.
func TestUniqueMiddlewareUpdatesAnother(t *testing.T) {
	client := initFirestoreClient(t)
	defer client.Close()

	ctx := context.Background()
	plain := model.NewCustomUniqueRepository(client)

	subject := &model.CustomUnique{Email: fmt.Sprintf("subject-%d@example.com", time.Now().UnixNano())}
	another := &model.CustomUnique{Email: "another-" + subject.Email}
	for _, s := range []*model.CustomUnique{subject, another} {
		id, err := plain.Insert(ctx, s)
		if err != nil {
			t.Fatalf("failed to insert: %+v", err)
		}
		s.ID = id
	}

	if err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
		repo := model.NewCustomUniqueRepository(client, &callInUpdate{call: func(mctx context.Context, _ string) error {
			if err := plain.Update(mctx, another); err != nil {
				return err
			}
			return plain.DeleteWithTx(mctx, tx, another)
		}})
		return repo.UpdateWithTx(cx, tx, subject)
	}); err != nil {
		t.Fatalf("failed to update: %+v", err)
	}
	if _, err := plain.Insert(ctx, &model.CustomUnique{Email: another.Email}); err != nil {
		t.Errorf("the value of the deleted document is still taken: %+v", err)
	}
}
