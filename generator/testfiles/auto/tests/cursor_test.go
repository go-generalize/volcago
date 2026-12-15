//go:build internal
// +build internal

package tests

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"cloud.google.com/go/firestore"
	model "github.com/go-generalize/volcago/generator/testfiles/auto"
)

// TestSearchByParamCursorDirection pages through seven tasks, with Count 0 to 6, in each direction of
// the cursor and checks that every page is in ascending order and that the pages cover the expected
// tasks once each.
func TestSearchByParamCursorDirection(t *testing.T) {
	client := initFirestoreClient(t)
	ctx := context.Background()
	taskRepo := model.NewTaskRepository(client)

	// The emulator keeps the data of earlier runs, so the tasks of this run are told apart by their Desc.
	marker := fmt.Sprintf("cursor-direction-%d", time.Now().UnixNano())
	tks := make([]*model.Task, 0, 7)
	for i := 0; i < 7; i++ {
		tks = append(tks, &model.Task{Desc: marker, Count: i, Created: time.Now()})
	}
	ids, err := taskRepo.InsertMulti(ctx, tks)
	if err != nil {
		t.Fatalf("%+v", err)
	}
	// Other tests count all the tasks of the collection.
	t.Cleanup(func() {
		if err := taskRepo.DeleteMultiByIDs(ctx, ids); err != nil {
			t.Errorf("%+v", err)
		}
	})

	newParam := func(key string, before, exclusive bool, limit int) *model.TaskSearchParam {
		return &model.TaskSearchParam{
			Desc:            model.NewQueryChainer().Equal(marker),
			Count:           model.NewQueryChainer().Asc(),
			CursorKey:       key,
			CursorBefore:    before,
			CursorExclusive: exclusive,
			CursorLimit:     limit,
		}
	}

	// pages reads pages until NextCursorKey is empty, passing it back with the same direction.
	pages := func(t *testing.T, key string, before, exclusive bool, limit int) [][]int {
		t.Helper()
		var res [][]int
		for i := 0; ; i++ {
			if i > 10 {
				t.Fatalf("too many pages: %v", res)
			}
			tasks, paging, err := taskRepo.SearchByParam(ctx, newParam(key, before, exclusive, limit))
			if err != nil {
				t.Fatalf("%+v", err)
			}
			page := make([]int, 0, len(tasks))
			for _, tk := range tasks {
				page = append(page, tk.Count)
			}
			if paging.Length != len(tasks) {
				t.Fatalf("Length = %d, but %d tasks", paging.Length, len(tasks))
			}
			res = append(res, page)
			if paging.NextCursorKey == "" {
				return res
			}
			key = paging.NextCursorKey
		}
	}

	tests := []struct {
		name      string
		key       string
		before    bool
		exclusive bool
		limit     int
		want      [][]int
	}{
		{name: "StartAt", key: ids[1], limit: 2, want: [][]int{{1, 2}, {3, 4}, {5, 6}}},
		{name: "StartAfter", key: ids[1], exclusive: true, limit: 2, want: [][]int{{2, 3}, {4, 5}, {6}}},
		{name: "EndAt", key: ids[5], before: true, limit: 2, want: [][]int{{4, 5}, {2, 3}, {0, 1}}},
		{name: "EndBefore", key: ids[5], before: true, exclusive: true, limit: 2, want: [][]int{{3, 4}, {1, 2}, {0}}},
		{name: "LastPage", before: true, limit: 3, want: [][]int{{4, 5, 6}, {1, 2, 3}, {0}}},
		{name: "BeforeWithoutLimit", key: ids[2], before: true, want: [][]int{{0, 1, 2}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := pages(t, tt.key, tt.before, tt.exclusive, tt.limit)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("pages = %v, want %v", got, tt.want)
			}
		})
	}

	t.Run("BeforeNeedsOrderBy", func(t *testing.T) {
		param := &model.TaskSearchParam{
			Desc:         model.NewQueryChainer().Equal(marker),
			CursorKey:    ids[5],
			CursorBefore: true,
			CursorLimit:  2,
		}
		_, _, err := taskRepo.SearchByParam(ctx, param)
		if err == nil || !strings.Contains(err.Error(), "CursorBefore needs an OrderBy") {
			t.Fatalf("err = %v, want the error for CursorBefore without an OrderBy", err)
		}
	})

	t.Run("RangeFilterOrdered", func(t *testing.T) {
		param := newParam(ids[5], true, true, 2)
		param.Count = model.NewQueryChainer().GreaterThan(0).Asc()
		tasks, paging, err := taskRepo.SearchByParam(ctx, param)
		if err != nil {
			t.Fatalf("%+v", err)
		}
		got := make([]int, 0, len(tasks))
		for _, tk := range tasks {
			got = append(got, tk.Count)
		}
		if !reflect.DeepEqual(got, []int{3, 4}) || paging.NextCursorKey != ids[3] {
			t.Fatalf("got %v and next %q, want [3 4] and %q", got, paging.NextCursorKey, ids[3])
		}
	})

	// Firestore orders by a range-filtered field that the query does not order by after the document
	// ID once a cursor is given, so the pages could skip or repeat documents.
	for _, tt := range []struct {
		name              string
		before, exclusive bool
	}{
		{name: "RangeFilterNeedsOrderByBefore", before: true},
		{name: "RangeFilterNeedsOrderByExclusive", exclusive: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			param := newParam(ids[3], tt.before, tt.exclusive, 2)
			param.Count64 = model.NewQueryChainer().GreaterThanOrEqual(0)
			_, _, err := taskRepo.SearchByParam(ctx, param)
			if err == nil || !strings.Contains(err.Error(), "need an OrderBy on count64") {
				t.Fatalf("err = %v, want the error for the range filter on count64 without an OrderBy", err)
			}
		})
	}

	for _, tt := range []struct {
		name              string
		before, exclusive bool
		count             *model.QueryChainer
	}{
		{name: "ValueCursorBefore", before: true, count: model.NewQueryChainer().Asc().StartAt(1)},
		{name: "ValueCursorExclusive", exclusive: true, count: model.NewQueryChainer().Asc().EndBefore(5)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			param := newParam(ids[3], tt.before, tt.exclusive, 2)
			param.Count = tt.count
			_, _, err := taskRepo.SearchByParam(ctx, param)
			if err == nil || !strings.Contains(err.Error(), "cannot be used with the cursors of a QueryChainer") {
				t.Fatalf("err = %v, want the error for the cursor of a QueryChainer", err)
			}
		})
	}

	// An empty map key is not a valid field path, so the query keeps an error for the filter, which a
	// cursor would clear and the search would run without the filter.
	for _, tt := range []struct {
		name              string
		before, exclusive bool
	}{
		{name: "RejectedFilterStartAt"},
		{name: "RejectedFilterStartAfter", exclusive: true},
		{name: "RejectedFilterEndAt", before: true},
		{name: "RejectedFilterEndBefore", before: true, exclusive: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			param := newParam(ids[3], tt.before, tt.exclusive, 2)
			param.Flag = model.NewQueryChainer().Equal(map[string]float64{"": 1})
			tasks, _, err := taskRepo.SearchByParam(ctx, param)
			if err == nil || !strings.Contains(err.Error(), "invalid query") {
				t.Fatalf("err = %v and %d tasks, want the error of the rejected filter", err, len(tasks))
			}
		})
	}

	// A cursor of a QueryChainer, on a field after that of the rejected filter, does not clear the
	// error either, with or without CursorKey. The SDK rejects NaN in a range filter.
	for _, key := range []string{"", ids[1]} {
		t.Run(fmt.Sprintf("RejectedFilterValueCursor%q", key), func(t *testing.T) {
			param := newParam(key, false, false, 2)
			param.Count = model.NewQueryChainer().Asc().GreaterThan(math.NaN())
			// One value for each order, Count and Proportion.
			param.Proportion = model.NewQueryChainer().Asc().StartAt(0, 0.0)
			tasks, _, err := taskRepo.SearchByParam(ctx, param)
			if err == nil || !strings.Contains(err.Error(), "invalid query") {
				t.Fatalf("err = %v and %d tasks, want the error of the rejected filter", err, len(tasks))
			}
		})
	}

	// Without the options, CursorKey replaces the start of a QueryChainer, which has one value for two
	// orders here, as before.
	t.Run("CursorKeyReplacesValueCursor", func(t *testing.T) {
		param := newParam(ids[1], false, false, 2)
		param.Done = model.NewQueryChainer().Asc()
		param.Count = model.NewQueryChainer().Asc().StartAt(0)
		tasks, paging, err := taskRepo.SearchByParam(ctx, param)
		if err != nil {
			t.Fatalf("%+v", err)
		}
		got := make([]int, 0, len(tasks))
		for _, tk := range tasks {
			got = append(got, tk.Count)
		}
		if !reflect.DeepEqual(got, []int{1, 2}) || paging.NextCursorKey != ids[3] {
			t.Fatalf("got %v and next %q, want [1 2] and %q", got, paging.NextCursorKey, ids[3])
		}
	})

	t.Run("ExclusiveWithoutOrderBy", func(t *testing.T) {
		// Without an OrderBy the pages follow the document IDs, which the IDs given by Firestore do not
		// sort in the order of Count.
		want := []string{ids[1], ids[2], ids[3]}
		sort.Strings(want)
		var got []string
		key := want[0]
		for i := 0; key != ""; i++ {
			if i > 5 {
				t.Fatalf("too many pages: %v", got)
			}
			tasks, paging, err := taskRepo.SearchByParam(ctx, &model.TaskSearchParam{
				Desc:            model.NewQueryChainer().Equal(marker),
				Count:           model.NewQueryChainer().In([]int{1, 2, 3}),
				CursorKey:       key,
				CursorExclusive: true,
				CursorLimit:     1,
			})
			if err != nil {
				t.Fatalf("%+v", err)
			}
			for _, tk := range tasks {
				got = append(got, tk.ID)
			}
			key = paging.NextCursorKey
		}
		if !reflect.DeepEqual(got, want[1:]) {
			t.Fatalf("got %v, want %v", got, want[1:])
		}
	})

	// Done is false for every task, so the pages order the tasks by their IDs.
	t.Run("TiedValues", func(t *testing.T) {
		want := append([]string(nil), ids...)
		sort.Strings(want)
		for _, before := range []bool{false, true} {
			var pages [][]string
			key := ""
			for i := 0; i == 0 || key != ""; i++ {
				if i > 10 {
					t.Fatalf("too many pages: %v", pages)
				}
				tasks, paging, err := taskRepo.SearchByParam(ctx, &model.TaskSearchParam{
					Desc:            model.NewQueryChainer().Equal(marker),
					Done:            model.NewQueryChainer().Asc(),
					CursorKey:       key,
					CursorBefore:    before,
					CursorExclusive: true,
					CursorLimit:     3,
				})
				if err != nil {
					t.Fatalf("%+v", err)
				}
				page := make([]string, 0, len(tasks))
				for _, tk := range tasks {
					page = append(page, tk.ID)
				}
				pages = append(pages, page)
				key = paging.NextCursorKey
			}
			var got []string
			if before {
				for i := len(pages) - 1; i >= 0; i-- {
					got = append(got, pages[i]...)
				}
			} else {
				for _, page := range pages {
					got = append(got, page...)
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("before=%v: got %v, want %v", before, got, want)
			}
		}
	})

	t.Run("WithTx", func(t *testing.T) {
		err := taskRepo.RunInTransaction()(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			tasks, paging, err := taskRepo.SearchByParamWithTx(tx, newParam(ids[5], true, true, 2))
			if err != nil {
				return err
			}
			got := make([]int, 0, len(tasks))
			for _, tk := range tasks {
				got = append(got, tk.Count)
			}
			if !reflect.DeepEqual(got, []int{3, 4}) || paging.NextCursorKey != ids[3] {
				return fmt.Errorf("got %v and next %q, want [3 4] and %q", got, paging.NextCursorKey, ids[3])
			}
			return nil
		})
		if err != nil {
			t.Fatalf("%+v", err)
		}
	})
}
