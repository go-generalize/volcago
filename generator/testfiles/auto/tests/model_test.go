//go:build internal
// +build internal

package tests

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"cloud.google.com/go/firestore"
	model "github.com/go-generalize/volcago/generator/testfiles/auto"
	"golang.org/x/xerrors"
)

var desc = "Hello, World!"

func initFirestoreClient(t *testing.T) *firestore.Client {
	t.Helper()

	if os.Getenv("FIRESTORE_EMULATOR_HOST") == "" {
		os.Setenv("FIRESTORE_EMULATOR_HOST", "localhost:8000")
	}

	if os.Getenv("FIRESTORE_PROJECT_ID") == "" {
		os.Setenv("FIRESTORE_PROJECT_ID", "project-id-in-google")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client, err := firestore.NewClient(ctx, os.Getenv("FIRESTORE_PROJECT_ID"))

	if err != nil {
		t.Fatalf("failed to initialize firestore client: %+v", err)
	}

	return client
}

func compareTask(t *testing.T, expected, actual *model.Task) {
	t.Helper()

	if actual.ID != expected.ID {
		t.Fatalf("unexpected identity: %s (expected: %s)", actual.ID, expected.ID)
	}

	if !actual.Created.Equal(expected.Created) {
		t.Fatalf("unexpected time: %s(expected: %s)", actual.Created, expected.Created)
	}

	if actual.Desc != expected.Desc {
		t.Fatalf("unexpected desc: %s(expected: %s)", actual.Desc, expected.Created)
	}

	if actual.Done != expected.Done {
		t.Fatalf("unexpected done: %v(expected: %v)", actual.Done, expected.Done)
	}
}

func TestFirestore(t *testing.T) {
	client := initFirestoreClient(t)

	taskRepo := model.NewTaskRepository(client)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	var ids []string
	defer func() {
		defer cancel()
		if err := taskRepo.DeleteMultiByIDs(ctx, ids); err != nil {
			t.Fatal(err)
		}
	}()

	now := time.Unix(0, time.Now().UnixNano()).UTC()

	t.Run("Multi", func(tr *testing.T) {
		tks := make([]*model.Task, 0)
		for i := int64(1); i <= 10; i++ {
			tk := &model.Task{
				Desc:       fmt.Sprintf("%s%d", desc, i),
				Created:    now,
				Done:       true,
				Done2:      false,
				Count:      int(i),
				Count64:    0,
				Proportion: 0.12345 + float64(i),
				NameList:   []string{"a", "b", "c"},
				Flag: map[string]float64{
					"1": 1.1,
					"2": 2.2,
					"3": 3.3,
				},
			}
			tks = append(tks, tk)
		}
		idList, err := taskRepo.InsertMulti(ctx, tks)
		if err != nil {
			tr.Fatalf("%+v", err)
		}
		ids = append(ids, idList...)

		tks2 := make([]*model.Task, 0)
		for i := int64(1); i <= 10; i++ {
			tk := &model.Task{
				ID:         ids[i-1],
				Desc:       fmt.Sprintf("%s%d", desc, i),
				Created:    now,
				Done:       true,
				Done2:      false,
				Count:      int(i),
				Count64:    i,
				Proportion: 0.12345 + float64(i),
				NameList:   []string{"a", "b", "c"},
				Flag: map[string]float64{
					"4": 4.4,
					"5": 5.5,
					"6": 6.6,
				},
			}
			tks2 = append(tks2, tk)
		}
		if err := taskRepo.UpdateMulti(ctx, tks2); err != nil {
			tr.Fatalf("%+v", err)
		}

		if tks[0].ID != tks2[0].ID {
			tr.Fatalf("unexpected identity: %s (expected: %s)", tks[0].ID, tks2[0].ID)
		}
	})

	t.Run("Single", func(tr *testing.T) {
		tk := &model.Task{
			Desc:       fmt.Sprintf("%s%d", desc, 1001),
			Created:    now,
			Done:       true,
			Done2:      false,
			Count:      11,
			Count64:    11,
			Proportion: 11.12345,
			NameList:   []string{"a", "b", "c"},
			Flag: map[string]float64{
				"1": 1.1,
				"2": 2.2,
				"3": 3.3,
			},
		}
		id, err := taskRepo.Insert(ctx, tk)
		if err != nil {
			tr.Fatalf("%+v", err)
		}
		ids = append(ids, id)

		tk.Count++
		tk.Flag["4"] = 4.4
		if err = taskRepo.Update(ctx, tk); err != nil {
			tr.Fatalf("%+v", err)
		}

		tsk, err := taskRepo.Get(ctx, tk.ID)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if tsk.Count != 12 {
			tr.Fatalf("unexpected Count: %d (expected: %d)", tsk.Count, 12)
		}

		if _, ok := tsk.Flag["4"]; !ok {
			tr.Fatalf("unexpected Flag: %v (expected: %v)", ok, true)
		}

		tr.Run("UpdateBuilder", func(ttr *testing.T) {
			desc1002 := fmt.Sprintf("%s%d", desc, 1002)

			updateParam := &model.TaskUpdateParam{
				Desc:       desc1002,
				Created:    firestore.ServerTimestamp,
				Done:       false,
				Count:      firestore.Increment(1),
				Count64:    firestore.Increment(2),
				Proportion: firestore.Increment(0.1),
			}

			if err = taskRepo.StrictUpdate(ctx, tsk.ID, updateParam); err != nil {
				ttr.Fatalf("%+v", err)
			}

			tsk, err = taskRepo.Get(ctx, tk.ID)
			if err != nil {
				ttr.Fatalf("%+v", err)
			}

			if tsk.Desc != desc1002 {
				ttr.Fatalf("unexpected Desc: %s (expected: %s)", tsk.Desc, desc1002)
			}

			if tsk.Created.Before(now) {
				ttr.Fatalf("unexpected Created > now: %t (expected: %t)", tsk.Created.Before(now), tsk.Created.After(now))
			}

			if tsk.Done {
				ttr.Fatalf("unexpected Done: %t (expected: %t)", tsk.Done, false)
			}

			if tsk.Count != 13 {
				ttr.Fatalf("unexpected Count: %d (expected: %d)", tsk.Count, 13)
			}

			if tsk.Count64 != 13 {
				ttr.Fatalf("unexpected Count64: %d (expected: %d)", tsk.Count64, 13)
			}

			if tsk.Proportion != 11.22345 {
				ttr.Fatalf("unexpected Proportion: %g (expected: %g)", tsk.Proportion, 11.22345)
			}
		})

		tr.Run("ParentDocWithNewInstance", func(ttr *testing.T) {
			subTask := &model.SubCollection{
				Flag: true,
			}

			subTaskRepo := model.NewSubCollectionRepository(client, nil).
				NewRepositoryByParent(taskRepo.GetDocRef(id))
			id, err := subTaskRepo.Insert(ctx, subTask)
			if err != nil {
				ttr.Fatalf("unexpected err: %+v", err)
			}
			gotSubTask, err := subTaskRepo.Get(ctx, id)
			if err != nil {
				ttr.Fatalf("unexpected err: %+v", err)
			}
			if subTask.Flag != gotSubTask.Flag {
				ttr.Fatal("wrong model")
			}
		})
	})
}

func TestFirestoreTransaction_Single(t *testing.T) {
	client := initFirestoreClient(t)

	taskRepo := model.NewTaskRepository(client)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	var ids []string
	defer func() {
		defer cancel()
		if err := taskRepo.DeleteMultiByIDs(ctx, ids); err != nil {
			t.Fatal(err)
		}
	}()

	now := time.Unix(0, time.Now().UnixNano())

	t.Run("Insert", func(tr *testing.T) {
		err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			tk := &model.Task{
				Desc:       fmt.Sprintf("%s01", desc),
				Created:    now,
				Done:       true,
				Done2:      false,
				Count:      10,
				Count64:    11,
				Proportion: 11.12345,
				NameList:   []string{"a", "b", "c"},
				Flag: map[string]float64{
					"1": 1.1,
					"2": 2.2,
					"3": 3.3,
				},
			}

			id, err := taskRepo.InsertWithTx(cx, tx, tk)
			if err != nil {
				return err
			}

			ids = append(ids, id)
			return nil
		})

		if err != nil {
			tr.Fatalf("error: %+v", err)
		}

		tsk, err := taskRepo.Get(ctx, ids[len(ids)-1])
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if tsk.Count != 10 {
			tr.Fatalf("unexpected Count: %d (expected: %d)", tsk.Count, 10)
		}
	})

	t.Run("Update", func(tr *testing.T) {
		tkID := ids[len(ids)-1]
		err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			tk, err := taskRepo.GetWithTx(tx, tkID)
			if err != nil {
				return err
			}

			if tk.Count != 10 {
				return fmt.Errorf("unexpected Count: %d (expected: %d)", tk.Count, 10)
			}

			tk.Count = 11
			if err = taskRepo.UpdateWithTx(cx, tx, tk); err != nil {
				return err
			}
			return nil
		})

		if err != nil {
			tr.Fatalf("error: %+v", err)
		}

		tsk, err := taskRepo.Get(ctx, tkID)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if tsk.Count != 11 {
			tr.Fatalf("unexpected Count: %d (expected: %d)", tsk.Count, 11)
		}
	})

	t.Run("UseUpdateBuilder", func(tr *testing.T) {
		tkID := ids[len(ids)-1]
		desc1002 := fmt.Sprintf("%s%d", desc, 1002)
		err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			tk, err := taskRepo.GetWithTx(tx, tkID)
			if err != nil {
				return err
			}

			if tk.Count != 11 {
				return fmt.Errorf("unexpected Count: %d (expected: %d)", tk.Count, 11)
			}

			updateParam := &model.TaskUpdateParam{
				Desc:       desc1002,
				Created:    firestore.ServerTimestamp,
				Done:       false,
				Count:      firestore.Increment(1),
				Count64:    firestore.Increment(2),
				Proportion: firestore.Increment(0.1),
			}
			if err = taskRepo.StrictUpdateWithTx(tx, tk.ID, updateParam); err != nil {
				return err
			}
			return nil
		})

		if err != nil {
			tr.Fatalf("error: %+v", err)
		}

		tsk, err := taskRepo.Get(ctx, tkID)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if tsk.Desc != desc1002 {
			tr.Fatalf("unexpected Desc: %s (expected: %s)", tsk.Desc, desc1002)
		}

		if tsk.Created.Before(now) {
			tr.Fatalf("unexpected Created > now: %t (expected: %t)", tsk.Created.Before(now), tsk.Created.After(now))
		}

		if tsk.Done {
			tr.Fatalf("unexpected Done: %t (expected: %t)", tsk.Done, false)
		}

		if tsk.Count != 12 {
			tr.Fatalf("unexpected Count: %d (expected: %d)", tsk.Count, 12)
		}

		if tsk.Count64 != 13 {
			tr.Fatalf("unexpected Count64: %d (expected: %d)", tsk.Count64, 13)
		}

		if tsk.Proportion != 11.22345 {
			tr.Fatalf("unexpected Proportion: %g (expected: %g)", tsk.Proportion, 11.22345)
		}
	})
}

func TestFirestoreTransaction_Multi(t *testing.T) {
	client := initFirestoreClient(t)

	taskRepo := model.NewTaskRepository(client)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	var ids []string
	defer func() {
		defer cancel()
		if err := taskRepo.DeleteMultiByIDs(ctx, ids); err != nil {
			t.Fatal(err)
		}
	}()

	now := time.Unix(0, time.Now().UnixNano())

	tks := make([]*model.Task, 0)
	t.Run("InsertMulti", func(tr *testing.T) {
		for i := int64(1); i <= 10; i++ {
			tk := &model.Task{
				ID:         fmt.Sprintf("Task_%d", i),
				Desc:       fmt.Sprintf("%s%d", desc, i),
				Created:    now,
				Done:       true,
				Done2:      false,
				Count:      int(i),
				Count64:    0,
				NameList:   []string{"a", "b", "c"},
				Proportion: 0.12345 + float64(i),
				Flag: map[string]float64{
					"1": 1.1,
					"2": 2.2,
					"3": 3.3,
				},
			}
			tks = append(tks, tk)
		}

		if err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			idList, err := taskRepo.InsertMultiWithTx(ctx, tx, tks)
			if err != nil {
				return err
			}
			ids = append(ids, idList...)
			return nil
		}); err != nil {
			tr.Fatalf("error: %+v", err)
		}
	})

	tks2 := make([]*model.Task, 0)
	t.Run("UpdateMulti", func(tr *testing.T) {
		for i := int64(1); i <= 10; i++ {
			tk := &model.Task{
				ID:         ids[i-1],
				Desc:       fmt.Sprintf("%s%d", desc, i+1),
				Created:    now,
				Done:       false,
				Done2:      true,
				Count:      int(i),
				Count64:    i,
				NameList:   []string{"a", "b", "c"},
				Proportion: 0.12345 + float64(i),
				Flag: map[string]float64{
					"1": 1.1,
					"2": 2.2,
					"3": 3.3,
				},
			}
			tks2 = append(tks2, tk)
		}

		if err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			if err := taskRepo.UpdateMultiWithTx(cx, tx, tks2); err != nil {
				return err
			}
			return nil
		}); err != nil {
			tr.Fatalf("error: %+v", err)
		}

		if tks[0].ID != tks2[0].ID {
			tr.Fatalf("unexpected identity: %s (expected: %s)", tks[0].ID, tks2[0].ID)
		}
	})
}

func TestFirestoreQuery(t *testing.T) {
	client := initFirestoreClient(t)

	taskRepo := model.NewTaskRepository(client)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	var ids []string
	defer func() {
		defer cancel()
		if err := taskRepo.DeleteMultiByIDs(ctx, ids); err != nil {
			t.Fatalf("%+v\n", err)
		}
	}()

	now := time.Unix(0, time.Now().UnixNano())

	tks := make([]*model.Task, 0)
	for i := 1; i <= 10; i++ {
		tk := &model.Task{
			ID:         fmt.Sprintf("%d", i),
			Desc:       fmt.Sprintf("%s%d", desc, i),
			Created:    now.Add(time.Millisecond * time.Duration(i)),
			Done:       true,
			Done2:      false,
			Count:      i,
			Count64:    int64(i),
			NameList:   []string{"a", "b", "c"},
			Proportion: 0.12345 + float64(i),
			Flag: map[string]float64{
				"1": 1.1,
				"2": 2.2,
				"3": 3.3,
				"4": 4.4,
				"5": 5.5,
			},
			SliceSubTask: []*model.SubTask{
				{
					Name: "slice_nested",
				},
			},
			NestedSubTask: model.SubTask{
				Name: fmt.Sprintf("nested_sub_task_%d", i),
				NestedSubSubTask: model.SubSubTask{
					Name: fmt.Sprintf("nested_sub_sub_task_%d", i),
				},
				NestedRefSubSubTask: &model.SubSubTask{
					Name: fmt.Sprintf("nested_sub_ref_sub_task_%d", i),
				},
			},
			NestedRefSubTask: &model.SubTask{
				Name: fmt.Sprintf("nested_ref_sub_task_%d", i),
				NestedRefSubSubTask: &model.SubSubTask{
					Name: fmt.Sprintf("nested_ref_sub_ref_sub_task_%d", i),
				},
			},
		}
		tks = append(tks, tk)
	}
	ids, err := taskRepo.InsertMulti(ctx, tks)
	if err != nil {
		t.Fatalf("%+v", err)
	}

	t.Run("Paging", func(tr *testing.T) {
		param := &model.TaskSearchParam{
			Done:        model.NewQueryChainer().Equal(true),
			CursorLimit: 8,
		}

		tasks, pagingResult, err := taskRepo.SearchByParam(ctx, param)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 8 && pagingResult.Length == len(tasks) {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 8)
		}

		param = &model.TaskSearchParam{
			Done:        model.NewQueryChainer().Equal(true),
			CursorLimit: 5,
			CursorKey:   pagingResult.NextCursorKey,
		}

		tasks, pagingResult, err = taskRepo.SearchByParam(ctx, param)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 2 && pagingResult.Length == len(tasks) {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 2)
		}
	})

	t.Run("Paging", func(tr *testing.T) {
		param := &model.TaskSearchParam{
			Done:        model.NewQueryChainer().Equal(true),
			CursorLimit: 30,
		}

		tasks, _, err := taskRepo.SearchByParam(ctx, param)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 10 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 10)
		}
	})

	t.Run("document id(1件)", func(tr *testing.T) {
		param := &model.TaskSearchParam{
			ID: model.NewQueryChainer().Equal(ids[0]),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 1 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 1)
		}
	})
	t.Run("document id for IN(3件)", func(tr *testing.T) {
		param := &model.TaskSearchParam{
			ID: model.NewQueryChainer().In([]string{ids[0], ids[1], ids[2]}),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 3 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 3)
		}
	})
	t.Run("document id for NOT IN(7件)", func(tr *testing.T) {
		param := &model.TaskSearchParam{
			ID: model.NewQueryChainer().NotIn([]string{ids[0], ids[1], ids[2]}),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 7 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 7)
		}
	})

	t.Run("int(1件)", func(tr *testing.T) {
		param := &model.TaskSearchParam{
			Count: model.NewQueryChainer().Equal(1),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 1 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 1)
		}
	})

	t.Run("int64(5件)", func(tr *testing.T) {
		param := &model.TaskSearchParam{
			Count64: model.NewQueryChainer().LessThanOrEqual(5),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 5 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 5)
		}
	})

	t.Run("float(1件)", func(tr *testing.T) {
		param := &model.TaskSearchParam{
			Proportion: model.NewQueryChainer().Equal(1.12345),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 1 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 1)
		}
	})

	t.Run("bool(10件)", func(tr *testing.T) {
		param := &model.TaskSearchParam{
			Done: model.NewQueryChainer().Equal(true),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 10 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 10)
		}
	})

	t.Run("time.Time(1件)", func(tr *testing.T) {
		param := &model.TaskSearchParam{
			Created: model.NewQueryChainer().Equal(now.Add(time.Millisecond)),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 1 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 1)
		}
	})

	t.Run("[]string(10件)", func(tr *testing.T) {
		param := &model.TaskSearchParam{
			NameList: model.NewQueryChainer().ArrayContainsAny([]string{"a", "b"}),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 10 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 10)
		}
	})

	t.Run("[]string(10件) by filter", func(tr *testing.T) {
		param := &model.TaskSearchParam{
			NameList: model.NewQueryChainer().Filters("a", model.FilterTypeAddSomething).Filters("b", model.FilterTypeAddSomething),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 10 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 10)
		}
	})

	t.Run("[]string(0件) by filter", func(tr *testing.T) {
		param := &model.TaskSearchParam{
			NameList: model.NewQueryChainer().Filters("d", model.FilterTypeAddSomething),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 0 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 10)
		}
	})

	t.Run("[]Object(10件)", func(tr *testing.T) {
		param := &model.TaskSearchParam{
			SliceSubTask: model.NewQueryChainer().ArrayContainsAny([]*model.SubTask{{Name: "slice_struct"}}),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 10 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 10)
		}
	})

	t.Run("[]Object(0件)", func(tr *testing.T) {
		param := &model.TaskSearchParam{
			SliceSubTask: model.NewQueryChainer().ArrayContains("slice_struct"),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 0 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 10)
		}
	})

	t.Run("Nested Object(1件)", func(tr *testing.T) {
		param := &model.TaskSearchParam{}
		param.NestedSubTask.Name = model.NewQueryChainer().Equal("nested_sub_task_1")

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 1 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 10)
		}
	})

	t.Run("Nested Nested Object(1件)", func(tr *testing.T) {
		param := &model.TaskSearchParam{}
		param.NestedSubTask.NestedSubSubTask.Name = model.NewQueryChainer().Equal("nested_sub_sub_task_1")

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 1 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 10)
		}
	})

	t.Run("Nullable Nested Object(1件)", func(tr *testing.T) {
		param := &model.TaskSearchParam{}
		param.NestedRefSubTask.Name = model.NewQueryChainer().Equal("nested_ref_sub_task_1")

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 1 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 10)
		}
	})

	t.Run("Nullable Nested Nullable Nested Object(1件)", func(tr *testing.T) {
		param := &model.TaskSearchParam{}
		param.NestedRefSubTask.NestedRefSubSubTask.Name = model.NewQueryChainer().Equal("nested_ref_sub_ref_sub_task_1")

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 1 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 10)
		}
	})

	t.Run("Flag(10件)", func(tr *testing.T) {
		param := &model.TaskSearchParam{
			Flag: model.NewQueryChainer().Equal(map[string]float64{
				"1": 1.1,
				"2": 2.2,
				"3": 3.3,
			}),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 10 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 10)
		}
	})

	t.Run("NotEqual(9件)", func(tr *testing.T) {
		description := fmt.Sprintf("%s%d", desc, 1)
		param := &model.TaskSearchParam{
			Desc: model.NewQueryChainer().NotEqual(description),
		}
		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}
		if len(tasks) != 9 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 9)
		}
	})

	t.Run("NotIn(8件)", func(tr *testing.T) {
		description1 := fmt.Sprintf("%s%d", desc, 1)
		description2 := fmt.Sprintf("%s%d", desc, 2)
		param := &model.TaskSearchParam{
			Desc: model.NewQueryChainer().NotIn([]string{description1, description2}),
		}
		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}
		if len(tasks) != 8 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 8)
		}
	})

	t.Run("UseQueryBuilder", func(tr *testing.T) {
		tr.Run("range query(3<count<8)", func(ttr *testing.T) {
			qb := model.NewQueryBuilder(taskRepo.GetCollection())
			qb.GreaterThan("count", 3)
			qb.LessThan("count", 8)

			q, err := qb.Query()
			if err != nil {
				ttr.Fatalf("%+v", err)
			}

			tasks, err := taskRepo.Search(ctx, nil, q)
			if err != nil {
				ttr.Fatalf("%+v", err)
			}

			if len(tasks) != 4 {
				ttr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 4)
			}
		})
		tr.Run("!=(count!=1)", func(ttr *testing.T) {
			qb := model.NewQueryBuilder(taskRepo.GetCollection())
			qb.NotEqual("count", 1)

			q, err := qb.Query()
			if err != nil {
				ttr.Fatalf("%+v", err)
			}

			tasks, err := taskRepo.Search(ctx, nil, q)
			if err != nil {
				ttr.Fatalf("%+v", err)
			}

			if len(tasks) != 9 {
				ttr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 9)
			}
		})
		tr.Run("not-in(count not-in [1,2,3,4,5])", func(ttr *testing.T) {
			qb := model.NewQueryBuilder(taskRepo.GetCollection())
			qb.NotIn("count", []int{1, 2, 3, 4, 5})

			q, err := qb.Query()
			if err != nil {
				ttr.Fatalf("%+v", err)
			}

			tasks, err := taskRepo.Search(ctx, nil, q)
			if err != nil {
				ttr.Fatalf("%+v", err)
			}

			if len(tasks) != 5 {
				ttr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 5)
			}
		})
		tr.Run("search by document id", func(ttr *testing.T) {
			qb := model.NewQueryBuilder(taskRepo.GetCollection())
			qb.Equal(firestore.DocumentID, taskRepo.GetDocRef(tks[0].ID))

			q, err := qb.Query()
			if err != nil {
				ttr.Fatalf("%+v", err)
			}

			tasks, err := taskRepo.Search(ctx, nil, q)
			if err != nil {
				ttr.Fatalf("%+v", err)
			}

			if len(tasks) != 1 {
				ttr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 1)
			}
		})
	})

	t.Run("Indexes", func(tr *testing.T) {
		tr.Run("Equal", func(ttr *testing.T) {
			param := &model.TaskSearchParam{
				Desc: model.NewQueryChainer().Filters("Hello, World!1"),
			}

			tasks, err := taskRepo.Search(ctx, param, nil)
			if err != nil {
				ttr.Fatalf("%+v", err)
			}

			if len(tasks) != 1 {
				ttr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 1)
			}
		})
		tr.Run("Prefix", func(ttr *testing.T) {
			chainer := model.NewQueryChainer
			param := &model.TaskSearchParam{
				Desc: chainer().Filters("Hel", model.FilterTypeAddPrefix),
				Done: chainer().Equal(true),
			}

			tasks, err := taskRepo.Search(ctx, param, nil)
			if err != nil {
				ttr.Fatalf("%+v", err)
			}

			if len(tasks) != 10 {
				ttr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 10)
			}
		})
		tr.Run("Suffix", func(ttr *testing.T) {
			param := &model.TaskSearchParam{
				Desc: model.NewQueryChainer().Filters("10", model.FilterTypeAddSuffix),
			}

			tasks, err := taskRepo.Search(ctx, param, nil)
			if err != nil {
				ttr.Fatalf("%+v", err)
			}

			if len(tasks) != 1 {
				ttr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 1)
			}
		})
		tr.Run("Biunigrams", func(ttr *testing.T) {
			ttr.Run("1", func(ttrr *testing.T) {
				param := &model.TaskSearchParam{
					Desc: model.NewQueryChainer().Filters("o, Wor", model.FilterTypeAddBiunigrams),
				}

				tasks, err := taskRepo.Search(ctx, param, nil)
				if err != nil {
					ttrr.Fatalf("%+v", err)
				}

				if len(tasks) != 10 {
					ttrr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 10)
				}
			})
			ttr.Run("2", func(ttrr *testing.T) {
				param := &model.TaskSearchParam{
					Desc: model.NewQueryChainer().Filters("!1", model.FilterTypeAddBiunigrams),
				}

				tasks, err := taskRepo.Search(ctx, param, nil)
				if err != nil {
					ttr.Fatalf("%+v", err)
				}

				if len(tasks) != 2 {
					ttr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 2)
				}
			})
			ttr.Run("3", func(ttrr *testing.T) {
				param := &model.TaskSearchParam{
					Desc: model.NewQueryChainer().Filters("Hello, W", model.FilterTypeAddBiunigrams),
				}

				tasks, err := taskRepo.Search(ctx, param, nil)
				if err != nil {
					ttr.Fatalf("%+v", err)
				}

				if len(tasks) != 10 {
					ttr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 10)
				}
			})
			ttr.Run("NG", func(ttrr *testing.T) {
				param := &model.TaskSearchParam{
					Desc: model.NewQueryChainer().Filters("Hello,W", model.FilterTypeAddBiunigrams),
				}

				tasks, err := taskRepo.Search(ctx, param, nil)
				if err != nil {
					ttr.Fatalf("%+v", err)
				}

				if len(tasks) != 0 {
					ttr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 0)
				}
			})
		})
		tr.Run("Something", func(ttr *testing.T) {
			param := &model.TaskSearchParam{
				Proportion: model.NewQueryChainer().Filters(10.12345, model.FilterTypeAddSomething),
			}

			tasks, err := taskRepo.Search(ctx, param, nil)
			if err != nil {
				ttr.Fatalf("%+v", err)
			}

			if len(tasks) != 1 {
				ttr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 1)
			}
		})
	})
}

func TestFirestoreError(t *testing.T) {
	client := initFirestoreClient(t)

	taskRepo := model.NewTaskRepository(client)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	var ids []string
	defer func() {
		defer cancel()
		if err := taskRepo.DeleteMultiByIDs(ctx, ids); err != nil {
			t.Fatalf("%+v\n", err)
		}
	}()

	now := time.Unix(0, time.Now().UnixNano())

	t.Run("Prepare", func(tr *testing.T) {
		tk := &model.Task{
			Desc:       desc,
			Created:    now,
			Done:       true,
			Done2:      false,
			Count:      11,
			Count64:    11,
			Proportion: 0.12345 + 11,
			NameList:   []string{"a", "b", "c"},
			Flag: map[string]float64{
				"1": 1.1,
				"2": 2.2,
				"3": 3.3,
			},
		}
		id, err := taskRepo.Insert(ctx, tk)
		if err != nil {
			tr.Fatalf("%+v", err)
		}
		ids = append(ids, id)
	})

	t.Run("ErrorReadAfterWrite", func(tr *testing.T) {
		tkID := ids[len(ids)-1]
		errReadAfterWrite := xerrors.New("firestore: read after write in transaction")

		if err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			tk, err := taskRepo.GetWithTx(tx, tkID)
			if err != nil {
				return err
			}

			if tk.Count != 11 {
				return fmt.Errorf("unexpected Count: %d (expected: %d)", tk.Count, 11)
			}

			tk.Count = 12
			if err = taskRepo.UpdateWithTx(cx, tx, tk); err != nil {
				return err
			}

			if _, err = taskRepo.GetWithTx(tx, tkID); err != nil {
				return err
			}
			return nil
		}); err != nil && xerrors.Is(xerrors.Unwrap(err), errReadAfterWrite) {
			tr.Fatalf("error: %+v", err)
		}

		tsk, err := taskRepo.Get(ctx, tkID)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if tsk.Count != 11 {
			tr.Fatalf("unexpected Count: %d (expected: %d)", tsk.Count, 11)
		}

		if err = client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			id, er := taskRepo.InsertWithTx(cx, tx, new(model.Task))
			if er != nil {
				return er
			}

			if _, err = taskRepo.GetWithTx(tx, id); err != nil {
				return err
			}
			return nil
		}); err != nil && xerrors.Is(xerrors.Unwrap(err), errReadAfterWrite) {
			tr.Fatalf("error: %+v", err)
		}
	})
}

func TestFirestoreOfTaskRepo(t *testing.T) {
	client := initFirestoreClient(t)

	taskRepo := model.NewTaskRepository(client)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	now := time.Unix(time.Now().Unix(), 0)

	id, err := taskRepo.Insert(ctx, &model.Task{
		Desc:    desc,
		Created: now,
		Done:    true,
	})

	if err != nil {
		t.Fatalf("failed to put item: %+v", err)
	}

	ret, err := taskRepo.Get(ctx, id)

	if err != nil {
		t.Fatalf("failed to get item: %+v", err)
	}

	compareTask(t, &model.Task{
		ID:      id,
		Desc:    desc,
		Created: now,
		Done:    true,
	}, ret)

	returns, err := taskRepo.GetMulti(ctx, []string{id})

	if err != nil {
		t.Fatalf("failed to get item: %+v", err)
	}

	if len(returns) != 1 {
		t.Fatalf("GetMulti should return 1 item: %#v", returns)
	}

	compareTask(t, &model.Task{
		ID:      id,
		Desc:    desc,
		Created: now,
		Done:    true,
	}, returns[0])

	compareTask(t, &model.Task{
		ID:      id,
		Desc:    desc,
		Created: now,
		Done:    true,
	}, ret)

	if err := taskRepo.DeleteByID(ctx, id); err != nil {
		t.Fatalf("delete failed: %+v", err)
	}

	if _, err := taskRepo.Get(ctx, id); err == nil {
		t.Fatalf("should get an error")
	}
}

func TestFirestoreOfLockRepo(t *testing.T) {
	client := initFirestoreClient(t)

	lockRepo := model.NewLockRepository(client)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	ids := make([]string, 0)
	defer func() {
		defer cancel()
		mode := model.DeleteOption{Mode: model.DeleteModeHard}
		if err := lockRepo.DeleteMultiByIDs(ctx, ids, mode); err != nil {
			t.Fatal(err)
		}
	}()

	text := "hello"

	t.Run("insert_test", func(tr *testing.T) {
		l := &model.Lock{
			Text: text,
			Flag: nil,
			Meta: model.Meta{},
		}

		id, err := lockRepo.Insert(ctx, l)
		if err != nil {
			tr.Fatalf("failed to put item: %+v", err)
		}

		ids = append(ids, id)

		ret, err := lockRepo.Get(ctx, id)

		if err != nil {
			tr.Fatalf("failed to get item: %+v", err)
		}

		if text != ret.Text {
			tr.Fatalf("unexpected Text: %s (expected: %s)", ret.Text, text)
		}
		if ret.CreatedAt.IsZero() {
			tr.Fatal("unexpected createdAt zero")
		}
		if ret.UpdatedAt.IsZero() {
			tr.Fatal("unexpected updatedAt zero")
		}
	})

	t.Run("update_test", func(tr *testing.T) {
		l := &model.Lock{
			Text: text,
			Flag: nil,
			Meta: model.Meta{},
		}

		id, err := lockRepo.Insert(ctx, l)
		if err != nil {
			tr.Fatalf("failed to put item: %+v", err)
		}

		ids = append(ids, id)

		text = "hello!!!"
		l.Text = text
		err = lockRepo.Update(ctx, l)
		if err != nil {
			tr.Fatalf("failed to update item: %+v", err)
		}

		ret, err := lockRepo.Get(ctx, id)
		if err != nil {
			tr.Fatalf("failed to get item: %+v", err)
		}

		if text != ret.Text {
			tr.Fatalf("unexpected Text: %s (expected: %s)", ret.Text, text)
		}
		if ret.CreatedAt.Equal(ret.UpdatedAt) {
			tr.Fatalf("unexpected CreatedAt == updatedAt: %d == %d",
				ret.CreatedAt.Unix(), ret.UpdatedAt.Unix())
		}
	})

	t.Run("soft_delete_test", func(tr *testing.T) {
		l := &model.Lock{
			Text: text,
			Flag: nil,
			Meta: model.Meta{},
		}

		id, err := lockRepo.Insert(ctx, l)
		if err != nil {
			tr.Fatalf("failed to put item: %+v", err)
		}

		ids = append(ids, id)

		l.Text = text
		err = lockRepo.Delete(ctx, l, model.DeleteOption{
			Mode: model.DeleteModeSoft,
		})
		if err != nil {
			tr.Fatalf("failed to soft delete item: %+v", err)
		}

		ret, err := lockRepo.Get(ctx, id, model.GetOption{
			IncludeSoftDeleted: true,
		})
		if err != nil {
			tr.Fatalf("failed to get item: %+v", err)
		}

		if text != ret.Text {
			tr.Fatalf("unexpected Text: %s (expected: %s)", ret.Text, text)
		}
		if ret.DeletedAt == nil {
			tr.Fatalf("unexpected DeletedAt == nil: %+v", ret.DeletedAt)
		}
	})

	t.Run("hard_delete_test", func(tr *testing.T) {
		l := &model.Lock{
			Text: text,
			Flag: nil,
			Meta: model.Meta{},
		}

		id, err := lockRepo.Insert(ctx, l)
		if err != nil {
			tr.Fatalf("failed to put item: %+v", err)
		}

		l.Text = text
		err = lockRepo.Delete(ctx, l)
		if err != nil {
			tr.Fatalf("failed to hard delete item: %+v", err)
		}

		ret, err := lockRepo.Get(ctx, id, model.GetOption{
			IncludeSoftDeleted: true,
		})
		if err != nil && !strings.Contains(err.Error(), "not found") {
			tr.Fatalf("failed to get item: %+v", err)
		}

		if ret != nil {
			tr.Fatalf("failed to delete item (found!): %+v", ret)
		}
	})

	t.Run("UseQueryBuilder", func(tr *testing.T) {
		l := &model.Lock{
			Text: text,
			Flag: nil,
			Meta: model.Meta{},
		}
		id, err := lockRepo.Insert(ctx, l)
		if err != nil {
			tr.Fatalf("failed to put item: %+v", err)
		}

		ids = append(ids, id)

		qb := model.NewQueryBuilder(lockRepo.GetCollection())
		qb.GreaterThanOrEqual("createdAt", model.SetLastThreeToZero(l.CreatedAt).Add(-100))
		qb.LessThanOrEqual("createdAt", model.SetLastThreeToZero(l.CreatedAt).Add(100))
		if err = qb.Check(); err != nil {
			tr.Fatal(err)
		}

		q, err := qb.Query()
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		locks, err := lockRepo.Search(ctx, nil, q)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(locks) != 1 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(locks), 1)
		}

		if id != locks[0].ID {
			tr.Fatalf("unexpected length: %s (expected: %s)", locks[0].ID, id)
		}
	})

	t.Run("UseQueryChainer", func(tr *testing.T) {
		time.Local = time.UTC
		l := &model.Lock{
			Text: "Hello",
			Flag: nil,
			Meta: model.Meta{},
		}
		id, err := lockRepo.Insert(ctx, l)
		if err != nil {
			tr.Fatalf("failed to put item: %+v", err)
		}
		ids = append(ids, id)
		l = &model.Lock{
			Text: "World",
			Flag: nil,
			Meta: model.Meta{},
		}
		id, err = lockRepo.Insert(ctx, l)
		if err != nil {
			tr.Fatalf("failed to put item: %+v", err)
		}
		ids = append(ids, id)
		param := &model.LockSearchParam{
			Text:               model.NewQueryChainer().In([]string{"Hello", "World"}),
			IncludeSoftDeleted: true,
		}
		locks, err := lockRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}
		if len(locks) != 2 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(locks), 2)
		}

		now := time.Now()
		param = &model.LockSearchParam{
			CreatedAt:          model.NewQueryChainer().GreaterThanOrEqual(now.Add(time.Second * 5 * -1)).LessThanOrEqual(now.Add(time.Second * 5)),
			IncludeSoftDeleted: true,
		}
		locks, err = lockRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}
		if len(locks) != 6 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(locks), 6)
		}

		param = &model.LockSearchParam{
			CreatedAt:          model.NewQueryChainer().Asc(),
			CursorLimit:        5,
			IncludeSoftDeleted: true,
		}
		locks, err = lockRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(locks) != 5 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(locks), 5)
		}

		param = &model.LockSearchParam{
			CreatedAt:          model.NewQueryChainer().Asc().StartAfter(locks[len(locks)-1].CreatedAt),
			CursorLimit:        5,
			IncludeSoftDeleted: true,
		}
		locks, err = lockRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(locks) != 1 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(locks), 1)
		}

		param = &model.LockSearchParam{
			CreatedAt:          model.NewQueryChainer().Asc().EndAt(locks[len(locks)-1].CreatedAt),
			IncludeSoftDeleted: true,
		}
		locks, err = lockRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(locks) != 6 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(locks), 6)
		}

		param = &model.LockSearchParam{
			CreatedAt:          model.NewQueryChainer().Asc().EndBefore(locks[len(locks)-1].CreatedAt),
			IncludeSoftDeleted: true,
		}
		locks, err = lockRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(locks) != 5 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(locks), 5)
		}
	})

	t.Run("update_builder", func(tr *testing.T) {
		l := &model.Lock{
			Text: text,
			Flag: nil,
			Meta: model.Meta{},
		}

		id, err := lockRepo.Insert(ctx, l)
		if err != nil {
			tr.Fatalf("failed to put item: %+v", err)
		}

		ids = append(ids, id)

		flag := map[string]float64{"test": 123.456}
		hello := fmt.Sprintf("%s world", text)

		t := time.NewTicker(1 * time.Millisecond)
		defer t.Stop()
		<-t.C

		updateParam := &model.LockUpdateParam{
			Text:      hello,
			Flag:      flag,
			UpdatedAt: firestore.ServerTimestamp,
			Version:   firestore.Increment(1),
		}

		if err = lockRepo.StrictUpdate(ctx, id, updateParam); err != nil {
			tr.Fatalf("failed to update item: %+v", err)
		}

		ret, err := lockRepo.Get(ctx, id)
		if err != nil {
			tr.Fatalf("failed to get item: %+v", err)
		}

		if ret.Text != hello {
			tr.Fatalf("unexpected Text: %s (expected: %s)", ret.Text, hello)
		}

		if !reflect.DeepEqual(ret.Flag, flag) {
			tr.Fatalf("unexpected Flag: %v (expected: %v)", ret.Flag, flag)
		}

		if ret.CreatedAt.Equal(ret.UpdatedAt) {
			tr.Fatalf("unexpected CreatedAt == UpdatedAt: %d == %d",
				ret.CreatedAt.Unix(), ret.UpdatedAt.Unix())
		}

		if ret.UpdatedAt.Before(ret.CreatedAt) {
			tr.Fatalf("unexpected UpdatedAt > CreatedAt: %t (expected: %t)", ret.UpdatedAt.Before(ret.CreatedAt), ret.UpdatedAt.After(ret.CreatedAt))
		}

		if ret.Version != 2 {
			tr.Fatalf("unexpected Version: %d (expected: %d)", ret.Version, 2)
		}
	})

	t.Run("GetByXXX test", func(tr *testing.T) {
		l := &model.Lock{
			Text2: text,
		}

		id, err := lockRepo.Insert(ctx, l)
		if err != nil {
			tr.Fatalf("failed to put item: %+v", err)
		}

		l, err = lockRepo.GetByText2(ctx, text)
		if err != nil {
			tr.Fatalf("%+v", err)
		}
		if err = lockRepo.DeleteByID(ctx, id, model.DeleteOption{Mode: model.DeleteModeSoft}); err != nil {
			tr.Fatalf("%+v", err)
		}
		l, err = lockRepo.GetByText2(ctx, text)
		if !xerrors.Is(err, model.ErrNotFound) {
			tr.Fatalf("%+v", err)
		}
		l, err = lockRepo.GetByText2(ctx, text, model.GetOption{IncludeSoftDeleted: true})
		if err != nil {
			tr.Fatalf("%+v", err)
		}
	})

	t.Run("UniqueConstraints", func(tr *testing.T) {
		l := &model.Lock{
			Text2: text + "2",
		}

		if _, err := lockRepo.Insert(ctx, l); err != nil {
			tr.Fatalf("unexpected error: %+v", err)
		}

		// Check if the documents in the Unique collection can be deleted.
		if err := lockRepo.DeleteByID(ctx, l.ID, model.DeleteOption{Mode: model.DeleteModeSoft}); err != nil {
			tr.Fatalf("unexpected err != nil: %+v", err)
		}

		l = &model.Lock{
			Text2: text + "2",
		}

		if _, err := lockRepo.Insert(ctx, l); err != nil {
			tr.Fatalf("unexpected error: %+v", err)
		}
	})
}

func TestFirestoreStrictUpdatePointerFields(t *testing.T) {
	client := initFirestoreClient(t)

	taskRepo := model.NewTaskRepository(client)

	ctx := context.Background()

	memo := "memo"
	tk := &model.Task{
		Desc:    fmt.Sprintf("%s%d", desc, 3001),
		Created: time.Now(),
		Memo:    &memo,
		NestedRefSubTask: &model.SubTask{
			Name:             "sub",
			NestedSubSubTask: model.SubSubTask{Name: "subsub"},
		},
	}
	id, err := taskRepo.Insert(ctx, tk)
	if err != nil {
		t.Fatalf("%+v", err)
	}
	defer func() {
		if err := taskRepo.DeleteByID(ctx, id); err != nil {
			t.Fatalf("%+v", err)
		}
	}()

	get := func(t *testing.T) *model.Task {
		t.Helper()

		got, err := taskRepo.Get(ctx, id)
		if err != nil {
			t.Fatalf("%+v", err)
		}

		return got
	}

	t.Run("OmittedPointerIsKept", func(tr *testing.T) {
		if err := taskRepo.StrictUpdate(ctx, id, &model.TaskUpdateParam{Desc: "updated"}); err != nil {
			tr.Fatalf("%+v", err)
		}

		got := get(tr)
		if got.Memo == nil || *got.Memo != memo {
			tr.Fatalf("unexpected Memo: %v (expected: %s)", got.Memo, memo)
		}
	})

	t.Run("NestedPointerKeepsSiblings", func(tr *testing.T) {
		param := &model.TaskUpdateParam{}
		param.NestedRefSubTask.Name = "sub2"

		if err := taskRepo.StrictUpdate(ctx, id, param); err != nil {
			tr.Fatalf("%+v", err)
		}

		got := get(tr)
		if got.NestedRefSubTask == nil || got.NestedRefSubTask.Name != "sub2" {
			tr.Fatalf("unexpected NestedRefSubTask: %+v (expected Name: sub2)", got.NestedRefSubTask)
		}

		if got.NestedRefSubTask.NestedSubSubTask.Name != "subsub" {
			tr.Fatalf("unexpected NestedSubSubTask.Name: %s (expected: subsub)", got.NestedRefSubTask.NestedSubSubTask.Name)
		}
	})

	t.Run("PointerIsUpdated", func(tr *testing.T) {
		memo2 := "memo2"
		if err := taskRepo.StrictUpdate(ctx, id, &model.TaskUpdateParam{Memo: &memo2}); err != nil {
			tr.Fatalf("%+v", err)
		}

		got := get(tr)
		if got.Memo == nil || *got.Memo != memo2 {
			tr.Fatalf("unexpected Memo: %v (expected: %s)", got.Memo, memo2)
		}
	})
}

// TestInsertMultiWithTx checks that InsertMultiWithTx writes the unique constraints in the transaction.
func TestInsertMultiWithTx(t *testing.T) {
	client := initFirestoreClient(t)
	lockRepo := model.NewLockRepository(client)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// The suffix keeps the unique constraints of a run, failed or not, apart from the next run.
	suffix := fmt.Sprint(time.Now().UnixNano())
	newLock := func(name string) *model.Lock {
		return &model.Lock{Text2: "InsertMultiWithTx " + name + " " + suffix}
	}
	var ids []string
	defer func() {
		if err := lockRepo.DeleteMultiByIDs(ctx, ids); err != nil {
			t.Errorf("failed to delete: %+v", err)
		}
	}()

	// insertable checks that the unique constraint of the lock is not left, inserting it again.
	insertable := func(t *testing.T, l *model.Lock) {
		t.Helper()

		id, err := lockRepo.Insert(ctx, &model.Lock{Text2: l.Text2})
		if err != nil {
			t.Errorf("%s: the unique constraint is left: %+v", l.Text2, err)
			return
		}
		ids = append(ids, id)
	}

	t.Run("CallbackContext", func(t *testing.T) {
		// The context of the transaction does not start a nested transaction.
		locks := []*model.Lock{newLock("cb1"), newLock("cb2")}
		var inserted []string
		if err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			var err error
			inserted, err = lockRepo.InsertMultiWithTx(cx, tx, locks)
			return err
		}); err != nil {
			t.Fatalf("unexpected error: %+v", err)
		}
		ids = append(ids, inserted...)
		for _, id := range inserted {
			if _, err := lockRepo.Get(ctx, id); err != nil {
				t.Errorf("%s is not written: %+v", id, err)
			}
		}
	})

	t.Run("Rollback", func(t *testing.T) {
		// The unique constraints are rolled back with the documents.
		locks := []*model.Lock{newLock("rb1"), newLock("rb2")}
		errRollback := xerrors.New("rollback")
		err := client.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
			// The context from outside the transaction, as callers may pass it.
			if _, err := lockRepo.InsertMultiWithTx(ctx, tx, locks); err != nil {
				return err
			}
			return errRollback
		})
		if !xerrors.Is(err, errRollback) {
			t.Fatalf("want the error of the callback, got %+v", err)
		}
		for _, l := range locks {
			insertable(t, l)
		}
	})

	t.Run("DuplicateUniqueInBatch", func(t *testing.T) {
		// A unique value given again by a later subject is reported before it is written.
		first := newLock("du1")
		err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			_, err := lockRepo.InsertMultiWithTx(cx, tx, []*model.Lock{first, newLock("du1")})
			return err
		})
		if !xerrors.Is(err, model.ErrUniqueConstraint) {
			t.Fatalf("want ErrUniqueConstraint, got %+v", err)
		}
		insertable(t, first)
	})

	t.Run("TakenUnique", func(t *testing.T) {
		// A unique value already taken is reported, as by Insert.
		taken := newLock("tu1")
		id, err := lockRepo.Insert(ctx, taken)
		if err != nil {
			t.Fatalf("failed to insert: %+v", err)
		}
		ids = append(ids, id)
		err = client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			_, err := lockRepo.InsertMultiWithTx(cx, tx, []*model.Lock{newLock("tu2"), newLock("tu1")})
			return err
		})
		if !xerrors.Is(err, model.ErrUniqueConstraint) {
			t.Fatalf("want ErrUniqueConstraint, got %+v", err)
		}
		insertable(t, newLock("tu2"))
	})
}

// TestInsertMultiWithTxTwoUniqueFields checks the conflicts of InsertMultiWithTx on a model with two unique fields,
// as when the subjects are inserted one by one.
func TestInsertMultiWithTxTwoUniqueFields(t *testing.T) {
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())
	var ids []string
	defer func() {
		if err := model.NewAccountRepository(client).DeleteMultiByIDs(ctx, ids); err != nil {
			t.Errorf("failed to delete: %+v", err)
		}
	}()

	t.Run("WaivedConflictSkipsOtherFields", func(t *testing.T) {
		// The middleware waives the conflict of the taken email, so the first subject writes no unique constraint,
		// and the second can take the handle.
		taken := &model.Account{Email: "waived taken " + suffix}
		id, err := model.NewAccountRepository(client).Insert(ctx, taken)
		if err != nil {
			t.Fatalf("failed to insert: %+v", err)
		}
		ids = append(ids, id)
		handle := "waived handle " + suffix
		repo := model.NewAccountRepository(client)
		var inserted []string
		err = client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			var err error
			inserted, err = repo.InsertMultiWithTx(context.WithValue(cx, model.UniqueMiddlewareKey{}, waiveField{field: "Email"}), tx,
				[]*model.Account{{Email: taken.Email, Handle: handle}, {Handle: handle}})
			return err
		})
		if err != nil {
			t.Fatalf("unexpected error: %+v", err)
		}
		ids = append(ids, inserted...)
	})

	t.Run("AllConflicts", func(t *testing.T) {
		// The middleware gets every conflict of a subject at once.
		m := &recordConflicts{}
		repo := model.NewAccountRepository(client)
		account := func() *model.Account {
			return &model.Account{Email: "all email " + suffix, Handle: "all handle " + suffix}
		}
		err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			_, err := repo.InsertMultiWithTx(context.WithValue(cx, model.UniqueMiddlewareKey{}, m), tx,
				[]*model.Account{account(), account()})
			return err
		})
		if !xerrors.Is(err, model.ErrUniqueConstraint) {
			t.Fatalf("want ErrUniqueConstraint, got %+v", err)
		}
		if len(m.fields) != 2 || m.fields[0] != "Email" || m.fields[1] != "Handle" {
			t.Errorf("want the conflicts of Email and Handle, got %v", m.fields)
		}
	})
}

func TestInsertMultiWithTxMirrorToOtherDatabase(t *testing.T) {
	// The middleware inserts the account into another database in a transaction of its own, with the context it
	// gets: the unique values written in the call do not count there.
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	other, err := firestore.NewClientWithDatabase(ctx, os.Getenv("FIRESTORE_PROJECT_ID"), "other")
	if err != nil {
		t.Fatalf("failed to initialize firestore client: %+v", err)
	}
	defer other.Close()

	suffix := fmt.Sprint(time.Now().UnixNano())
	repo := model.NewAccountRepository(client, &mirrorAccount{client: other})
	var ids []string
	err = client.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
		var err error
		ids, err = repo.InsertMultiWithTx(ctx, tx, []*model.Account{
			{Email: "mirror first " + suffix},
			{Email: "mirror second " + suffix},
		})
		return err
	})
	if err != nil {
		t.Fatalf("want the accounts inserted, got %+v", err)
	}
	if err := model.NewAccountRepository(client).DeleteMultiByIDs(ctx, ids); err != nil {
		t.Errorf("failed to delete: %+v", err)
	}
}

func TestInsertMultiWithTxParallelMiddleware(t *testing.T) {
	// The middleware inserts copies of the account in two transactions of their own at once, with the context it
	// gets: the bulk inserts in them do not share the reservations of the outer call.
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	other, err := firestore.NewClientWithDatabase(ctx, os.Getenv("FIRESTORE_PROJECT_ID"), "other")
	if err != nil {
		t.Fatalf("failed to initialize firestore client: %+v", err)
	}
	defer other.Close()

	suffix := fmt.Sprint(time.Now().UnixNano())
	repo := model.NewAccountRepository(client, &mirrorAccountInParallel{client: other})
	var ids []string
	err = client.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
		var err error
		ids, err = repo.InsertMultiWithTx(ctx, tx, []*model.Account{
			{Email: "parallel first " + suffix},
			{Email: "parallel second " + suffix},
		})
		return err
	})
	if err != nil {
		t.Fatalf("want the accounts inserted, got %+v", err)
	}
	if err := model.NewAccountRepository(client).DeleteMultiByIDs(ctx, ids); err != nil {
		t.Errorf("failed to delete: %+v", err)
	}
}

func TestInsertMultiWithTxNested(t *testing.T) {
	// The middleware of the first lock inserts a lock in the same transaction with the value of the second: the
	// second gets ErrUniqueConstraint, as the value is taken in the transaction.
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	shared := fmt.Sprint("InsertMultiWithTx nested ", time.Now().UnixNano())
	m := &insertInTx{repo: model.NewLockRepository(client), text2: shared}
	repo := model.NewLockRepository(client, m)
	err := client.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
		m.tx = tx
		_, err := repo.InsertMultiWithTx(ctx, tx, []*model.Lock{
			{Text2: shared + " first"},
			{Text2: shared},
		})
		return err
	})
	if !xerrors.Is(err, model.ErrUniqueConstraint) {
		t.Fatalf("want ErrUniqueConstraint, got %+v", err)
	}
}

func TestInsertMultiWithTxReentered(t *testing.T) {
	// The middleware of an account starts another transaction, whose middleware inserts the same email in the
	// first one: it gets ErrUniqueConstraint and skips it, and both transactions commit.
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())
	email := "reentered " + suffix
	reenter := &reenterAccount{repo: model.NewAccountRepository(client), email: email}
	audit := &auditInOtherTx{client: client, repo: model.NewLockRepository(client, reenter), text2: "reentered audit " + suffix}
	repo := model.NewAccountRepository(client, audit)
	var ids []string
	err := client.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
		reenter.tx = tx
		var err error
		ids, err = repo.InsertMultiWithTx(ctx, tx, []*model.Account{{Email: email}})
		return err
	})
	if err != nil {
		t.Fatalf("want the account inserted, got %+v", err)
	}
	if !xerrors.Is(reenter.err, model.ErrUniqueConstraint) {
		t.Errorf("want ErrUniqueConstraint for the email given again, got %+v", reenter.err)
	}
	if err := model.NewAccountRepository(client).DeleteMultiByIDs(ctx, ids); err != nil {
		t.Errorf("failed to delete: %+v", err)
	}
}

// auditInOtherTx is a middleware of Account that inserts a lock in a transaction of its own, once.
type auditInOtherTx struct {
	client *firestore.Client
	repo   model.LockRepository
	text2  string
	done   bool
}

func (m *auditInOtherTx) BeforeInsert(ctx context.Context, _ *model.Account) (bool, error) {
	if m.done {
		return true, nil
	}
	m.done = true
	return true, m.client.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
		_, err := m.repo.InsertMultiWithTx(ctx, tx, []*model.Lock{{Text2: m.text2}})
		return err
	})
}

func (m *auditInOtherTx) BeforeUpdate(context.Context, *model.Account, *model.Account) (bool, error) {
	return true, nil
}

func (m *auditInOtherTx) BeforeDelete(context.Context, *model.Account, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *auditInOtherTx) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

// reenterAccount is a middleware of Lock that inserts an account with email in tx, and keeps the error.
type reenterAccount struct {
	repo  model.AccountRepository
	tx    *firestore.Transaction
	email string
	err   error
}

func (m *reenterAccount) BeforeInsert(ctx context.Context, _ *model.Lock) (bool, error) {
	_, m.err = m.repo.InsertMultiWithTx(ctx, m.tx, []*model.Account{{Email: m.email}})
	return true, nil
}

func (m *reenterAccount) BeforeUpdate(context.Context, *model.Lock, *model.Lock) (bool, error) {
	return true, nil
}

func (m *reenterAccount) BeforeDelete(context.Context, *model.Lock, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *reenterAccount) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

// insertInTx is a middleware of Lock that inserts a lock with text2 in tx when it gets the first subject.
type insertInTx struct {
	repo  model.LockRepository
	tx    *firestore.Transaction
	text2 string
	done  bool
}

func (m *insertInTx) BeforeInsert(ctx context.Context, _ *model.Lock) (bool, error) {
	if m.done {
		return true, nil
	}
	m.done = true
	_, err := m.repo.InsertMultiWithTx(ctx, m.tx, []*model.Lock{{Text2: m.text2}})
	return true, err
}

func (m *insertInTx) BeforeUpdate(context.Context, *model.Lock, *model.Lock) (bool, error) {
	return true, nil
}

func (m *insertInTx) BeforeDelete(context.Context, *model.Lock, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *insertInTx) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

// mirrorAccount is a middleware of Account that inserts a copy of the account with the client.
type mirrorAccount struct {
	client *firestore.Client
}

func (m *mirrorAccount) BeforeInsert(ctx context.Context, subject *model.Account) (bool, error) {
	repo := model.NewAccountRepository(m.client)
	return true, m.client.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
		_, err := repo.InsertWithTx(ctx, tx, &model.Account{Email: subject.Email})
		return err
	})
}

func (m *mirrorAccount) BeforeUpdate(context.Context, *model.Account, *model.Account) (bool, error) {
	return true, nil
}

func (m *mirrorAccount) BeforeDelete(context.Context, *model.Account, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *mirrorAccount) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

// mirrorAccountInParallel is a middleware of Account that inserts two copies of the account with the client, in
// two transactions at once.
type mirrorAccountInParallel struct {
	client *firestore.Client
}

func (m *mirrorAccountInParallel) BeforeInsert(ctx context.Context, subject *model.Account) (bool, error) {
	repo := model.NewAccountRepository(m.client)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = m.client.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
				_, err := repo.InsertMultiWithTx(ctx, tx, []*model.Account{{Email: fmt.Sprint(subject.Email, " copy ", i)}})
				return err
			})
		}(i)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return true, err
		}
	}
	return true, nil
}

func (m *mirrorAccountInParallel) BeforeUpdate(context.Context, *model.Account, *model.Account) (bool, error) {
	return true, nil
}

func (m *mirrorAccountInParallel) BeforeDelete(context.Context, *model.Account, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *mirrorAccountInParallel) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

// waiveField is a middleware of the unique constraints that lets the conflicts of one field through.
type waiveField struct {
	field string
}

func (m waiveField) WrapError(_ context.Context, err error, uniques []*model.Unique) error {
	for _, u := range uniques {
		if u.Data != m.field {
			return err
		}
	}
	return nil
}

// recordConflicts is a middleware of the unique constraints that keeps the fields of the conflicts it gets.
type recordConflicts struct {
	fields []string
}

func (m *recordConflicts) WrapError(_ context.Context, err error, uniques []*model.Unique) error {
	for _, u := range uniques {
		m.fields = append(m.fields, u.Data)
	}
	return err
}

// TestJSONIgnoredFields checks that every field tagged json:"-" can be updated, not only the last.
func TestJSONIgnoredFields(t *testing.T) {
	client := initFirestoreClient(t)
	repo := model.NewJSONIgnoredRepository(client)
	ctx := context.Background()

	id, err := repo.Insert(ctx, &model.JSONIgnored{First: "first", Second: "second"})
	if err != nil {
		t.Fatalf("%+v", err)
	}
	defer func() {
		if err := repo.DeleteByID(ctx, id); err != nil {
			t.Fatalf("%+v", err)
		}
	}()

	if err := repo.StrictUpdate(ctx, id, &model.JSONIgnoredUpdateParam{First: "first2", Second: "second2"}); err != nil {
		t.Fatalf("%+v", err)
	}

	got, err := repo.Get(ctx, id)
	if err != nil {
		t.Fatalf("%+v", err)
	}

	if got.First != "first2" || got.Second != "second2" {
		t.Fatalf("unexpected fields: First=%q Second=%q (expected: first2, second2)", got.First, got.Second)
	}
}

// TestCustomUniqueCollection checks that a model generated with -unique-collection records its unique constraints
// in that collection, not in Unique, and that the constraint holds.
func TestCustomUniqueCollection(t *testing.T) {
	client := initFirestoreClient(t)
	repo := model.NewCustomUniqueRepository(client)
	ctx := context.Background()

	count := func(collection, value string) int {
		t.Helper()

		docs, err := client.Collection(collection).Where("Value", "==", value).Documents(ctx).GetAll()
		if err != nil {
			t.Fatalf("%+v", err)
		}

		return len(docs)
	}

	// The emulator keeps its data, so every run uses its own value.
	email := fmt.Sprintf("custom-unique-%d@example.com", time.Now().UnixNano())

	id, err := repo.Insert(ctx, &model.CustomUnique{Email: email})
	if err != nil {
		t.Fatalf("%+v", err)
	}
	deleted := false
	defer func() {
		if !deleted {
			if err := repo.DeleteByID(ctx, id); err != nil {
				t.Fatalf("%+v", err)
			}
		}
	}()

	if got := count("CustomUniqueRecords", email); got != 1 {
		t.Errorf("records in CustomUniqueRecords = %d, want 1", got)
	}
	if got := count("Unique", email); got != 0 {
		t.Errorf("records in Unique = %d, want 0", got)
	}

	if _, err := repo.Insert(ctx, &model.CustomUnique{Email: email}); !xerrors.Is(err, model.ErrUniqueConstraint) {
		t.Errorf("want ErrUniqueConstraint, got %+v", err)
	}

	if err := repo.DeleteByID(ctx, id); err != nil {
		t.Fatalf("%+v", err)
	}
	deleted = true

	if got := count("CustomUniqueRecords", email); got != 0 {
		t.Errorf("records in CustomUniqueRecords after the delete = %d, want 0", got)
	}

	// The value is free again.
	id, err = repo.Insert(ctx, &model.CustomUnique{Email: email})
	if err != nil {
		t.Fatalf("%+v", err)
	}
	deleted = false
}

// insertFirstCustomUnique is a middleware of CustomUnique that runs insert when it gets the first subject, with the
// context of the call, which carries the unique records written in its transaction.
type insertFirstCustomUnique struct {
	insert func(ctx context.Context) error
	done   bool
}

func (m *insertFirstCustomUnique) BeforeInsert(ctx context.Context, _ *model.CustomUnique) (bool, error) {
	if m.done {
		return true, nil
	}
	m.done = true
	return true, m.insert(ctx)
}

func (m *insertFirstCustomUnique) BeforeUpdate(context.Context, *model.CustomUnique, *model.CustomUnique) (bool, error) {
	return true, nil
}

func (m *insertFirstCustomUnique) BeforeDelete(context.Context, *model.CustomUnique, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *insertFirstCustomUnique) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

// TestInsertMultiWithTxCustomUniqueCollections checks that the unique records written in a transaction are told
// apart by collection: two models with the same collection and unique value give their records the same ID, and keep
// them in different collections.
func TestInsertMultiWithTxCustomUniqueCollections(t *testing.T) {
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())

	t.Run("other unique collection", func(t *testing.T) {
		email := "custom unique twin " + suffix
		twinRepo := model.NewCustomUniqueTwinRepository(client)
		var twinIDs []string
		m := &insertFirstCustomUnique{}
		repo := model.NewCustomUniqueRepository(client, m)
		var ids []string
		err := client.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
			m.done = false
			m.insert = func(cx context.Context) error {
				var err error
				twinIDs, err = twinRepo.InsertMultiWithTx(cx, tx, []*model.CustomUniqueTwin{{Email: email}})
				return err
			}
			var err error
			ids, err = repo.InsertMultiWithTx(ctx, tx, []*model.CustomUnique{{Email: email}})
			return err
		})
		if err != nil {
			t.Fatalf("want both inserted, got %+v", err)
		}
		if err := repo.DeleteMultiByIDs(ctx, ids); err != nil {
			t.Fatalf("%+v", err)
		}
		if err := twinRepo.DeleteMultiByIDs(ctx, twinIDs); err != nil {
			t.Fatalf("%+v", err)
		}
	})

	t.Run("same unique collection", func(t *testing.T) {
		email := "custom unique same " + suffix
		other := model.NewCustomUniqueRepository(client)
		m := &insertFirstCustomUnique{}
		repo := model.NewCustomUniqueRepository(client, m)
		err := client.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
			m.done = false
			m.insert = func(cx context.Context) error {
				_, err := other.InsertMultiWithTx(cx, tx, []*model.CustomUnique{{Email: email}})
				return err
			}
			_, err := repo.InsertMultiWithTx(ctx, tx, []*model.CustomUnique{{Email: email}})
			return err
		})
		if !xerrors.Is(err, model.ErrUniqueConstraint) {
			t.Fatalf("want ErrUniqueConstraint, got %+v", err)
		}
	})
}

// afterAccount is a middleware of Account that records the calls of its after middleware, with the state of the
// account in the database that the call sees.
type afterAccount struct {
	repo  model.AccountRepository
	err   error
	calls []string
}

func newAfterAccount(client *firestore.Client) *afterAccount {
	m := &afterAccount{}
	m.repo = model.NewAccountRepository(client, m)
	return m
}

func (m *afterAccount) state(ctx context.Context, id string) string {
	_, err := m.repo.Get(ctx, id)
	switch {
	case err == nil:
		return "stored"
	case xerrors.Is(err, model.ErrNotFound):
		return "gone"
	default:
		return err.Error()
	}
}

func (m *afterAccount) BeforeInsert(context.Context, *model.Account) (bool, error) {
	return true, nil
}

func (m *afterAccount) BeforeUpdate(context.Context, *model.Account, *model.Account) (bool, error) {
	return true, nil
}

func (m *afterAccount) BeforeDelete(context.Context, *model.Account, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *afterAccount) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *afterAccount) AfterInsert(ctx context.Context, subject *model.Account) error {
	m.calls = append(m.calls, fmt.Sprintf("AfterInsert %s %s", subject.ID, m.state(ctx, subject.ID)))
	return m.err
}

func (m *afterAccount) AfterUpdate(ctx context.Context, old, subject *model.Account) error {
	m.calls = append(m.calls, fmt.Sprintf("AfterUpdate %s oldid=%s old=%q new=%q %s", subject.ID, old.ID, old.Email, subject.Email, m.state(ctx, subject.ID)))
	return m.err
}

func (m *afterAccount) AfterDelete(ctx context.Context, subject *model.Account, _ ...model.DeleteOption) error {
	m.calls = append(m.calls, fmt.Sprintf("AfterDelete %s %s", subject.ID, m.state(ctx, subject.ID)))
	return m.err
}

func (m *afterAccount) AfterDeleteByID(ctx context.Context, ids []string, _ ...model.DeleteOption) error {
	states := make([]string, len(ids))
	for i, id := range ids {
		states[i] = m.state(ctx, id)
	}
	m.calls = append(m.calls, fmt.Sprintf("AfterDeleteByID %s %s", strings.Join(ids, ","), strings.Join(states, ",")))
	return m.err
}

func TestAfterMiddleware(t *testing.T) {
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())
	plain := model.NewAccountRepository(client)

	// The documents are deleted at the end in case a subtest stops halfway.
	var created []string
	t.Cleanup(func() {
		for _, id := range created {
			_ = plain.DeleteByID(context.Background(), id)
		}
	})
	insert := func(t *testing.T, repo model.AccountRepository, names ...string) []*model.Account {
		t.Helper()
		accounts := make([]*model.Account, len(names))
		for i, name := range names {
			accounts[i] = &model.Account{Email: fmt.Sprintf("after %s %s", name, suffix)}
		}
		ids, err := repo.InsertMulti(ctx, accounts)
		if err != nil {
			t.Fatalf("failed to insert: %+v", err)
		}
		created = append(created, ids...)
		return accounts
	}
	check := func(t *testing.T, m *afterAccount, want ...string) {
		t.Helper()
		if !reflect.DeepEqual(m.calls, want) {
			t.Fatalf("unexpected calls:\n got: %q\nwant: %q", m.calls, want)
		}
		m.calls = nil
	}

	t.Run("Single", func(t *testing.T) {
		m := newAfterAccount(client)

		a := &model.Account{Email: "after single " + suffix}
		id, err := m.repo.Insert(ctx, a)
		if err != nil {
			t.Fatalf("failed to insert: %+v", err)
		}
		created = append(created, id)
		// The data is stored when the middleware is called.
		check(t, m, fmt.Sprintf("AfterInsert %s stored", id))

		a.Email = "after single updated " + suffix
		if err = m.repo.Update(ctx, a); err != nil {
			t.Fatalf("failed to update: %+v", err)
		}
		check(t, m, fmt.Sprintf("AfterUpdate %s oldid=%s old=%q new=%q stored", id, id, "after single "+suffix, a.Email))

		if err = m.repo.Delete(ctx, a); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		check(t, m, fmt.Sprintf("AfterDelete %s gone", id))
	})

	t.Run("DeleteByID", func(t *testing.T) {
		m := newAfterAccount(client)
		a := insert(t, plain, "delete by id")[0]

		if err := m.repo.DeleteByID(ctx, a.ID); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		// AfterDelete is called once, even though DeleteByID calls Delete.
		check(t, m, fmt.Sprintf("AfterDelete %s gone", a.ID), fmt.Sprintf("AfterDeleteByID %s gone", a.ID))
	})

	t.Run("Multi", func(t *testing.T) {
		m := newAfterAccount(client)

		accounts := []*model.Account{{Email: "after multi 1 " + suffix}, {Email: "after multi 2 " + suffix}}
		ids, err := m.repo.InsertMulti(ctx, accounts)
		if err != nil {
			t.Fatalf("failed to insert: %+v", err)
		}
		created = append(created, ids...)
		// Every document is stored when the first call is made.
		check(t, m, "AfterInsert "+ids[0]+" stored", "AfterInsert "+ids[1]+" stored")

		accounts[0].Email = "after multi 1 updated " + suffix
		accounts[1].Email = "after multi 2 updated " + suffix
		if err = m.repo.UpdateMulti(ctx, accounts); err != nil {
			t.Fatalf("failed to update: %+v", err)
		}
		check(t, m,
			fmt.Sprintf("AfterUpdate %s oldid=%s old=%q new=%q stored", ids[0], ids[0], "after multi 1 "+suffix, accounts[0].Email),
			fmt.Sprintf("AfterUpdate %s oldid=%s old=%q new=%q stored", ids[1], ids[1], "after multi 2 "+suffix, accounts[1].Email),
		)

		if err = m.repo.DeleteMulti(ctx, accounts); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		check(t, m, "AfterDelete "+ids[0]+" gone", "AfterDelete "+ids[1]+" gone")

		again := insert(t, plain, "multi 3", "multi 4")
		if err = m.repo.DeleteMultiByIDs(ctx, []string{again[0].ID, again[1].ID}); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		check(t, m,
			"AfterDelete "+again[0].ID+" gone", "AfterDelete "+again[1].ID+" gone",
			fmt.Sprintf("AfterDeleteByID %s,%s gone,gone", again[0].ID, again[1].ID),
		)
	})

	t.Run("Error", func(t *testing.T) {
		m := newAfterAccount(client)
		errAfter := xerrors.New("after middleware failed")
		m.err = errAfter

		// The write is not undone, and the error is returned.
		a := &model.Account{Email: "after error " + suffix}
		id, err := m.repo.Insert(ctx, a)
		if !xerrors.Is(err, errAfter) {
			t.Fatalf("want the error of the middleware, got %+v", err)
		}
		if id == "" {
			t.Fatal("want the id of the inserted data")
		}
		created = append(created, id)
		if _, err = plain.Get(ctx, id); err != nil {
			t.Fatalf("want the data inserted: %+v", err)
		}

		a.Email = "after error updated " + suffix
		if err = m.repo.Update(ctx, a); !xerrors.Is(err, errAfter) {
			t.Fatalf("want the error of the middleware, got %+v", err)
		}
		if got, err := plain.Get(ctx, id); err != nil || got.Email != a.Email {
			t.Fatalf("want the data updated: %+v, %+v", got, err)
		}

		if err = m.repo.Delete(ctx, a); !xerrors.Is(err, errAfter) {
			t.Fatalf("want the error of the middleware, got %+v", err)
		}
		if _, err = plain.Get(ctx, id); !xerrors.Is(err, model.ErrNotFound) {
			t.Fatalf("want the data deleted: %+v", err)
		}

		// The first error stops the calls.
		m.calls = nil
		accounts := []*model.Account{{Email: "after error 1 " + suffix}, {Email: "after error 2 " + suffix}}
		ids, err := m.repo.InsertMulti(ctx, accounts)
		if !xerrors.Is(err, errAfter) {
			t.Fatalf("want the error of the middleware, got %+v", err)
		}
		created = append(created, ids...)
		if len(ids) != 2 || len(m.calls) != 1 {
			t.Fatalf("want 2 ids and 1 call, got %v and %q", ids, m.calls)
		}
		for _, id := range ids {
			if _, err = plain.Get(ctx, id); err != nil {
				t.Fatalf("want the data inserted: %+v", err)
			}
		}

		accounts[0].Email = "after error 1 updated " + suffix
		accounts[1].Email = "after error 2 updated " + suffix
		m.calls = nil
		if err = m.repo.UpdateMulti(ctx, accounts); !xerrors.Is(err, errAfter) {
			t.Fatalf("want the error of the middleware, got %+v", err)
		}
		if len(m.calls) != 1 {
			t.Fatalf("want 1 call, got %q", m.calls)
		}
		for _, a := range accounts {
			if got, err := plain.Get(ctx, a.ID); err != nil || got.Email != a.Email {
				t.Fatalf("want the data updated: %+v, %+v", got, err)
			}
		}

		m.calls = nil
		if err = m.repo.DeleteMulti(ctx, accounts); !xerrors.Is(err, errAfter) {
			t.Fatalf("want the error of the middleware, got %+v", err)
		}
		if len(m.calls) != 1 {
			t.Fatalf("want 1 call, got %q", m.calls)
		}
		for _, id := range ids {
			if _, err = plain.Get(ctx, id); !xerrors.Is(err, model.ErrNotFound) {
				t.Fatalf("want the data deleted: %+v", err)
			}
		}

		// DeleteMultiByIDs gets the error of the middleware too.
		again := insert(t, plain, "error by ids 1", "error by ids 2")
		m.calls = nil
		if err = m.repo.DeleteMultiByIDs(ctx, []string{again[0].ID, again[1].ID}); !xerrors.Is(err, errAfter) {
			t.Fatalf("want the error of the middleware, got %+v", err)
		}
		for _, a := range again {
			if _, err = plain.Get(ctx, a.ID); !xerrors.Is(err, model.ErrNotFound) {
				t.Fatalf("want the data deleted: %+v", err)
			}
		}
	})

	t.Run("WriteFailed", func(t *testing.T) {
		m := newAfterAccount(client)

		// Nothing is written, so the middleware is not called.
		if err := m.repo.Update(ctx, &model.Account{ID: "after-not-found-" + suffix, Email: "after not found " + suffix}); !xerrors.Is(err, model.ErrNotFound) {
			t.Fatalf("want ErrNotFound, got %+v", err)
		}
		if err := m.repo.Delete(ctx, &model.Account{ID: "after-not-found-" + suffix}); err == nil {
			t.Fatal("want an error")
		}
		if err := m.repo.DeleteByID(ctx, "after-not-found-"+suffix); err == nil {
			t.Fatal("want an error")
		}
		a := &model.Account{Email: "after unique " + suffix}
		id, err := m.repo.Insert(ctx, a)
		if err != nil {
			t.Fatalf("failed to insert: %+v", err)
		}
		created = append(created, id)
		if _, err = m.repo.Insert(ctx, &model.Account{Email: a.Email}); !xerrors.Is(err, model.ErrUniqueConstraint) {
			t.Fatalf("want ErrUniqueConstraint, got %+v", err)
		}
		check(t, m, fmt.Sprintf("AfterInsert %s stored", id))
	})

	t.Run("WithTx", func(t *testing.T) {
		m := newAfterAccount(client)
		inTx := func(f func(context.Context, *firestore.Transaction) error) {
			t.Helper()
			if err := client.RunTransaction(ctx, f); err != nil {
				t.Fatalf("unexpected error: %+v", err)
			}
		}

		// The methods succeed, and the middleware is not called by any of them.
		a := &model.Account{Email: "after tx " + suffix}
		inTx(func(cx context.Context, tx *firestore.Transaction) error {
			id, err := m.repo.InsertWithTx(cx, tx, a)
			created = append(created, id)
			return err
		})
		a.Email = "after tx updated " + suffix
		inTx(func(cx context.Context, tx *firestore.Transaction) error { return m.repo.UpdateWithTx(cx, tx, a) })
		inTx(func(cx context.Context, tx *firestore.Transaction) error { return m.repo.DeleteWithTx(cx, tx, a) })
		if _, err := plain.Get(ctx, a.ID); !xerrors.Is(err, model.ErrNotFound) {
			t.Fatalf("want the data deleted: %+v", err)
		}

		b := insert(t, plain, "tx by id")[0]
		inTx(func(cx context.Context, tx *firestore.Transaction) error {
			return m.repo.DeleteByIDWithTx(cx, tx, b.ID)
		})

		var ids []string
		accounts := []*model.Account{{Email: "after tx 1 " + suffix}, {Email: "after tx 2 " + suffix}}
		inTx(func(cx context.Context, tx *firestore.Transaction) error {
			var err error
			ids, err = m.repo.InsertMultiWithTx(cx, tx, accounts)
			created = append(created, ids...)
			return err
		})
		accounts[0].Email = "after tx 1 updated " + suffix
		accounts[1].Email = "after tx 2 updated " + suffix
		inTx(func(cx context.Context, tx *firestore.Transaction) error {
			return m.repo.UpdateMultiWithTx(cx, tx, accounts)
		})
		inTx(func(cx context.Context, tx *firestore.Transaction) error {
			return m.repo.DeleteMultiWithTx(cx, tx, accounts)
		})

		c := insert(t, plain, "tx multi by ids 1", "tx multi by ids 2")
		inTx(func(cx context.Context, tx *firestore.Transaction) error {
			return m.repo.DeleteMultiByIDsWithTx(cx, tx, []string{c[0].ID, c[1].ID})
		})
		for _, id := range append(ids, b.ID, c[0].ID, c[1].ID) {
			if _, err := plain.Get(ctx, id); !xerrors.Is(err, model.ErrNotFound) {
				t.Fatalf("want the data deleted: %+v", err)
			}
		}

		check(t, m)
	})
}

// afterLock is a middleware of Lock that records the calls of its after middleware.
type afterLock struct {
	calls []string
}

func (m *afterLock) BeforeInsert(context.Context, *model.Lock) (bool, error) {
	return true, nil
}

func (m *afterLock) BeforeUpdate(context.Context, *model.Lock, *model.Lock) (bool, error) {
	return true, nil
}

func (m *afterLock) BeforeDelete(context.Context, *model.Lock, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *afterLock) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *afterLock) AfterInsert(_ context.Context, subject *model.Lock) error {
	m.calls = append(m.calls, "AfterInsert "+subject.ID)
	return nil
}

func (m *afterLock) AfterUpdate(_ context.Context, old, subject *model.Lock) error {
	m.calls = append(m.calls, "AfterUpdate "+subject.ID+" oldid="+old.ID)
	return nil
}

func (m *afterLock) AfterDelete(_ context.Context, subject *model.Lock, opts ...model.DeleteOption) error {
	m.calls = append(m.calls, fmt.Sprintf("AfterDelete %s soft=%v deleted=%v", subject.ID, len(opts) > 0 && opts[0].Mode == model.DeleteModeSoft, subject.DeletedAt != nil))
	return nil
}

func (m *afterLock) AfterDeleteByID(_ context.Context, ids []string, opts ...model.DeleteOption) error {
	m.calls = append(m.calls, fmt.Sprintf("AfterDeleteByID %s soft=%v", strings.Join(ids, ","), len(opts) > 0 && opts[0].Mode == model.DeleteModeSoft))
	return nil
}

func TestAfterMiddlewareSoftDeleteAndStrictUpdate(t *testing.T) {
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	m := &afterLock{}
	repo := model.NewLockRepository(client, m)
	soft := model.DeleteOption{Mode: model.DeleteModeSoft}
	suffix := fmt.Sprint(time.Now().UnixNano())

	l := &model.Lock{Text2: "after soft " + suffix}
	id, err := repo.Insert(ctx, l)
	if err != nil {
		t.Fatalf("failed to insert: %+v", err)
	}
	defer func() { _ = repo.DeleteByID(context.Background(), id) }()

	// StrictUpdate does not call the middleware: it has neither the old nor the new subject.
	if err = repo.StrictUpdate(ctx, id, &model.LockUpdateParam{Text: "after strict " + suffix}); err != nil {
		t.Fatalf("failed to update: %+v", err)
	}
	if got, err := repo.Get(ctx, id); err != nil || got.Text != "after strict "+suffix {
		t.Fatalf("want the data updated: %+v, %+v", got, err)
	}

	if err = repo.Delete(ctx, l, soft); err != nil {
		t.Fatalf("failed to delete: %+v", err)
	}
	l2 := &model.Lock{Text2: "after soft 2 " + suffix}
	id2, err := repo.Insert(ctx, l2)
	if err != nil {
		t.Fatalf("failed to insert: %+v", err)
	}
	defer func() { _ = repo.DeleteByID(context.Background(), id2) }()
	if err = repo.DeleteByID(ctx, id2, soft); err != nil {
		t.Fatalf("failed to delete: %+v", err)
	}

	locks := []*model.Lock{{Text2: "after soft 3 " + suffix}, {Text2: "after soft 4 " + suffix}}
	ids, err := repo.InsertMulti(ctx, locks)
	if err != nil {
		t.Fatalf("failed to insert: %+v", err)
	}
	if err = repo.DeleteMulti(ctx, locks, soft); err != nil {
		t.Fatalf("failed to delete: %+v", err)
	}
	locks = []*model.Lock{{Text2: "after soft 5 " + suffix}, {Text2: "after soft 6 " + suffix}}
	ids2, err := repo.InsertMulti(ctx, locks)
	if err != nil {
		t.Fatalf("failed to insert: %+v", err)
	}
	if err = repo.DeleteMultiByIDs(ctx, ids2, soft); err != nil {
		t.Fatalf("failed to delete: %+v", err)
	}
	for _, id := range append(append([]string{}, ids...), ids2...) {
		if _, err = repo.Get(ctx, id); !xerrors.Is(err, model.ErrAlreadyDeleted) {
			t.Fatalf("want the data soft deleted: %+v", err)
		}
	}

	want := []string{
		"AfterInsert " + id,
		fmt.Sprintf("AfterDelete %s soft=true deleted=true", id),
		"AfterInsert " + id2,
		fmt.Sprintf("AfterDelete %s soft=true deleted=true", id2),
		fmt.Sprintf("AfterDeleteByID %s soft=true", id2),
		"AfterInsert " + ids[0],
		"AfterInsert " + ids[1],
		fmt.Sprintf("AfterDelete %s soft=true deleted=true", ids[0]),
		fmt.Sprintf("AfterDelete %s soft=true deleted=true", ids[1]),
		"AfterInsert " + ids2[0],
		"AfterInsert " + ids2[1],
		fmt.Sprintf("AfterDelete %s soft=true deleted=true", ids2[0]),
		fmt.Sprintf("AfterDelete %s soft=true deleted=true", ids2[1]),
		fmt.Sprintf("AfterDeleteByID %s,%s soft=true", ids2[0], ids2[1]),
	}
	if !reflect.DeepEqual(m.calls, want) {
		t.Fatalf("unexpected calls:\n got: %q\nwant: %q", m.calls, want)
	}
}

// rekeyAccount is a middleware of Account whose before middleware change the key of the subject, and whose after
// middleware record the keys they get.
type rekeyAccount struct {
	inserted, updated, updatedOld, deleted []string
	// The subjects that the after middleware got. They set Handle, which the caller can see if they are its subjects.
	insertedSubjects, updatedSubjects, deletedSubjects []*model.Account
	// err is returned by the after middleware.
	err error
}

func (m *rekeyAccount) BeforeInsert(_ context.Context, subject *model.Account) (bool, error) {
	subject.ID = "rekey-insert-" + subject.Email
	return true, nil
}

func (m *rekeyAccount) BeforeUpdate(_ context.Context, _, subject *model.Account) (bool, error) {
	subject.ID = "rekey-update-" + subject.Email
	return true, nil
}

func (m *rekeyAccount) BeforeDelete(_ context.Context, subject *model.Account, _ ...model.DeleteOption) (bool, error) {
	subject.ID = "rekey-delete-" + subject.Email
	return true, nil
}

func (m *rekeyAccount) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *rekeyAccount) AfterInsert(_ context.Context, subject *model.Account) error {
	m.inserted = append(m.inserted, subject.ID)
	m.insertedSubjects = append(m.insertedSubjects, subject)
	subject.Handle = "touched by after"
	return m.err
}

func (m *rekeyAccount) AfterUpdate(_ context.Context, old, subject *model.Account) error {
	m.updated = append(m.updated, subject.ID)
	m.updatedOld = append(m.updatedOld, old.ID)
	m.updatedSubjects = append(m.updatedSubjects, subject)
	subject.Handle = "touched by after"
	return m.err
}

func (m *rekeyAccount) AfterDelete(_ context.Context, subject *model.Account, _ ...model.DeleteOption) error {
	m.deleted = append(m.deleted, subject.ID)
	m.deletedSubjects = append(m.deletedSubjects, subject)
	subject.Handle = "touched by after"
	return m.err
}

func (m *rekeyAccount) AfterDeleteByID(context.Context, []string, ...model.DeleteOption) error {
	return nil
}

func TestAfterMiddlewareGetsTheKeyOfTheWrittenDocument(t *testing.T) {
	// A before middleware changes the key of the subject after the multiple methods chose the document to write.
	// The document is written, and its id is returned, and the after middleware get the same key.
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())
	m := &rekeyAccount{}
	repo := model.NewAccountRepository(client, m)
	plain := model.NewAccountRepository(client)

	accounts := []*model.Account{{Email: "rekey 1 " + suffix}, {Email: "rekey 2 " + suffix}}
	ids, err := repo.InsertMulti(ctx, accounts)
	if err != nil {
		t.Fatalf("failed to insert: %+v", err)
	}
	t.Cleanup(func() {
		for _, id := range ids {
			_ = plain.DeleteByID(context.Background(), id)
		}
	})
	if !reflect.DeepEqual(m.inserted, ids) {
		t.Fatalf("InsertMulti: want the keys %q, got %q", ids, m.inserted)
	}
	for _, id := range ids {
		if _, err = plain.Get(ctx, id); err != nil {
			t.Fatalf("want the data inserted: %+v", err)
		}
	}
	// The after middleware get the subjects of the caller, with the key written put back, and what they change is seen.
	sameSubjects := func(name string, got, want []*model.Account, keys []string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: want %d subjects, got %d", name, len(want), len(got))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s: the subject %d is not the one of the caller", name, i)
			}
			if want[i].ID != keys[i] || want[i].Handle != "touched by after" {
				t.Fatalf("%s: want the key %q and the change of the middleware in the subject of the caller, got %+v", name, keys[i], want[i])
			}
		}
	}
	sameSubjects("InsertMulti", m.insertedSubjects, accounts, ids)

	m.inserted = nil
	id, err := repo.Insert(ctx, &model.Account{Email: "rekey single " + suffix})
	if err != nil {
		t.Fatalf("failed to insert: %+v", err)
	}
	t.Cleanup(func() { _ = plain.DeleteByID(context.Background(), id) })
	if !reflect.DeepEqual(m.inserted, []string{id}) {
		t.Fatalf("Insert: want the key %q, got %q", id, m.inserted)
	}

	for i, a := range accounts {
		a.ID = ids[i]
		a.Handle = ""
		a.Email = fmt.Sprintf("rekey %d updated %s", i+1, suffix)
	}
	if err = repo.UpdateMulti(ctx, accounts); err != nil {
		t.Fatalf("failed to update: %+v", err)
	}
	sameSubjects("UpdateMulti", m.updatedSubjects, accounts, ids)
	if !reflect.DeepEqual(m.updated, ids) || !reflect.DeepEqual(m.updatedOld, ids) {
		t.Fatalf("UpdateMulti: want the keys %q, got %q and %q", ids, m.updated, m.updatedOld)
	}
	for i, id := range ids {
		if got, err := plain.Get(ctx, id); err != nil || got.Email != accounts[i].Email {
			t.Fatalf("want the data updated: %+v, %+v", got, err)
		}
	}

	for i, a := range accounts {
		a.ID = ids[i]
		a.Handle = ""
	}
	if err = repo.DeleteMulti(ctx, accounts); err != nil {
		t.Fatalf("failed to delete: %+v", err)
	}
	sameSubjects("DeleteMulti", m.deletedSubjects, accounts, ids)
	if !reflect.DeepEqual(m.deleted, ids) {
		t.Fatalf("DeleteMulti: want the keys %q, got %q", ids, m.deleted)
	}
	for _, id := range ids {
		if _, err = plain.Get(ctx, id); !xerrors.Is(err, model.ErrNotFound) {
			t.Fatalf("want the data deleted: %+v", err)
		}
	}
}

// beforeOnlyAccount is a middleware of Account without after middleware that records the key of old.
type beforeOnlyAccount struct {
	oldIDs []string
}

func (m *beforeOnlyAccount) BeforeInsert(context.Context, *model.Account) (bool, error) {
	return true, nil
}

func (m *beforeOnlyAccount) BeforeUpdate(_ context.Context, old, _ *model.Account) (bool, error) {
	m.oldIDs = append(m.oldIDs, old.ID)
	return true, nil
}

func (m *beforeOnlyAccount) BeforeDelete(context.Context, *model.Account, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *beforeOnlyAccount) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func TestUpdateMultiOldOfBeforeUpdateHasNoKey(t *testing.T) {
	// UpdateMulti has always read old without its key, which is not stored. It stays so for BeforeUpdate.
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())
	m := &beforeOnlyAccount{}
	repo := model.NewAccountRepository(client, m)

	accounts := []*model.Account{{Email: "old key 1 " + suffix}, {Email: "old key 2 " + suffix}}
	ids, err := repo.InsertMulti(ctx, accounts)
	if err != nil {
		t.Fatalf("failed to insert: %+v", err)
	}
	t.Cleanup(func() { _ = repo.DeleteMultiByIDs(context.Background(), ids) })

	accounts[0].Email = "old key 1 updated " + suffix
	accounts[1].Email = "old key 2 updated " + suffix
	if err = repo.UpdateMulti(ctx, accounts); err != nil {
		t.Fatalf("failed to update: %+v", err)
	}
	if !reflect.DeepEqual(m.oldIDs, []string{"", ""}) {
		t.Fatalf("want old without keys, got %q", m.oldIDs)
	}
}

// redirectDeleteAccount is a middleware of Account whose BeforeDelete changes the key of the subject to target, and
// whose after middleware record the keys they get.
type redirectDeleteAccount struct {
	target string
	// rewriteAfter is the key that AfterDelete sets in the subject, when it is not empty.
	rewriteAfter string
	deleted      []string
	deletedBy    [][]string
}

func (m *redirectDeleteAccount) BeforeInsert(context.Context, *model.Account) (bool, error) {
	return true, nil
}

func (m *redirectDeleteAccount) BeforeUpdate(context.Context, *model.Account, *model.Account) (bool, error) {
	return true, nil
}

func (m *redirectDeleteAccount) BeforeDelete(_ context.Context, subject *model.Account, _ ...model.DeleteOption) (bool, error) {
	if m.target != "" {
		subject.ID = m.target
	}
	return true, nil
}

func (m *redirectDeleteAccount) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *redirectDeleteAccount) AfterInsert(context.Context, *model.Account) error { return nil }

func (m *redirectDeleteAccount) AfterUpdate(context.Context, *model.Account, *model.Account) error {
	return nil
}

func (m *redirectDeleteAccount) AfterDelete(_ context.Context, subject *model.Account, _ ...model.DeleteOption) error {
	m.deleted = append(m.deleted, subject.ID)
	if m.rewriteAfter != "" {
		subject.ID = m.rewriteAfter
	}
	return nil
}

func (m *redirectDeleteAccount) AfterDeleteByID(_ context.Context, ids []string, _ ...model.DeleteOption) error {
	m.deletedBy = append(m.deletedBy, ids)
	return nil
}

func TestAfterDeleteByIDGetsTheKeyDeleted(t *testing.T) {
	// A before middleware changes the key of the subject, so that another document is deleted. AfterDelete gets the key
	// of the document that was deleted, and AfterDeleteByID the key that the caller gave.
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())
	plain := model.NewAccountRepository(client)
	ids, err := plain.InsertMulti(ctx, []*model.Account{
		{Email: "redirect 1 " + suffix}, {Email: "redirect 2 " + suffix}, {Email: "redirect 3 " + suffix},
	})
	if err != nil {
		t.Fatalf("failed to insert: %+v", err)
	}
	t.Cleanup(func() {
		for _, id := range ids {
			_ = plain.DeleteByID(context.Background(), id)
		}
	})

	t.Run("DeleteByID", func(t *testing.T) {
		m := &redirectDeleteAccount{target: ids[1]}
		repo := model.NewAccountRepository(client, m)

		if err := repo.DeleteByID(ctx, ids[0]); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		if _, err := plain.Get(ctx, ids[1]); !xerrors.Is(err, model.ErrNotFound) {
			t.Fatalf("want the document of the changed key deleted: %+v", err)
		}
		// AfterDelete gets the key of the document that was deleted, and AfterDeleteByID the key that the caller gave.
		if !reflect.DeepEqual(m.deleted, []string{ids[1]}) {
			t.Fatalf("AfterDelete: want the deleted key %q, got %q", ids[1], m.deleted)
		}
		if !reflect.DeepEqual(m.deletedBy, [][]string{{ids[0]}}) {
			t.Fatalf("AfterDeleteByID: want the key of the caller %q, got %q", ids[0], m.deletedBy)
		}
	})

	t.Run("DeleteMultiByIDs", func(t *testing.T) {
		// The multiple methods delete the documents of the keys they get, whatever the before middleware do.
		m := &redirectDeleteAccount{target: "redirect-not-exist-" + suffix}
		repo := model.NewAccountRepository(client, m)

		if err := repo.DeleteMultiByIDs(ctx, []string{ids[0], ids[2]}); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		for _, id := range []string{ids[0], ids[2]} {
			if _, err := plain.Get(ctx, id); !xerrors.Is(err, model.ErrNotFound) {
				t.Fatalf("want the data deleted: %+v", err)
			}
		}
		if !reflect.DeepEqual(m.deleted, []string{ids[0], ids[2]}) || !reflect.DeepEqual(m.deletedBy, [][]string{{ids[0], ids[2]}}) {
			t.Fatalf("want the deleted keys %q, got %q and %q", []string{ids[0], ids[2]}, m.deleted, m.deletedBy)
		}
	})
}

// redirectDeleteLock is a middleware of Lock whose BeforeDelete changes the key of the subject to target, and whose
// after middleware record the keys they get.
type redirectDeleteLock struct {
	target string
	// rewriteAfter is the key that AfterDelete sets in the subject, when it is not empty.
	rewriteAfter string
	deleted      []string
	deletedBy    [][]string
}

func (m *redirectDeleteLock) BeforeInsert(context.Context, *model.Lock) (bool, error) {
	return true, nil
}

func (m *redirectDeleteLock) BeforeUpdate(context.Context, *model.Lock, *model.Lock) (bool, error) {
	return true, nil
}

func (m *redirectDeleteLock) BeforeDelete(_ context.Context, subject *model.Lock, _ ...model.DeleteOption) (bool, error) {
	subject.ID = m.target
	return true, nil
}

func (m *redirectDeleteLock) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *redirectDeleteLock) AfterInsert(context.Context, *model.Lock) error { return nil }

func (m *redirectDeleteLock) AfterUpdate(context.Context, *model.Lock, *model.Lock) error {
	return nil
}

func (m *redirectDeleteLock) AfterDelete(_ context.Context, subject *model.Lock, _ ...model.DeleteOption) error {
	m.deleted = append(m.deleted, subject.ID)
	if m.rewriteAfter != "" {
		subject.ID = m.rewriteAfter
	}
	return nil
}

func (m *redirectDeleteLock) AfterDeleteByID(_ context.Context, ids []string, _ ...model.DeleteOption) error {
	m.deletedBy = append(m.deletedBy, ids)
	return nil
}

func TestAfterDeleteByIDGetsTheKeyDeletedSoft(t *testing.T) {
	// The same as TestAfterDeleteByIDGetsTheKeyDeleted, for a soft delete: the subject is written to the document of
	// the changed key, and AfterDeleteByID still gets the key of the caller.
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())
	plain := model.NewLockRepository(client)
	ids, err := plain.InsertMulti(ctx, []*model.Lock{{Text2: "redirect soft 1 " + suffix}, {Text2: "redirect soft 2 " + suffix}})
	if err != nil {
		t.Fatalf("failed to insert: %+v", err)
	}

	m := &redirectDeleteLock{target: ids[1]}
	repo := model.NewLockRepository(client, m)
	if err = repo.DeleteByID(ctx, ids[0], model.DeleteOption{Mode: model.DeleteModeSoft}); err != nil {
		t.Fatalf("failed to delete: %+v", err)
	}
	if !reflect.DeepEqual(m.deleted, []string{ids[1]}) {
		t.Fatalf("AfterDelete: want the deleted key %q, got %q", ids[1], m.deleted)
	}
	if !reflect.DeepEqual(m.deletedBy, [][]string{{ids[0]}}) {
		t.Fatalf("AfterDeleteByID: want the key of the caller %q, got %q", ids[0], m.deletedBy)
	}
}

func TestAfterDeleteByIDGetsTheKeyAfterDeleteChangesIt(t *testing.T) {
	// AfterDeleteBy gets the key of the caller, also when AfterDelete changes the key of the subject.
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())

	t.Run("Hard", func(t *testing.T) {
		repo := model.NewAccountRepository(client)
		id, err := repo.Insert(ctx, &model.Account{Email: "rewrite hard " + suffix})
		if err != nil {
			t.Fatalf("failed to insert: %+v", err)
		}
		m := &redirectDeleteAccount{rewriteAfter: "rewritten-" + suffix}
		if err = model.NewAccountRepository(client, m).DeleteByID(ctx, id); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		if !reflect.DeepEqual(m.deleted, []string{id}) || !reflect.DeepEqual(m.deletedBy, [][]string{{id}}) {
			t.Fatalf("want the deleted key %q, got %q and %q", id, m.deleted, m.deletedBy)
		}
	})

	t.Run("Soft", func(t *testing.T) {
		repo := model.NewLockRepository(client)
		id, err := repo.Insert(ctx, &model.Lock{Text2: "rewrite soft " + suffix})
		if err != nil {
			t.Fatalf("failed to insert: %+v", err)
		}
		m := &redirectDeleteLock{target: id, rewriteAfter: "rewritten-" + suffix}
		if err = model.NewLockRepository(client, m).DeleteByID(ctx, id, model.DeleteOption{Mode: model.DeleteModeSoft}); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		if !reflect.DeepEqual(m.deleted, []string{id}) || !reflect.DeepEqual(m.deletedBy, [][]string{{id}}) {
			t.Fatalf("want the deleted key %q, got %q and %q", id, m.deleted, m.deletedBy)
		}
	})
}

// redirectUpdateAccount is a middleware of Account whose BeforeUpdate changes the key of the subject to target when it
// is not empty, and the email of old when mutateOld is set, and whose AfterUpdate records the old and the subject it
// gets.
type redirectUpdateAccount struct {
	target    string
	mutateOld bool
	calls     []string
}

func (m *redirectUpdateAccount) BeforeInsert(context.Context, *model.Account) (bool, error) {
	return true, nil
}

func (m *redirectUpdateAccount) BeforeUpdate(_ context.Context, old, subject *model.Account) (bool, error) {
	if m.mutateOld {
		old.Email = "mutated by BeforeUpdate"
	}
	if m.target != "" {
		subject.ID = m.target
	}
	return true, nil
}

func (m *redirectUpdateAccount) BeforeDelete(context.Context, *model.Account, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *redirectUpdateAccount) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *redirectUpdateAccount) AfterInsert(context.Context, *model.Account) error { return nil }

func (m *redirectUpdateAccount) AfterUpdate(_ context.Context, old, subject *model.Account) error {
	if old == nil {
		m.calls = append(m.calls, fmt.Sprintf("subject=%s old=nil", subject.ID))
		return nil
	}
	m.calls = append(m.calls, fmt.Sprintf("subject=%s old=%s,%s", subject.ID, old.ID, old.Email))
	return nil
}

func (m *redirectUpdateAccount) AfterDelete(context.Context, *model.Account, ...model.DeleteOption) error {
	return nil
}

func (m *redirectUpdateAccount) AfterDeleteByID(context.Context, []string, ...model.DeleteOption) error {
	return nil
}

func TestAfterUpdateGetsTheOldThatWasRead(t *testing.T) {
	// old is the document that was read with the key given to Update, before the before middleware ran. It is the
	// same when a before middleware changes the key of the subject, and when it changes old.
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())
	plain := model.NewAccountRepository(client)
	ids, err := plain.InsertMulti(ctx, []*model.Account{{Email: "old doc 1 " + suffix}, {Email: "old doc 2 " + suffix}})
	if err != nil {
		t.Fatalf("failed to insert: %+v", err)
	}
	missing := "old-doc-missing-" + suffix
	t.Cleanup(func() {
		for _, id := range append(ids, missing) {
			_ = plain.DeleteByID(context.Background(), id)
		}
	})

	update := func(m *redirectUpdateAccount, id, email string) {
		t.Helper()
		if err := model.NewAccountRepository(client, m).Update(ctx, &model.Account{ID: id, Email: email}); err != nil {
			t.Fatalf("failed to update: %+v", err)
		}
	}
	check := func(name string, m *redirectUpdateAccount, want string) {
		t.Helper()
		if !reflect.DeepEqual(m.calls, []string{want}) {
			t.Fatalf("%s: want %q, got %q", name, want, m.calls)
		}
	}

	m := &redirectUpdateAccount{}
	update(m, ids[0], "old doc 1 updated "+suffix)
	check("without a change", m, fmt.Sprintf("subject=%s old=%s,%s", ids[0], ids[0], "old doc 1 "+suffix))

	// The document of the changed key exists: it is written, and old is still the document of the key given.
	m = &redirectUpdateAccount{target: ids[1]}
	update(m, ids[0], "old doc 1 again "+suffix)
	check("to a document that exists", m, fmt.Sprintf("subject=%s old=%s,%s", ids[1], ids[0], "old doc 1 updated "+suffix))

	// The document of the changed key does not exist: it is created.
	m = &redirectUpdateAccount{target: missing}
	update(m, ids[0], "old doc 1 third "+suffix)
	check("to a document that does not exist", m, fmt.Sprintf("subject=%s old=%s,%s", missing, ids[0], "old doc 1 updated "+suffix))
	if _, err = plain.Get(ctx, missing); err != nil {
		t.Fatalf("want the document written: %+v", err)
	}

	// old is not what the before middleware changed.
	m = &redirectUpdateAccount{mutateOld: true}
	update(m, ids[0], "old doc 1 fourth "+suffix)
	check("mutated old", m, fmt.Sprintf("subject=%s old=%s,%s", ids[0], ids[0], "old doc 1 updated "+suffix))

	// The same in UpdateMulti, where the old of the before middleware has no key.
	accounts := []*model.Account{{ID: ids[0], Email: "old doc 1 multi " + suffix}, {ID: ids[1], Email: "old doc 2 multi " + suffix}}
	m = &redirectUpdateAccount{mutateOld: true}
	if err = model.NewAccountRepository(client, m).UpdateMulti(ctx, accounts); err != nil {
		t.Fatalf("failed to update: %+v", err)
	}
	want := []string{
		fmt.Sprintf("subject=%s old=%s,%s", ids[0], ids[0], "old doc 1 fourth "+suffix),
		fmt.Sprintf("subject=%s old=%s,%s", ids[1], ids[1], "old doc 1 again "+suffix),
	}
	if !reflect.DeepEqual(m.calls, want) {
		t.Fatalf("UpdateMulti: want %q, got %q", want, m.calls)
	}
}

// nilOutAccount is a middleware of Account without after middleware that sets the subjects it has handled to nil in
// the slice that the caller passed.
type nilOutAccount struct {
	subjects []*model.Account
}

func (m *nilOutAccount) nilOut(subject *model.Account) {
	for i, s := range m.subjects {
		if s == subject {
			m.subjects[i] = nil
		}
	}
}

func (m *nilOutAccount) BeforeInsert(_ context.Context, subject *model.Account) (bool, error) {
	m.nilOut(subject)
	return true, nil
}

func (m *nilOutAccount) BeforeUpdate(_ context.Context, _, subject *model.Account) (bool, error) {
	m.nilOut(subject)
	return true, nil
}

func (m *nilOutAccount) BeforeDelete(_ context.Context, subject *model.Account, _ ...model.DeleteOption) (bool, error) {
	m.nilOut(subject)
	return true, nil
}

func (m *nilOutAccount) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func TestMultiWithoutAfterMiddlewareDoesNotReadTheSliceAgain(t *testing.T) {
	// Without an after middleware the multiple methods behave as before: a before middleware that sets handled
	// elements of the slice to nil does not make them fail.
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())
	m := &nilOutAccount{}
	repo := model.NewAccountRepository(client, m)

	accounts := []*model.Account{{Email: "nil out 1 " + suffix}, {Email: "nil out 2 " + suffix}}
	kept := append([]*model.Account{}, accounts...)
	m.subjects = accounts
	ids, err := repo.InsertMulti(ctx, accounts)
	if err != nil {
		t.Fatalf("failed to insert: %+v", err)
	}
	t.Cleanup(func() { _ = model.NewAccountRepository(client).DeleteMultiByIDs(context.Background(), ids) })

	for i, a := range kept {
		a.Email += " updated"
		a.ID = ids[i]
	}
	accounts = append([]*model.Account{}, kept...)
	m.subjects = accounts
	if err = repo.UpdateMulti(ctx, accounts); err != nil {
		t.Fatalf("failed to update: %+v", err)
	}

	accounts = append([]*model.Account{}, kept...)
	m.subjects = accounts
	if err = repo.DeleteMulti(ctx, accounts); err != nil {
		t.Fatalf("failed to delete: %+v", err)
	}
}

// mutateKeysAccount is a middleware of Account whose AfterDeleteByID changes the keys it gets.
type mutateKeysAccount struct{}

func (m *mutateKeysAccount) BeforeInsert(context.Context, *model.Account) (bool, error) {
	return true, nil
}

func (m *mutateKeysAccount) BeforeUpdate(context.Context, *model.Account, *model.Account) (bool, error) {
	return true, nil
}

func (m *mutateKeysAccount) BeforeDelete(context.Context, *model.Account, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *mutateKeysAccount) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *mutateKeysAccount) AfterInsert(context.Context, *model.Account) error { return nil }

func (m *mutateKeysAccount) AfterUpdate(context.Context, *model.Account, *model.Account) error {
	return nil
}

func (m *mutateKeysAccount) AfterDelete(context.Context, *model.Account, ...model.DeleteOption) error {
	return nil
}

func (m *mutateKeysAccount) AfterDeleteByID(_ context.Context, ids []string, _ ...model.DeleteOption) error {
	for i := range ids {
		ids[i] = "mutated"
	}
	return nil
}

func TestAfterDeleteByIDGetsItsOwnKeys(t *testing.T) {
	// The after middleware do not share the slice of keys: the one that changes it does not change what the next gets.
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())
	plain := model.NewAccountRepository(client)
	ids, err := plain.InsertMulti(ctx, []*model.Account{
		{Email: "own keys 1 " + suffix}, {Email: "own keys 2 " + suffix}, {Email: "own keys 3 " + suffix},
	})
	if err != nil {
		t.Fatalf("failed to insert: %+v", err)
	}
	t.Cleanup(func() {
		for _, id := range ids {
			_ = plain.DeleteByID(context.Background(), id)
		}
	})

	m := &redirectDeleteAccount{}
	repo := model.NewAccountRepository(client, &mutateKeysAccount{}, m)

	if err = repo.DeleteByID(ctx, ids[0]); err != nil {
		t.Fatalf("failed to delete: %+v", err)
	}
	if !reflect.DeepEqual(m.deletedBy, [][]string{{ids[0]}}) {
		t.Fatalf("DeleteByID: want the key %q, got %q", ids[0], m.deletedBy)
	}

	m.deletedBy = nil
	keys := []string{ids[1], ids[2]}
	if err = repo.DeleteMultiByIDs(ctx, keys); err != nil {
		t.Fatalf("failed to delete: %+v", err)
	}
	if !reflect.DeepEqual(m.deletedBy, [][]string{{ids[1], ids[2]}}) {
		t.Fatalf("DeleteMultiByIDs: want the keys %q, got %q", []string{ids[1], ids[2]}, m.deletedBy)
	}
	// The slice of the caller is not changed either.
	if !reflect.DeepEqual(keys, []string{ids[1], ids[2]}) {
		t.Fatalf("the keys of the caller were changed: %q", keys)
	}
}

// modeLock is a middleware of Lock whose BeforeDelete sets the mode in the options for each subject: hard for a text
// that has "hard" in it, soft for the others. Its after middleware record the modes they get.
type modeLock struct {
	deleted   []string
	deletedBy []string
}

func modeName(opts []model.DeleteOption) string {
	if len(opts) == 0 {
		return "none"
	}
	if opts[0].Mode == model.DeleteModeSoft {
		return "soft"
	}
	return "hard"
}

func (m *modeLock) BeforeInsert(context.Context, *model.Lock) (bool, error) {
	return true, nil
}

func (m *modeLock) BeforeUpdate(context.Context, *model.Lock, *model.Lock) (bool, error) {
	return true, nil
}

func (m *modeLock) BeforeDelete(_ context.Context, subject *model.Lock, opts ...model.DeleteOption) (bool, error) {
	if len(opts) > 0 {
		opts[0].Mode = model.DeleteModeSoft
		if strings.Contains(subject.Text2, "hard") {
			opts[0].Mode = model.DeleteModeHard
		}
	}
	return true, nil
}

func (m *modeLock) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *modeLock) AfterInsert(context.Context, *model.Lock) error { return nil }

func (m *modeLock) AfterUpdate(context.Context, *model.Lock, *model.Lock) error { return nil }

func (m *modeLock) AfterDelete(_ context.Context, subject *model.Lock, opts ...model.DeleteOption) error {
	m.deleted = append(m.deleted, subject.ID+" "+modeName(opts))
	return nil
}

func (m *modeLock) AfterDeleteByID(_ context.Context, ids []string, opts ...model.DeleteOption) error {
	m.deletedBy = append(m.deletedBy, strings.Join(ids, ",")+" "+modeName(opts))
	return nil
}

func TestAfterDeleteGetsTheModeUsedForTheSubject(t *testing.T) {
	// A before middleware chooses soft or hard for each subject of DeleteMulti by changing the options. The after
	// middleware get the mode that was used for the subject, not the one that the last subject left.
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())
	plain := model.NewLockRepository(client)
	m := &modeLock{}
	repo := model.NewLockRepository(client, m)

	locks := []*model.Lock{
		{Text2: "mode soft first " + suffix}, {Text2: "mode hard second " + suffix}, {Text2: "mode soft third " + suffix},
	}
	ids, err := plain.InsertMulti(ctx, locks)
	if err != nil {
		t.Fatalf("failed to insert: %+v", err)
	}
	// The request is soft for all of them: the before middleware changes it.
	if err = repo.DeleteMulti(ctx, locks, model.DeleteOption{Mode: model.DeleteModeSoft}); err != nil {
		t.Fatalf("failed to delete: %+v", err)
	}
	want := []string{ids[0] + " soft", ids[1] + " hard", ids[2] + " soft"}
	if !reflect.DeepEqual(m.deleted, want) {
		t.Fatalf("want the modes %q, got %q", want, m.deleted)
	}
	// The soft deleted documents are left, and the hard deleted one is gone.
	for i, wantErr := range []error{model.ErrAlreadyDeleted, model.ErrNotFound, model.ErrAlreadyDeleted} {
		if _, err = plain.Get(ctx, ids[i]); !xerrors.Is(err, wantErr) {
			t.Fatalf("document %d: want %v, got %+v", i, wantErr, err)
		}
	}

	// The specification of AfterDeleteByID: it gets the keys and the options that the caller gave to DeleteMultiByIDs,
	// not the mode that the before middleware chose for each key. The mode used for each document is the one that
	// its AfterDelete gets (m.deleted).
	m.deleted, m.deletedBy = nil, nil
	ids, err = plain.InsertMulti(ctx, []*model.Lock{{Text2: "mode hard by ids " + suffix}, {Text2: "mode soft by ids " + suffix}})
	if err != nil {
		t.Fatalf("failed to insert: %+v", err)
	}
	if err = repo.DeleteMultiByIDs(ctx, ids, model.DeleteOption{Mode: model.DeleteModeSoft}); err != nil {
		t.Fatalf("failed to delete: %+v", err)
	}
	if want = []string{ids[0] + " hard", ids[1] + " soft"}; !reflect.DeepEqual(m.deleted, want) {
		t.Fatalf("want the modes %q, got %q", want, m.deleted)
	}
	if want = []string{ids[0] + "," + ids[1] + " soft"}; !reflect.DeepEqual(m.deletedBy, want) {
		t.Fatalf("want the request %q, got %q", want, m.deletedBy)
	}
}

// swapAccount is a middleware of Account without after middleware whose BeforeUpdate replaces itself in the slice of
// middleware that the repository was made from.
type swapAccount struct {
	middleware  []model.AccountRepositoryMiddleware
	replacement model.AccountRepositoryMiddleware
}

func (m *swapAccount) BeforeInsert(context.Context, *model.Account) (bool, error) {
	return true, nil
}

func (m *swapAccount) BeforeUpdate(context.Context, *model.Account, *model.Account) (bool, error) {
	m.middleware[0] = m.replacement
	return true, nil
}

func (m *swapAccount) BeforeDelete(context.Context, *model.Account, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *swapAccount) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func TestAfterMiddlewareIsTakenWhenTheMethodStarts(t *testing.T) {
	// A before middleware changes the middleware of the repository while Update runs. The after middleware that are
	// called are the ones the method started with, so a middleware that is added then is not called without the old
	// that was not read for it.
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())
	plain := model.NewAccountRepository(client)
	id, err := plain.Insert(ctx, &model.Account{Email: "swap " + suffix})
	if err != nil {
		t.Fatalf("failed to insert: %+v", err)
	}
	t.Cleanup(func() { _ = plain.DeleteByID(context.Background(), id) })

	recorder := &redirectUpdateAccount{}
	swap := &swapAccount{replacement: recorder}
	swap.middleware = []model.AccountRepositoryMiddleware{swap}
	repo := model.NewAccountRepository(client, swap.middleware...)

	if err = repo.Update(ctx, &model.Account{ID: id, Email: "swap updated " + suffix}); err != nil {
		t.Fatalf("failed to update: %+v", err)
	}
	if len(recorder.calls) != 0 {
		t.Fatalf("want the after middleware that was added later not called, got %q", recorder.calls)
	}
}

func TestMultiPutsBackAllTheKeysBeforeTheFirstAfter(t *testing.T) {
	// The after middleware of the first subject fails: the subjects after it have the keys written too, not the ones
	// the before middleware set.
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())
	errAfter := xerrors.New("after middleware failed")
	m := &rekeyAccount{err: errAfter}
	repo := model.NewAccountRepository(client, m)
	plain := model.NewAccountRepository(client)

	accounts := []*model.Account{{Email: "put back 1 " + suffix}, {Email: "put back 2 " + suffix}}
	ids, err := repo.InsertMulti(ctx, accounts)
	if !xerrors.Is(err, errAfter) {
		t.Fatalf("want the error of the middleware, got %+v", err)
	}
	t.Cleanup(func() {
		for _, id := range ids {
			_ = plain.DeleteByID(context.Background(), id)
		}
	})
	if len(ids) != 2 || len(m.inserted) != 1 {
		t.Fatalf("want 2 ids and 1 call, got %q and %q", ids, m.inserted)
	}
	for i, a := range accounts {
		if a.ID != ids[i] {
			t.Fatalf("InsertMulti: want the key %q in the subject %d, got %q", ids[i], i, a.ID)
		}
	}

	for i, a := range accounts {
		a.ID = ids[i]
		a.Handle = ""
		a.Email = fmt.Sprintf("put back %d updated %s", i+1, suffix)
	}
	m.updated = nil
	if err = repo.UpdateMulti(ctx, accounts); !xerrors.Is(err, errAfter) {
		t.Fatalf("want the error of the middleware, got %+v", err)
	}
	if len(m.updated) != 1 {
		t.Fatalf("want 1 call, got %q", m.updated)
	}
	for i, a := range accounts {
		if a.ID != ids[i] {
			t.Fatalf("UpdateMulti: want the key %q in the subject %d, got %q", ids[i], i, a.ID)
		}
	}

	for i, a := range accounts {
		a.ID = ids[i]
		a.Handle = ""
	}
	m.deleted = nil
	if err = repo.DeleteMulti(ctx, accounts); !xerrors.Is(err, errAfter) {
		t.Fatalf("want the error of the middleware, got %+v", err)
	}
	if len(m.deleted) != 1 {
		t.Fatalf("want 1 call, got %q", m.deleted)
	}
	for i, a := range accounts {
		if a.ID != ids[i] {
			t.Fatalf("DeleteMulti: want the key %q in the subject %d, got %q", ids[i], i, a.ID)
		}
	}
}

// holdOptsLock is a middleware of Lock that keeps the options of BeforeDelete, and changes them in AfterDelete.
type holdOptsLock struct {
	held []model.DeleteOption
}

func (m *holdOptsLock) BeforeInsert(context.Context, *model.Lock) (bool, error) { return true, nil }

func (m *holdOptsLock) BeforeUpdate(context.Context, *model.Lock, *model.Lock) (bool, error) {
	return true, nil
}

func (m *holdOptsLock) BeforeDelete(_ context.Context, _ *model.Lock, opts ...model.DeleteOption) (bool, error) {
	m.held = opts
	return true, nil
}

func (m *holdOptsLock) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *holdOptsLock) AfterInsert(context.Context, *model.Lock) error { return nil }

func (m *holdOptsLock) AfterUpdate(context.Context, *model.Lock, *model.Lock) error { return nil }

func (m *holdOptsLock) AfterDelete(context.Context, *model.Lock, ...model.DeleteOption) error {
	for i := range m.held {
		m.held[i].Mode = model.DeleteModeHard
	}
	return nil
}

func (m *holdOptsLock) AfterDeleteByID(context.Context, []string, ...model.DeleteOption) error {
	return nil
}

func TestAfterDeleteGetsTheModeOfTheDeleteWhenOptsAreHeld(t *testing.T) {
	// A middleware keeps the options it gets in BeforeDelete and changes them in AfterDelete. The after middleware
	// after it get the mode that the delete used.
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())
	plain := model.NewLockRepository(client)
	rec := &recordModeLock{}
	repo := model.NewLockRepository(client, &holdOptsLock{}, rec)
	soft := model.DeleteOption{Mode: model.DeleteModeSoft}

	lock := &model.Lock{Text2: "held single " + suffix}
	id, err := plain.Insert(ctx, lock)
	if err != nil {
		t.Fatalf("failed to insert: %+v", err)
	}
	if err = repo.Delete(ctx, lock, soft); err != nil {
		t.Fatalf("failed to delete: %+v", err)
	}
	if want := []string{id + " soft"}; !reflect.DeepEqual(rec.deleted, want) {
		t.Fatalf("Delete: want %q, got %q", want, rec.deleted)
	}

	rec.deleted, rec.deletedBy = nil, nil
	id, err = plain.Insert(ctx, &model.Lock{Text2: "held by id " + suffix})
	if err != nil {
		t.Fatalf("failed to insert: %+v", err)
	}
	if err = repo.DeleteByID(ctx, id, soft); err != nil {
		t.Fatalf("failed to delete: %+v", err)
	}
	if want := []string{id + " soft"}; !reflect.DeepEqual(rec.deleted, want) || !reflect.DeepEqual(rec.deletedBy, want) {
		t.Fatalf("DeleteByID: want %q, got %q and %q", want, rec.deleted, rec.deletedBy)
	}
	// The document is soft deleted, as the mode of the delete was.
	if _, err = plain.Get(ctx, id); !xerrors.Is(err, model.ErrAlreadyDeleted) {
		t.Fatalf("want the data soft deleted: %+v", err)
	}
}

// recordModeLock is a middleware of Lock whose after middleware record the mode they get.
type recordModeLock struct {
	deleted   []string
	deletedBy []string
}

func (m *recordModeLock) BeforeInsert(context.Context, *model.Lock) (bool, error) { return true, nil }

func (m *recordModeLock) BeforeUpdate(context.Context, *model.Lock, *model.Lock) (bool, error) {
	return true, nil
}

func (m *recordModeLock) BeforeDelete(context.Context, *model.Lock, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *recordModeLock) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *recordModeLock) AfterInsert(context.Context, *model.Lock) error { return nil }

func (m *recordModeLock) AfterUpdate(context.Context, *model.Lock, *model.Lock) error { return nil }

func (m *recordModeLock) AfterDelete(_ context.Context, subject *model.Lock, opts ...model.DeleteOption) error {
	m.deleted = append(m.deleted, subject.ID+" "+modeName(opts))
	return nil
}

func (m *recordModeLock) AfterDeleteByID(_ context.Context, ids []string, opts ...model.DeleteOption) error {
	m.deletedBy = append(m.deletedBy, strings.Join(ids, ",")+" "+modeName(opts))
	return nil
}

func TestAfterDeleteByIDGetsTheOptionsOfTheCaller(t *testing.T) {
	// A before middleware changes the mode of the options. AfterDelete gets the mode that was used, and AfterDeleteByID
	// the mode that the caller gave.
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())
	plain := model.NewLockRepository(client)
	// modeLock changes the mode to soft, and to hard for a subject with "hard" in Text2.
	ids, err := plain.InsertMulti(ctx, []*model.Lock{{Text2: "options soft " + suffix}, {Text2: "options hard " + suffix}})
	if err != nil {
		t.Fatalf("failed to insert: %+v", err)
	}
	t.Cleanup(func() {
		for _, id := range ids {
			_ = plain.DeleteByID(context.Background(), id, model.DeleteOption{Mode: model.DeleteModeHard})
		}
	})

	// The soft delete path: the caller asks for hard.
	m := &modeLock{}
	repo := model.NewLockRepository(client, m)
	if err = repo.DeleteByID(ctx, ids[0], model.DeleteOption{Mode: model.DeleteModeHard}); err != nil {
		t.Fatalf("failed to delete: %+v", err)
	}
	if want := []string{ids[0] + " soft"}; !reflect.DeepEqual(m.deleted, want) {
		t.Fatalf("soft: AfterDelete: want %q, got %q", want, m.deleted)
	}
	if want := []string{ids[0] + " hard"}; !reflect.DeepEqual(m.deletedBy, want) {
		t.Fatalf("soft: AfterDeleteByID: want %q, got %q", want, m.deletedBy)
	}

	// The hard delete path: the caller asks for soft.
	m.deleted, m.deletedBy = nil, nil
	if err = repo.DeleteByID(ctx, ids[1], model.DeleteOption{Mode: model.DeleteModeSoft}); err != nil {
		t.Fatalf("failed to delete: %+v", err)
	}
	if want := []string{ids[1] + " hard"}; !reflect.DeepEqual(m.deleted, want) {
		t.Fatalf("hard: AfterDelete: want %q, got %q", want, m.deleted)
	}
	if want := []string{ids[1] + " soft"}; !reflect.DeepEqual(m.deletedBy, want) {
		t.Fatalf("hard: AfterDeleteByID: want %q, got %q", want, m.deletedBy)
	}
}

// modeAccount is a middleware of Account, a model without the meta fields, whose after middleware record the mode they
// get.
type modeAccount struct {
	deleted   []string
	deletedBy []string
}

func (m *modeAccount) BeforeInsert(context.Context, *model.Account) (bool, error) { return true, nil }

func (m *modeAccount) BeforeUpdate(context.Context, *model.Account, *model.Account) (bool, error) {
	return true, nil
}

func (m *modeAccount) BeforeDelete(context.Context, *model.Account, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *modeAccount) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *modeAccount) AfterInsert(context.Context, *model.Account) error { return nil }

func (m *modeAccount) AfterUpdate(context.Context, *model.Account, *model.Account) error { return nil }

func (m *modeAccount) AfterDelete(_ context.Context, subject *model.Account, opts ...model.DeleteOption) error {
	m.deleted = append(m.deleted, subject.Email+" "+modeName(opts))
	return nil
}

func (m *modeAccount) AfterDeleteByID(_ context.Context, ids []string, opts ...model.DeleteOption) error {
	m.deletedBy = append(m.deletedBy, strings.Join(ids, ",")+" "+modeName(opts))
	return nil
}

func TestAfterDeleteGetsHardWhenTheModelHasNoMetaFields(t *testing.T) {
	// A model without the meta fields always deletes physically, also when the caller asks for soft. AfterDelete gets
	// the mode that was done, and AfterDeleteByID the options of the caller.
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())
	plain := model.NewAccountRepository(client)
	m := &modeAccount{}
	repo := model.NewAccountRepository(client, m)
	soft := model.DeleteOption{Mode: model.DeleteModeSoft}

	insert := func(name string) *model.Account {
		t.Helper()
		a := &model.Account{Email: name + " " + suffix}
		id, err := plain.Insert(ctx, a)
		if err != nil {
			t.Fatalf("failed to insert: %+v", err)
		}
		t.Cleanup(func() { _ = plain.DeleteByID(context.Background(), id) })
		a.ID = id
		return a
	}
	check := func(name string, deleted, deletedBy []string) {
		t.Helper()
		if !reflect.DeepEqual(m.deleted, deleted) {
			t.Fatalf("%s: AfterDelete: want %q, got %q", name, deleted, m.deleted)
		}
		if !reflect.DeepEqual(m.deletedBy, deletedBy) {
			t.Fatalf("%s: AfterDeleteByID: want %q, got %q", name, deletedBy, m.deletedBy)
		}
		m.deleted, m.deletedBy = nil, nil
	}

	a := insert("no meta delete")
	if err := repo.Delete(ctx, a, soft); err != nil {
		t.Fatalf("failed to delete: %+v", err)
	}
	check("Delete", []string{a.Email + " hard"}, nil)

	a = insert("no meta delete by id")
	if err := repo.DeleteByID(ctx, a.ID, soft); err != nil {
		t.Fatalf("failed to delete: %+v", err)
	}
	check("DeleteByID", []string{a.Email + " hard"}, []string{a.ID + " soft"})

	a, b := insert("no meta multi 1"), insert("no meta multi 2")
	if err := repo.DeleteMulti(ctx, []*model.Account{a, b}, soft); err != nil {
		t.Fatalf("failed to delete: %+v", err)
	}
	check("DeleteMulti", []string{a.Email + " hard", b.Email + " hard"}, nil)

	a, b = insert("no meta multi by ids 1"), insert("no meta multi by ids 2")
	if err := repo.DeleteMultiByIDs(ctx, []string{a.ID, b.ID}, soft); err != nil {
		t.Fatalf("failed to delete: %+v", err)
	}
	check("DeleteMultiByIDs", []string{a.Email + " hard", b.Email + " hard"}, []string{a.ID + "," + b.ID + " soft"})
}

// optsName describes the options that an after middleware got: their number, and the mode of the first one.
func optsName(opts []model.DeleteOption) string {
	if len(opts) == 0 {
		return "empty"
	}
	return fmt.Sprintf("%d:%s", len(opts), modeName(opts))
}

// optsAccount is a middleware of Account whose after middleware record the options they get.
type optsAccount struct {
	deleted   []string
	deletedBy []string
}

func (m *optsAccount) BeforeInsert(context.Context, *model.Account) (bool, error) { return true, nil }

func (m *optsAccount) BeforeUpdate(context.Context, *model.Account, *model.Account) (bool, error) {
	return true, nil
}

func (m *optsAccount) BeforeDelete(context.Context, *model.Account, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *optsAccount) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *optsAccount) AfterInsert(context.Context, *model.Account) error { return nil }

func (m *optsAccount) AfterUpdate(context.Context, *model.Account, *model.Account) error { return nil }

func (m *optsAccount) AfterDelete(_ context.Context, _ *model.Account, opts ...model.DeleteOption) error {
	m.deleted = append(m.deleted, optsName(opts))
	return nil
}

func (m *optsAccount) AfterDeleteByID(_ context.Context, _ []string, opts ...model.DeleteOption) error {
	m.deletedBy = append(m.deletedBy, optsName(opts))
	return nil
}

// optsLock is optsAccount for Lock, a model with the meta fields.
type optsLock struct {
	deleted   []string
	deletedBy []string
}

func (m *optsLock) BeforeInsert(context.Context, *model.Lock) (bool, error) { return true, nil }

func (m *optsLock) BeforeUpdate(context.Context, *model.Lock, *model.Lock) (bool, error) {
	return true, nil
}

func (m *optsLock) BeforeDelete(context.Context, *model.Lock, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *optsLock) BeforeDeleteByID(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *optsLock) AfterInsert(context.Context, *model.Lock) error { return nil }

func (m *optsLock) AfterUpdate(context.Context, *model.Lock, *model.Lock) error { return nil }

func (m *optsLock) AfterDelete(_ context.Context, _ *model.Lock, opts ...model.DeleteOption) error {
	m.deleted = append(m.deleted, optsName(opts))
	return nil
}

func (m *optsLock) AfterDeleteByID(_ context.Context, _ []string, opts ...model.DeleteOption) error {
	m.deletedBy = append(m.deletedBy, optsName(opts))
	return nil
}

func TestAfterDeleteGetsTheModeDoneWithoutOptions(t *testing.T) {
	// The options of AfterDelete always hold the mode that was done in the first element, also when the caller gave no
	// options. AfterDeleteByID gets the options of the caller, which are empty then.
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())

	t.Run("Account", func(t *testing.T) {
		// A model without the meta fields always deletes physically.
		plain := model.NewAccountRepository(client)
		m := &optsAccount{}
		repo := model.NewAccountRepository(client, m)
		n := 0
		insert := func() *model.Account {
			t.Helper()
			n++
			a := &model.Account{Email: fmt.Sprintf("no opts %d %s", n, suffix)}
			id, err := plain.Insert(ctx, a)
			if err != nil {
				t.Fatalf("failed to insert: %+v", err)
			}
			t.Cleanup(func() { _ = plain.DeleteByID(context.Background(), id) })
			a.ID = id
			return a
		}
		check := func(name string, deleted, deletedBy []string) {
			t.Helper()
			if !reflect.DeepEqual(m.deleted, deleted) {
				t.Fatalf("%s: AfterDelete: want %q, got %q", name, deleted, m.deleted)
			}
			if !reflect.DeepEqual(m.deletedBy, deletedBy) {
				t.Fatalf("%s: AfterDeleteByID: want %q, got %q", name, deletedBy, m.deletedBy)
			}
			m.deleted, m.deletedBy = nil, nil
		}

		if err := repo.Delete(ctx, insert()); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		check("Delete", []string{"1:hard"}, nil)

		if err := repo.DeleteByID(ctx, insert().ID); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		check("DeleteByID", []string{"1:hard"}, []string{"empty"})

		if err := repo.DeleteMulti(ctx, []*model.Account{insert(), insert()}); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		check("DeleteMulti", []string{"1:hard", "1:hard"}, nil)

		if err := repo.DeleteMultiByIDs(ctx, []string{insert().ID, insert().ID}); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		check("DeleteMultiByIDs", []string{"1:hard", "1:hard"}, []string{"empty"})
	})

	t.Run("Lock", func(t *testing.T) {
		// A model with the meta fields deletes physically without options, and softly when the options say so.
		plain := model.NewLockRepository(client)
		m := &optsLock{}
		repo := model.NewLockRepository(client, m)
		n := 0
		insert := func() *model.Lock {
			t.Helper()
			n++
			l := &model.Lock{Text2: fmt.Sprintf("no opts %d %s", n, suffix)}
			id, err := plain.Insert(ctx, l)
			if err != nil {
				t.Fatalf("failed to insert: %+v", err)
			}
			t.Cleanup(func() { _ = plain.DeleteByID(context.Background(), id, model.DeleteOption{Mode: model.DeleteModeHard}) })
			l.ID = id
			return l
		}
		check := func(name string, deleted, deletedBy []string) {
			t.Helper()
			if !reflect.DeepEqual(m.deleted, deleted) {
				t.Fatalf("%s: AfterDelete: want %q, got %q", name, deleted, m.deleted)
			}
			if !reflect.DeepEqual(m.deletedBy, deletedBy) {
				t.Fatalf("%s: AfterDeleteByID: want %q, got %q", name, deletedBy, m.deletedBy)
			}
			m.deleted, m.deletedBy = nil, nil
		}
		soft := model.DeleteOption{Mode: model.DeleteModeSoft}

		if err := repo.Delete(ctx, insert()); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		check("Delete", []string{"1:hard"}, nil)
		if err := repo.DeleteByID(ctx, insert().ID); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		check("DeleteByID", []string{"1:hard"}, []string{"empty"})
		if err := repo.DeleteMulti(ctx, []*model.Lock{insert(), insert()}); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		check("DeleteMulti", []string{"1:hard", "1:hard"}, nil)
		if err := repo.DeleteMultiByIDs(ctx, []string{insert().ID, insert().ID}); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		check("DeleteMultiByIDs", []string{"1:hard", "1:hard"}, []string{"empty"})

		if err := repo.Delete(ctx, insert(), soft); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		check("Delete soft", []string{"1:soft"}, nil)
		if err := repo.DeleteByID(ctx, insert().ID, soft); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		check("DeleteByID soft", []string{"1:soft"}, []string{"1:soft"})
		if err := repo.DeleteMulti(ctx, []*model.Lock{insert(), insert()}, soft); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		check("DeleteMulti soft", []string{"1:soft", "1:soft"}, nil)
		if err := repo.DeleteMultiByIDs(ctx, []string{insert().ID, insert().ID}, soft); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		check("DeleteMultiByIDs soft", []string{"1:soft", "1:soft"}, []string{"1:soft"})
	})
}
