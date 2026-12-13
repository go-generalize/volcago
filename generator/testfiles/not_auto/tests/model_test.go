//go:build internal
// +build internal

package tests

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"cloud.google.com/go/firestore"
	model "github.com/go-generalize/volcago/generator/testfiles/not_auto"
	"golang.org/x/xerrors"
	"google.golang.org/genproto/googleapis/type/latlng"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var desc = "Hello, World!"

func initFirestoreClient(t *testing.T) *firestore.Client {
	t.Helper()

	if os.Getenv("FIRESTORE_EMULATOR_HOST") == "" {
		os.Setenv("FIRESTORE_EMULATOR_HOST", "localhost:8000")
	}

	if os.Getenv("FIRESTORE_PROJECT_ID") == "" {
		os.Setenv("FIRESTORE_PROJECT_ID", "project-id-in-google2")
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

	if actual.Identity != expected.Identity {
		t.Fatalf("unexpected identity: %s (expected: %s)", actual.Identity, expected.Identity)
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

type uniqueError struct{}

func newUniqueError() model.UniqueRepositoryMiddleware {
	return &uniqueError{}
}

func (e *uniqueError) WrapError(_ context.Context, err error, _ []*model.Unique) error {
	// processing
	return xerrors.Errorf("WrapError: %w", err)
}

func TestFirestore(t *testing.T) {
	client := initFirestoreClient(t)

	taskRepo := model.NewTaskRepository(client)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	var ids []string
	defer func() {
		defer cancel()
		if err := taskRepo.DeleteMultiByIdentities(ctx, ids); err != nil {
			t.Fatal(err)
		}
	}()

	ctx = context.WithValue(ctx, model.UniqueMiddlewareKey{}, newUniqueError())

	now := time.Unix(0, time.Now().UnixNano()).UTC()

	t.Run("Multi", func(tr *testing.T) {
		tks := make([]*model.Task, 0)
		for i := int64(1); i <= 10; i++ {
			tk := &model.Task{
				Identity:   fmt.Sprintf("Task_%d", i),
				Desc:       fmt.Sprintf("%s%d", desc, i),
				Created:    now,
				Done:       true,
				Done2:      false,
				Count:      int(i),
				Count64:    0,
				Proportion: 0.12345 + float64(i),
				NameList:   []string{"a", "b", "c"},
				Flag:       model.Flag(true),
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
				Identity:   ids[i-1],
				Desc:       fmt.Sprintf("%s%d", desc, i),
				Created:    now,
				Done:       true,
				Done2:      false,
				Count:      int(i),
				Count64:    i,
				Proportion: 0.12345 + float64(i),
				NameList:   []string{"a", "b", "c"},
				Flag:       model.Flag(true),
			}
			tks2 = append(tks2, tk)
		}
		if err = taskRepo.UpdateMulti(ctx, tks2); err != nil {
			tr.Fatalf("%+v", err)
		}

		if tks[0].Identity != tks2[0].Identity {
			tr.Fatalf("unexpected identity: %s (expected: %s)", tks[0].Identity, tks2[0].Identity)
		}
	})

	t.Run("Single", func(tr *testing.T) {
		tk := &model.Task{
			Identity:   "Single",
			Desc:       fmt.Sprintf("%s%d", desc, 1001),
			Created:    now,
			Done:       true,
			Done2:      false,
			Count:      11,
			Count64:    11,
			Proportion: 11.12345,
			NameList:   []string{"a", "b", "c"},
			Flag:       model.Flag(true),
		}
		id, err := taskRepo.Insert(ctx, tk)
		if err != nil {
			tr.Fatalf("%+v", err)
		}
		ids = append(ids, id)

		tr.Run("SubCollection", func(tr *testing.T) {
			ids2 := make([]string, 0, 3)
			doc := taskRepo.GetDocRef(id)
			subRepo := model.NewSubTaskRepository(client, doc)
			defer func() {
				if err = subRepo.DeleteMultiByIDs(ctx, ids2); err != nil {
					tr.Fatalf("%+v", err)
				}
			}()
			st := &model.SubTask{IsSubCollection: true}
			id, err = subRepo.Insert(ctx, st)
			if err != nil {
				tr.Fatalf("%+v", err)
			}
			ids2 = append(ids2, id)

			sts := []*model.SubTask{
				{IsSubCollection: true},
				{IsSubCollection: false},
			}
			stsIDs, er := subRepo.InsertMulti(ctx, sts)
			if er != nil {
				tr.Fatalf("%+v", er)
			}
			ids2 = append(ids2, stsIDs...)

			param := &model.SubTaskSearchParam{IsSubCollection: model.NewQueryChainer().Equal(true)}
			sts, err = subRepo.Search(ctx, param, nil)
			if err != nil {
				tr.Fatalf("%+v", err)
			}

			if len(sts) != 2 {
				tr.Fatal("not match")
			}

			tr.Run("CollectionGroup", func(ttrr *testing.T) {
				sts, err = model.NewSubTaskCollectionGroupRepository(client).Search(ctx, param, nil)
				if err != nil {
					tr.Fatalf("%+v", err)
				}

				if len(sts) != 2 {
					tr.Fatal("not match")
				}
			})

			tr.Run("Reference", func(tr2 *testing.T) {
				tk.Sub = subRepo.GetDocRef(sts[1].ID)
				if err = taskRepo.Update(ctx, tk); err != nil {
					tr2.Fatalf("%+v", err)
				}

				tkr, er := taskRepo.Get(ctx, doc.ID)
				if er != nil {
					tr2.Fatalf("%+v", er)
				}

				sub, er := subRepo.GetWithDoc(ctx, tkr.Sub)
				if er != nil {
					tr2.Fatalf("%+v", er)
				}

				if sub.ID != sts[1].ID {
					tr2.Fatal("not match")
				}

				taskSearchParam := &model.TaskSearchParam{Sub: model.NewQueryChainer().Equal(tk.Sub)}
				tks, er := taskRepo.Search(ctx, taskSearchParam, nil)
				if er != nil {
					tr2.Fatalf("%+v", er)
				}
				if len(tks) != 1 {
					tr2.Fatal("not match")
				}
			})
		})

		tk.Count++
		if err = taskRepo.Update(ctx, tk); err != nil {
			tr.Fatalf("%+v", err)
		}

		tsk, err := taskRepo.Get(ctx, tk.Identity)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if tsk.Count != 12 {
			tr.Fatalf("unexpected Count: %d (expected: %d)", tsk.Count, 12)
		}

		tr.Run("UpdateBuilder", func(ttr *testing.T) {
			desc1002 := fmt.Sprintf("%s%d", desc, 1002)

			updateParam := &model.TaskUpdateParam{
				Desc2:      desc1002,
				Created:    firestore.ServerTimestamp,
				Done:       false,
				Count:      firestore.Increment(1),
				Count64:    firestore.Increment(2),
				Proportion: firestore.Increment(0.1),
			}

			if err = taskRepo.StrictUpdate(ctx, tsk.Identity, updateParam); err != nil {
				ttr.Fatalf("%+v", err)
			}

			tsk, err = taskRepo.Get(ctx, tk.Identity)
			if err != nil {
				ttr.Fatalf("%+v", err)
			}

			if tsk.Desc2 != desc1002 {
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

		tr.Run("UniqueConstraints", func(ttrr *testing.T) {
			tk = &model.Task{
				Identity:   "Single",
				Desc:       fmt.Sprintf("%s%d", desc, 1001),
				Created:    now,
				Done:       true,
				Done2:      false,
				Count:      11,
				Count64:    11,
				Proportion: 11.12345,
				NameList:   []string{"a", "b", "c"},
				Flag:       true,
			}
			if _, err = taskRepo.Insert(ctx, tk); err == nil {
				ttrr.Fatalf("expected err != nil")
			} else if !xerrors.Is(err, model.ErrUniqueConstraint) {
				fmt.Printf("[CheckUnique] Fin %+v\n", tk)
				ttrr.Fatalf("expected err == ErrUniqueConstraint: %+v", err)
			}

			// Check if the documents in the Unique collection can be deleted.
			if err = taskRepo.DeleteByIdentity(ctx, tk.Identity, model.DeleteOption{Mode: model.DeleteModeSoft}); err != nil {
				ttrr.Fatalf("unexpected err != nil: %+v", err)
			}

			if _, err = taskRepo.Insert(ctx, tk); err != nil {
				ttrr.Fatalf("unexpected error: %+v", err)
			}
		})

		tr.Run("GetByXXX", func(ttr *testing.T) {
			if _, err := taskRepo.GetByDesc(ctx, fmt.Sprintf("%s%d", desc, 1001)); err != nil {
				ttr.Fatalf("%+v", err)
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
		if err := taskRepo.DeleteMultiByIdentities(ctx, ids); err != nil {
			t.Fatal(err)
		}
	}()

	now := time.Unix(0, time.Now().UnixNano())
	latLng := &latlng.LatLng{
		Latitude:  35.678803,
		Longitude: 139.756263,
	}

	t.Run("Insert", func(tr *testing.T) {
		if err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			tk := &model.Task{
				Identity:   "identity",
				Desc:       fmt.Sprintf("%s01", desc),
				Created:    now,
				Done:       true,
				Done2:      false,
				Count:      10,
				Count64:    11,
				NameList:   []string{"a", "b", "c"},
				Proportion: 0.12345 + 11,
				Geo:        latLng,
				Flag:       true,
			}

			id, err := taskRepo.InsertWithTx(cx, tx, tk)
			if err != nil {
				return err
			}

			ids = append(ids, id)
			return nil
		}); err != nil {
			tr.Fatalf("error: %+v", err)
		}

		tsk, err := taskRepo.Get(ctx, ids[len(ids)-1])
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if reflect.DeepEqual(tsk.Geo, latLng) {
			tr.Fatalf("unexpected Geo: %+v (expected: %+v)", tsk.Geo, latLng)
		}
	})

	t.Run("Update", func(tr *testing.T) {
		id := ids[len(ids)-1]
		if err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			tk, err := taskRepo.GetWithTx(tx, id)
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
		}); err != nil {
			tr.Fatalf("error: %+v", err)
		}

		tsk, err := taskRepo.Get(ctx, id)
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
				Desc2:      desc1002,
				Created:    firestore.ServerTimestamp,
				Done:       false,
				Count:      firestore.Increment(1),
				Count64:    firestore.Increment(2),
				Proportion: firestore.Increment(0.1),
			}
			if err = taskRepo.StrictUpdateWithTx(tx, tk.Identity, updateParam); err != nil {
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

		if tsk.Desc2 != desc1002 {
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

	t.Run("UniqueConstraints", func(tr *testing.T) {
		if err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			tk := &model.Task{
				Identity:   "identity",
				Desc:       fmt.Sprintf("%s01", desc),
				Created:    now,
				Done:       true,
				Done2:      false,
				Count:      10,
				Count64:    11,
				NameList:   []string{"a", "b", "c"},
				Proportion: 0.12345 + 11,
				Geo:        latLng,
				Flag:       true,
			}

			if _, err := taskRepo.InsertWithTx(cx, tx, tk); err != nil {
				return err
			}

			return nil
		}); err == nil {
			tr.Fatalf("unexpected err != nil")
		} else if !xerrors.Is(err, model.ErrUniqueConstraint) {
			tr.Fatalf("unexpected err == ErrUniqueConstraint err:%+v", err)
		}
	})

	t.Run("GetByXXXWithTx", func(tr *testing.T) {
		if err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			if _, err := taskRepo.GetByDescWithTx(tx, fmt.Sprintf("%s01", desc)); err != nil {
				return err
			}

			return nil
		}); err != nil {
			tr.Fatalf("error: %+v", err)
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
		if err := taskRepo.DeleteMultiByIdentities(ctx, ids); err != nil {
			t.Fatal(err)
		}
	}()

	now := time.Unix(0, time.Now().UnixNano())
	latLng := &latlng.LatLng{
		Latitude:  35.678803,
		Longitude: 139.756263,
	}

	tks := make([]*model.Task, 0)
	t.Run("InsertMulti", func(tr *testing.T) {
		for i := int64(1); i <= 10; i++ {
			tk := &model.Task{
				Identity:   fmt.Sprintf("Task_%d", i),
				Desc:       fmt.Sprintf("%s%d", desc, i),
				Created:    now,
				Done:       true,
				Done2:      false,
				Count:      int(i),
				Count64:    0,
				NameList:   []string{"a", "b", "c"},
				Proportion: 0.12345 + float64(i),
				Geo:        latLng,
				Flag:       model.Flag(true),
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

	t.Run("UniqueConstraints", func(tr *testing.T) {
		tks2 := make([]*model.Task, 10)
		for i := int64(1); i <= 10; i++ {
			tks2[i-1] = &model.Task{
				Identity:   ids[i-1],
				Desc:       fmt.Sprintf("%s%d", desc, i+1),
				Created:    now,
				Done:       false,
				Done2:      true,
				Count:      int(i),
				Count64:    i,
				NameList:   []string{"a", "b", "c"},
				Proportion: 0.12345 + float64(i),
				Geo:        latLng,
				Flag:       true,
			}
		}

		if err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			if err := taskRepo.UpdateMultiWithTx(cx, tx, tks2); err != nil {
				return err
			}
			return nil
		}); err == nil {
			tr.Fatalf("unexpected err != nil")
		} else if !xerrors.Is(err, model.ErrUniqueConstraint) {
			tr.Fatalf("unexpected err == ErrUniqueConstraint err:%+v", err)
		}
	})

	t.Run("UpdateMulti", func(tr *testing.T) {
		tks2 := make([]*model.Task, 0)
		for i := int64(1); i <= 10; i++ {
			tk := &model.Task{
				Identity:   ids[i-1],
				Desc:       fmt.Sprintf("%s%d", desc, i+10),
				Created:    now,
				Done:       false,
				Done2:      true,
				Count:      int(i),
				Count64:    i,
				NameList:   []string{"a", "b", "c"},
				Proportion: 0.12345 + float64(i),
				Geo:        latLng,
				Flag:       model.Flag(true),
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

		if tks[0].Identity != tks2[0].Identity {
			tr.Fatalf("unexpected identity: %s (expected: %s)", tks[0].Identity, tks2[0].Identity)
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
		if err := taskRepo.DeleteMultiByIdentities(ctx, ids); err != nil {
			t.Fatalf("%+v\n", err)
		}
	}()

	now := time.Unix(0, time.Now().UnixNano())
	latLng := &latlng.LatLng{
		Latitude:  35.678803,
		Longitude: 139.756263,
	}
	skyTreeLatLng := &latlng.LatLng{
		Latitude:  35.7100069,
		Longitude: 139.8108103,
	}

	tks := make([]*model.Task, 0)
	for i := 1; i <= 9; i++ {
		tk := &model.Task{
			Identity:     fmt.Sprintf("%d", i),
			Desc:         fmt.Sprintf("%s%d", desc, i),
			Created:      now,
			ReservedDate: &now,
			Done:         true,
			Done2:        false,
			Count:        i,
			Count64:      int64(i),
			NameList:     []string{"a", "b", "c"},
			Proportion:   0.12345 + float64(i),
			Geo:          latLng,
			Flag:         model.Flag(true),
		}
		tks = append(tks, tk)
	}

	{
		tk := &model.Task{
			Identity:   fmt.Sprintf("%d", 10),
			Desc:       fmt.Sprintf("%s%d", desc, 10),
			Created:    now,
			Done:       true,
			Done2:      false,
			Count:      10,
			Count64:    10,
			NameList:   []string{"a", "b", "c"},
			Proportion: 10.12345,
			Geo:        skyTreeLatLng,
			Flag:       model.Flag(true),
		}
		tks = append(tks, tk)
	}

	ids, err := taskRepo.InsertMulti(ctx, tks)
	if err != nil {
		t.Fatalf("%+v", err)
	}

	t.Run("int(1件)", func(t *testing.T) {
		param := &model.TaskSearchParam{
			Count: model.NewQueryChainer().Equal(1),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			t.Fatalf("%+v", err)
		}

		if len(tasks) != 1 {
			t.Fatal("not match")
		}
	})

	t.Run("int64(6件)", func(tr *testing.T) {
		param := &model.TaskSearchParam{
			Count64: model.NewQueryChainer().GreaterThanOrEqual(5),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}

		if len(tasks) != 6 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 6)
		}
	})

	t.Run("float(1件)", func(t *testing.T) {
		param := &model.TaskSearchParam{
			Proportion: model.NewQueryChainer().Equal(1.12345),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			t.Fatalf("%+v", err)
		}

		if len(tasks) != 1 {
			t.Fatal("not match")
		}
	})

	t.Run("bool(10件)", func(t *testing.T) {
		param := &model.TaskSearchParam{
			Done: model.NewQueryChainer().Equal(true),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			t.Fatalf("%+v", err)
		}

		if len(tasks) != 10 {
			t.Fatal("not match")
		}
	})

	t.Run("time.Time(10件)", func(t *testing.T) {
		param := &model.TaskSearchParam{
			Created: model.NewQueryChainer().Equal(now),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			t.Fatalf("%+v", err)
		}

		if len(tasks) != 10 {
			t.Fatal("not match")
		}
	})

	t.Run("*time.Time(9件)", func(t *testing.T) {
		param := &model.TaskSearchParam{
			ReservedDate: model.NewQueryChainer().Equal(&now),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			t.Fatalf("%+v", err)
		}

		if len(tasks) != 9 {
			t.Fatal("not match")
		}
	})

	t.Run("[]string(10件)", func(t *testing.T) {
		param := &model.TaskSearchParam{
			NameList: model.NewQueryChainer().ArrayContainsAny([]string{"a", "b"}),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			t.Fatalf("%+v", err)
		}

		if len(tasks) != 10 {
			t.Fatal("not match")
		}
	})

	t.Run("Flag(10件)", func(t *testing.T) {
		param := &model.TaskSearchParam{
			Flag: model.NewQueryChainer().Equal(true),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			t.Fatalf("%+v", err)
		}

		if len(tasks) != 10 {
			t.Fatal("not match")
		}
	})

	t.Run("Geo(9件)", func(t *testing.T) {
		param := &model.TaskSearchParam{
			Geo: model.NewQueryChainer().Equal(latLng),
		}

		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			t.Fatalf("%+v", err)
		}

		if len(tasks) != 9 {
			t.Fatal("not match")
		}
	})

	t.Run("NotEqual(1件)", func(tr *testing.T) {
		param := &model.TaskSearchParam{
			Geo: model.NewQueryChainer().NotEqual(latLng),
		}
		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}
		if len(tasks) != 1 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 1)
		}
	})

	t.Run("NotIn(9件)", func(tr *testing.T) {
		param := &model.TaskSearchParam{
			Geo: model.NewQueryChainer().NotIn([]*latlng.LatLng{skyTreeLatLng}),
		}
		tasks, err := taskRepo.Search(ctx, param, nil)
		if err != nil {
			tr.Fatalf("%+v", err)
		}
		if len(tasks) != 9 {
			tr.Fatalf("unexpected length: %d (expected: %d)", len(tasks), 9)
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
	})
}

func TestFirestoreError(t *testing.T) {
	client := initFirestoreClient(t)

	taskRepo := model.NewTaskRepository(client)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	var ids []string
	defer func() {
		defer cancel()
		if err := taskRepo.DeleteMultiByIdentities(ctx, ids); err != nil {
			t.Fatalf("%+v\n", err)
		}
	}()

	now := time.Unix(0, time.Now().UnixNano())

	t.Run("Prepare", func(tr *testing.T) {
		tk := &model.Task{
			Identity:   "identity",
			Desc:       desc,
			Created:    now,
			Done:       true,
			Done2:      false,
			Count:      11,
			Count64:    11,
			Proportion: 0.12345 + 11,
			NameList:   []string{"a", "b", "c"},
			Flag:       model.Flag(true),
		}
		id, err := taskRepo.Insert(ctx, tk)
		if err != nil {
			tr.Fatalf("%+v", err)
		}
		ids = append(ids, id)
	})

	t.Run("Create test", func(tr *testing.T) {
		tk := &model.Task{
			Identity:   "identity",
			Desc:       desc + "2",
			Created:    now,
			Done:       true,
			Done2:      false,
			Count:      11,
			Count64:    11,
			Proportion: 0.12345 + 11,
			NameList:   []string{"a", "b", "c"},
			Flag:       model.Flag(true),
		}
		id, err := taskRepo.Insert(ctx, tk)
		if err != nil {
			if !xerrors.Is(err, model.ErrAlreadyExists) {
				tr.Fatalf("%+v", err)
			}
		} else {
			ids = append(ids, id)
		}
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

			if _, er = taskRepo.GetWithTx(tx, id); er != nil {
				return er
			}
			return nil
		}); err != nil && xerrors.Is(xerrors.Unwrap(err), errReadAfterWrite) {
			tr.Fatalf("error: %+v", err)
		}
	})
}

func TestFirestoreValueCheck(t *testing.T) {
	client := initFirestoreClient(t)

	taskRepo := model.NewTaskRepository(client)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	now := time.Unix(time.Now().Unix(), 0)
	desc = "hello"

	id, err := taskRepo.Insert(ctx, &model.Task{
		Identity: "TestID",
		Desc:     desc,
		Created:  now,
		Done:     true,
	})

	if err != nil {
		t.Fatalf("failed to put item: %+v", err)
	}

	ret, err := taskRepo.Get(ctx, id)

	if err != nil {
		t.Fatalf("failed to get item: %+v", err)
	}

	compareTask(t, &model.Task{
		Identity: id,
		Desc:     desc,
		Created:  now,
		Done:     true,
	}, ret)

	returns, err := taskRepo.GetMulti(ctx, []string{id})

	if err != nil {
		t.Fatalf("failed to get item: %+v", err)
	}

	if len(returns) != 1 {
		t.Fatalf("GetMulti should return 1 item: %#v", returns)
	}

	compareTask(t, &model.Task{
		Identity: id,
		Desc:     desc,
		Created:  now,
		Done:     true,
	}, returns[0])

	compareTask(t, &model.Task{
		Identity: id,
		Desc:     desc,
		Created:  now,
		Done:     true,
	}, ret)

	if err = taskRepo.DeleteByIdentity(ctx, id); err != nil {
		t.Fatalf("delete failed: %+v", err)
	}

	if _, err = taskRepo.Get(ctx, id); err == nil {
		t.Fatalf("should get an error")
	}
}

// TestInsertMultiWithTx checks InsertMultiWithTx of a model whose identities are given.
func TestInsertMultiWithTx(t *testing.T) {
	client := initFirestoreClient(t)
	taskRepo := model.NewTaskRepository(client)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// The suffix keeps the documents and the unique constraints of a run, failed or not, apart from the next run.
	suffix := fmt.Sprint(time.Now().UnixNano())
	newTask := func(name string) *model.Task {
		return &model.Task{
			Identity: "InsertMultiWithTx_" + name + "_" + suffix,
			Desc:     "InsertMultiWithTx " + name + " " + suffix,
			Created:  time.Unix(0, time.Now().UnixNano()),
		}
	}
	var written []string
	defer func() {
		if err := taskRepo.DeleteMultiByIdentities(ctx, written); err != nil {
			t.Errorf("failed to delete: %+v", err)
		}
	}()

	// notWritten checks that the task was not written: neither the document nor its unique constraint.
	notWritten := func(t *testing.T, tk *model.Task) {
		t.Helper()

		if _, err := taskRepo.Get(ctx, tk.Identity); !xerrors.Is(err, model.ErrNotFound) {
			t.Errorf("%s: want ErrNotFound, got %+v", tk.Identity, err)
		}
		again := *tk
		if _, err := taskRepo.Insert(ctx, &again); err != nil {
			t.Errorf("%s: the unique constraint is left: %+v", tk.Identity, err)
			return
		}
		written = append(written, tk.Identity)
	}

	t.Run("CallbackContext", func(t *testing.T) {
		// The context of the transaction does not start a nested transaction.
		tks := []*model.Task{newTask("cb1"), newTask("cb2")}
		if err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			_, err := taskRepo.InsertMultiWithTx(cx, tx, tks)
			return err
		}); err != nil {
			t.Fatalf("unexpected error: %+v", err)
		}
		for _, tk := range tks {
			written = append(written, tk.Identity)
			if _, err := taskRepo.Get(ctx, tk.Identity); err != nil {
				t.Errorf("%s is not written: %+v", tk.Identity, err)
			}
		}
	})

	t.Run("AfterWrite", func(t *testing.T) {
		// A call after a write in the same transaction reads nothing in it, so the transaction commits.
		first, second := newTask("aw1"), newTask("aw2")
		if err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			if _, err := taskRepo.InsertWithTx(cx, tx, first); err != nil {
				return err
			}
			_, err := taskRepo.InsertMultiWithTx(cx, tx, []*model.Task{second})
			return err
		}); err != nil {
			t.Fatalf("unexpected error: %+v", err)
		}
		written = append(written, first.Identity, second.Identity)
	})

	t.Run("AlreadyExists", func(t *testing.T) {
		// A document that exists makes the commit fail, and nothing of the call is written.
		existing := newTask("ae1")
		if _, err := taskRepo.Insert(ctx, existing); err != nil {
			t.Fatalf("failed to insert: %+v", err)
		}
		written = append(written, existing.Identity)

		fresh := newTask("ae2")
		again := newTask("ae3")
		again.Identity = existing.Identity
		err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			_, err := taskRepo.InsertMultiWithTx(cx, tx, []*model.Task{fresh, again})
			return err
		})
		if status.Code(err) != codes.AlreadyExists {
			t.Fatalf("want AlreadyExists, got %+v", err)
		}
		notWritten(t, fresh)
		// The unique constraint of the subject with the taken identity is not left either.
		notWritten(t, newTask("ae3"))
	})
}

// TestInsertDuplicatedAndEmptyIdentity checks the errors of the insert methods of a model whose identities are given.
func TestInsertDuplicatedAndEmptyIdentity(t *testing.T) {
	client := initFirestoreClient(t)
	taskRepo := model.NewTaskRepository(client)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// The suffix keeps the documents and the unique constraints of a run, failed or not, apart from the next run.
	suffix := fmt.Sprint(time.Now().UnixNano())
	newTask := func(name string) *model.Task {
		return &model.Task{
			Identity: "InsertDuplicated_" + name + "_" + suffix,
			Desc:     "InsertDuplicated " + name + " " + suffix,
			Created:  time.Unix(0, time.Now().UnixNano()),
		}
	}
	var written []string
	defer func() {
		if err := taskRepo.DeleteMultiByIdentities(ctx, written); err != nil {
			t.Errorf("failed to delete: %+v", err)
		}
	}()

	t.Run("InsertMultiAlreadyExists", func(t *testing.T) {
		existing := newTask("im1")
		if _, err := taskRepo.Insert(ctx, existing); err != nil {
			t.Fatalf("failed to insert: %+v", err)
		}
		written = append(written, existing.Identity)

		again := newTask("im2")
		again.Identity = existing.Identity
		if _, err := taskRepo.InsertMulti(ctx, []*model.Task{again}); !xerrors.Is(err, model.ErrAlreadyExists) {
			t.Errorf("want ErrAlreadyExists, got %+v", err)
		}
		// A nil subject after it is not reached: the existing key is reported first.
		if _, err := taskRepo.InsertMulti(ctx, []*model.Task{again, nil}); !xerrors.Is(err, model.ErrAlreadyExists) {
			t.Errorf("want ErrAlreadyExists before the nil subject, got %+v", err)
		}
		// Keys given twice after a nil subject are not reached either: the nil subject fails first, as before the
		// check of the keys given twice.
		func() {
			twice := newTask("im6")
			defer func() {
				if recover() == nil {
					t.Errorf("want the panic of the nil subject before the keys given twice")
				}
			}()
			_, err := taskRepo.InsertMulti(ctx, []*model.Task{nil, twice, twice})
			t.Errorf("want the panic of the nil subject, got %+v", err)
		}()
	})

	t.Run("InsertMultiSameIdentityTwice", func(t *testing.T) {
		// A document is not written twice by one call: the second subject would overwrite the first one.
		first, second := newTask("im3"), newTask("im4")
		second.Identity = first.Identity
		if _, err := taskRepo.InsertMulti(ctx, []*model.Task{first, second}); !xerrors.Is(err, model.ErrAlreadyExists) {
			t.Errorf("want ErrAlreadyExists, got %+v", err)
		}
		if _, err := taskRepo.Get(ctx, first.Identity); !xerrors.Is(err, model.ErrNotFound) {
			t.Errorf("want ErrNotFound, got %+v", err)
		}
		// The unique value of the first subject is not reserved by the call that failed.
		retry := newTask("im3")
		retry.Identity = newTask("im5").Identity
		if _, err := taskRepo.Insert(ctx, retry); err != nil {
			t.Errorf("the unique value is left: %+v", err)
		} else {
			written = append(written, retry.Identity)
		}
	})

	t.Run("EmptyIdentity", func(t *testing.T) {
		empty := newTask("ei1")
		empty.Identity = ""
		id, err := taskRepo.Insert(ctx, empty)
		// InvalidArgument, as the server returns for a document without an ID, but from the check before the write:
		// the server names the document instead.
		if status.Code(err) != codes.InvalidArgument || !strings.Contains(err.Error(), "the key of the document is empty") {
			t.Errorf("Insert: want InvalidArgument before the write, got id=%q err=%+v", id, err)
		}
	})

	t.Run("EmptyIdentityWithTx", func(t *testing.T) {
		// A transaction is left to its commit: the calls return no error, and the commit fails with what it holds,
		// the unique records of the before middleware included.
		empty := newTask("ew1")
		empty.Identity = ""
		var got error
		err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			_, got = taskRepo.InsertWithTx(cx, tx, empty)
			return got
		})
		if got != nil || err == nil {
			t.Errorf("InsertWithTx: want no error from the call and an error from the commit, got %+v and %+v", got, err)
		}

		emptyMulti := newTask("ew2")
		emptyMulti.Identity = ""
		got = nil
		err = client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			_, got = taskRepo.InsertMultiWithTx(cx, tx, []*model.Task{emptyMulti})
			return got
		})
		if got != nil || err == nil {
			t.Errorf("InsertMultiWithTx: want no error from the call and an error from the commit, got %+v and %+v", got, err)
		}

		// Nothing of the failed transactions is left.
		for _, tk := range []*model.Task{empty, emptyMulti} {
			again := *tk
			again.Identity = "InsertDuplicated_" + tk.Desc + "_again"
			if _, err := taskRepo.Insert(ctx, &again); err != nil {
				t.Errorf("%s: the unique value is left: %+v", tk.Desc, err)
				continue
			}
			written = append(written, again.Identity)
		}
	})
}

// afterTask is a middleware of Task that records the calls of its after middleware, with the state of the task in
// the database that the call sees.
type afterTask struct {
	repo  model.TaskRepository
	err   error
	calls []string
}

func (m *afterTask) state(ctx context.Context, identity string) string {
	_, err := m.repo.Get(ctx, identity)
	switch {
	case err == nil:
		return "stored"
	case xerrors.Is(err, model.ErrNotFound):
		return "gone"
	default:
		return err.Error()
	}
}

func (m *afterTask) BeforeInsert(context.Context, *model.Task) (bool, error) {
	return true, nil
}

func (m *afterTask) BeforeUpdate(context.Context, *model.Task, *model.Task) (bool, error) {
	return true, nil
}

func (m *afterTask) BeforeDelete(context.Context, *model.Task, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *afterTask) BeforeDeleteByIdentity(context.Context, []string, ...model.DeleteOption) (bool, error) {
	return true, nil
}

func (m *afterTask) AfterInsert(ctx context.Context, subject *model.Task) error {
	m.calls = append(m.calls, fmt.Sprintf("AfterInsert %s %s", subject.Identity, m.state(ctx, subject.Identity)))
	return m.err
}

func (m *afterTask) AfterUpdate(ctx context.Context, old, subject *model.Task) error {
	m.calls = append(m.calls, fmt.Sprintf("AfterUpdate %s old=%q new=%q %s", subject.Identity, old.Desc2, subject.Desc2, m.state(ctx, subject.Identity)))
	return m.err
}

func (m *afterTask) AfterDelete(ctx context.Context, subject *model.Task, _ ...model.DeleteOption) error {
	m.calls = append(m.calls, fmt.Sprintf("AfterDelete %s %s", subject.Identity, m.state(ctx, subject.Identity)))
	return m.err
}

func (m *afterTask) AfterDeleteByIdentity(ctx context.Context, identities []string, _ ...model.DeleteOption) error {
	for _, identity := range identities {
		m.calls = append(m.calls, fmt.Sprintf("AfterDeleteByIdentity %s %s", identity, m.state(ctx, identity)))
	}
	return m.err
}

func TestAfterMiddleware(t *testing.T) {
	client := initFirestoreClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	suffix := fmt.Sprint(time.Now().UnixNano())
	m := &afterTask{}
	repo := model.NewTaskRepository(client, m)
	m.repo = repo
	plain := model.NewTaskRepository(client)

	newTask := func(name string) *model.Task {
		return &model.Task{Identity: fmt.Sprintf("after_%s_%s", name, suffix), Desc: fmt.Sprintf("after %s %s", name, suffix), Created: time.Now()}
	}
	check := func(t *testing.T, want ...string) {
		t.Helper()
		if !reflect.DeepEqual(m.calls, want) {
			t.Fatalf("unexpected calls:\n got: %q\nwant: %q", m.calls, want)
		}
		m.calls = nil
	}

	t.Run("Single", func(t *testing.T) {
		task := newTask("single")
		id, err := repo.Insert(ctx, task)
		if err != nil {
			t.Fatalf("failed to insert: %+v", err)
		}
		check(t, fmt.Sprintf("AfterInsert %s stored", id))

		task.Desc2 = "updated"
		if err = repo.Update(ctx, task); err != nil {
			t.Fatalf("failed to update: %+v", err)
		}
		check(t, fmt.Sprintf("AfterUpdate %s old=%q new=%q stored", id, "", "updated"))

		if err = repo.DeleteByIdentity(ctx, id); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		check(t, fmt.Sprintf("AfterDelete %s gone", id), fmt.Sprintf("AfterDeleteByIdentity %s gone", id))
	})

	t.Run("Multi", func(t *testing.T) {
		tasks := []*model.Task{newTask("multi1"), newTask("multi2")}
		ids, err := repo.InsertMulti(ctx, tasks)
		if err != nil {
			t.Fatalf("failed to insert: %+v", err)
		}
		check(t, "AfterInsert "+ids[0]+" stored", "AfterInsert "+ids[1]+" stored")

		if err = repo.DeleteMultiByIdentities(ctx, ids); err != nil {
			t.Fatalf("failed to delete: %+v", err)
		}
		check(t,
			"AfterDelete "+ids[0]+" gone", "AfterDelete "+ids[1]+" gone",
			"AfterDeleteByIdentity "+ids[0]+" gone", "AfterDeleteByIdentity "+ids[1]+" gone",
		)
	})

	t.Run("Error", func(t *testing.T) {
		errAfter := xerrors.New("after middleware failed")
		m.err = errAfter
		defer func() { m.err = nil }()

		task := newTask("error")
		id, err := repo.Insert(ctx, task)
		if !xerrors.Is(err, errAfter) {
			t.Fatalf("want the error of the middleware, got %+v", err)
		}
		if id != task.Identity {
			t.Fatalf("want the id of the inserted data, got %q", id)
		}
		if _, err = plain.Get(ctx, id); err != nil {
			t.Fatalf("want the data inserted: %+v", err)
		}

		if err = repo.DeleteByIdentity(ctx, id); !xerrors.Is(err, errAfter) {
			t.Fatalf("want the error of the middleware, got %+v", err)
		}
		if _, err = plain.Get(ctx, id); !xerrors.Is(err, model.ErrNotFound) {
			t.Fatalf("want the data deleted: %+v", err)
		}
		m.calls = nil
	})

	t.Run("WriteFailed", func(t *testing.T) {
		if err := repo.Update(ctx, newTask("notfound")); !xerrors.Is(err, model.ErrNotFound) {
			t.Fatalf("want ErrNotFound, got %+v", err)
		}
		if err := repo.Delete(ctx, newTask("notfound")); err == nil {
			t.Fatal("want an error")
		}
		check(t)
	})

	t.Run("WithTx", func(t *testing.T) {
		task := newTask("tx")
		if err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			_, err := repo.InsertWithTx(cx, tx, task)
			return err
		}); err != nil {
			t.Fatalf("unexpected error: %+v", err)
		}
		task.Desc2 = "updated"
		if err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			return repo.UpdateWithTx(cx, tx, task)
		}); err != nil {
			t.Fatalf("unexpected error: %+v", err)
		}
		if err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			return repo.DeleteByIdentityWithTx(cx, tx, task.Identity)
		}); err != nil {
			t.Fatalf("unexpected error: %+v", err)
		}
		if _, err := plain.Get(ctx, task.Identity); !xerrors.Is(err, model.ErrNotFound) {
			t.Fatalf("want the data deleted: %+v", err)
		}
		check(t)
	})
}
