package sqlitestore

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/fullfran/training-mcp/internal/training"
)

func fold(site string, values ...float64) training.BodySiteInput {
	return training.BodySiteInput{Kind: "skinfold", Site: site, Unit: "mm", Values: values}
}

func girth(site, side string, values ...float64) training.BodySiteInput {
	return training.BodySiteInput{Kind: "circumference", Site: site, Side: side, Unit: "cm", Values: values}
}

func used(name string, value float64) training.BodyReadingUsed {
	return training.BodyReadingUsed{Name: name, Value: value}
}

func logBody(t *testing.T, svc *training.Service, in training.BodyLogInput) training.BodyLogResult {
	t.Helper()
	out, err := svc.LogBodyMeasurements(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func bodyHistory(t *testing.T, svc *training.Service, from, to string) training.BodyHistory {
	t.Helper()
	h, err := svc.BodyMeasurements(context.Background(), from, to)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func siteOf(e training.BodyEntry, key string) *training.BodySite {
	for i := range e.Sites {
		if e.Sites[i].Key() == key {
			return &e.Sites[i]
		}
	}
	return nil
}

func trendOf(h training.BodyHistory, measure string) *training.BodyTrend {
	for i := range h.Trends {
		if h.Trends[i].Measure == measure {
			return &h.Trends[i]
		}
	}
	return nil
}

func TestWeightFoldsAndGirthsInSeparateMessagesAreOneRecordAcrossARestart(t *testing.T) {
	ctx := context.Background()
	path := freshDB(t)
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	clock := func() time.Time { return time.Date(2026, 11, 22, 9, 0, 0, 0, time.UTC) }
	svc := training.NewService(store.ForUser(1), clock)
	if _, err = svc.LogBodyweight(ctx, training.BodyweightInput{Weight: 80, Unit: "kg"}); err != nil {
		t.Fatal(err)
	}
	fasted := true
	first := logBody(t, svc, training.BodyLogInput{Key: "a", Context: training.BodyContext{Fasted: &fasted, Note: "en ayunas"}, Sites: []training.BodySiteInput{fold("pectoral", 8, 10, 9), fold("abdominal", 17, 18)}})
	second := logBody(t, svc, training.BodyLogInput{Key: "b", Context: training.BodyContext{Device: "cinta"}, Sites: []training.BodySiteInput{fold("anterior_thigh", 12), girth("relaxed_arm", "left", 34.5), girth("flexed_arm", "left", 37)}})
	third := logBody(t, svc, training.BodyLogInput{Key: "c", AssessmentID: first.Assessment.ID, Sites: []training.BodySiteInput{fold("pectoral", 20)}})
	if !first.Created || second.Created || third.Created || second.Assessment.ID != first.Assessment.ID {
		t.Fatalf("created %v %v %v, ids %d and %d; want one assessment", first.Created, second.Created, third.Created, first.Assessment.ID, second.Assessment.ID)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}

	if store, err = Open(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	h := bodyHistory(t, training.NewService(store.ForUser(1), clock), "", "")
	if len(h.Entries) != 1 {
		t.Fatalf("%d entries, want 1", len(h.Entries))
	}
	e := h.Entries[0]
	if e.Date != "2026-11-22" || e.WeightKG == nil || *e.WeightKG != 80 || e.Fasted == nil || !*e.Fasted || e.Device != "cinta" || e.Note != "en ayunas" || len(e.Sites) != 5 {
		t.Fatalf("entry = %+v", e)
	}
	pectoral := siteOf(e, "skinfold.pectoral")
	if !reflect.DeepEqual(pectoral.Values, []float64{8, 10, 9, 20}) || pectoral.Median != 9.5 || pectoral.Unit != "mm" {
		t.Fatalf("pectoral = %+v, want every reading and the median 9.5 mm", pectoral)
	}
	// 9.5 + 17.5 + 12
	if !e.Sum3.Available || e.Sum3.MM != 39 {
		t.Fatalf("sum = %+v, want 39", e.Sum3)
	}
	if siteOf(e, "circumference.relaxed_arm.left").Median != 34.5 || siteOf(e, "circumference.flexed_arm.left").Median != 37 {
		t.Fatalf("arm states were mixed: %+v", e.Sites)
	}
}

func TestRetryingAMeasurementStoresNothingNewButIntentionalRepeatsDo(t *testing.T) {
	ctx := context.Background()
	store, svc, _ := newBodyweightService(t)
	in := training.BodyLogInput{Key: "k", Sites: []training.BodySiteInput{fold("triceps", 11)}}
	first := logBody(t, svc, in)
	before := dumpAll(t, store)
	again := logBody(t, svc, in)
	if !again.Replayed || again.Assessment.ID != first.Assessment.ID || dumpAll(t, store) != before {
		t.Fatalf("retry = %+v and the rows changed", again)
	}
	other := in
	other.Sites = []training.BodySiteInput{fold("triceps", 12)}
	if _, err := svc.LogBodyMeasurements(ctx, other); !errors.Is(err, training.ErrIdempotencyConflict) {
		t.Fatalf("a reused key = %v, want a conflict", err)
	}
	in.Key = "k2"
	if got := logBody(t, svc, in).Assessment.Sites[0].Values; !reflect.DeepEqual(got, []float64{11, 11}) {
		t.Fatalf("an intentional repeat = %v, want both readings", got)
	}
}

func TestTwoAssessmentsOnADateNeedAnIDToAddTo(t *testing.T) {
	ctx := context.Background()
	store, svc, _ := newBodyweightService(t)
	one := logBody(t, svc, training.BodyLogInput{Key: "1", Date: "2026-11-20", Sites: []training.BodySiteInput{fold("triceps", 11)}})
	two := logBody(t, svc, training.BodyLogInput{Key: "2", Date: "2026-11-20", NewAssessment: true, Sites: []training.BodySiteInput{fold("triceps", 13)}})
	if !two.Created || one.Assessment.ID == two.Assessment.ID {
		t.Fatalf("second assessment = %+v", two)
	}
	before := dumpAll(t, store)
	_, err := svc.LogBodyMeasurements(ctx, training.BodyLogInput{Key: "3", Date: "2026-11-20", Sites: []training.BodySiteInput{girth("navel", "", 80)}})
	if !errors.Is(err, training.ErrValidation) || !strings.Contains(err.Error(), "several assessments (1, 2)") {
		t.Fatalf("ambiguous date = %v", err)
	}
	_, err = svc.LogBodyMeasurements(ctx, training.BodyLogInput{Key: "4", AssessmentID: one.Assessment.ID, Date: "2026-11-21", Sites: []training.BodySiteInput{girth("navel", "", 80)}})
	if !errors.Is(err, training.ErrValidation) {
		t.Fatalf("an id of another date = %v", err)
	}
	if after := dumpAll(t, store); after != before {
		t.Fatal("a refused log changed rows, its key included")
	}
	got := logBody(t, svc, training.BodyLogInput{Key: "5", AssessmentID: two.Assessment.ID, Sites: []training.BodySiteInput{girth("navel", "", 80)}})
	if len(got.Assessment.Sites) != 2 || len(bodyHistory(t, svc, "", "").Entries[0].Sites) != 1 {
		t.Fatal("the reading did not go only to the assessment named")
	}
}

func TestADifferentContextIsNotOverwritten(t *testing.T) {
	ctx := context.Background()
	_, svc, _ := newBodyweightService(t)
	logBody(t, svc, training.BodyLogInput{Key: "1", Context: training.BodyContext{Device: "Harpenden"}, Sites: []training.BodySiteInput{fold("triceps", 11)}})
	_, err := svc.LogBodyMeasurements(ctx, training.BodyLogInput{Key: "2", Context: training.BodyContext{Device: "Slim Guide"}, Sites: []training.BodySiteInput{fold("triceps", 12)}})
	if !errors.Is(err, training.ErrValidation) || !strings.Contains(err.Error(), "new_assessment") {
		t.Fatalf("err = %v", err)
	}
	if e := bodyHistory(t, svc, "", "").Entries; len(e) != 1 || e[0].Device != "Harpenden" || len(e[0].Sites[0].Values) != 1 {
		t.Fatalf("entries = %+v", e)
	}
}

func TestCorrectingOneSiteKeepsTheOthersAndMarksItsEstimatesStale(t *testing.T) {
	ctx := context.Background()
	store, svc, _ := newBodyweightService(t)
	if _, err := svc.LogBodyweight(ctx, training.BodyweightInput{Weight: 80, Unit: "kg"}); err != nil {
		t.Fatal(err)
	}
	id := logBody(t, svc, training.BodyLogInput{Key: "1", Sites: []training.BodySiteInput{fold("pectoral", 9), fold("abdominal", 17), fold("anterior_thigh", 12), girth("neck", "", 38)}}).Assessment.ID
	save := func(metric, method string, from ...training.BodyReadingUsed) training.BodyEstimate {
		t.Helper()
		e, err := svc.SaveBodyEstimate(ctx, training.BodyEstimateInput{AssessmentID: id, Metric: metric, Value: 12, Method: method, FormulaVersion: "v1", Provenance: "test", FromReadings: from,
			OtherInputs: []training.BodyInput{{Name: "age", Value: 30, Unit: "years"}}})
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	jp := save("body_fat_pct", "jackson_pollock_3_siri", used("skinfold.pectoral", 9), used("skinfold.abdominal", 17), used("skinfold.anterior_thigh", 12))
	save("body_fat_pct", "us_navy", used("circumference.neck", 38))
	save("fat_mass", "jackson_pollock_3_siri", used("skinfold.pectoral", 9), used("weight", 80))
	if len(jp.Inputs) != 4 || jp.Inputs[0].Value != 9 || !jp.Inputs[0].Observed || jp.Inputs[3].Observed || jp.Unit != "%" {
		t.Fatalf("inputs = %+v", jp)
	}
	stale := func() (out []bool) {
		for _, e := range bodyHistory(t, svc, "", "").Entries[0].Estimates {
			out = append(out, e.Stale)
		}
		return out
	}
	if got := stale(); !reflect.DeepEqual(got, []bool{false, false, false}) {
		t.Fatalf("fresh estimates stale = %v", got)
	}
	if _, err := svc.CorrectBodyMeasurements(ctx, id, training.BodyCorrection{Sites: []training.BodySiteInput{fold("abdominal", 18, 19)}}); err != nil {
		t.Fatal(err)
	}
	e := bodyHistory(t, svc, "", "").Entries[0]
	if siteOf(e, "skinfold.abdominal").Median != 18.5 || siteOf(e, "skinfold.pectoral").Median != 9 || siteOf(e, "circumference.neck").Median != 38 {
		t.Fatalf("sites after correcting = %+v", e.Sites)
	}
	if got := stale(); !reflect.DeepEqual(got, []bool{true, false, false}) {
		t.Fatalf("stale = %v, want only the estimate that used the abdominal fold", got)
	}
	if trendOf(bodyHistory(t, svc, "", ""), "estimate.body_fat_pct.jackson_pollock_3_siri.v1") != nil {
		t.Fatal("a stale estimate is in the trends")
	}
	// The day's weight is an input too.
	if _, err := svc.LogBodyweight(ctx, training.BodyweightInput{Weight: 81, Unit: "kg"}); err != nil {
		t.Fatal(err)
	}
	if got := stale(); !reflect.DeepEqual(got, []bool{true, false, true}) {
		t.Fatalf("stale after a new weight = %v", got)
	}
	// Removing a site leaves it missing.
	if _, err := svc.CorrectBodyMeasurements(ctx, id, training.BodyCorrection{Sites: []training.BodySiteInput{fold("pectoral")}}); err != nil {
		t.Fatal(err)
	}
	if e = bodyHistory(t, svc, "", "").Entries[0]; siteOf(e, "skinfold.pectoral") != nil || e.Sum3.Available || !reflect.DeepEqual(e.Sum3.Missing, []string{"pectoral"}) || e.Sum3.MM != 0 {
		t.Fatalf("after removing: %+v", e)
	}
	before := dumpAll(t, store)
	if _, err := svc.CorrectBodyMeasurements(ctx, id, training.BodyCorrection{Sites: []training.BodySiteInput{fold("abdominal", 1), fold("triceps")}}); !errors.Is(err, training.ErrNotFound) {
		t.Fatalf("removing a site that is not there = %v", err)
	}
	if dumpAll(t, store) != before {
		t.Fatal("a refused correction changed rows")
	}
}

func TestBodyHistoryComparesYearsWithoutCarryingValuesForward(t *testing.T) {
	ctx := context.Background()
	_, svc, _ := newBodyweightService(t)
	if _, err := svc.LogBodyweight(ctx, training.BodyweightInput{Date: "2023-05-01", Weight: 90, Unit: "kg"}); err != nil {
		t.Fatal(err)
	}
	logBody(t, svc, training.BodyLogInput{Key: "1", Date: "2023-05-01", Sites: []training.BodySiteInput{fold("pectoral", 15), fold("abdominal", 30), fold("anterior_thigh", 20), girth("navel", "", 95)}})
	logBody(t, svc, training.BodyLogInput{Key: "2", Date: "2025-05-01", Sites: []training.BodySiteInput{fold("pectoral", 12)}})
	logBody(t, svc, training.BodyLogInput{Key: "3", Date: "2026-05-01", Sites: []training.BodySiteInput{fold("pectoral", 9), fold("abdominal", 17), fold("anterior_thigh", 12)}})
	h := bodyHistory(t, svc, "2023-05-01", "2026-05-01")
	if len(h.Entries) != 3 || h.Entries[1].WeightKG != nil || h.Entries[2].WeightKG != nil || h.Entries[1].Sum3.Available || len(h.Entries[1].Sites) != 1 {
		t.Fatalf("entries = %+v, want the partial one with nothing carried over", h.Entries)
	}
	sum, navel := trendOf(h, training.Sum3Measure), trendOf(h, "circumference.navel")
	if sum == nil || sum.Count != 2 || sum.First.Value != 65 || sum.Last.Value != 38 || sum.Change != -27 {
		t.Fatalf("sum trend = %+v", sum)
	}
	if p := trendOf(h, "skinfold.pectoral"); p.Count != 3 || p.Change != -6 || navel.Count != 1 || navel.Change != 0 {
		t.Fatalf("pectoral %+v, navel %+v", p, navel)
	}
	if h = bodyHistory(t, svc, "2024-01-01", "2025-12-31"); len(h.Entries) != 1 {
		t.Fatalf("range = %+v", h.Entries)
	}
}

func TestTheSumNeverMixesSides(t *testing.T) {
	_, svc, _ := newBodyweightService(t)
	right := fold("pectoral", 9)
	right.Side = "right"
	logBody(t, svc, training.BodyLogInput{Key: "1", Sites: []training.BodySiteInput{right, fold("abdominal", 17), fold("anterior_thigh", 12)}})
	if sum := bodyHistory(t, svc, "", "").Entries[0].Sum3; sum.Available || !reflect.DeepEqual(sum.Missing, []string{"pectoral"}) {
		t.Fatalf("sum = %+v", sum)
	}
}

func TestBodyMeasurementsRefuseWrongUnitsAndValues(t *testing.T) {
	ctx := context.Background()
	store, svc, _ := newBodyweightService(t)
	before := dumpAll(t, store)
	cm := fold("triceps", 11)
	cm.Unit = "cm"
	mm := girth("navel", "", 80)
	mm.Unit = "mm"
	side := fold("triceps", 11)
	side.Side = "both"
	for name, tc := range map[string]struct {
		in   training.BodyLogInput
		want string
	}{
		"fold in cm":      {training.BodyLogInput{Key: "k", Sites: []training.BodySiteInput{cm}}, "skinfold unit must be mm"},
		"girth in mm":     {training.BodyLogInput{Key: "k", Sites: []training.BodySiteInput{mm}}, "circumference unit must be cm"},
		"site of other":   {training.BodyLogInput{Key: "k", Sites: []training.BodySiteInput{fold("navel", 11)}}, "skinfold site must be one of"},
		"side":            {training.BodyLogInput{Key: "k", Sites: []training.BodySiteInput{side}}, "side must be left or right"},
		"too thick":       {training.BodyLogInput{Key: "k", Sites: []training.BodySiteInput{fold("triceps", 151)}}, "between 1 and 150 mm"},
		"no values":       {training.BodyLogInput{Key: "k", Sites: []training.BodySiteInput{fold("triceps")}}, "at least one value"},
		"repeated site":   {training.BodyLogInput{Key: "k", Sites: []training.BodySiteInput{fold("triceps", 11), fold("triceps", 12)}}, "is repeated"},
		"nothing":         {training.BodyLogInput{Key: "k"}, "at least one reading"},
		"no key":          {training.BodyLogInput{Sites: []training.BodySiteInput{fold("triceps", 11)}}, "idempotency_key"},
		"bad date":        {training.BodyLogInput{Key: "k", Date: "22/11/2026", Sites: []training.BodySiteInput{fold("triceps", 11)}}, "date must be"},
		"bad time":        {training.BodyLogInput{Key: "k", Context: training.BodyContext{Time: "9:5"}, Sites: []training.BodySiteInput{fold("triceps", 11)}}, "HH:MM"},
		"too many values": {training.BodyLogInput{Key: "k", Sites: []training.BodySiteInput{fold("triceps", 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11)}}, "at most 10"},
	} {
		if _, err := svc.LogBodyMeasurements(ctx, tc.in); !errors.Is(err, training.ErrValidation) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
	if dumpAll(t, store) != before {
		t.Fatal("a refused record changed rows")
	}
}

func TestEstimatesKeepMethodsApartAndNeedTheirInputs(t *testing.T) {
	ctx := context.Background()
	_, svc, _ := newBodyweightService(t)
	id := logBody(t, svc, training.BodyLogInput{Key: "1", Sites: []training.BodySiteInput{fold("pectoral", 9), girth("neck", "", 38)}}).Assessment.ID
	base := training.BodyEstimateInput{AssessmentID: id, Metric: "body_fat_pct", Value: 12, Method: "us_navy", FormulaVersion: "v1", FromReadings: []training.BodyReadingUsed{used("circumference.neck", 38)}}
	for name, tc := range map[string]struct {
		change func(*training.BodyEstimateInput)
		want   string
	}{
		"muscle from navy": {func(e *training.BodyEstimateInput) { e.Metric = "skeletal_muscle_mass" }, "fat-free mass is not skeletal muscle"},
		"fat from lee":     {func(e *training.BodyEstimateInput) { e.Method = "lee" }, "lee estimates only"},
		"missing reading": {func(e *training.BodyEstimateInput) {
			e.FromReadings = []training.BodyReadingUsed{used("skinfold.abdominal", 17)}
		}, "missing inputs are not filled in"},
		"changed reading": {func(e *training.BodyEstimateInput) {
			e.FromReadings = []training.BodyReadingUsed{used("circumference.neck", 37)}
		}, "is now 38 cm, not 37"},
		"missing weight":     {func(e *training.BodyEstimateInput) { e.FromReadings = []training.BodyReadingUsed{used("weight", 80)} }, "missing inputs are not filled in"},
		"no readings":        {func(e *training.BodyEstimateInput) { e.FromReadings = nil }, "from_readings"},
		"no version":         {func(e *training.BodyEstimateInput) { e.FormulaVersion = " " }, "formula_version"},
		"device, no source":  {func(e *training.BodyEstimateInput) { e.Method = "device" }, "provenance is required"},
		"impossible percent": {func(e *training.BodyEstimateInput) { e.Value = 120 }, "between 1 and 80"},
	} {
		in := base
		tc.change(&in)
		if _, err := svc.SaveBodyEstimate(ctx, in); !errors.Is(err, training.ErrValidation) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
	first, err := svc.SaveBodyEstimate(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	base.Value = 13
	again, err := svc.SaveBodyEstimate(ctx, base)
	if err != nil || again.ID != first.ID {
		t.Fatalf("saving again = %+v, %v; want the same estimate replaced", again, err)
	}
	base.FormulaVersion = "v2"
	if _, err = svc.SaveBodyEstimate(ctx, base); err != nil {
		t.Fatal(err)
	}
	if got := bodyHistory(t, svc, "", "").Entries[0].Estimates; len(got) != 2 || got[0].Value != 13 {
		t.Fatalf("estimates = %+v", got)
	}
	if err = svc.DeleteBodyMeasurements(ctx, id, first.ID); err != nil {
		t.Fatal(err)
	}
	if e := bodyHistory(t, svc, "", "").Entries[0]; len(e.Estimates) != 1 || len(e.Sites) != 2 {
		t.Fatalf("after deleting one estimate: %+v", e)
	}
	if err = svc.DeleteBodyMeasurements(ctx, id, 0); err != nil {
		t.Fatal(err)
	}
	if got := bodyHistory(t, svc, "", "").Entries; len(got) != 0 {
		t.Fatalf("after deleting: %+v", got)
	}
}

func TestAFailedMeasurementLogStoresNothing(t *testing.T) {
	store, _, _ := newBodyweightService(t)
	user := store.ForUser(1).(*userStore)
	user.failpoint = func(string) error { return errors.New("disk full") }
	before := dumpAll(t, store)
	svc := training.NewService(user, time.Now)
	if _, err := svc.LogBodyMeasurements(context.Background(), training.BodyLogInput{Key: "k", Sites: []training.BodySiteInput{fold("triceps", 11)}}); err == nil {
		t.Fatal("no error")
	}
	if dumpAll(t, store) != before {
		t.Fatal("a failed log left rows")
	}
}

func TestMigration035AddsEmptyTablesAndKeepsBodyweight(t *testing.T) {
	path := t.TempDir() + "/training.db"
	db := migrateTo(t, path, 34)
	if _, err := db.Exec(`INSERT INTO bodyweight(user_id,date,weight_kg,note,created_at,updated_at) VALUES (1,'2026-11-12',80.5,'ayunas','a','b')`); err != nil {
		t.Fatal(err)
	}
	before := dumpQuery(t, db, `SELECT * FROM bodyweight`)
	db.Close()
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if after := dumpQuery(t, store.db, `SELECT * FROM bodyweight`); after != before {
		t.Fatalf("bodyweight changed:\n%s\n%s", before, after)
	}
	for _, table := range []string{"body_assessments", "body_readings", "body_estimates"} {
		if rows := dumpQuery(t, store.db, `SELECT * FROM `+table); rows != "" {
			t.Fatalf("%s is not empty: %s", table, rows)
		}
	}
}

func TestAKeyReusedForAnotherDateIsRefused(t *testing.T) {
	ctx := context.Background()
	_, svc, _ := newBodyweightService(t)
	in := training.BodyLogInput{Key: "k", Date: "2026-06-02", Sites: []training.BodySiteInput{fold("triceps", 10)}}
	logBody(t, svc, in)
	if again := logBody(t, svc, in); !again.Replayed {
		t.Fatalf("the same request = %+v, want a replay", again)
	}
	in.Date = "2026-06-03"
	if _, err := svc.LogBodyMeasurements(ctx, in); !errors.Is(err, training.ErrIdempotencyConflict) {
		t.Fatalf("another date = %v, want a conflict", err)
	}
	// A date nobody gave is not part of the request: a retry after midnight.
	in = training.BodyLogInput{Key: "k2", Date: "2026-06-04", DateAssumed: true, Sites: in.Sites}
	first := logBody(t, svc, in)
	in.Date = "2026-06-05"
	if again := logBody(t, svc, in); !again.Replayed || again.Assessment.ID != first.Assessment.ID {
		t.Fatalf("a retry after midnight = %+v", again)
	}
}

func TestADeletedAssessmentsIDIsNeverGivenToAnother(t *testing.T) {
	ctx := context.Background()
	_, svc, _ := newBodyweightService(t)
	gone := logBody(t, svc, training.BodyLogInput{Key: "a", Date: "2026-06-02", Sites: []training.BodySiteInput{fold("triceps", 10)}}).Assessment.ID
	if err := svc.DeleteBodyMeasurements(ctx, gone, 0); err != nil {
		t.Fatal(err)
	}
	if next := logBody(t, svc, training.BodyLogInput{Key: "b", Date: "2026-06-09", Sites: []training.BodySiteInput{fold("triceps", 10)}}).Assessment.ID; next == gone {
		t.Fatalf("assessment %d was given to another", gone)
	}
	if _, err := svc.LogBodyMeasurements(ctx, training.BodyLogInput{Key: "c", AssessmentID: gone, Sites: []training.BodySiteInput{fold("chest", 90)}}); err == nil {
		t.Fatal("a message to the deleted assessment was stored")
	}
}

func TestTrendsCoverAssessmentsTheHistoryLeavesOut(t *testing.T) {
	_, svc, _ := newBodyweightService(t)
	day := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range training.MaxBodyHistory + 2 {
		value := 10.0
		if i == 0 {
			value = 30
		}
		date := day.AddDate(0, 0, i).Format("2006-01-02")
		logBody(t, svc, training.BodyLogInput{Key: date, Date: date, Sites: []training.BodySiteInput{fold("triceps", value)}})
	}
	h := bodyHistory(t, svc, "2024-01-01", "2024-12-31")
	if !h.Truncated || len(h.Entries) != training.MaxBodyHistory || h.Entries[0].Date != "2024-01-03" {
		t.Fatalf("truncated = %v, %d entries from %s", h.Truncated, len(h.Entries), h.Entries[0].Date)
	}
	if tr := trendOf(h, "skinfold.triceps"); tr == nil || tr.First.Value != 30 || tr.Change != -20 || tr.Count != training.MaxBodyHistory+2 {
		t.Fatalf("trend = %+v", tr)
	}
}

func TestACorrectionNamesTheSideAndNoDateIsInTheFuture(t *testing.T) {
	ctx := context.Background()
	store, svc, _ := newBodyweightService(t)
	right := fold("triceps", 10)
	right.Side = "right"
	id := logBody(t, svc, training.BodyLogInput{Key: "a", Sites: []training.BodySiteInput{right}}).Assessment.ID
	before := dumpAll(t, store)
	if _, err := svc.CorrectBodyMeasurements(ctx, id, training.BodyCorrection{Sites: []training.BodySiteInput{fold("triceps", 12)}}); !errors.Is(err, training.ErrValidation) || !strings.Contains(err.Error(), "say which side") {
		t.Fatalf("correcting without the side = %v", err)
	}
	future := "2999-01-01"
	if _, err := svc.CorrectBodyMeasurements(ctx, id, training.BodyCorrection{BodyPatch: training.BodyPatch{Date: &future}}); !errors.Is(err, training.ErrValidation) {
		t.Fatalf("moving to the future = %v", err)
	}
	if _, err := svc.LogBodyMeasurements(ctx, training.BodyLogInput{Key: "b", Date: future, Sites: []training.BodySiteInput{right}}); !errors.Is(err, training.ErrValidation) {
		t.Fatalf("logging in the future = %v", err)
	}
	if dumpAll(t, store) != before {
		t.Fatal("a refused write changed rows")
	}
}
