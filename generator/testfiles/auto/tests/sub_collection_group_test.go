//go:build internal
// +build internal

package tests

import (
	"context"
	"reflect"
	"sort"
	"testing"

	model "github.com/go-generalize/volcago/generator/testfiles/auto"
	"golang.org/x/xerrors"
)

// TestCollectionGroupRepositoryWithParent checks that the repository of a collection group that gets a
// parent document works on the collection of that parent only, and not on every parent.
func TestCollectionGroupRepositoryWithParent(t *testing.T) {
	client := initFirestoreClient(t)
	defer client.Close()

	ctx := context.Background()
	parents := client.Collection("collection_group_parents")
	parentA, parentB := parents.NewDoc(), parents.NewDoc()

	insert := func(parent model.SubCollectionRepository, n int) []string {
		t.Helper()

		subjects := make([]*model.SubCollection, n)
		for i := range subjects {
			subjects[i] = &model.SubCollection{Flag: true}
		}
		ids, err := parent.InsertMulti(ctx, subjects)
		if err != nil {
			t.Fatalf("failed to insert: %+v", err)
		}
		sort.Strings(ids)

		return ids
	}
	idsA := insert(model.NewSubCollectionRepository(client, parentA), 2)
	idsB := insert(model.NewSubCollectionRepository(client, parentB), 3)

	param := func() *model.SubCollectionSearchParam {
		return &model.SubCollectionSearchParam{Flag: model.NewQueryChainer().Equal(true)}
	}
	idsOf := func(subjects []*model.SubCollection) []string {
		ids := make([]string, len(subjects))
		for i, s := range subjects {
			ids[i] = s.ID
		}
		sort.Strings(ids)

		return ids
	}
	// check that repo finds the documents of the parent whose IDs are want, and no others.
	check := func(t *testing.T, repo model.SubCollectionRepository, want []string) {
		t.Helper()

		found, _, err := repo.SearchByParam(ctx, param())
		if err != nil {
			t.Fatalf("failed to search by param: %+v", err)
		}
		if got := idsOf(found); !reflect.DeepEqual(got, want) {
			t.Fatalf("SearchByParam found %v, want %v", got, want)
		}

		found, err = repo.Search(ctx, param(), nil)
		if err != nil {
			t.Fatalf("failed to search: %+v", err)
		}
		if got := idsOf(found); !reflect.DeepEqual(got, want) {
			t.Fatalf("Search found %v, want %v", got, want)
		}

		for _, id := range want {
			if _, err := repo.Get(ctx, id); err != nil {
				t.Fatalf("failed to get %s: %+v", id, err)
			}
		}
	}
	// checkGroup checks that repo searches every parent: the documents of both.
	checkGroup := func(t *testing.T, repo model.SubCollectionRepository) {
		t.Helper()

		found, _, err := repo.SearchByParam(ctx, param())
		if err != nil {
			t.Fatalf("failed to search by param: %+v", err)
		}
		got := map[string]bool{}
		for _, id := range idsOf(found) {
			got[id] = true
		}
		for _, id := range append(append([]string{}, idsA...), idsB...) {
			if !got[id] {
				t.Fatalf("the collection group does not find %s", id)
			}
		}
		if _, err := repo.Get(ctx, idsA[0]); !xerrors.Is(err, model.ErrNotAvailableCG) {
			t.Fatalf("Get of a collection group: %+v, want ErrNotAvailableCG", err)
		}
	}

	t.Run("NewRepositoryByParent", func(t *testing.T) {
		group := model.NewSubCollectionCollectionGroupRepository(client)

		repo := group.NewRepositoryByParent(parentA)
		check(t, repo, idsA)
		// The repository that it was called on is left as it was.
		checkGroup(t, group)

		check(t, group.NewRepositoryByParent(parentB), idsB)

		id, err := repo.Insert(ctx, &model.SubCollection{Flag: true})
		if err != nil {
			t.Fatalf("failed to insert: %+v", err)
		}
		if _, err := model.NewSubCollectionRepository(client, parentA).Get(ctx, id); err != nil {
			t.Fatalf("the document is not in the parent: %+v", err)
		}
		if _, err := model.NewSubCollectionRepository(client, parentB).Get(ctx, id); !xerrors.Is(err, model.ErrNotFound) {
			t.Fatalf("Get of the other parent: %+v, want ErrNotFound", err)
		}
		if err := repo.DeleteByID(ctx, id); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
	})

	t.Run("SetParentDoc", func(t *testing.T) {
		repo := model.NewSubCollectionCollectionGroupRepository(client)

		repo.SetParentDoc(parentA)
		check(t, repo, idsA)
		repo.SetParentDoc(parentB)
		check(t, repo, idsB)

		// A nil parent changes nothing.
		repo.SetParentDoc(nil)
		check(t, repo, idsB)

		repo.Free()
		checkGroup(t, repo)
	})

	t.Run("WithoutParent", func(t *testing.T) {
		repo := model.NewSubCollectionCollectionGroupRepository(client)
		checkGroup(t, repo)
		checkGroup(t, repo.NewRepositoryByParent(nil))
	})
}
