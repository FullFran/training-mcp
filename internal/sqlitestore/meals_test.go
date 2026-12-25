package sqlitestore

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fullfran/training-mcp/internal/training"
)

const (
	eggBoiled = "usda:173424"
)

func num(v float64) *float64 { return &v }

func strp(v string) *string { return &v }

func madridService(t *testing.T) (*Store, func(string) *training.Service) {
	t.Helper()
	store, _, _ := newBodyweightService(t)
	zone, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatal(err)
	}
	return store, func(now string) *training.Service {
		instant, err := time.Parse(time.RFC3339, now)
		if err != nil {
			t.Fatal(err)
		}
		return training.NewService(store.ForUser(1), func() time.Time { return instant.In(zone) })
	}
}

func values(t *testing.T, n training.Nutrients) [5]float64 {
	t.Helper()
	var out [5]float64
	for i, name := range training.NutrientNames {
		out[i] = -1
		if v := n.Of(name); v != nil {
			out[i] = *v
		}
	}
	return out
}

func servingOf(t *testing.T, svc *training.Service, id string, amount float64, unit string) training.Nutrients {
	t.Helper()
	d, err := svc.GetFood(context.Background(), id, &training.FoodAmount{Amount: amount, Unit: unit})
	if err != nil {
		t.Fatal(err)
	}
	return d.Serving.Values
}

func logMeal(t *testing.T, svc *training.Service, in training.MealInput) training.Meal {
	t.Helper()
	r, err := svc.LogMeal(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	return r.Meal
}

func TestMealLogsOnceAndAddsUp(t *testing.T) {
	ctx := context.Background()
	store, svc, other := newBodyweightService(t)
	rice, err := svc.SearchFood(ctx, training.FoodSearch{Query: "arroz blanco cocido"})
	if err != nil || rice.ResolvedID == "" {
		t.Fatalf("rice = %+v, %v", rice, err)
	}
	in := training.MealInput{Key: "k", Type: training.MealLunch, Time: "14:30", Note: " en casa ", Items: []training.MealItemInput{
		{FoodID: rice.ResolvedID, Amount: num(150), Unit: "g"},
		{FoodID: eggBoiled, Amount: num(100), Unit: "g", Approximate: true},
	}}
	got := logMeal(t, svc, in)
	a, b := values(t, servingOf(t, svc, rice.ResolvedID, 150, "g")), values(t, servingOf(t, svc, eggBoiled, 100, "g"))
	for i, v := range values(t, got.Totals) {
		if d := v - a[i] - b[i]; d > 0.006 || d < -0.006 {
			t.Errorf("total %s = %v, want %v + %v", training.NutrientNames[i], v, a[i], b[i])
		}
	}
	if got.Date != "2026-11-22" || got.UTCOffset != "+00:00" || got.Note != "en casa" || len(got.Items) != 2 || got.Items[0].FoodID != rice.ResolvedID ||
		got.Items[0].SourceVersion == "" || got.Approximate != 1 || len(got.Incomplete) != 0 || got.UnknownPortions != 0 {
		t.Fatalf("meal = %+v", got)
	}
	before := dumpAll(t, store)
	again, err := svc.LogMeal(ctx, in)
	if err != nil || !again.Replayed || again.Meal.ID != got.ID || dumpAll(t, store) != before {
		t.Fatalf("retry = %+v, %v", again, err)
	}
	in.Items[0].Amount = num(200)
	if _, err = svc.LogMeal(ctx, in); !errors.Is(err, training.ErrIdempotencyConflict) {
		t.Fatalf("another meal under the key: %v", err)
	}
	if _, err = other.Meal(ctx, got.ID); !errors.Is(err, training.ErrNotFound) {
		t.Fatalf("another person's meal: %v", err)
	}
	if err = other.DeleteMeal(ctx, got.ID, ""); !errors.Is(err, training.ErrNotFound) {
		t.Fatalf("deleting another person's meal: %v", err)
	}
	if err = svc.DeleteMeal(ctx, got.ID, ""); err != nil {
		t.Fatal(err)
	}
	if day, err := svc.DailyNutrition(ctx, ""); err != nil || day.Logged || day.Totals.Kcal != nil {
		t.Fatalf("after deleting = %+v, %v", day, err)
	}
}

// A retry after midnight, with no date said, is the same meal.
func TestMealRetriedAfterMidnightIsTheSame(t *testing.T) {
	_, at := madridService(t)
	in := training.MealInput{Key: "k", Items: []training.MealItemInput{{Name: "tortilla"}}}
	first := logMeal(t, at("2026-11-22T22:59:00Z"), in)
	if first.Date != "2026-11-22" || first.UTCOffset != "+01:00" {
		t.Fatalf("first = %+v", first)
	}
	// 23:10 UTC is already the 23rd in Madrid.
	late := at("2026-11-22T23:10:00Z")
	if r, err := late.LogMeal(context.Background(), in); err != nil || !r.Replayed || r.Meal.Date != "2026-11-22" {
		t.Fatalf("retry = %+v, %v", r, err)
	}
	in.Key = "k2"
	if m := logMeal(t, late, in); m.Date != "2026-11-23" {
		t.Fatalf("a new one = %+v", m)
	}
}

func TestMealTimesOnClockChanges(t *testing.T) {
	ctx := context.Background()
	_, at := madridService(t)
	svc := at("2026-11-22T12:00:00Z")
	log := func(date, clock string) (training.MealResult, error) {
		return svc.LogMeal(ctx, training.MealInput{Key: date + clock, Date: date, Time: clock, Items: []training.MealItemInput{{Name: "pan"}}})
	}
	for _, tc := range []struct{ date, clock, offset string }{
		{"2026-03-29", "01:59", "+01:00"}, {"2026-03-29", "03:00", "+02:00"}, {"2026-03-29", "", "+02:00"},
		{"2026-10-25", "01:59", "+02:00"}, {"2026-10-25", "02:30", "+02:00"}, {"2026-10-25", "03:00", "+01:00"}, {"2026-10-25", "", "+01:00"},
	} {
		if r, err := log(tc.date, tc.clock); err != nil || r.Meal.UTCOffset != tc.offset {
			t.Errorf("%s %q = %s, %v; want %s", tc.date, tc.clock, r.Meal.UTCOffset, err, tc.offset)
		}
	}
	if _, err := log("2026-03-29", "02:30"); !errors.Is(err, training.ErrValidation) || !strings.Contains(err.Error(), "skipped") {
		t.Errorf("a time that never was: %v", err)
	}
	for _, bad := range [][2]string{{"2026-11-23", ""}, {"2026-02-30", ""}, {"2026-11-01", "24:00"}, {"2026-11-01", "9:00"}} {
		if _, err := log(bad[0], bad[1]); !errors.Is(err, training.ErrValidation) {
			t.Errorf("%v: %v", bad, err)
		}
	}
	// Both change days are one day each in a range.
	h, err := svc.NutritionHistory(ctx, "2026-10-24", "2026-10-26")
	if err != nil || len(h.Days) != 1 || h.Days[0].Count != 4 || !reflect.DeepEqual(h.Missing, []string{"2026-10-24", "2026-10-26"}) {
		t.Fatalf("history = %+v, %v", h, err)
	}
}

func TestMealItemsRefuseWhatDoesNotAddUp(t *testing.T) {
	ctx := context.Background()
	store, svc, _ := newBodyweightService(t)
	good := training.MealItemInput{FoodID: eggBoiled, Amount: num(100), Unit: "g"}
	before := dumpAll(t, store)
	for name, tc := range map[string]struct {
		item training.MealItemInput
		want error
	}{
		"millilitres of a weighed food": {training.MealItemInput{FoodID: eggBoiled, Amount: num(100), Unit: "ml"}, training.ErrValidation},
		"no such portion":               {training.MealItemInput{FoodID: eggBoiled, Amount: num(1), Unit: "cazo"}, training.ErrValidation},
		"amount without unit":           {training.MealItemInput{FoodID: eggBoiled, Amount: num(1)}, training.ErrValidation},
		"unit without amount":           {training.MealItemInput{FoodID: eggBoiled, Unit: "g"}, training.ErrValidation},
		"nothing of it":                 {training.MealItemInput{FoodID: eggBoiled, Amount: num(0), Unit: "g"}, training.ErrValidation},
		"no such food":                  {training.MealItemInput{FoodID: "own:99", Amount: num(1), Unit: "g"}, training.ErrNotFound},
		"food with its own values":      {training.MealItemInput{FoodID: eggBoiled, Values: training.Nutrients{Kcal: num(1)}}, training.ErrValidation},
		"no name":                       {training.MealItemInput{}, training.ErrValidation},
		"values from nowhere":           {training.MealItemInput{Name: "x", Values: training.Nutrients{Kcal: num(100)}}, training.ErrValidation},
		"negative":                      {training.MealItemInput{Name: "x", Values: training.Nutrients{Fat: num(-1)}, Source: "carta"}, training.ErrValidation},
		"heavier than it is":            {training.MealItemInput{Name: "x", Amount: num(50), Unit: "g", Values: training.Nutrients{Fat: num(60)}, Source: "carta"}, training.ErrValidation},
		"kJ":                            {training.MealItemInput{Name: "x", Amount: num(50), Unit: "g", Values: training.Nutrients{Kcal: num(900)}, Source: "carta"}, training.ErrValidation},
	} {
		// The good item goes first: a refused one leaves nothing behind.
		_, err := svc.LogMeal(ctx, training.MealInput{Key: name, Items: []training.MealItemInput{good, tc.item}})
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if after := dumpAll(t, store); after != before {
		t.Fatalf("a refused meal left rows:\n%s", after)
	}
}

func TestFailedMealWritesLeaveNothing(t *testing.T) {
	ctx := context.Background()
	store, svc, _ := newBodyweightService(t)
	m := logMeal(t, svc, training.MealInput{Key: "a", Items: []training.MealItemInput{{Name: "pan"}, {Name: "queso"}}})
	user := store.ForUser(1).(*userStore)
	user.failpoint = func(string) error { return errors.New("disk full") }
	broken := training.NewService(user, func() time.Time { return time.Date(2026, 11, 22, 21, 0, 0, 0, time.UTC) })
	before := dumpAll(t, store)
	if _, err := broken.LogMeal(ctx, training.MealInput{Key: "b", Items: []training.MealItemInput{{Name: "x"}, {Name: "y"}}}); err == nil {
		t.Fatal("logged")
	}
	if _, err := broken.UpdateMeal(ctx, training.MealUpdate{Key: "c", ID: m.ID, Note: strp("n"), RemoveItems: []int64{m.Items[0].ID}, AddItems: []training.MealItemInput{{Name: "z"}}}); err == nil {
		t.Fatal("updated")
	}
	if after := dumpAll(t, store); after != before {
		t.Fatalf("rows left behind:\n%s", after)
	}
}

// Raw and cooked are different foods, and a meal keeps the values it was
// logged with whatever happens to the food.
func TestPastMealsSurviveCatalogueChanges(t *testing.T) {
	ctx := context.Background()
	_, svc, _ := newBodyweightService(t)
	food := training.FoodInput{Name: "arroz de casa cocido", Basis: "g", Values: training.Nutrients{Kcal: num(130), Carbs: num(28)}, Source: "etiqueta"}
	cooked, err := svc.SaveFood(ctx, food)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := svc.SaveFood(ctx, training.FoodInput{Name: "arroz de casa crudo", Basis: "g", Values: training.Nutrients{Kcal: num(360), Carbs: num(79)}, Source: "etiqueta"})
	if err != nil {
		t.Fatal(err)
	}
	m := logMeal(t, svc, training.MealInput{Key: "a", Items: []training.MealItemInput{{FoodID: cooked.ID, Amount: num(100), Unit: "g"}, {FoodID: raw.ID, Amount: num(100), Unit: "g"}}})
	if *m.Items[0].Values.Kcal != 130 || *m.Items[1].Values.Kcal != 360 || *m.Totals.Kcal != 490 {
		t.Fatalf("meal = %+v", m)
	}
	food.ID, food.Name, food.Values.Kcal = cooked.ID, "otro arroz", num(200)
	if _, err = svc.SaveFood(ctx, food); err != nil {
		t.Fatal(err)
	}
	after, err := svc.Meal(ctx, m.ID)
	if err != nil || !reflect.DeepEqual(after, m) {
		t.Fatalf("the past meal = %+v, %v\nwant %+v", after, err, m)
	}
	// Changing another item, or the note, does not bring the new values in.
	changed, err := svc.UpdateMeal(ctx, training.MealUpdate{Key: "b", ID: m.ID, Note: strp("x"), RemoveItems: []int64{m.Items[1].ID}})
	if err != nil || *changed.Meal.Totals.Kcal != 130 || changed.Meal.Items[0].Name != "arroz de casa cocido" {
		t.Fatalf("changed = %+v, %v", changed, err)
	}
	// Sending the item again does.
	changed, err = svc.UpdateMeal(ctx, training.MealUpdate{Key: "c", ID: m.ID, ChangeItems: []training.MealItemChange{{ItemID: m.Items[0].ID, MealItemInput: training.MealItemInput{FoodID: cooked.ID, Amount: num(50), Unit: "g"}}}})
	if err != nil || *changed.Meal.Totals.Kcal != 100 || changed.Meal.Items[0].ID != m.Items[0].ID {
		t.Fatalf("corrected = %+v, %v", changed, err)
	}
	// A public food the person corrected is logged as their version.
	mine, err := svc.SaveFood(ctx, training.FoodInput{Name: "mi huevo", Basis: "g", Values: training.Nutrients{Kcal: num(140)}, Source: "etiqueta", Corrects: eggBoiled})
	if err != nil {
		t.Fatal(err)
	}
	if e := logMeal(t, svc, training.MealInput{Key: "d", Items: []training.MealItemInput{{FoodID: eggBoiled, Amount: num(100), Unit: "g"}}}); e.Items[0].FoodID != mine.ID || *e.Totals.Kcal != 140 {
		t.Fatalf("corrected egg = %+v", e)
	}
}

func TestUpdateMealChangesOnlyWhatItNames(t *testing.T) {
	ctx := context.Background()
	store, svc, _ := newBodyweightService(t)
	m := logMeal(t, svc, training.MealInput{Key: "a", Type: training.MealDinner, Time: "21:00", Note: "n", Items: []training.MealItemInput{
		{Name: "pan", Values: training.Nutrients{Kcal: num(80)}, Source: "etiqueta"}, {Name: "vino"}, {Name: "queso"}}})
	up := training.MealUpdate{Key: "u", ID: m.ID, Time: strp(""), AddItems: []training.MealItemInput{{Name: "fruta"}}, RemoveItems: []int64{m.Items[1].ID}}
	r, err := svc.UpdateMeal(ctx, up)
	if err != nil {
		t.Fatal(err)
	}
	got := r.Meal
	if got.Time != "" || got.Type != training.MealDinner || got.Note != "n" || len(got.Items) != 3 || !reflect.DeepEqual(got.Items[0], m.Items[0]) || got.Items[1].ID != m.Items[2].ID || got.Items[2].Name != "fruta" {
		t.Fatalf("updated = %+v", got)
	}
	before := dumpAll(t, store)
	if r, err = svc.UpdateMeal(ctx, up); err != nil || !r.Replayed || dumpAll(t, store) != before {
		t.Fatalf("retry = %+v, %v", r, err)
	}
	for name, in := range map[string]training.MealUpdate{
		"nothing":        {},
		"no items left":  {RemoveItems: []int64{got.Items[0].ID, got.Items[1].ID, got.Items[2].ID}},
		"item gone":      {RemoveItems: []int64{m.Items[1].ID}},
		"item twice":     {RemoveItems: []int64{got.Items[0].ID}, ChangeItems: []training.MealItemChange{{ItemID: got.Items[0].ID, MealItemInput: training.MealItemInput{Name: "x"}}}},
		"type":           {Type: strp("brunch")},
		"future":         {Date: strp("2026-11-23")},
		"stale":          {Note: strp("z"), Seen: m.Version(true, nil)},
		"item of others": {RemoveItems: []int64{9999}},
	} {
		in.Key, in.ID = name, m.ID
		if _, err = svc.UpdateMeal(ctx, in); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if after := dumpAll(t, store); after != before {
		t.Fatalf("a refused change wrote:\n%s", after)
	}
}

func TestDailyTotalsSayWhatIsUnknown(t *testing.T) {
	ctx := context.Background()
	_, svc, _ := newBodyweightService(t)
	if _, err := svc.SetGoals(ctx, training.GoalsInput{Set: training.Nutrients{Kcal: num(2000), Protein: num(150)}}); err != nil {
		t.Fatal(err)
	}
	logMeal(t, svc, training.MealInput{Key: "a", Time: "20:00", Items: []training.MealItemInput{
		{Name: "menú", Values: training.Nutrients{Kcal: num(900), Carbs: num(80)}, Source: "carta", Approximate: true}}})
	day, err := svc.DailyNutrition(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if !day.Logged || *day.Remaining.Kcal != 1100 || day.Remaining.Protein != nil || day.Totals.Protein != nil || day.UnknownPortions != 1 || day.Approximate != 1 ||
		!reflect.DeepEqual(day.Incomplete, []string{"protein_g", "fat_g", "fiber_g"}) {
		t.Fatalf("day = %+v", day)
	}
	// A food whose portion nobody knows makes every total a minimum.
	logMeal(t, svc, training.MealInput{Key: "b", Time: "09:00", Items: []training.MealItemInput{{FoodID: eggBoiled}}})
	if day, err = svc.DailyNutrition(ctx, ""); err != nil || *day.Totals.Kcal != 900 || day.Remaining.Kcal != nil || len(day.Incomplete) != 5 || day.UnknownPortions != 2 || day.Meals[0].Time != "09:00" {
		t.Fatalf("day = %+v, %v", day, err)
	}
	// USDA carbohydrate counts fiber; the menu's does not.
	logMeal(t, svc, training.MealInput{Key: "c", Items: []training.MealItemInput{{FoodID: eggBoiled, Amount: num(100), Unit: "g"}}})
	if day, err = svc.DailyNutrition(ctx, ""); err != nil || !day.MixedCarbs {
		t.Fatalf("mixed carbs = %+v, %v", day, err)
	}
}

func TestNutritionHistoryTellsMissingFromZero(t *testing.T) {
	ctx := context.Background()
	_, svc, _ := newBodyweightService(t)
	for _, d := range []struct {
		date string
		v    training.Nutrients
	}{{"2026-11-17", training.Nutrients{Kcal: num(2000), Protein: num(100)}}, {"2026-11-19", training.Nutrients{Kcal: num(3000)}}, {"2026-11-22", training.Nutrients{Kcal: num(10)}}} {
		logMeal(t, svc, training.MealInput{Key: d.date, Date: d.date, Items: []training.MealItemInput{{Name: "todo", Values: d.v, Source: "etiqueta"}}})
	}
	h, err := svc.NutritionHistory(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if h.From != "2026-11-16" || h.To != "2026-11-22" || len(h.Days) != 3 || !reflect.DeepEqual(h.Missing, []string{"2026-11-16", "2026-11-18", "2026-11-20", "2026-11-21"}) ||
		*h.Average.Kcal != 2500 || *h.Average.Protein != 100 || h.Average.Fat != nil || h.AverageDays["kcal"] != 2 || h.AverageDays["protein_g"] != 1 {
		t.Fatalf("history = %+v", h)
	}
	for _, r := range [][2]string{{"2026-11-20", "2026-11-19"}, {"2026-11-20", "2026-11-23"}, {"2026-08-22", "2026-11-22"}, {"x", ""}, {"", "x"}} {
		if _, err = svc.NutritionHistory(ctx, r[0], r[1]); !errors.Is(err, training.ErrValidation) {
			t.Errorf("%v: %v", r, err)
		}
	}
	if _, err = svc.NutritionHistory(ctx, "2026-08-23", "2026-11-22"); err != nil {
		t.Errorf("92 days: %v", err)
	}
}

// Past days keep the targets they had.
func TestTargetsAreDated(t *testing.T) {
	ctx := context.Background()
	store, at := madridService(t)
	first, second, third := at("2026-11-10T12:00:00Z"), at("2026-11-15T12:00:00Z"), at("2026-11-20T12:00:00Z")
	if g, err := first.Goals(ctx); err != nil || g != nil {
		t.Fatalf("before any = %+v, %v", g, err)
	}
	if _, err := first.SetGoals(ctx, training.GoalsInput{Set: training.Nutrients{Kcal: num(2000), Protein: num(120)}}); err != nil {
		t.Fatal(err)
	}
	if g, err := second.SetGoals(ctx, training.GoalsInput{Set: training.Nutrients{Protein: num(150)}}); err != nil || *g.Kcal != 2000 || *g.Protein != 150 || g.Date != "2026-11-15" {
		t.Fatalf("second = %+v, %v", g, err)
	}
	if g, err := third.SetGoals(ctx, training.GoalsInput{Clear: []string{"kcal", "protein_g"}}); err != nil || g != nil {
		t.Fatalf("cleared = %+v, %v", g, err)
	}
	for date, want := range map[string]float64{"2026-11-09": -1, "2026-11-10": 120, "2026-11-14": 120, "2026-11-15": 150, "2026-11-19": 150, "2026-11-20": -1} {
		day, err := third.DailyNutrition(ctx, date)
		got := -1.0
		if day.Targets != nil {
			got = *day.Targets.Protein
		}
		if err != nil || got != want || day.Remaining != nil {
			t.Errorf("%s = %v, %v; want %v", date, got, err, want)
		}
	}
	before := dumpAll(t, store)
	for name, in := range map[string]training.GoalsInput{
		"nothing": {}, "zero": {Set: training.Nutrients{Kcal: num(0)}}, "too much": {Set: training.Nutrients{Fat: num(1e9)}}, "unknown": {Clear: []string{"sal"}},
		"set and clear": {Set: training.Nutrients{Fat: num(1)}, Clear: []string{"fat_g"}},
		"stale":         {Set: training.Nutrients{Kcal: num(1900)}, Was: &training.Nutrients{Kcal: num(2000)}},
	} {
		if _, err := third.SetGoals(ctx, in); !errors.Is(err, training.ErrValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if dumpAll(t, store) != before {
		t.Error("a refused target was stored")
	}
}

func TestMealTablesRefuseBadRows(t *testing.T) {
	store, _, _ := newBodyweightService(t)
	meal := `INSERT INTO meals(user_id,date,time,utc_offset,type,created_at,updated_at) VALUES `
	item := `INSERT INTO meal_items(user_id,meal_id,name,amount,unit,kcal,carbs_include_fiber,approximate) VALUES `
	if _, err := store.db.Exec(meal + `(1,'2026-01-01','','+01:00','','x','x')`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(item + `(1,1,'a',NULL,'',NULL,0,0)`); err != nil {
		t.Fatal(err)
	}
	for name, sql := range map[string]string{
		"unknown user": meal + `(9,'2026-01-01','','+01:00','','x','x')`,
		"date":         meal + `(1,'hoy','','+01:00','','x','x')`,
		"time":         meal + `(1,'2026-01-01','9:00','+01:00','','x','x')`,
		"offset":       meal + `(1,'2026-01-01','','Z','','x','x')`,
		"type":         meal + `(1,'2026-01-01','','+01:00','brunch','x','x')`,
		"no meal":      item + `(1,99,'a',NULL,'',NULL,0,0)`,
		"no name":      item + `(1,1,'',NULL,'',NULL,0,0)`,
		"no unit":      item + `(1,1,'a',2,'',NULL,0,0)`,
		"negative":     item + `(1,1,'a',NULL,'',-1,0,0)`,
		"zero target":  `INSERT INTO nutrition_goals(user_id,date,kcal,updated_at) VALUES (1,'2026-01-01',0,'x')`,
	} {
		if _, err := store.db.Exec(sql); err == nil {
			t.Errorf("%s was stored", name)
		}
	}
}

// Of two changes made at once from the same targets, one is refused: neither
// overwrites the other unseen.
func TestConcurrentTargetChangesDoNotOverwrite(t *testing.T) {
	ctx := context.Background()
	_, svc, _ := newBodyweightService(t)
	for i := range 60 {
		base := float64(1000 + 10*i)
		if _, err := svc.SetGoals(ctx, training.GoalsInput{Set: training.Nutrients{Kcal: num(base)}}); err != nil {
			t.Fatal(err)
		}
		start, errs := make(chan struct{}), make([]error, 2)
		var wg sync.WaitGroup
		for n := range errs {
			wg.Go(func() {
				<-start
				_, errs[n] = svc.SetGoals(ctx, training.GoalsInput{Set: training.Nutrients{Kcal: num(base + 1 + float64(n))}, Was: &training.Nutrients{Kcal: num(base)}})
			})
		}
		close(start)
		wg.Wait()
		won := 0
		if errs[0] != nil {
			won = 1
		}
		if errs[won] != nil || !errors.Is(errs[1-won], training.ErrValidation) {
			t.Fatalf("round %d: errors = %v", i, errs)
		}
		if g, err := svc.Goals(ctx); err != nil || *g.Kcal != base+1+float64(won) {
			t.Fatalf("round %d: goals = %+v, %v", i, g, err)
		}
	}
}
