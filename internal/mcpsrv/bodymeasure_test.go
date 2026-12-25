package mcpsrv

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/fullfran/training-mcp/internal/training"
)

func readingArg(kind, site, unit string, values ...float64) map[string]any {
	return map[string]any{"kind": kind, "site": site, "unit": unit, "values": values}
}

func measuresOf(t *testing.T, w isolationWorld) BodyMeasurementHistoryOut {
	t.Helper()
	var out BodyMeasurementHistoryOut
	decode(t, call(t, w.owner, "body_measurement_history", map[string]any{}), &out)
	return out
}

func setMode(t *testing.T, w isolationWorld, mode string) {
	t.Helper()
	if err := w.ownerService.SetApprovalMode(context.Background(), mode); err != nil {
		t.Fatal(err)
	}
}

// The acceptance journey of #150: weight, folds and girths in separate turns,
// without a workout, end up in one record.
func TestMeasurementsOverSeveralMessagesAreOneRecord(t *testing.T) {
	w := newIsolationWorld(t)
	setMode(t, w, training.ApprovalAcceptExceptDelete)
	const day = "2026-08-01"
	if r := call(t, w.owner, "log_bodyweight", map[string]any{"weight": 80, "unit": "kg", "date": day}); r.IsError {
		t.Fatal(stringContent(r))
	}
	log := func(key string, extra map[string]any, readings ...map[string]any) LogBodyMeasurementsOut {
		t.Helper()
		args := map[string]any{"idempotency_key": key, "date": day, "readings": readings}
		for k, v := range extra {
			args[k] = v
		}
		var out LogBodyMeasurementsOut
		decode(t, call(t, w.owner, "log_body_measurements", args), &out)
		return out
	}
	first := log("folds", map[string]any{"fasted": true}, readingArg("skinfold", "pectoral", "mm", 9), readingArg("skinfold", "abdominal", "mm", 17, 19), readingArg("skinfold", "anterior_thigh", "mm", 12))
	second := log("girths", nil, readingArg("circumference", "neck", "cm", 38), readingArg("circumference", "navel", "cm", 82))
	if first.Assessment == nil || second.Assessment == nil || !first.Created || second.Created || first.Assessment.ID != second.Assessment.ID {
		t.Fatalf("first = %+v, second = %+v", first, second)
	}
	retry := log("girths", nil, readingArg("circumference", "neck", "cm", 38), readingArg("circumference", "navel", "cm", 82))
	if !retry.Replayed {
		t.Fatalf("retry = %+v", retry)
	}
	h := measuresOf(t, w)
	var got *BodyEntryOut
	for i := range h.Entries {
		if h.Entries[i].Date == day {
			if got != nil {
				t.Fatal("two records of one day")
			}
			got = &h.Entries[i]
		}
	}
	if got == nil || len(got.Sites) != 5 || got.Weight == nil || *got.Weight != 80 || got.WeightUnit != "kg" || got.Fasted == nil || !got.Sum3.Available || got.Sum3.MM != 39 {
		t.Fatalf("record = %+v", got)
	}
	bad := call(t, w.owner, "log_body_measurements", map[string]any{"idempotency_key": "cm", "readings": []map[string]any{readingArg("skinfold", "triceps", "cm", 1)}})
	if !bad.IsError {
		t.Fatalf("a fold in cm was accepted: %s", answer(t, bad))
	}
}

func TestMeasurementsWaitForApprovalAndRejectionStoresNothing(t *testing.T) {
	ctx := context.Background()
	w := newIsolationWorld(t)
	setMode(t, w, training.ApprovalReviewAll)
	before := measuresOf(t, w)
	propose := func(key string) int64 {
		t.Helper()
		r := structured(t, call(t, w.owner, "log_body_measurements", map[string]any{"idempotency_key": key, "readings": []map[string]any{readingArg("skinfold", "triceps", "mm", 11)}}))
		if r["status"] != "pending" {
			t.Fatalf("status = %v", r)
		}
		if !reflect.DeepEqual(measuresOf(t, w), before) {
			t.Fatal("a pending proposal stored something")
		}
		return proposalOf(t, r)
	}
	if _, err := w.ownerService.RejectProposal(ctx, propose("no"), ""); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(measuresOf(t, w), before) {
		t.Fatal("a rejected proposal stored something")
	}
	if r := structured(t, call(t, w.owner, "delete_body_measurements", map[string]any{"assessment_id": w.ids.assessment})); r["status"] != "pending" {
		t.Fatalf("delete = %v", r)
	}
}

func TestCorrectingADeletedSiteIsADeletingAction(t *testing.T) {
	w := newIsolationWorld(t)
	setMode(t, w, training.ApprovalAcceptExceptDelete)
	correct := func(args map[string]any) any {
		t.Helper()
		args["assessment_id"] = w.ids.assessment
		return structured(t, call(t, w.owner, "correct_body_measurements", args))["status"]
	}
	if got := correct(map[string]any{"readings": []map[string]any{readingArg("skinfold", "abdominal", "mm", 20)}}); got != "accepted" {
		t.Fatalf("replacing a site = %v", got)
	}
	empty := readingArg("skinfold", "abdominal", "mm")
	empty["values"] = []float64{}
	if got := correct(map[string]any{"readings": []map[string]any{empty}}); got != "pending" {
		t.Fatalf("removing a site = %v, want pending", got)
	}
	if got := correct(map[string]any{"note": " "}); got != "pending" {
		t.Fatalf("clearing the note = %v, want pending", got)
	}
}

func TestBodyMeasurementWritesUndoExactly(t *testing.T) {
	ctx := context.Background()
	w := newIsolationWorld(t)
	setMode(t, w, training.ApprovalAcceptAll)
	seed := map[string]any{"assessment_id": w.ids.assessment, "metric": "body_fat_pct", "value": 14, "method": "us_navy", "formula_version": "v1", "from_readings": []map[string]any{{"name": "skinfold.abdominal", "value": 17.5}}}
	if r := call(t, w.owner, "save_body_estimate", seed); r.IsError {
		t.Fatal(stringContent(r))
	}
	before := measuresOf(t, w)
	for tool, args := range map[string]map[string]any{
		"log_body_measurements":     {"idempotency_key": "u", "assessment_id": w.ids.assessment, "readings": []map[string]any{readingArg("circumference", "neck", "cm", 38)}},
		"correct_body_measurements": {"assessment_id": w.ids.assessment, "readings": []map[string]any{readingArg("skinfold", "abdominal", "mm", 25)}},
		"save_body_estimate":        {"assessment_id": w.ids.assessment, "metric": "body_fat_pct", "value": 20, "method": "us_navy", "formula_version": "v1", "from_readings": []map[string]any{{"name": "skinfold.abdominal", "value": 17.5}}},
		"delete_body_measurements":  {"assessment_id": w.ids.assessment},
	} {
		result := structured(t, call(t, w.owner, tool, args))
		if result["status"] != "accepted" || reflect.DeepEqual(measuresOf(t, w), before) {
			t.Fatalf("%s changed nothing: %v", tool, result)
		}
		if _, err := w.ownerService.UndoProposal(ctx, proposalOf(t, result)); err != nil {
			t.Fatalf("undoing %s: %v", tool, err)
		}
		if after := measuresOf(t, w); !reflect.DeepEqual(after, before) {
			t.Fatalf("after undoing %s:\n%+v\nwant\n%+v", tool, after, before)
		}
	}
	// Undoing the log that created an assessment is refused once more readings hang from it.
	created := structured(t, call(t, w.owner, "log_body_measurements", map[string]any{"idempotency_key": "n1", "date": "2026-07-01", "readings": []map[string]any{readingArg("skinfold", "triceps", "mm", 11)}}))
	call(t, w.owner, "log_body_measurements", map[string]any{"idempotency_key": "n2", "date": "2026-07-01", "readings": []map[string]any{readingArg("skinfold", "triceps", "mm", 12)}})
	if _, err := w.ownerService.UndoProposal(ctx, proposalOf(t, created)); err == nil || !strings.Contains(err.Error(), "undo") {
		t.Fatalf("undoing under later readings = %v, want a refusal", err)
	}
}

// A reading taken later is another row, even with the same value: undoing the
// first log must not take it for its own.
func TestUndoingALogKeepsAnEqualLaterReading(t *testing.T) {
	w := newIsolationWorld(t)
	setMode(t, w, training.ApprovalAcceptAll)
	neck := func(key string) map[string]any {
		return map[string]any{"idempotency_key": key, "assessment_id": w.ids.assessment, "readings": []map[string]any{readingArg("circumference", "neck", "cm", 38)}}
	}
	first := structured(t, call(t, w.owner, "log_body_measurements", neck("a")))
	if r := call(t, w.owner, "correct_body_measurements", map[string]any{"assessment_id": w.ids.assessment, "readings": []map[string]any{readingArg("circumference", "neck", "cm")}}); r.IsError {
		t.Fatal(stringContent(r))
	}
	call(t, w.owner, "log_body_measurements", neck("b"))
	before := measuresOf(t, w)
	if _, err := w.ownerService.UndoProposal(context.Background(), proposalOf(t, first)); err == nil {
		t.Error("undid a log whose readings were already gone")
	}
	if after := measuresOf(t, w); !reflect.DeepEqual(after, before) {
		t.Errorf("the later reading was removed:\n%+v\nwant\n%+v", after, before)
	}
}
