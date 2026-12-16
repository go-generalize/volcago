//go:build internal
// +build internal

package tests

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"cloud.google.com/go/firestore"
	model "github.com/go-generalize/volcago/generator/testfiles/auto"
)

// TestAggregationByParam counts, sums and averages the documents that a search param finds.
func TestAggregationByParam(t *testing.T) {
	client := initFirestoreClient(t)
	ctx := context.Background()
	repo := model.NewAggregatedRepository(client)

	// The emulator keeps the data of earlier runs, so the documents of this run are told apart by their Group.
	group := fmt.Sprintf("aggregation-%d", time.Now().UnixNano())
	other := group + "-other"
	half, oneAndHalf := 0.5, 1.5
	subjects := []*model.Aggregated{
		{Name: group + "-a", Group: group, Count: 1, Price: 1.5, Elapsed: time.Second, Net: 1},
		{Name: group + "-b", Group: group, Count: 2, Price: 2.5, Discount: &half, Elapsed: 2 * time.Second, Net: 2},
		{Name: group + "-c", Group: group, Count: 3, Price: 3, Discount: &oneAndHalf},
		{Name: group + "-d", Group: other, Count: 10, Price: 10},
	}
	ids, err := repo.InsertMulti(ctx, subjects)
	if err != nil {
		t.Fatalf("%+v", err)
	}
	t.Cleanup(func() {
		// The soft-deleted document is deleted too.
		if err := repo.DeleteMultiByIDs(ctx, ids, model.DeleteOption{Mode: model.DeleteModeHard}); err != nil {
			t.Errorf("%+v", err)
		}
	})
	// The soft-deleted document is left out unless IncludeSoftDeleted is set.
	if err := repo.Delete(ctx, subjects[2], model.DeleteOption{Mode: model.DeleteModeSoft}); err != nil {
		t.Fatalf("%+v", err)
	}

	inGroup := func(g string) *model.AggregatedSearchParam {
		return &model.AggregatedSearchParam{Group: model.NewQueryChainer().Equal(g)}
	}

	t.Run("Count", func(t *testing.T) {
		withDeleted := inGroup(group)
		withDeleted.IncludeSoftDeleted = true
		// The fields of the cursor are ignored.
		withCursor := inGroup(group)
		withCursor.CursorKey = ids[1]
		withCursor.CursorLimit = 1
		greater := inGroup(group)
		greater.Count = model.NewQueryChainer().GreaterThan(1)

		for name, tc := range map[string]struct {
			param *model.AggregatedSearchParam
			want  int64
		}{
			"group":         {inGroup(group), 2},
			"soft deleted":  {withDeleted, 3},
			"cursor":        {withCursor, 2},
			"range":         {greater, 1},
			"no documents":  {inGroup(group + "-none"), 0},
			"another group": {inGroup(other), 1},
		} {
			got, err := repo.CountByParam(ctx, tc.param)
			if err != nil {
				t.Fatalf("%s: %+v", name, err)
			}
			if got != tc.want {
				t.Errorf("%s: CountByParam() = %d, want %d", name, got, tc.want)
			}
		}
	})

	t.Run("Sum", func(t *testing.T) {
		for name, tc := range map[string]struct {
			param *model.AggregatedSearchParam
			field string
			want  float64
		}{
			"int":        {inGroup(group), "count", 3},
			"float":      {inGroup(group), "price", 4},
			"pointer":    {inGroup(group), "discount", 0.5},
			"named type": {inGroup(group), "elapsed", float64(3 * time.Second)},
			// The SDK does not parse a name with a slash as a path.
			"slash":        {inGroup(group), "net/total", 3},
			"no documents": {inGroup(group + "-none"), "price", 0},
		} {
			got, err := repo.SumByParam(ctx, tc.param, tc.field)
			if err != nil {
				t.Fatalf("%s: %+v", name, err)
			}
			if got != tc.want {
				t.Errorf("%s: SumByParam() = %v, want %v", name, got, tc.want)
			}
		}
	})

	t.Run("Avg", func(t *testing.T) {
		for name, tc := range map[string]struct {
			param *model.AggregatedSearchParam
			field string
			want  *float64
		}{
			"int":   {inGroup(group), "count", ptr(1.5)},
			"float": {inGroup(group), "price", ptr(2)},
			// The document without a discount is not counted.
			"pointer":      {inGroup(group), "discount", ptr(0.5)},
			"no numbers":   {inGroup(other), "discount", nil},
			"no documents": {inGroup(group + "-none"), "price", nil},
		} {
			got, err := repo.AvgByParam(ctx, tc.param, tc.field)
			if err != nil {
				t.Fatalf("%s: %+v", name, err)
			}
			if (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want {
				t.Errorf("%s: AvgByParam() = %v, want %v", name, show(got), show(tc.want))
			}
		}
	})

	t.Run("not a number field", func(t *testing.T) {
		for _, field := range []string{"name", "Count", "unknown", ""} {
			if _, err := repo.SumByParam(ctx, inGroup(group), field); err == nil {
				t.Errorf("SumByParam(%q) succeeded", field)
			}
			if _, err := repo.AvgByParam(ctx, inGroup(group), field); err == nil {
				t.Errorf("AvgByParam(%q) succeeded", field)
			}
		}
	})

	t.Run("invalid param", func(t *testing.T) {
		param := inGroup(group)
		param.ID = model.NewQueryChainer().Equal(1)
		if _, err := repo.CountByParam(ctx, param); err == nil {
			t.Error("CountByParam succeeded with an ID that is not a string")
		}
	})

	t.Run("rejected filter", func(t *testing.T) {
		// The SDK rejects NaN in a range filter, and the cursor of a QueryChainer on a later field would
		// clear that error.
		param := inGroup(group)
		param.Count = model.NewQueryChainer().GreaterThan(math.NaN())
		param.Price = model.NewQueryChainer().Asc().StartAt(1.0)
		if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "invalid query") {
			t.Errorf("CountByParam() = %d, %v, want the error of the rejected filter", got, err)
		}
	})

	t.Run("rejected cursor", func(t *testing.T) {
		// The SDK rejects a snapshot with another value, and the end cursor on a later field would clear
		// that error.
		snapshot, err := repo.GetDocRef(ids[0]).Get(ctx)
		if err != nil {
			t.Fatalf("%+v", err)
		}
		param := inGroup(group)
		param.Count = model.NewQueryChainer().Asc().StartAfter(snapshot, 1)
		param.Price = model.NewQueryChainer().Asc().EndAt(10, 100.0)
		if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "invalid query") {
			t.Errorf("CountByParam() = %d, %v, want the error of the rejected cursor", got, err)
		}
	})

	t.Run("lost cursor", func(t *testing.T) {
		// Each cursor would be left out of the query.
		for name, set := range map[string]func(param *model.AggregatedSearchParam){
			"no value": func(param *model.AggregatedSearchParam) { param.Count = model.NewQueryChainer().Asc().StartAfter() },
			"no order": func(param *model.AggregatedSearchParam) { param.Count = model.NewQueryChainer().StartAt(1) },
			"two cursors": func(param *model.AggregatedSearchParam) {
				param.Count = model.NewQueryChainer().Asc().StartAt(1).EndAt(2)
			},
			"map field": func(param *model.AggregatedSearchParam) { param.Scores = model.NewQueryChainer().Asc().StartAt(1) },
			"descending": func(param *model.AggregatedSearchParam) {
				param.Count = model.NewQueryChainer().StartAfter(1)
				param.Count.OrderByDirection = -1
			},
			// A later QueryChainer would replace the lower bound of Count.
			"same side": func(param *model.AggregatedSearchParam) {
				param.Count = model.NewQueryChainer().Asc().StartAt(10, 0.0)
				param.Price = model.NewQueryChainer().Asc().StartAt(1, 0.0)
			},
		} {
			param := inGroup(group)
			set(param)
			if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "invalid") {
				t.Errorf("%s: CountByParam() = %d, %v, want the error of the cursor", name, got, err)
			}
		}
	})

	t.Run("dotted name", func(t *testing.T) {
		// The filter would read the dot of tenant.id as a separator of the path.
		param := inGroup(group)
		param.TenantID = model.NewQueryChainer().Equal("tenant")
		if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "another path") {
			t.Errorf("CountByParam() = %d, %v, want the error of the path", got, err)
		}

		// An empty QueryChainer adds nothing, as a nil one.
		want, err := repo.CountByParam(ctx, inGroup(group))
		if err != nil {
			t.Fatalf("CountByParam() failed: %+v", err)
		}
		param = inGroup(group)
		param.TenantID = model.NewQueryChainer()
		if got, err := repo.CountByParam(ctx, param); err != nil || got != want {
			t.Errorf("CountByParam() with an empty chainer = %d, %v, want %d", got, err, want)
		}
	})

	t.Run("no number field", func(t *testing.T) {
		textRepo := model.NewAggregatedTextRepository(client)
		if _, err := textRepo.SumByParam(ctx, &model.AggregatedTextSearchParam{}, "text"); err == nil {
			t.Error("SumByParam of AggregatedText succeeded")
		}
		if _, err := textRepo.AvgByParam(ctx, &model.AggregatedTextSearchParam{}, "text"); err == nil {
			t.Error("AvgByParam of AggregatedText succeeded")
		}
	})

	t.Run("no index", func(t *testing.T) {
		// AggregatedText has no index to filter Text by.
		param := &model.AggregatedTextSearchParam{Text: model.NewQueryChainer().Filters("restricted")}
		if got, err := model.NewAggregatedTextRepository(client).CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "no index") {
			t.Errorf("CountByParam() = %d, %v, want the error of the index filter", got, err)
		}
	})

	t.Run("both sides", func(t *testing.T) {
		// One lower and one upper bound from two QueryChainers: count 2 and price 2.5 are left.
		param := inGroup(group)
		param.Count = model.NewQueryChainer().Asc().StartAt(2, 0.0)
		param.Price = model.NewQueryChainer().Asc().EndAt(2, 2.5)
		if got, err := repo.CountByParam(ctx, param); err != nil || got != 1 {
			t.Errorf("CountByParam() = %d, %v, want 1", got, err)
		}
	})

	t.Run("missing snapshot", func(t *testing.T) {
		// GetAll gives a snapshot of a missing document, which the SDK would panic at.
		snapshots, err := client.GetAll(ctx, []*firestore.DocumentRef{repo.GetDocRef(group + "-missing")})
		if err != nil {
			t.Fatalf("%+v", err)
		}
		param := inGroup(group)
		param.Count = model.NewQueryChainer().Asc().StartAt(snapshots[0])
		if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "missing document") {
			t.Errorf("CountByParam() = %d, %v, want the error of the missing document", got, err)
		}
	})

	t.Run("nil snapshot", func(t *testing.T) {
		// The SDK takes a nil snapshot as a cursor without a bound.
		var snapshot *firestore.DocumentSnapshot
		for name, qc := range map[string]*model.QueryChainer{
			"StartAfter": model.NewQueryChainer().Asc().StartAfter(snapshot),
			"EndAt":      model.NewQueryChainer().Asc().EndAt(snapshot),
		} {
			param := inGroup(group)
			param.Count = qc
			if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "nil DocumentSnapshot") {
				t.Errorf("%s: CountByParam() = %d, %v, want the error of the nil snapshot", name, got, err)
			}
		}
	})

	t.Run("rejected value", func(t *testing.T) {
		// A QueryChainer does not filter by an int32 and keeps the error.
		param := inGroup(group)
		param.Count = model.NewQueryChainer().Equal(int32(1))
		if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "invalid filter of Count") {
			t.Errorf("CountByParam() = %d, %v, want the error of the QueryChainer", got, err)
		}

		// The indexer of Code takes only a string.
		param = inGroup(group)
		param.Code = model.NewQueryChainer().Filters(123, model.FilterTypeAddPrefix)
		if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "invalid filter of Code") {
			t.Errorf("CountByParam() = %d, %v, want the error of the index filter", got, err)
		}

		// Code has no suffix index, and equality would count other documents.
		param = inGroup(group)
		param.Code = model.NewQueryChainer().Filters("BC", model.FilterTypeAddSuffix)
		if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "has no index of the filter type") {
			t.Errorf("CountByParam() = %d, %v, want the error of the missing index", got, err)
		}

		// The search orders by Asc and Desc only, also without a cursor.
		param = inGroup(group)
		param.Count = model.NewQueryChainer()
		param.Count.OrderByDirection = -1
		if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "invalid order of Count") {
			t.Errorf("CountByParam() = %d, %v, want the error of the direction", got, err)
		}

		// The search does not order by a map field.
		param = inGroup(group)
		param.Scores = model.NewQueryChainer().Asc()
		if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "invalid order of Scores") {
			t.Errorf("CountByParam() = %d, %v, want the error of the map order", got, err)
		}

		// A nil query of a QueryChainer.
		param = inGroup(group)
		param.Count = &model.QueryChainer{QueryGroup: []*model.Query{nil}}
		if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "a nil query") {
			t.Errorf("CountByParam() = %d, %v, want the error of the nil query", got, err)
		}

		// The repository stores the tokens of each word of Code.
		for _, value := range []string{"", "AB C"} {
			param = inGroup(group)
			param.Code = model.NewQueryChainer().Filters(value, model.FilterTypeAddPrefix)
			if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "is not one word") {
				t.Errorf("%q: CountByParam() = %d, %v, want the error of the prefix filter", value, got, err)
			}
		}

		// The indexes read malformed UTF-8 as U+FFFD, whatever the filter type.
		for _, filterType := range []model.FilterType{model.FilterTypeAddPrefix, model.FilterTypeAddBiunigrams} {
			param = inGroup(group)
			param.Code = model.NewQueryChainer().Filters("A\xff", filterType)
			if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "is not valid UTF-8") {
				t.Errorf("%v: CountByParam() = %d, %v, want the error of the malformed UTF-8", filterType, got, err)
			}
		}

		// The bi-unigram filter of more than one character leaves out a word of one character.
		param = inGroup(group)
		param.Code = model.NewQueryChainer().Filters("X ABC", model.FilterTypeAddBiunigrams)
		if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "a word of one character") {
			t.Errorf("CountByParam() = %d, %v, want the error of the word of one character", got, err)
		}

		// So does AddSomething in the strings of a value that is not a string.
		param = inGroup(group)
		param.Code = model.NewQueryChainer().Filters([]string{"A\xff"}, model.FilterTypeAdd)
		if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "is not valid UTF-8") {
			t.Errorf("CountByParam() = %d, %v, want the error of the malformed UTF-8 in the slice", got, err)
		}

		// The search leaves out a filter value without a filter type.
		param = inGroup(group)
		param.Code = &model.QueryChainer{Filter: model.Filter{Value: "AB"}}
		if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "has no filter type") {
			t.Errorf("CountByParam() = %d, %v, want the error of the value without a filter type", got, err)
		}

		// The strings of a value that is not a string are made once, so that they are the strings checked.
		calls := 0
		param = inGroup(group)
		param.Code = model.NewQueryChainer().Filters([]fmt.Stringer{countedStringer{calls: &calls}}, model.FilterTypeAdd)
		if got, err := repo.CountByParam(ctx, param); err == nil {
			t.Errorf("CountByParam() = %d, want the error of the equality filter", got)
		}
		if calls != 1 {
			t.Errorf("String() was called %d times, want once", calls)
		}

		// The repository stores no space as a token.
		param = inGroup(group)
		param.Code = model.NewQueryChainer().Filters(" ", model.FilterTypeAddBiunigrams)
		if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "invalid filter of Code") {
			t.Errorf("CountByParam() = %d, %v, want the error of the space", got, err)
		}

		// The repository writes no equality index of Code, so a filter by equality would find nothing.
		for name, qc := range map[string]*model.QueryChainer{
			"add":    model.NewQueryChainer().Filters("ABC"),
			"suffix": model.NewQueryChainer().Filters("ABC", model.FilterTypeAddSuffix),
		} {
			param = inGroup(group)
			param.Code = qc
			if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "has no index of") {
				t.Errorf("%s: CountByParam() = %d, %v, want the error of the equality filter", name, got, err)
			}
		}

		// A filter without a token is left out of the indexes, even before another filter type.
		for name, qc := range map[string]*model.QueryChainer{
			"bi-unigrams": model.NewQueryChainer().Filters("a b", model.FilterTypeAddBiunigrams, model.FilterTypeAddPrefix),
			"empty slice": model.NewQueryChainer().Filters([]string{}, model.FilterTypeAdd),
		} {
			param = inGroup(group)
			param.Code = qc
			if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "gives no token") {
				t.Errorf("%s: CountByParam() = %d, %v, want the error of the index filter", name, got, err)
			}
		}

		// The SDK reads malformed UTF-8 in a key as U+FFFD.
		param = inGroup(group)
		param.Scores = model.NewQueryChainer().Equal(map[string]float64{"\xff": 1})
		if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "is not valid UTF-8") {
			t.Errorf("CountByParam() = %d, %v, want the error of the malformed key", got, err)
		}

		// Scores is a map[string]float64.
		param = inGroup(group)
		param.Scores = model.NewQueryChainer().Equal(map[string]int{"a": 1})
		if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "invalid filter of Scores") {
			t.Errorf("CountByParam() = %d, %v, want the error of the map filter", got, err)
		}

		// An empty map filters by nothing.
		for name, scores := range map[string]map[string]float64{"empty": {}, "nil": nil} {
			param = inGroup(group)
			param.Scores = model.NewQueryChainer().Equal(scores)
			if got, err := repo.CountByParam(ctx, param); err == nil || !strings.Contains(err.Error(), "invalid filter of Scores") {
				t.Errorf("%s: CountByParam() = %d, %v, want the error of the map filter", name, got, err)
			}
		}
	})

	t.Run("nil param", func(t *testing.T) {
		if _, err := repo.CountByParam(ctx, nil); err == nil {
			t.Error("CountByParam succeeded without a param")
		}
		if _, err := repo.SumByParam(ctx, nil, "price"); err == nil {
			t.Error("SumByParam succeeded without a param")
		}
		if _, err := repo.AvgByParam(ctx, nil, "price"); err == nil {
			t.Error("AvgByParam succeeded without a param")
		}
	})

	t.Run("nil transaction", func(t *testing.T) {
		if _, err := repo.CountByParamWithTx(ctx, nil, inGroup(group)); err == nil {
			t.Error("CountByParamWithTx succeeded without a transaction")
		}
		if _, err := repo.SumByParamWithTx(ctx, nil, inGroup(group), "price"); err == nil {
			t.Error("SumByParamWithTx succeeded without a transaction")
		}
		if _, err := repo.AvgByParamWithTx(ctx, nil, inGroup(group), "price"); err == nil {
			t.Error("AvgByParamWithTx succeeded without a transaction")
		}
	})

	t.Run("WithTx", func(t *testing.T) {
		err := client.RunTransaction(ctx, func(cx context.Context, tx *firestore.Transaction) error {
			count, err := repo.CountByParamWithTx(cx, tx, inGroup(group))
			if err != nil {
				return err
			}
			sum, err := repo.SumByParamWithTx(cx, tx, inGroup(group), "price")
			if err != nil {
				return err
			}
			avg, err := repo.AvgByParamWithTx(cx, tx, inGroup(group), "price")
			if err != nil {
				return err
			}
			if count != 2 || sum != 4 || avg == nil || *avg != 2 {
				t.Errorf("count, sum, avg = %d, %v, %v, want 2, 4, 2", count, sum, show(avg))
			}

			return nil
		})
		if err != nil {
			t.Fatalf("%+v", err)
		}
	})
}

// countedStringer counts the calls of its String.
type countedStringer struct {
	calls *int
}

func (s countedStringer) String() string {
	*s.calls++

	return "a"
}

func ptr(f float64) *float64 {
	return &f
}

func show(f *float64) interface{} {
	if f == nil {
		return nil
	}

	return *f
}
