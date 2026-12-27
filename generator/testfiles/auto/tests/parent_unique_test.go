//go:build internal
// +build internal

package tests

import (
	"context"
	"crypto/md5"
	"fmt"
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

// TestParentUniqueRecordIDs fixes the IDs of the records, which the data that is already stored has: another ID would
// lose the constraints of it.
func TestParentUniqueRecordIDs(t *testing.T) {
	client, a, _, repoA, _ := parentUniqueRepos(t)
	code := client.Collection("codes").NewDoc().ID
	insertParentUnique(t, repoA, &model.ParentUnique{Email: parentUniqueEmail, Code: code})

	path := "parent_unique_parents/" + a.ID
	for _, tt := range []struct{ key, collection string }{
		{key: "ParentUnique#Code#" + code, collection: "ParentUnique"},
		{
			key:        fmt.Sprintf("/%d:%s#ParentUnique#Email#%s", len(path), path, parentUniqueEmail),
			collection: path + "/ParentUnique",
		},
	} {
		doc, err := client.Collection("Unique").Doc(fmt.Sprintf("%x", md5.Sum([]byte(tt.key)))).Get(context.Background())
		if err != nil {
			t.Errorf("no record for the key %s: %+v", tt.key, err)
			continue
		}
		if got := doc.Data()["Collection"]; got != tt.collection {
			t.Errorf("Collection of the record for the key %s is %v, want %s", tt.key, got, tt.collection)
		}
	}
}

// moveParent is a middleware that changes the parent of the repository that it runs in, when it has one.
type moveParent struct {
	repo   model.ParentUniqueRepository
	parent *firestore.DocumentRef
	// overwrite is the reference that it changes in place, when it is set.
	overwrite *firestore.DocumentRef
}

func (m *moveParent) move() (bool, error) {
	if m.overwrite != nil {
		*m.overwrite = *m.parent
	}
	if m.repo != nil {
		m.repo.SetParentDoc(m.parent)
	}

	return true, nil
}

func (m *moveParent) BeforeInsert(context.Context, *model.ParentUnique) (bool, error) {
	return m.move()
}

func (m *moveParent) BeforeUpdate(context.Context, *model.ParentUnique, *model.ParentUnique) (bool, error) {
	return m.move()
}

func (m *moveParent) BeforeDelete(context.Context, *model.ParentUnique, ...model.DeleteOption) (bool, error) {
	return m.move()
}

func (m *moveParent) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

// TestParentUniqueErrors checks that no document is written, changed or deleted when the parent that the constraint is
// for is not that of the document.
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

	t.Run("parent in another database", func(t *testing.T) {
		parent := client.Collection("parent_unique_parents").NewDoc()
		other := *parent
		other.Path = strings.Replace(parent.Path, "/databases/(default)/", "/databases/other/", 1)
		if other.Path == parent.Path {
			t.Fatalf("no database in %s", parent.Path)
		}
		m := &moveParent{parent: &other}
		m.repo = model.NewParentUniqueRepository(client, parent, m)
		_, err := m.repo.Insert(ctx, &model.ParentUnique{Email: parentUniqueEmail})
		if err == nil || !strings.Contains(err.Error(), "parent document changed") {
			t.Errorf("want an error about the changed parent document, got %+v", err)
		}
	})

	t.Run("parent overwritten by a middleware", func(t *testing.T) {
		parent := client.Collection("parent_unique_parents").NewDoc()
		m := &moveParent{overwrite: parent, parent: b}
		if _, err := model.NewParentUniqueRepository(client, parent, m).Insert(ctx, &model.ParentUnique{Email: "overwritten@example.com"}); err == nil {
			t.Error("a document is inserted under another parent than its constraint")
		}
	})

	for _, tt := range []struct {
		name string
		do   func(repo model.ParentUniqueRepository, id string) error
	}{
		{name: "update", do: func(repo model.ParentUniqueRepository, id string) error {
			return repo.Update(ctx, &model.ParentUnique{ID: id, Email: "changed@example.com"})
		}},
		{name: "delete", do: func(repo model.ParentUniqueRepository, id string) error { return repo.DeleteByID(ctx, id) }},
	} {
		t.Run("parent changed by a middleware in "+tt.name, func(t *testing.T) {
			parent := client.Collection("parent_unique_parents").NewDoc()
			id := insertParentUnique(t, model.NewParentUniqueRepository(client, parent), &model.ParentUnique{Email: parentUniqueEmail})

			m := &moveParent{parent: b}
			m.repo = model.NewParentUniqueRepository(client, parent, m)
			if err := tt.do(m.repo, id); err == nil || !strings.Contains(err.Error(), "parent document changed") {
				t.Errorf("want an error about the changed parent document, got %+v", err)
			}
			got, err := model.NewParentUniqueRepository(client, parent).Get(ctx, id)
			if err != nil {
				t.Fatalf("%+v", err)
			}
			if got.Email != parentUniqueEmail {
				t.Errorf("the email is %s, want %s", got.Email, parentUniqueEmail)
			}
		})
	}
}
