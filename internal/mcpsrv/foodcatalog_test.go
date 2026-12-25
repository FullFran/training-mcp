package mcpsrv

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/fullfran/training-mcp/internal/training"
)

func TestFoodCatalogTools(t *testing.T) {
	w := newIsolationWorld(t)
	setMode(t, w, training.ApprovalAcceptAll)
	var found SearchFoodOut
	decode(t, call(t, w.owner, "search_food", map[string]any{"query": "arroz", "limit": 3}), &found)
	if found.ResolvedID != "" || len(found.Candidates) != 3 || found.Total < 4 {
		t.Fatalf("arroz = %+v", found)
	}
	decode(t, call(t, w.owner, "search_food", map[string]any{"query": "arroz cocido"}), &found)
	rice := found.ResolvedID
	var detail GetFoodOut
	decode(t, call(t, w.owner, "get_food", map[string]any{"food_id": rice, "amount": 200, "unit": "g"}), &detail)
	if detail.Serving == nil || *detail.Serving.Values.Kcal != 2**detail.Food.Per100.Kcal || detail.Food.Source.License != "CC0-1.0" {
		t.Fatalf("200 g = %+v", detail)
	}
	var saved SaveFoodOut
	decode(t, call(t, w.owner, "save_food", map[string]any{"name": "arroz de casa", "basis": "g", "kcal": 140, "source": "etiqueta", "corrects": rice,
		"portions": []map[string]any{{"name": "bol", "amount": 180}}}), &saved)
	if saved.Status != "accepted" || saved.Food == nil || saved.Food.Corrects != rice || len(saved.Food.Missing) != 4 {
		t.Fatalf("saved = %+v", saved)
	}
	var alias SetFoodAliasOut
	decode(t, call(t, w.owner, "set_food_alias", map[string]any{"alias": "mi arroz", "food_id": rice}), &alias)
	if alias.Status != "accepted" || alias.Food == nil || alias.Food.ID != saved.Food.ID {
		t.Fatalf("alias = %+v", alias)
	}
	for _, query := range []string{"mi arroz", "arroz cocido"} {
		var mine, theirs SearchFoodOut
		decode(t, call(t, w.owner, "search_food", map[string]any{"query": query}), &mine)
		decode(t, call(t, w.second, "search_food", map[string]any{"query": query}), &theirs)
		if mine.ResolvedID != saved.Food.ID || theirs.ResolvedID == saved.Food.ID {
			t.Fatalf("%s: mine %+v, theirs %+v", query, mine, theirs)
		}
	}
}

func TestFoodWritesWaitForApprovalAndUndoExactly(t *testing.T) {
	ctx := context.Background()
	w := newIsolationWorld(t)
	foods := func() string { return dumpTables(t, w.db, ownersFoods) }
	before := foods()
	setMode(t, w, training.ApprovalReviewAll)
	args := map[string]any{"name": "nuevo", "basis": "ml", "kcal": 40, "source": "etiqueta"}
	if got := structured(t, call(t, w.owner, "save_food", args)); got["status"] != "pending" || got["food"] != nil || foods() != before {
		t.Fatalf("before approval = %v", got)
	}
	setMode(t, w, training.ApprovalAcceptAll)
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"save_food", args},
		{"save_food", map[string]any{"food_id": w.ids.food, "name": "pan cambiado", "basis": "g", "fat_g": 3, "source": "otra", "corrects": "usda:171287"}},
		{"set_food_alias", map[string]any{"alias": "mi pan", "food_id": "usda:171287"}},
	} {
		result := structured(t, call(t, w.owner, tc.tool, tc.args))
		if result["status"] != "accepted" || foods() == before {
			t.Fatalf("%s changed nothing: %v", tc.tool, result)
		}
		if _, err := w.ownerService.UndoProposal(ctx, proposalOf(t, result)); err != nil {
			t.Fatalf("undoing %s: %v", tc.tool, err)
		}
		if after := foods(); after != before {
			t.Fatalf("after undoing %s:\n%s\nwant\n%s", tc.tool, after, before)
		}
	}
}

// ownersFoods keeps only the food tables in a dump.
var ownersFoods = func() map[string]string {
	out := map[string]string{}
	for table := range ownersRows {
		out[table] = `WHERE 0`
	}
	out["foods"], out["food_aliases"] = `WHERE user_id=1`, `WHERE user_id=1`
	return out
}()

func TestFoodToolsRefuseWhatTheyCannotUse(t *testing.T) {
	w := newIsolationWorld(t)
	setMode(t, w, training.ApprovalAcceptAll)
	label := func(change map[string]any) map[string]any {
		out := map[string]any{"name": "x", "basis": "g", "kcal": 1, "source": "etiqueta"}
		for k, v := range change {
			out[k] = v
		}
		return out
	}
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"search_food", map[string]any{"query": " "}},
		{"search_food", map[string]any{"query": "pan", "limit": 21}},
		{"get_food", map[string]any{"food_id": "pan"}},
		{"get_food", map[string]any{"food_id": "usda:1"}},
		{"get_food", map[string]any{"food_id": "usda:171287", "amount": 100}},
		{"get_food", map[string]any{"food_id": "usda:171287", "unit": "g"}},
		{"get_food", map[string]any{"food_id": "usda:171287", "amount": 100, "unit": "ml"}},
		{"save_food", label(map[string]any{"basis": "oz"})},
		{"save_food", label(map[string]any{"kcal": 1500})},
		{"save_food", label(map[string]any{"kcal": -1})},
		{"save_food", label(map[string]any{"source": " "})},
		{"save_food", label(map[string]any{"name": "pan de casa"})},
		{"save_food", label(map[string]any{"food_id": "usda:171287"})},
		{"save_food", label(map[string]any{"food_id": "own:99"})},
		{"set_food_alias", map[string]any{"alias": "x", "food_id": "own:99"}},
	} {
		before := dumpTables(t, w.db, nil)
		if result := call(t, w.owner, tc.tool, tc.args); !result.IsError || strings.Contains(stringContent(result), "internal") {
			t.Errorf("%s %v = %s", tc.tool, tc.args, answer(t, result))
		}
		if after := dumpTables(t, w.db, nil); !reflect.DeepEqual(after, before) {
			t.Errorf("%s %v changed rows", tc.tool, tc.args)
		}
	}
}
