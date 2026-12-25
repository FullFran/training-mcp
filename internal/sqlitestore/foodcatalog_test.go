package sqlitestore

import (
	"context"
	"reflect"
	"testing"

	"github.com/fullfran/training-mcp/internal/training"
)

func TestFoodsRoundTrip(t *testing.T) {
	ctx := context.Background()
	store, svc, _ := newBodyweightService(t)
	kcal, fiber := 123.4, 0.0
	in := training.FoodInput{Name: "Pan de casa", Basis: "g", PerAmount: 30, Values: training.Nutrients{Kcal: &kcal, Fiber: &fiber}, CarbsIncludeFiber: true,
		Portions: []training.FoodPortion{{Name: "rebanada", Amount: 35.5}}, Source: "etiqueta", Corrects: "usda:171287"}
	saved, err := svc.SaveFood(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	u := store.ForUser(training.OwnerUserID)
	stored, err := u.(training.FoodStore).OwnFoods(ctx)
	if err != nil || len(stored) != 1 {
		t.Fatalf("stored = %+v, %v", stored, err)
	}
	f := stored[0]
	if f.PerAmount != 30 || *f.Values.Kcal != 123.4 || *f.Values.Fiber != 0 || f.Values.Fat != nil || !f.CarbsIncludeFiber || f.Corrects != "usda:171287" || f.UpdatedAt == "" || !reflect.DeepEqual(f.Portions, in.Portions) {
		t.Fatalf("stored = %+v", f)
	}
	before := dumpAll(t, store)
	if again, err := svc.SaveFood(ctx, in); err != nil || again.ID != saved.ID || dumpAll(t, store) != before {
		t.Fatalf("the same food again = %+v, %v", again, err)
	}
	in.ID, in.Name, in.Portions = saved.ID, "Pan nuevo", nil
	if changed, err := svc.SaveFood(ctx, in); err != nil || changed.ID != saved.ID || changed.Name != "Pan nuevo" || len(changed.Portions) != 0 {
		t.Fatalf("changed = %+v, %v", changed, err)
	}
	if again, err := svc.SaveFood(ctx, in); err != nil || again.ID != saved.ID {
		t.Fatalf("the same change again = %+v, %v", again, err)
	}
	if _, err = svc.SetFoodAlias(ctx, "mi pan", saved.ID, nil); err != nil {
		t.Fatal(err)
	}
	if r, err := svc.SearchFood(ctx, training.FoodSearch{Query: "Mi  Pan"}); err != nil || r.ResolvedID != saved.ID {
		t.Fatalf("alias = %+v, %v", r, err)
	}
}

func TestFoodTablesRefuseBadRows(t *testing.T) {
	store, _, _ := newBodyweightService(t)
	insert := `INSERT INTO foods(user_id,match_key,name,basis,per_amount,kcal,carbs_include_fiber,portions,source,corrects,updated_at) VALUES `
	if _, err := store.db.Exec(insert + `(1,'a','a','g',100,NULL,0,'[]','x','usda:1','x')`); err != nil {
		t.Fatal(err)
	}
	for name, row := range map[string]string{
		"unknown user":      `(9,'b','b','g',100,1,0,'[]','x','','x')`,
		"name twice":        `(1,'a','a','g',100,1,0,'[]','x','','x')`,
		"corrected twice":   `(1,'b','b','g',100,1,0,'[]','x','usda:1','x')`,
		"basis":             `(1,'b','b','oz',100,1,0,'[]','x','','x')`,
		"per nothing":       `(1,'b','b','g',0,1,0,'[]','x','','x')`,
		"negative":          `(1,'b','b','g',100,-1,0,'[]','x','','x')`,
		"portions no array": `(1,'b','b','g',100,1,0,'{}','x','','x')`,
		"no source":         `(1,'b','b','g',100,1,0,'[]','','','x')`,
	} {
		if _, err := store.db.Exec(insert + row); err == nil {
			t.Errorf("%s was stored", name)
		}
	}
}
