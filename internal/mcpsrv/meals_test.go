package mcpsrv

import (
	"context"
	"strings"
	"testing"

	"github.com/fullfran/training-mcp/internal/training"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var ownersMeals = map[string]string{"meals": `WHERE user_id=1`, "meal_items": `WHERE user_id=1`, "nutrition_goals": `WHERE user_id=1`, "idempotency_keys": `WHERE user_id=1`}

func acceptAs(t *testing.T, w isolationWorld, user, id int64) (training.Proposal, error) {
	t.Helper()
	return w.services.ForUser(user).AcceptProposal(context.Background(), id, training.AnswerAllowOnce, w.ownerServer.Apply)
}

// "Comí 150 g de arroz cocido y 2 huevos" (#120), from the search to the totals.
func TestAMealFromSearchToTotals(t *testing.T) {
	ctx := context.Background()
	w := newIsolationWorld(t)
	var found SearchFoodOut
	decode(t, call(t, w.second, "search_food", map[string]any{"query": "huevos"}), &found)
	if found.ResolvedID != "" || len(found.Candidates) < 2 {
		t.Fatalf("huevos should need a question: %+v", found)
	}
	decode(t, call(t, w.second, "search_food", map[string]any{"query": "huevo cocido"}), &found)
	egg := found.ResolvedID
	decode(t, call(t, w.second, "search_food", map[string]any{"query": "arroz blanco cocido"}), &found)
	rice := found.ResolvedID
	var detail GetFoodOut
	decode(t, call(t, w.second, "get_food", map[string]any{"food_id": egg, "amount": 2, "unit": "large"}), &detail)

	if err := w.services.ForUser(2).SetApprovalMode(ctx, training.ApprovalReviewAll); err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"idempotency_key": "comida-1", "type": "lunch", "items": []map[string]any{
		{"food_id": rice, "amount": 150, "unit": "g"}, {"food_id": egg, "amount": 2, "unit": "large"}}}
	pending := structured(t, call(t, w.second, "log_meal", args))
	if pending["status"] != "pending" || pending["meal"] != nil || pending["day"] != nil {
		t.Fatalf("pending = %v", pending)
	}
	if again := structured(t, call(t, w.second, "log_meal", args)); again["proposal_id"] != pending["proposal_id"] {
		t.Fatalf("a retry queued another proposal: %v", again)
	}
	var day GetDailyNutritionOut
	decode(t, call(t, w.second, "get_daily_nutrition", nil), &day)
	if day.Logged || day.Totals.Kcal != nil {
		t.Fatalf("before approval = %+v", day)
	}
	if _, err := acceptAs(t, w, 2, proposalOf(t, pending)); err != nil {
		t.Fatal(err)
	}
	decode(t, call(t, w.second, "get_daily_nutrition", nil), &day)
	if !day.Logged || len(day.Meals) != 1 || len(day.Meals[0].Items) != 2 || *day.Meals[0].Items[1].Quantity != 100 || len(day.Incomplete) != 0 {
		t.Fatalf("after approval = %+v", day)
	}
	want := *detail.Serving.Values.Protein + *day.Meals[0].Items[0].Values.Protein
	if d := *day.Totals.Protein - want; d > 0.006 || d < -0.006 {
		t.Fatalf("protein = %v, want %v", *day.Totals.Protein, want)
	}
	// The key keeps a late retry from logging it again.
	if again := structured(t, call(t, w.second, "log_meal", args)); again["status"] == "pending" {
		if _, err := acceptAs(t, w, 2, proposalOf(t, again)); err != nil {
			t.Fatal(err)
		}
	}
	decode(t, call(t, w.second, "get_daily_nutrition", nil), &day)
	if len(day.Meals) != 1 {
		t.Fatalf("logged twice: %+v", day)
	}
}

func TestMealWritesUndoExactly(t *testing.T) {
	ctx := context.Background()
	w := newIsolationWorld(t)
	setMode(t, w, training.ApprovalAcceptAll)
	rows := func() string { return dumpTables(t, w.db, ownersMeals) }
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"log_meal", map[string]any{"idempotency_key": "u1", "items": []map[string]any{{"name": "pan"}, {"food_id": w.ids.food, "amount": 40, "unit": "g"}}}},
		{"update_meal", map[string]any{"idempotency_key": "u2", "meal_id": w.ids.meal, "time": "10:00", "add_items": []map[string]any{{"name": "queso"}}, "remove_items": []int64{w.ids.mealItem}}},
		{"update_meal", map[string]any{"idempotency_key": "u3", "meal_id": w.ids.meal, "change_items": []map[string]any{{"item_id": w.ids.mealItem, "name": "tostada", "kcal": 90, "source": "etiqueta"}}}},
		{"delete_meal", map[string]any{"meal_id": w.ids.meal}},
		{"set_nutrition_goals", map[string]any{"kcal": 2300, "clear": []string{"protein_g"}}},
	} {
		before := rows()
		result := structured(t, call(t, w.owner, tc.tool, tc.args))
		if result["status"] != "accepted" || rows() == before {
			t.Fatalf("%s changed nothing: %v", tc.tool, result)
		}
		if _, err := w.ownerService.UndoProposal(ctx, proposalOf(t, result)); err != nil {
			t.Fatalf("undoing %s: %v", tc.tool, err)
		}
		if after := rows(); after != before {
			t.Fatalf("after undoing %s:\n%s\nwant\n%s", tc.tool, after, before)
		}
	}
}

// By default everything applies at once except what takes something away.
func TestTakingFromAMealWaits(t *testing.T) {
	w := newIsolationWorld(t)
	setMode(t, w, training.ApprovalAcceptExceptDelete)
	id := w.ids.meal
	for i, tc := range []struct {
		tool, status string
		args         map[string]any
	}{
		{"update_meal", "accepted", map[string]any{"meal_id": id, "note": "otra", "add_items": []map[string]any{{"name": "queso"}}}},
		{"update_meal", "pending", map[string]any{"meal_id": id, "note": " "}},
		{"update_meal", "pending", map[string]any{"meal_id": id, "remove_items": []int64{w.ids.mealItem}}},
		{"delete_meal", "pending", map[string]any{"meal_id": id}},
		{"set_nutrition_goals", "accepted", map[string]any{"kcal": 2000}},
		{"set_nutrition_goals", "pending", map[string]any{"kcal": 2100, "clear": []string{"protein_g"}}},
	} {
		if tc.tool == "update_meal" {
			tc.args["idempotency_key"] = "k" + string(rune('a'+i))
		}
		if got := structured(t, call(t, w.owner, tc.tool, tc.args)); got["status"] != tc.status {
			t.Errorf("%s %v = %v, want %s", tc.tool, tc.args, got["status"], tc.status)
		}
	}
}

// A change approved late never overwrites a newer one to the same thing, and
// what was approved is what is stored.
func TestStaleMealApprovals(t *testing.T) {
	ctx := context.Background()
	w := newIsolationWorld(t)
	setMode(t, w, training.ApprovalReviewAll)
	item := func(key string, grams float64) map[string]any {
		return map[string]any{"idempotency_key": key, "meal_id": w.ids.meal, "change_items": []map[string]any{{"item_id": w.ids.mealItem, "food_id": w.ids.food, "amount": grams, "unit": "g"}}}
	}
	propose := func(tool string, args map[string]any) int64 {
		return proposalOf(t, structured(t, call(t, w.owner, tool, args)))
	}
	old, newer := propose("update_meal", item("a", 100)), propose("update_meal", item("b", 60))
	note := propose("update_meal", map[string]any{"idempotency_key": "c", "meal_id": w.ids.meal, "note": "otra"})
	low, high := propose("set_nutrition_goals", map[string]any{"protein_g": 90}), propose("set_nutrition_goals", map[string]any{"protein_g": 170})
	bread := propose("log_meal", map[string]any{"idempotency_key": "d", "items": []map[string]any{{"food_id": w.ids.food, "amount": 100, "unit": "g"}}})
	kcal := 999.0 / 2
	if _, err := w.ownerService.SaveFood(ctx, training.FoodInput{ID: w.ids.food, Name: "pan nuevo", Basis: "g", Values: training.Nutrients{Kcal: &kcal}, Source: "x"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{newer, note, high, bread} {
		if p, err := acceptAs(t, w, 1, id); err != nil || p.Status != training.ProposalAccepted {
			t.Fatalf("accepting %d: %+v, %v", id, p, err)
		}
	}
	for _, id := range []int64{old, low} {
		if p, _ := acceptAs(t, w, 1, id); p.Status == training.ProposalAccepted {
			t.Fatalf("stale proposal %d was applied", id)
		}
	}
	day, err := w.ownerService.DailyNutrition(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	m := day.Meals[0]
	if *m.Items[0].Amount != 60 || m.Note != "otra" || *day.Targets.Protein != 170 || day.Meals[1].Items[0].Name != "pan de casa" || *day.Meals[1].Totals.Kcal != 250 {
		t.Fatalf("day = %+v", day)
	}
}

func TestMealToolsHideWhatTheServerFills(t *testing.T) {
	w := newIsolationWorld(t)
	tools, err := w.owner.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if !strings.Contains(tool.Name, "meal") && tool.Name != "set_nutrition_goals" {
			continue
		}
		props := tool.InputSchema.(map[string]any)["properties"].(map[string]any)
		for _, hidden := range []string{"resolved", "seen", "was", "on_date", "date_assumed"} {
			if props[hidden] != nil {
				t.Errorf("%s offers %s", tool.Name, hidden)
			}
		}
	}
	for tool, args := range map[string]map[string]any{
		"log_meal":            {"idempotency_key": "x", "items": []map[string]any{{"name": "a"}}, "resolved": []map[string]any{{"name": "b"}}},
		"set_nutrition_goals": {"kcal": 1, "was": map[string]any{}},
	} {
		if r, err := w.owner.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args}); err == nil && !r.IsError {
			t.Errorf("%s took a hidden field", tool)
		}
	}
}

// A client that lost the answer can send the change again, even though the item
// it took out is gone.
func TestRetriedMealUpdateIsTheSame(t *testing.T) {
	w := newIsolationWorld(t)
	setMode(t, w, training.ApprovalAcceptAll)
	args := map[string]any{"idempotency_key": "r", "meal_id": w.ids.meal, "add_items": []map[string]any{{"name": "queso"}}, "remove_items": []int64{w.ids.mealItem}}
	var first, again UpdateMealOut
	decode(t, call(t, w.owner, "update_meal", args), &first)
	decode(t, call(t, w.owner, "update_meal", args), &again)
	if first.Replayed || first.Day == nil || !again.Replayed || len(again.Meal.Items) != 1 || again.Meal.Items[0].ID != first.Meal.Items[0].ID {
		t.Fatalf("first = %+v\nagain = %+v", first, again)
	}
}

// A deletion approved late never takes what the person did not see.
func TestStaleMealDeletionIsRefused(t *testing.T) {
	ctx := context.Background()
	w := newIsolationWorld(t)
	setMode(t, w, training.ApprovalAcceptExceptDelete)
	args := map[string]any{"meal_id": w.ids.meal}
	old := proposalOf(t, structured(t, call(t, w.owner, "delete_meal", args)))
	call(t, w.owner, "update_meal", map[string]any{"idempotency_key": "more", "meal_id": w.ids.meal, "add_items": []map[string]any{{"name": "queso"}}})
	if p, _ := acceptAs(t, w, 1, old); p.Status == training.ProposalAccepted {
		t.Fatal("the stale deletion was applied")
	}
	if m, err := w.ownerService.Meal(ctx, w.ids.meal); err != nil || len(m.Items) != 2 {
		t.Fatalf("meal = %+v, %v", m, err)
	}
	if p, err := acceptAs(t, w, 1, proposalOf(t, structured(t, call(t, w.owner, "delete_meal", args)))); err != nil || p.Status != training.ProposalAccepted {
		t.Fatalf("deleting it as it is now: %+v, %v", p, err)
	}
}

func TestRetryAfterDeletingSaysSo(t *testing.T) {
	w := newIsolationWorld(t)
	setMode(t, w, training.ApprovalAcceptAll)
	args := map[string]any{"idempotency_key": "r", "items": []map[string]any{{"name": "queso"}}}
	var out, again LogMealOut
	decode(t, call(t, w.owner, "log_meal", args), &out)
	call(t, w.owner, "delete_meal", map[string]any{"meal_id": out.Meal.ID})
	decode(t, call(t, w.owner, "log_meal", args), &again)
	if out.Deleted || !again.Replayed || !again.Deleted || again.Day.Count != out.Day.Count-1 {
		t.Fatalf("out = %+v\nagain = %+v", out, again)
	}
}
