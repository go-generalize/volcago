//go:build internal
// +build internal

package tests

import (
	"context"
	"strings"
	"testing"

	"cloud.google.com/go/firestore"
	model "github.com/go-generalize/volcago/generator/testfiles/auto"
	"golang.org/x/xerrors"
)

const parentUniqueEmail = "member@example.com"

// parentUniqueRepos returns the repositories of two new parents.
func parentUniqueRepos(t *testing.T) (client *firestore.Client, a, b *firestore.DocumentRef, repoA, repoB model.ParentUniqueRepository) {
	t.Helper()

	client = initFirestoreClient(t)
	t.Cleanup(func() { client.Close() })
	parents := client.Collection("parent_unique_parents")
	a, b = parents.NewDoc(), parents.NewDoc()

	return client, a, b, model.NewParentUniqueRepository(client, a), model.NewParentUniqueRepository(client, b)
}

func insertParentUnique(t *testing.T, repo model.ParentUniqueRepository, subject *model.ParentUnique) string {
	t.Helper()

	id, err := repo.Insert(context.Background(), subject)
	if err != nil {
		t.Fatalf("failed to insert %+v: %+v", subject, err)
	}

	return id
}

func wantParentUniqueTaken(t *testing.T, repo model.ParentUniqueRepository, subject *model.ParentUnique) {
	t.Helper()

	if _, err := repo.Insert(context.Background(), subject); !xerrors.Is(err, model.ErrUniqueConstraint) {
		t.Fatalf("want ErrUniqueConstraint for %+v, got %+v", subject, err)
	}
}

func TestParentUniqueInsert(t *testing.T) {
	client, a, _, repoA, repoB := parentUniqueRepos(t)
	code := client.Collection("codes").NewDoc().ID

	insertParentUnique(t, repoA, &model.ParentUnique{Email: parentUniqueEmail, Code: code})
	wantParentUniqueTaken(t, repoA, &model.ParentUnique{Email: parentUniqueEmail})
	insertParentUnique(t, repoB, &model.ParentUnique{Email: parentUniqueEmail})
	// The field without the scope is unique among the documents of every parent.
	wantParentUniqueTaken(t, repoB, &model.ParentUnique{Code: code})

	t.Run("Collection of the record", func(t *testing.T) {
		m := &collectConflicts{}
		ctx := context.WithValue(context.Background(), model.UniqueMiddlewareKey{}, m)
		// The repository keeps the first middleware that it gets, so it is a new one.
		if _, err := model.NewParentUniqueRepository(client, a).Insert(ctx, &model.ParentUnique{Email: parentUniqueEmail}); err == nil {
			t.Fatal("the email is inserted again")
		}
		want := "parent_unique_parents/" + a.ID + "/ParentUnique"
		if len(m.got) != 1 || m.got[0].Collection != want || m.got[0].Data != "Email" || m.got[0].Value != parentUniqueEmail {
			t.Errorf("got the conflicts %+v, want one of Email in %s", m.got, want)
		}
	})
}

// collectConflicts is a middleware of the unique constraints that keeps the conflicts it gets.
type collectConflicts struct{ got []*model.Unique }

func (m *collectConflicts) WrapError(_ context.Context, err error, uniques []*model.Unique) error {
	m.got = append(m.got, uniques...)

	return err
}

func TestParentUniqueUpdate(t *testing.T) {
	ctx := context.Background()
	_, _, _, repoA, repoB := parentUniqueRepos(t)

	id := insertParentUnique(t, repoA, &model.ParentUnique{Email: parentUniqueEmail})
	insertParentUnique(t, repoB, &model.ParentUnique{Email: parentUniqueEmail})

	if err := repoA.Update(ctx, &model.ParentUnique{ID: id, Email: "new@example.com"}); err != nil {
		t.Fatalf("failed to update: %+v", err)
	}
	wantParentUniqueTaken(t, repoA, &model.ParentUnique{Email: "new@example.com"})
	wantParentUniqueTaken(t, repoB, &model.ParentUnique{Email: parentUniqueEmail})

	// The old value is free in the parent of the document only.
	other := insertParentUnique(t, repoA, &model.ParentUnique{Email: parentUniqueEmail})
	err := repoA.Update(ctx, &model.ParentUnique{ID: other, Email: "new@example.com"})
	if !xerrors.Is(err, model.ErrUniqueConstraint) {
		t.Fatalf("want ErrUniqueConstraint, got %+v", err)
	}
}

func TestParentUniqueDelete(t *testing.T) {
	ctx := context.Background()
	_, _, _, repoA, repoB := parentUniqueRepos(t)

	id := insertParentUnique(t, repoA, &model.ParentUnique{Email: parentUniqueEmail})
	insertParentUnique(t, repoB, &model.ParentUnique{Email: parentUniqueEmail})

	if err := repoA.DeleteByID(ctx, id); err != nil {
		t.Fatalf("failed to delete: %+v", err)
	}
	wantParentUniqueTaken(t, repoB, &model.ParentUnique{Email: parentUniqueEmail})
	insertParentUnique(t, repoA, &model.ParentUnique{Email: parentUniqueEmail})
}

// TestParentUniqueChangedParent checks that the scope follows the parent of the repository, and that a
// repository made for another parent leaves that of the first one alone.
func TestParentUniqueChangedParent(t *testing.T) {
	client, a, b, repoA, _ := parentUniqueRepos(t)
	insertParentUnique(t, repoA, &model.ParentUnique{Email: parentUniqueEmail})

	insertParentUnique(t, repoA.NewRepositoryByParent(b), &model.ParentUnique{Email: parentUniqueEmail})
	wantParentUniqueTaken(t, repoA, &model.ParentUnique{Email: parentUniqueEmail})

	group := model.NewParentUniqueCollectionGroupRepository(client)
	group.SetParentDoc(a)
	wantParentUniqueTaken(t, group, &model.ParentUnique{Email: parentUniqueEmail})
	group.SetParentDoc(client.Collection("parent_unique_parents").NewDoc())
	insertParentUnique(t, group, &model.ParentUnique{Email: parentUniqueEmail})
}

func TestParentUniqueInsertMultiWithTx(t *testing.T) {
	ctx := context.Background()
	client, _, _, repoA, repoB := parentUniqueRepos(t)

	err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
		_, err := repoA.InsertMultiWithTx(cx, tx, []*model.ParentUnique{{Email: parentUniqueEmail}, {Email: parentUniqueEmail}})
		return err
	})
	if !xerrors.Is(err, model.ErrUniqueConstraint) {
		t.Fatalf("want ErrUniqueConstraint, got %+v", err)
	}

	err = client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
		for _, repo := range []model.ParentUniqueRepository{repoA, repoB} {
			if _, err := repo.InsertMultiWithTx(cx, tx, []*model.ParentUnique{{Email: parentUniqueEmail}}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("failed to insert under two parents in a transaction: %+v", err)
	}
	wantParentUniqueTaken(t, repoA, &model.ParentUnique{Email: parentUniqueEmail})
	wantParentUniqueTaken(t, repoB, &model.ParentUnique{Email: parentUniqueEmail})
}

// TestParentUniqueSeparator checks that parents whose IDs hold the separator of the key of a record do
// not share records: joined without the length of the path, both keys are the same.
func TestParentUniqueSeparator(t *testing.T) {
	client := initFirestoreClient(t)
	defer client.Close()

	doc := client.Collection("parent_unique_parents").NewDoc()
	short := doc.Collection("x").Doc("a")
	long := doc.Collection("x").Doc("a#ParentUnique#Email#b")

	insertParentUnique(t, model.NewParentUniqueRepository(client, short), &model.ParentUnique{Email: "b#ParentUnique#Email#c"})
	insertParentUnique(t, model.NewParentUniqueRepository(client, long), &model.ParentUnique{Email: "c"})
}

// moveParent is a middleware that changes the parent of the repository that it runs in.
type moveParent struct {
	repo   model.ParentUniqueRepository
	parent *firestore.DocumentRef
}

func (m *moveParent) BeforeInsert(context.Context, *model.ParentUnique) (bool, error) {
	m.repo.SetParentDoc(m.parent)

	return true, nil
}

func (m *moveParent) BeforeUpdate(context.Context, *model.ParentUnique, *model.ParentUnique) (bool, error) {
	return true, nil
}

func (m *moveParent) BeforeDelete(context.Context, *model.ParentUnique, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *moveParent) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

// TestParentUniqueErrors checks that nothing is written when the parent that the constraint is for is
// not that of the document.
func TestParentUniqueErrors(t *testing.T) {
	ctx := context.Background()
	client, a, b, _, _ := parentUniqueRepos(t)

	t.Run("no parent", func(t *testing.T) {
		_, err := model.NewParentUniqueRepository(client, nil).Insert(ctx, &model.ParentUnique{Email: parentUniqueEmail})
		if err == nil || !strings.Contains(err.Error(), "parent document") {
			t.Errorf("want an error about the parent document, got %+v", err)
		}
	})

	t.Run("parent changed by a middleware", func(t *testing.T) {
		m := &moveParent{parent: b}
		m.repo = model.NewParentUniqueRepository(client, a, m)
		if _, err := m.repo.Insert(ctx, &model.ParentUnique{Email: parentUniqueEmail}); err == nil {
			t.Error("a document is inserted under another parent than its constraint")
		}
		for _, parent := range []*firestore.DocumentRef{a, b} {
			docs, err := parent.Collection("ParentUnique").Documents(ctx).GetAll()
			if err != nil {
				t.Fatalf("%+v", err)
			}
			if len(docs) != 0 {
				t.Errorf("%d documents under %s, want none", len(docs), parent.ID)
			}
		}
	})
}
