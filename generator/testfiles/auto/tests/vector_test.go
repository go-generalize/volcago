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

// TestFindNearestByParam searches the documents that a search param finds by the distance of their vectors.
func TestFindNearestByParam(t *testing.T) {
	client := initFirestoreClient(t)
	ctx := context.Background()
	repo := model.NewVectoredRepository(client)

	// The emulator keeps the data of earlier runs, so the documents of this run are told apart by their Group.
	group := fmt.Sprintf("vector-%d", time.Now().UnixNano())
	other := group + "-other"
	v64 := func(v ...float64) *firestore.Vector64 {
		vec := firestore.Vector64(v)
		return &vec
	}
	v32 := func(v ...float32) model.VectorRef {
		vec := firestore.Vector32(v)
		return &vec
	}
	// Each vector field orders the documents of the group differently from {1, 0}.
	subjects := []*model.Vectored{
		{
			Name: group + "-a", Group: group, Embed: firestore.Vector32{1, 0}, Wide: v64(0, 1), Ref: v32(0, 1),
			Detail: model.VectoredDetail{Embed: firestore.Vector32{1, 1}}, Floats: []float32{1, 0}, Own: model.Embedding{1, 0},
		},
		{
			Name: group + "-b", Group: group, Embed: firestore.Vector32{0, 1}, Wide: v64(1, 0), Ref: v32(1, 1),
			Detail: model.VectoredDetail{Embed: firestore.Vector32{0, 1}}, Floats: []float32{1, 0}, Own: model.Embedding{1, 0},
		},
		{
			Name: group + "-c", Group: group, Embed: firestore.Vector32{1, 1}, Wide: v64(1, 1), Ref: v32(1, 0),
			Detail: model.VectoredDetail{Embed: firestore.Vector32{1, 0}}, Floats: []float32{1, 0}, Own: model.Embedding{1, 0},
		},
		{
			Name: group + "-d", Group: other, Embed: firestore.Vector32{9, 9}, Wide: v64(1, 0), Ref: v32(1, 0),
			Detail: model.VectoredDetail{Embed: firestore.Vector32{1, 0}},
		},
	}
	ids, err := repo.InsertMulti(ctx, subjects)
	if err != nil {
		t.Fatalf("%+v", err)
	}
	t.Cleanup(func() {
		if err := repo.DeleteMultiByIDs(ctx, ids, model.DeleteOption{Mode: model.DeleteModeHard}); err != nil {
			t.Errorf("%+v", err)
		}
	})
	a, b, c := ids[0], ids[1], ids[2]

	inGroup := func(g string) *model.VectoredSearchParam {
		return &model.VectoredSearchParam{Group: model.NewQueryChainer().Equal(g)}
	}
	nearest := func(field string, limit int) *model.VectoredNearestParam {
		return &model.VectoredNearestParam{
			Field: field, Vector: []float32{1, 0}, Limit: limit, Measure: firestore.DistanceMeasureEuclidean,
		}
	}
	idsOf := func(subjects []*model.Vectored) []string {
		res := make([]string, 0, len(subjects))
		for _, s := range subjects {
			res = append(res, s.ID)
		}
		return res
	}

	t.Run("Order", func(t *testing.T) {
		for field, want := range map[string][]string{
			"embed": {a, c, b},
			"wide":  {b, c, a},
			"ref":   {c, b, a},
		} {
			got, err := repo.FindNearestByParam(ctx, inGroup(group), nearest(field, 10))
			if err != nil {
				t.Fatalf("%s: %+v", field, err)
			}
			if !reflect.DeepEqual(idsOf(got), want) {
				t.Errorf("%s: FindNearestByParam() = %v, want %v", field, idsOf(got), want)
			}
		}
		// The documents are read into the model.
		got, err := repo.FindNearestByParam(ctx, inGroup(group), nearest("embed", 1))
		if err != nil {
			t.Fatalf("%+v", err)
		}
		if len(got) != 1 || got[0].Name != group+"-a" || !reflect.DeepEqual(got[0].Embed, firestore.Vector32{1, 0}) {
			t.Errorf("FindNearestByParam() = %+v, want the document a", got)
		}
	})

	t.Run("Vectors", func(t *testing.T) {
		// Each of the four types of a query vector finds the same documents.
		for _, vector := range []interface{}{
			[]float32{1, 0}, []float64{1, 0}, firestore.Vector32{1, 0}, firestore.Vector64{1, 0},
		} {
			n := nearest("embed", 10)
			n.Vector = vector
			got, err := repo.FindNearestByParam(ctx, inGroup(group), n)
			if err != nil {
				t.Fatalf("%T: %+v", vector, err)
			}
			if want := []string{a, c, b}; !reflect.DeepEqual(idsOf(got), want) {
				t.Errorf("%T: FindNearestByParam() = %v, want %v", vector, idsOf(got), want)
			}
		}
		// A vector of another dimension finds no document on the emulator, which Firestore may refuse.
		n := nearest("embed", 10)
		n.Vector = []float32{1, 0, 0}
		got, err := repo.FindNearestByParam(ctx, inGroup(group), n)
		if err != nil || len(got) != 0 {
			t.Errorf("FindNearestByParam() with another dimension = %v, %+v, want none", idsOf(got), err)
		}
	})

	t.Run("Threshold", func(t *testing.T) {
		euclid := nearest("embed", 10)
		euclid.DistanceThreshold = ptr(1.2)
		got, err := repo.FindNearestByParam(ctx, inGroup(group), euclid)
		if err != nil {
			t.Fatalf("%+v", err)
		}
		if want := []string{a, c}; !reflect.DeepEqual(idsOf(got), want) {
			t.Errorf("euclidean: FindNearestByParam() = %v, want %v", idsOf(got), want)
		}

		// The dot product of a and c with {1, 0} is 1, and that of b 0: the threshold keeps the larger ones.
		dot := nearest("embed", 10)
		dot.Measure = firestore.DistanceMeasureDotProduct
		dot.DistanceThreshold = ptr(0.5)
		got, err = repo.FindNearestByParam(ctx, inGroup(group), dot)
		if err != nil {
			t.Fatalf("%+v", err)
		}
		gotIDs := idsOf(got)
		sort.Strings(gotIDs)
		want := []string{a, c}
		sort.Strings(want)
		if !reflect.DeepEqual(gotIDs, want) {
			t.Errorf("dot product: FindNearestByParam() = %v, want %v", gotIDs, want)
		}
	})

	t.Run("Filter", func(t *testing.T) {
		// d of another group is the nearest to {9, 9}, but the filter leaves it out before the limit.
		near := nearest("embed", 1)
		near.Vector = []float32{9, 9}
		got, err := repo.FindNearestByParam(ctx, inGroup(group), near)
		if err != nil {
			t.Fatalf("%+v", err)
		}
		if want := []string{c}; !reflect.DeepEqual(idsOf(got), want) {
			t.Errorf("FindNearestByParam() = %v, want %v", idsOf(got), want)
		}
		got, err = repo.FindNearestByParam(ctx, inGroup(other), near)
		if err != nil {
			t.Fatalf("%+v", err)
		}
		if want := []string{ids[3]}; !reflect.DeepEqual(idsOf(got), want) {
			t.Errorf("another group: FindNearestByParam() = %v, want %v", idsOf(got), want)
		}
	})

	t.Run("Errors", func(t *testing.T) {
		wrong := func(mutate func(p *model.VectoredSearchParam, n *model.VectoredNearestParam)) (*model.VectoredSearchParam, *model.VectoredNearestParam) {
			p, n := inGroup(group), nearest("embed", 10)
			mutate(p, n)
			return p, n
		}
		type params struct {
			param   *model.VectoredSearchParam
			nearest *model.VectoredNearestParam
		}
		pair := func(p *model.VectoredSearchParam, n *model.VectoredNearestParam) params { return params{p, n} }
		var nilVector firestore.Vector32
		for name, tc := range map[string]struct {
			params
			want string
		}{
			"nil param":        {params{nil, nearest("embed", 10)}, "needs a search parameter"},
			"nil nearest":      {params{inGroup(group), nil}, "needs a nearest parameter"},
			"unknown field":    {pair(wrong(func(_ *model.VectoredSearchParam, n *model.VectoredNearestParam) { n.Field = "nope" })), `"nope" is not a vector field`},
			"array":            {pair(wrong(func(_ *model.VectoredSearchParam, n *model.VectoredNearestParam) { n.Field = "floats" })), `"floats" is not a vector field`},
			"nested":           {pair(wrong(func(_ *model.VectoredSearchParam, n *model.VectoredNearestParam) { n.Field = "detail.embed" })), `"detail.embed" is not a vector field`},
			"own type":         {pair(wrong(func(_ *model.VectoredSearchParam, n *model.VectoredNearestParam) { n.Field = "own" })), `"own" is not a vector field`},
			"string":           {pair(wrong(func(_ *model.VectoredSearchParam, n *model.VectoredNearestParam) { n.Field = "name" })), `"name" is not a vector field`},
			"limit 0":          {pair(wrong(func(_ *model.VectoredSearchParam, n *model.VectoredNearestParam) { n.Limit = 0 })), "invalid limit"},
			"limit 1001":       {pair(wrong(func(_ *model.VectoredSearchParam, n *model.VectoredNearestParam) { n.Limit = 1001 })), "invalid limit"},
			"no measure":       {pair(wrong(func(_ *model.VectoredSearchParam, n *model.VectoredNearestParam) { n.Measure = 0 })), "invalid distance measure"},
			"vector type":      {pair(wrong(func(_ *model.VectoredSearchParam, n *model.VectoredNearestParam) { n.Vector = []int{1, 0} })), "is not a []float32"},
			"nil vector":       {pair(wrong(func(_ *model.VectoredSearchParam, n *model.VectoredNearestParam) { n.Vector = nil })), "is not a []float32"},
			"typed nil vector": {pair(wrong(func(_ *model.VectoredSearchParam, n *model.VectoredNearestParam) { n.Vector = nilVector })), "not 1 to 2048"},
			"empty vector":     {pair(wrong(func(_ *model.VectoredSearchParam, n *model.VectoredNearestParam) { n.Vector = []float64{} })), "not 1 to 2048"},
			"long vector":      {pair(wrong(func(_ *model.VectoredSearchParam, n *model.VectoredNearestParam) { n.Vector = make([]float32, 2049) })), "not 1 to 2048"},
			"NaN":              {pair(wrong(func(_ *model.VectoredSearchParam, n *model.VectoredNearestParam) { n.Vector = []float64{math.NaN(), 0} })), "is not finite"},
			"infinity": {pair(wrong(func(_ *model.VectoredSearchParam, n *model.VectoredNearestParam) {
				n.Vector = []float32{float32(math.Inf(1)), 0}
			})), "is not finite"},
			"zero cosine": {pair(wrong(func(_ *model.VectoredSearchParam, n *model.VectoredNearestParam) {
				n.Vector, n.Measure = []float32{0, 0}, firestore.DistanceMeasureCosine
			})), "takes no vector of zeros"},
			"NaN threshold": {pair(wrong(func(_ *model.VectoredSearchParam, n *model.VectoredNearestParam) {
				n.DistanceThreshold = ptr(math.NaN())
			})), "invalid distance threshold"},
			"vector filter": {pair(wrong(func(p *model.VectoredSearchParam, _ *model.VectoredNearestParam) {
				p.Embed = model.NewQueryChainer().Equal([]float64{1, 0})
			})), "invalid filter of Embed"},
			"nested vector filter": {pair(wrong(func(p *model.VectoredSearchParam, _ *model.VectoredNearestParam) {
				p.Detail.Embed = model.NewQueryChainer().In([]interface{}{[]float64{1, 0}})
			})), "invalid filter of Detail.Embed"},
			"order": {pair(wrong(func(p *model.VectoredSearchParam, _ *model.VectoredNearestParam) {
				p.Name = model.NewQueryChainer().Asc()
			})), "takes no order and no cursor"},
			"cursor": {pair(wrong(func(p *model.VectoredSearchParam, _ *model.VectoredNearestParam) {
				p.Name = model.NewQueryChainer().Asc().StartAt(group)
			})), "takes no order and no cursor"},
			"cursor without order": {pair(wrong(func(p *model.VectoredSearchParam, _ *model.VectoredNearestParam) {
				p.Name = model.NewQueryChainer().StartAt(group)
			})), "invalid cursor of Name"},
			"cursor key":       {pair(wrong(func(p *model.VectoredSearchParam, _ *model.VectoredNearestParam) { p.CursorKey = a })), "takes no CursorKey"},
			"cursor limit":     {pair(wrong(func(p *model.VectoredSearchParam, _ *model.VectoredNearestParam) { p.CursorLimit = 1 })), "takes no CursorLimit"},
			"cursor before":    {pair(wrong(func(p *model.VectoredSearchParam, _ *model.VectoredNearestParam) { p.CursorBefore = true })), "takes no CursorBefore"},
			"cursor exclusive": {pair(wrong(func(p *model.VectoredSearchParam, _ *model.VectoredNearestParam) { p.CursorExclusive = true })), "takes no CursorExclusive"},
		} {
			got, err := repo.FindNearestByParam(ctx, tc.param, tc.nearest)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%s: FindNearestByParam() = %v, %v, want an error with %q", name, idsOf(got), err, tc.want)
			}
		}
	})

	t.Run("Transaction", func(t *testing.T) {
		if _, err := repo.FindNearestByParamWithTx(nil, inGroup(group), nearest("embed", 10)); err == nil || !strings.Contains(err.Error(), "needs a transaction") {
			t.Errorf("FindNearestByParamWithTx() without a transaction = %v, want an error", err)
		}
		err := client.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
			got, err := repo.FindNearestByParamWithTx(tx, inGroup(group), nearest("embed", 10))
			if err != nil {
				return err
			}
			if want := []string{a, c, b}; !reflect.DeepEqual(idsOf(got), want) {
				t.Errorf("FindNearestByParamWithTx() = %v, want %v", idsOf(got), want)
			}

			return nil
		})
		if err != nil {
			t.Fatalf("%+v", err)
		}
		// The SDK refuses a read of the transaction after its writes, which a search outside it would not.
		err = client.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
			if err := tx.Update(repo.GetDocRef(a), []firestore.Update{{Path: "group", Value: group}}); err != nil {
				return err
			}
			_, err := repo.FindNearestByParamWithTx(tx, inGroup(group), nearest("embed", 10))

			return err
		})
		if err == nil || !strings.Contains(err.Error(), "read after write") {
			t.Errorf("FindNearestByParamWithTx() after a write of the transaction = %v, want an error of the read after the write", err)
		}
	})

	t.Run("StrictUpdate", func(t *testing.T) {
		// A slice or another value, which the SDK would store as it is, is refused before the write, so
		// that the document stays readable.
		for name, param := range map[string]*model.VectoredUpdateParam{
			"float32 slice": {Embed: []float32{9, 9}},
			"float64 slice": {Wide: []float64{9, 9}},
			"own type":      {Ref: model.Embedding{9, 9}},
			"nested": func() *model.VectoredUpdateParam {
				p := &model.VectoredUpdateParam{}
				p.Detail.Embed = []float32{9, 9}
				return p
			}(),
			"string":        {Embed: "9,9"},
			"dotted name":   {Dotted: []float32{9, 9}},
			"shared name":   {LegacyShared: "9,9"},
			"untagged name": {Plain: "9,9"},
			"float32 range": {Embed: firestore.Vector64{1e39, 0}},
			"float32 digit": {Embed: firestore.Vector64{1.00000001, 0}},
			"shared range":  {LegacyWide: firestore.Vector64{1e39, 0}},
			"NaN":           {Wide: firestore.Vector64{math.NaN(), 0}},
			"nil pointer":   {Wide: (*firestore.Vector64)(nil)},
			"nil vector":    {Embed: firestore.Vector32(nil)},
			"empty vector":  {Embed: firestore.Vector32{}},
			"in a tx":       nil,
			"2049 numbers":  {Wide: make(firestore.Vector64, 2049)},
		} {
			var err error
			if param == nil {
				err = client.RunTransaction(ctx, func(_ context.Context, tx *firestore.Transaction) error {
					return repo.StrictUpdateWithTx(tx, b, &model.VectoredUpdateParam{Embed: []float32{9, 9}})
				})
			} else {
				err = repo.StrictUpdate(ctx, b, param)
			}
			if err == nil || !strings.Contains(err.Error(), "invalid update of") {
				t.Errorf("%s: StrictUpdate() = %v, want an error", name, err)
			}
		}
		if got, err := repo.Get(ctx, b); err != nil || !reflect.DeepEqual(got.Embed, firestore.Vector32{0, 1}) || got.Wide == nil {
			t.Errorf("Get() after the refused updates = %+v, %v, want b as it was", got, err)
		}
		// Note, a string, is stored at its name rather than the deeper vector LegacyNote.
		if err := repo.StrictUpdate(ctx, b, &model.VectoredUpdateParam{Note: "updated"}); err != nil {
			t.Errorf("StrictUpdate() of Note = %v, want no error", err)
		}
		// The string at detail and title is not the vector at detail.title.
		title := &model.VectoredUpdateParam{}
		title.Detail.Title = "updated"
		if err := repo.StrictUpdate(ctx, b, title); err != nil {
			t.Errorf("StrictUpdate() of Detail.Title = %v, want no error", err)
		}
		// A vector of 2048 numbers, the most that Firestore stores, is taken.
		if err := repo.StrictUpdate(ctx, b, &model.VectoredUpdateParam{Wide: make(firestore.Vector64, 2048)}); err != nil {
			t.Errorf("StrictUpdate() of Wide with 2048 numbers = %v, want no error", err)
		}
		// A Vector64 field takes a number out of the range of float32.
		if err := repo.StrictUpdate(ctx, b, &model.VectoredUpdateParam{Wide: firestore.Vector64{1e39, 0}}); err != nil {
			t.Errorf("StrictUpdate() of Wide with 1e39 = %v, want no error", err)
		}
		// A vector behind a pointer to an interface is stored as a vector.
		var inner interface{} = firestore.Vector32{0, 1}
		if err := repo.StrictUpdate(ctx, b, &model.VectoredUpdateParam{Embed: &inner}); err != nil {
			t.Errorf("StrictUpdate() of Embed with a pointer to an interface = %v, want no error", err)
		}
		// A cycle of pointers is refused rather than followed forever.
		var cycle interface{}
		cycle = &cycle
		if err := repo.StrictUpdate(ctx, b, &model.VectoredUpdateParam{Embed: cycle}); err == nil || !strings.Contains(err.Error(), "invalid update of") {
			t.Errorf("StrictUpdate() of Embed with a cycle = %v, want an error", err)
		}
		// A pointer to a vector and a defined pointer type are stored as vectors.
		if err := repo.StrictUpdate(ctx, b, &model.VectoredUpdateParam{Wide: v64(1, 0), Ref: v32(1, 1)}); err != nil {
			t.Fatalf("%+v", err)
		}

		// A vector written by StrictUpdate is found as one.
		if err := repo.StrictUpdate(ctx, b, &model.VectoredUpdateParam{Embed: firestore.Vector32{1, 0}}); err != nil {
			t.Fatalf("%+v", err)
		}
		t.Cleanup(func() {
			if err := repo.StrictUpdate(ctx, b, &model.VectoredUpdateParam{Embed: firestore.Vector32{0, 1}}); err != nil {
				t.Errorf("%+v", err)
			}
		})
		n := nearest("embed", 10)
		n.DistanceThreshold = ptr(0)
		got, err := repo.FindNearestByParam(ctx, inGroup(group), n)
		if err != nil {
			t.Fatalf("%+v", err)
		}
		gotIDs := idsOf(got)
		sort.Strings(gotIDs)
		want := []string{a, b}
		sort.Strings(want)
		if !reflect.DeepEqual(gotIDs, want) {
			t.Errorf("FindNearestByParam() after StrictUpdate = %v, want %v", gotIDs, want)
		}
	})

	// Last, as it deletes a.
	t.Run("SoftDelete", func(t *testing.T) {
		if err := repo.Delete(ctx, subjects[0], model.DeleteOption{Mode: model.DeleteModeSoft}); err != nil {
			t.Fatalf("%+v", err)
		}
		// The nearest document is deleted, so that the limit of one gives the next one.
		got, err := repo.FindNearestByParam(ctx, inGroup(group), nearest("embed", 1))
		if err != nil {
			t.Fatalf("%+v", err)
		}
		if want := []string{c}; !reflect.DeepEqual(idsOf(got), want) {
			t.Errorf("FindNearestByParam() = %v, want %v", idsOf(got), want)
		}
		withDeleted := inGroup(group)
		withDeleted.IncludeSoftDeleted = true
		got, err = repo.FindNearestByParam(ctx, withDeleted, nearest("embed", 1))
		if err != nil {
			t.Fatalf("%+v", err)
		}
		if want := []string{a}; !reflect.DeepEqual(idsOf(got), want) {
			t.Errorf("FindNearestByParam() with IncludeSoftDeleted = %v, want %v", idsOf(got), want)
		}
	})
}

// TestFindNearestByParamIndexed searches a model with the indexes of xim, which take no index filter.
func TestFindNearestByParamIndexed(t *testing.T) {
	client := initFirestoreClient(t)
	ctx := context.Background()
	repo := model.NewVectoredIndexedRepository(client)

	group := fmt.Sprintf("vector-indexed-%d", time.Now().UnixNano())
	subjects := []*model.VectoredIndexed{
		{Group: group, Code: "ABC", Tag: "ABC", Embed: firestore.Vector32{1, 0}},
		{Group: group, Code: "XYZ", Tag: "XYZ", Embed: firestore.Vector32{0, 1}},
		{Group: group, Code: "ABD", Tag: "AB", Embed: firestore.Vector32{1, 1}},
	}
	ids, err := repo.InsertMulti(ctx, subjects)
	if err != nil {
		t.Fatalf("%+v", err)
	}
	t.Cleanup(func() {
		if err := repo.DeleteMultiByIDs(ctx, ids); err != nil {
			t.Errorf("%+v", err)
		}
	})

	nearest := &model.VectoredIndexedNearestParam{
		Field: "embed", Vector: []float32{0, 1}, Limit: 1, Measure: firestore.DistanceMeasureEuclidean,
	}
	// A search without an index filter, which filters by the fixed token of no filter, finds the documents.
	param := &model.VectoredIndexedSearchParam{Group: model.NewQueryChainer().Equal(group)}
	got, err := repo.FindNearestByParam(ctx, param, nearest)
	if err != nil {
		t.Fatalf("%+v", err)
	}
	if len(got) != 1 || got[0].ID != ids[1] {
		t.Errorf("FindNearestByParam() = %+v, want XYZ", got)
	}
	// An index filter queries a field for each value, which would need a composite index for each: it is
	// refused, by equality as well as by prefix.
	for name, p := range map[string]*model.VectoredIndexedSearchParam{
		"prefix":   {Group: param.Group, Code: model.NewQueryChainer().Filters("AB", model.FilterTypeAddPrefix)},
		"equality": {Group: param.Group, Tag: model.NewQueryChainer().Filters("AB", model.FilterTypeAdd)},
		"no type":  {Group: param.Group, Tag: &model.QueryChainer{Filter: model.Filter{Value: "AB"}}},
	} {
		if got, err := repo.FindNearestByParam(ctx, p, nearest); err == nil || !strings.Contains(err.Error(), "takes no index filter") {
			t.Errorf("%s: FindNearestByParam() = %d documents, %v, want an error", name, len(got), err)
		}
	}
}

// TestFindNearestByParamSubCollection searches a subcollection under a parent and a collection group.
func TestFindNearestByParamSubCollection(t *testing.T) {
	client := initFirestoreClient(t)
	ctx := context.Background()

	group := fmt.Sprintf("vector-sub-%d", time.Now().UnixNano())
	parents := []*firestore.DocumentRef{
		client.Collection("VectoredParent").Doc(group + "-1"),
		client.Collection("VectoredParent").Doc(group + "-2"),
	}
	var all []string
	for i, parent := range parents {
		repo := model.NewVectoredSubRepository(client, parent)
		ids, err := repo.InsertMulti(ctx, []*model.VectoredSub{
			{Group: group, Embed: firestore.Vector32{1, float32(i)}},
			{Group: group, Embed: firestore.Vector32{0, 5}},
		})
		if err != nil {
			t.Fatalf("%+v", err)
		}
		all = append(all, ids...)
		t.Cleanup(func() {
			if err := repo.DeleteMultiByIDs(ctx, ids); err != nil {
				t.Errorf("%+v", err)
			}
		})
	}
	param := &model.VectoredSubSearchParam{Group: model.NewQueryChainer().Equal(group)}
	nearest := &model.VectoredSubNearestParam{
		Field: "embed", Vector: []float32{1, 0}, Limit: 10, Measure: firestore.DistanceMeasureEuclidean,
	}

	repo := model.NewVectoredSubRepository(client, parents[1])
	got, err := repo.FindNearestByParam(ctx, param, nearest)
	if err != nil {
		t.Fatalf("%+v", err)
	}
	if len(got) != 2 || got[0].ID != all[2] || got[1].ID != all[3] {
		t.Errorf("FindNearestByParam() under a parent = %+v, want the two documents of the second parent", got)
	}

	// A collection group searches under every parent, with a transaction of the client.
	groupRepo := model.NewVectoredSubCollectionGroupRepository(client)
	err = client.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		got, err := groupRepo.FindNearestByParamWithTx(tx, param, nearest)
		if err != nil {
			return err
		}
		if len(got) != 4 || got[0].ID != all[0] || got[1].ID != all[2] {
			t.Errorf("FindNearestByParamWithTx() of the group = %+v, want the four documents, the first of each parent first", got)
		}

		return nil
	})
	if err != nil {
		t.Fatalf("%+v", err)
	}

	// A collection group with a parent searches under the parent only.
	for name, scoped := range map[string]model.VectoredSubRepository{
		"NewRepositoryByParent": groupRepo.NewRepositoryByParent(parents[0]),
		"SetParentDoc": func() model.VectoredSubRepository {
			r := model.NewVectoredSubCollectionGroupRepository(client)
			r.SetParentDoc(parents[0])
			return r
		}(),
	} {
		got, err := scoped.FindNearestByParam(ctx, param, nearest)
		if err != nil {
			t.Fatalf("%s: %+v", name, err)
		}
		if len(got) != 2 || got[0].ID != all[0] || got[1].ID != all[1] {
			t.Errorf("%s: FindNearestByParam() of a group with a parent = %+v, want the two documents of the first parent", name, got)
		}
	}

	repo.Free()
	if _, err := repo.FindNearestByParam(ctx, param, nearest); err == nil {
		t.Error("FindNearestByParam() of a freed repository returns no error")
	}
}

// TestFindNearestByParamMetaPath checks that StrictUpdate refuses to write the time of UpdatedAt, which it
// sets, to the vector that the SDK stores at its name.
func TestFindNearestByParamMetaPath(t *testing.T) {
	client := initFirestoreClient(t)
	ctx := context.Background()
	repo := model.NewVectoredMetaRepository(client)

	id, err := repo.Insert(ctx, &model.VectoredMeta{Embed: firestore.Vector32{1, 0}, Stamp: firestore.Vector32{0, 1}})
	if err != nil {
		t.Fatalf("%+v", err)
	}
	t.Cleanup(func() {
		if err := repo.DeleteByID(ctx, id, model.DeleteOption{Mode: model.DeleteModeHard}); err != nil {
			t.Errorf("%+v", err)
		}
	})
	if err := repo.StrictUpdate(ctx, id, &model.VectoredMetaUpdateParam{Embed: firestore.Vector32{1, 1}}); err == nil || !strings.Contains(err.Error(), "invalid update of") {
		t.Errorf("StrictUpdate() = %v, want an error of the time at the vector", err)
	}
	if got, err := repo.Get(ctx, id); err != nil || !reflect.DeepEqual(got.Stamp, firestore.Vector32{0, 1}) {
		t.Errorf("Get() after the refused update = %+v, %v, want the document as it was", got, err)
	}
}

// TestFindNearestByParamSelector checks that StrictUpdate checks the path that it writes a field of the
// update param to, which can be another one than that of the field that its name selects in Go.
func TestFindNearestByParamSelector(t *testing.T) {
	client := initFirestoreClient(t)
	ctx := context.Background()
	repo := model.NewVectoredSelectorRepository(client)

	subject := &model.VectoredSelector{Embed: firestore.Vector32{1, 0}}
	subject.VectoredSelectorLegacy.Detail.V = firestore.Vector32{0, 1}
	id, err := repo.Insert(ctx, subject)
	if err != nil {
		t.Fatalf("%+v", err)
	}
	t.Cleanup(func() {
		if err := repo.DeleteByID(ctx, id); err != nil {
			t.Errorf("%+v", err)
		}
	})

	param := &model.VectoredSelectorUpdateParam{}
	param.Detail.V = []float32{9, 9}
	if err := repo.StrictUpdate(ctx, id, param); err == nil || !strings.Contains(err.Error(), "invalid update of") {
		t.Errorf("StrictUpdate() with a slice = %v, want an error", err)
	}
	got, err := repo.Get(ctx, id)
	if err != nil || !reflect.DeepEqual(got.VectoredSelectorLegacy.Detail.V, firestore.Vector32{0, 1}) {
		t.Errorf("Get() after the refused update = %+v, %v, want the document as it was", got, err)
	}
	param.Detail.V = firestore.Vector32{1, 1}
	if err := repo.StrictUpdate(ctx, id, param); err != nil {
		t.Errorf("StrictUpdate() with a vector = %v, want no error", err)
	}
}
