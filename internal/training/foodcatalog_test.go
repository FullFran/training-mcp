package training

import (
	"cmp"
	"context"
	"errors"
	"math"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// foodFake is a store that keeps one person's foods.
type foodFake struct {
	*memoryStore
	foods   []OwnFood
	aliases []FoodAlias
}

func (f *foodFake) OwnFoods(context.Context) ([]OwnFood, error) { return slices.Clone(f.foods), nil }
func (f *foodFake) SaveOwnFood(_ context.Context, food OwnFood) (int64, error) {
	if food.ID == 0 {
		food.ID = int64(len(f.foods) + 1)
		f.foods = append(f.foods, food)
		return food.ID, nil
	}
	f.foods[food.ID-1] = food
	return food.ID, nil
}
func (f *foodFake) FoodAliases(context.Context) ([]FoodAlias, error) { return f.aliases, nil }
func (f *foodFake) SetFoodAlias(_ context.Context, a FoodAlias) error {
	f.aliases = append(slices.DeleteFunc(f.aliases, func(b FoodAlias) bool { return a.Key == b.Key }), a)
	return nil
}

func newFoodService() (*Service, *foodFake) {
	store := &foodFake{memoryStore: newMemoryStore()}
	return NewService(store, time.Now), store
}

func searchFood(t *testing.T, svc *Service, query string) FoodSearchResult {
	t.Helper()
	r, err := svc.SearchFood(context.Background(), FoodSearch{Query: query})
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return r
}

func TestPublicFoodsLoadWithProvenanceAndPlausibleValues(t *testing.T) {
	info, n, err := PublicFoodInfo()
	if err != nil {
		t.Fatal(err)
	}
	if n < 6000 || info.License != "CC0-1.0" || info.Release != "2018-04" || len(info.UpstreamSHA256) != 64 {
		t.Fatalf("%d foods, %+v", n, info)
	}
	p, _ := loadPublicFoods()
	for _, f := range p.foods {
		if *f.Per100.Kcal > maxKcalPer100 || *f.Per100.Protein+*f.Per100.Carbs+*f.Per100.Fat > 100*foodRoundingSlack || f.Per100.Fiber == nil != slices.Contains(f.Missing, "fiber_g") {
			t.Errorf("%s %s: %+v missing %v", f.ID, f.Name, f.Per100, f.Missing)
		}
	}
}

// A Spanish name means one food, and one without its state is not a name when
// the catalogue has that food in another state too.
func TestSpanishFoodNamesAreUnambiguous(t *testing.T) {
	p, err := loadPublicFoods()
	if err != nil {
		t.Fatal(err)
	}
	owner, states := map[string]string{}, map[string][]string{}
	base := func(words []string) string {
		out := slices.DeleteFunc(slices.Clone(words), func(w string) bool { return foodStateWords[w] })
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	for _, f := range p.foods {
		if f.SourceName == "" {
			continue
		}
		for _, name := range append([]string{f.Name}, f.Aliases...) {
			key := FoldExerciseName(name)
			if owner[key] != "" {
				t.Errorf("%q names both %s and %s", name, owner[key], f.ID)
			}
			owner[key] = f.ID
			words := foodWords(name)
			// Salt barely moves energy and macros: "mantequilla" may mean unsalted.
			if b := base(words); len(strings.Fields(b)) < len(words) && !slices.Contains(words, "sal") {
				states[b] = append(states[b], f.ID)
			}
		}
	}
	// The same against all of USDA: "cebolla" is not the raw onion when there is a
	// boiled one.
	cooked := regexp.MustCompile(`^[^,]*\b(cooked|boiled|roasted|dry-roasted|dry roasted)\b`)
	for _, f := range p.foods {
		prefix, _, raw := strings.Cut(f.SourceName, ", raw")
		if f.SourceName == "" || !raw {
			continue
		}
		for _, other := range p.foods {
			rest, ok := strings.CutPrefix(cmp.Or(other.SourceName, other.Name), prefix+", ")
			if !ok || !cooked.MatchString(rest) {
				continue
			}
			for _, name := range append([]string{f.Name}, f.Aliases...) {
				if !slices.ContainsFunc(foodWords(name), func(w string) bool { return foodStateWords[w] }) {
					t.Errorf("%q means %q, but there is %q", name, f.SourceName, cmp.Or(other.SourceName, other.Name))
				}
			}
			break
		}
	}
	for key, id := range owner {
		words := foodWords(key)
		if b := base(words); len(strings.Fields(b)) == len(words) {
			for _, other := range states[b] {
				if other != id {
					t.Errorf("%q means %s, but %s is the same food in another state", key, id, other)
				}
			}
		}
	}
}

// foodBenchmark is how people ask for food: the id it must resolve to, or the
// food that must come first without being resolved.
var foodBenchmark = []struct{ query, resolves, first string }{
	{"Arroz blanco cocido", "arroz blanco cocido", ""},
	{"arroz cocido", "arroz blanco cocido", ""},
	{"ARROZ BLANCO CRUDO", "arroz blanco redondo crudo", ""},
	{"macarrones cocidos", "pasta cocida", ""},
	{"platano", "plátano", ""},
	{"huevo duro", "huevo cocido", ""},
	{"huevos cocidos", "", "huevo cocido"},
	{"claras de huevo", "clara de huevo cruda", ""},
	{"jamón york", "jamón cocido en lonchas", ""},
	{"AOVE", "aceite de oliva", ""},
	{"lentejas cocidas", "lentejas cocidas", ""},
	{"atun en aceite", "atún en aceite en lata escurrido", ""},
	{"judías verdes cocidas", "judías verdes cocidas", ""},
	{"cebolla", "", "cebolla cruda"},
	{"calabacín", "", "calabacín crudo"},
	{"tomate triturado en conserva", "tomate triturado en conserva", ""},
	{"nuez", "nueces", ""},
	{"yogur griego", "yogur griego natural entero", ""},
	{"batata asada", "boniato asado", ""},
	{"pechuga de pollo", "", "pechuga de pollo a la plancha"},
	{"garbanzos", "", "garbanzos cocidos"},
	{"leche semidesnatada", "", "leche semidesnatada 2%"},
	{"copos avena", "", "copos de avena"},
	{"salmón", "", "salmón ahumado"},
	{"chicken breast raw", "", "pechuga de pollo cruda"},
	{"Bananas, raw", "plátano", ""},
}

func TestFoodNameBenchmark(t *testing.T) {
	svc, _ := newFoodService()
	for _, tc := range foodBenchmark {
		r := searchFood(t, svc, tc.query)
		if len(r.Candidates) == 0 {
			t.Errorf("%q: nothing found", tc.query)
			continue
		}
		top := r.Candidates[0]
		if want := tc.resolves + tc.first; top.Name != want || (r.ResolvedID != "") != (tc.resolves != "") {
			t.Errorf("%q = %q (%s), resolved %q; want %q", tc.query, top.Name, top.Match, r.ResolvedID, want)
		}
	}
	// What the catalogue does not have is not answered with something else.
	for _, query := range []string{"merluza", "xilófono cocido", "crudo", "setas secas", "castañas secas"} {
		if r := searchFood(t, svc, query); r.Total != 0 || r.ResolvedID != "" || r.Candidates == nil {
			t.Errorf("%q = %+v, want no candidates", query, r)
		}
	}
	for _, c := range searchFood(t, svc, "huevos cocidos").Candidates {
		if strings.Contains(c.Name, "alcachofa") {
			t.Errorf("a boiled egg matched %q by its state", c.Name)
		}
	}
	if r := searchFood(t, svc, "jamón serrano"); r.ResolvedID != "" || len(r.Candidates) > 0 && r.Candidates[0].Match != FoodMatchPartial {
		t.Errorf("serrano ham = %+v", r)
	}
}

// Two foods with the same whole name are a question for the person, unless one
// is theirs.
func TestASharedFoodNameIsNotResolved(t *testing.T) {
	svc, _ := newFoodService()
	const name = "Pancakes, whole wheat, dry mix, incomplete"
	r := searchFood(t, svc, name)
	if r.ResolvedID != "" || len(r.Candidates) < 2 || r.Candidates[0].Match != FoodMatchExact || r.Candidates[1].Match != FoodMatchExact {
		t.Fatalf("shared name = %+v", r)
	}
	own, err := svc.SaveFood(context.Background(), FoodInput{Name: name, Basis: "g", Values: Nutrients{Kcal: ptr(300)}, Source: "etiqueta"})
	if err != nil {
		t.Fatal(err)
	}
	if r = searchFood(t, svc, name); r.ResolvedID != own.ID {
		t.Fatalf("with an own one = %+v", r)
	}
}

func TestSearchFoodIsBounded(t *testing.T) {
	ctx := context.Background()
	svc, _ := newFoodService()
	if r := searchFood(t, svc, "beef"); len(r.Candidates) != DefaultFoodLimit || r.Total <= DefaultFoodLimit {
		t.Fatalf("%d of %d", len(r.Candidates), r.Total)
	}
	if r, err := svc.SearchFood(ctx, FoodSearch{Query: "beef", Limit: 3}); err != nil || len(r.Candidates) != 3 {
		t.Fatalf("limit 3 = %d, %v", len(r.Candidates), err)
	}
	for _, in := range []FoodSearch{{Query: " "}, {Query: strings.Repeat("a", 121)}, {Query: "a", Limit: MaxFoodLimit + 1}, {Query: "a", Limit: -1}} {
		if _, err := svc.SearchFood(ctx, in); !errors.Is(err, ErrValidation) {
			t.Errorf("%+v = %v", in, err)
		}
	}
}

func approx(v *float64, want float64) bool { return v != nil && math.Abs(*v-want) < 0.006 }

func TestFoodAmountsConvertOnlyWhatIsKnown(t *testing.T) {
	ctx := context.Background()
	svc, _ := newFoodService()
	egg := searchFood(t, svc, "huevo crudo").ResolvedID
	per100, err := svc.GetFood(ctx, egg, nil)
	if err != nil || per100.Serving != nil || per100.Food.SourceName != "Egg, whole, raw, fresh" || per100.Food.Source.License != "CC0-1.0" || !per100.Food.CarbsIncludeFiber {
		t.Fatalf("food = %+v, %v", per100, err)
	}
	large, err := svc.GetFood(ctx, egg, &FoodAmount{Amount: 2, Unit: "Large"})
	if err != nil || large.Serving.Quantity != 100 || !approx(large.Serving.Values.Kcal, *per100.Food.Per100.Kcal) {
		t.Fatalf("two large eggs = %+v, %v", large.Serving, err)
	}
	if g, err := svc.GetFood(ctx, egg, &FoodAmount{Amount: 250, Unit: "g"}); err != nil || !approx(g.Serving.Values.Protein, *per100.Food.Per100.Protein*2.5) {
		t.Fatalf("250 g = %+v, %v", g.Serving, err)
	}
	for name, in := range map[string]FoodAmount{"volume of a food by weight": {100, "ml"}, "unknown portion": {1, "puñado"}, "zero": {0, "g"}, "negative": {-1, "g"}, "not a number": {math.NaN(), "g"}, "no unit": {1, " "}} {
		if _, err := svc.GetFood(ctx, egg, &in); !errors.Is(err, ErrValidation) {
			t.Errorf("%s = %v", name, err)
		}
	}

	// A label's 30 g serving, with no fiber, and a drink by volume.
	bar, err := svc.SaveFood(ctx, FoodInput{Name: "barrita", Basis: "g", PerAmount: 30, Values: Nutrients{Kcal: ptr(100), Protein: ptr(10), Carbs: ptr(9.99), Fat: ptr(2)}, Portions: []FoodPortion{{"barrita", 45}}, Source: "etiqueta"})
	if err != nil {
		t.Fatal(err)
	}
	if !approx(bar.Per100.Kcal, 333.33) || bar.Per100.Fiber != nil || !slices.Equal(bar.Missing, []string{"fiber_g"}) || bar.CarbsIncludeFiber {
		t.Fatalf("bar = %+v", bar)
	}
	// The serving is worked out from the label's values, not the rounded ones.
	if one, err := svc.GetFood(ctx, bar.ID, &FoodAmount{Amount: 3, Unit: "barrita"}); err != nil || !approx(one.Serving.Values.Kcal, 450) || one.Serving.Values.Fiber != nil {
		t.Fatalf("three bars = %+v, %v", one.Serving, err)
	}
	drink, err := svc.SaveFood(ctx, FoodInput{Name: "batido", Basis: "ml", Values: Nutrients{Kcal: ptr(60)}, Source: "etiqueta"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.GetFood(ctx, drink.ID, &FoodAmount{Amount: 100, Unit: "g"}); !errors.Is(err, ErrValidation) || !strings.Contains(err.Error(), "per 100 ml") {
		t.Fatalf("grams of a drink = %v", err)
	}
	if _, err = svc.GetFood(ctx, "usda:1", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown id = %v", err)
	}
	if _, err = svc.GetFood(ctx, "egg", nil); !errors.Is(err, ErrValidation) {
		t.Fatalf("malformed id = %v", err)
	}
}

func TestCorrectingAPublicFoodCopiesIt(t *testing.T) {
	ctx := context.Background()
	svc, _ := newFoodService()
	public := searchFood(t, svc, "huevo crudo").ResolvedID
	before, _ := svc.GetFood(ctx, public, nil)
	if _, err := svc.SetFoodAlias(ctx, "huevos del corral", public, nil); err != nil {
		t.Fatal(err)
	}
	own, err := svc.SaveFood(ctx, FoodInput{Name: "huevo de casa", Basis: "g", Values: Nutrients{Kcal: ptr(150)}, Source: "etiqueta", Corrects: public})
	if err != nil || own.Layer != LayerOwn || own.Corrects != public {
		t.Fatalf("own = %+v, %v", own, err)
	}
	for _, query := range []string{"huevo crudo", "huevo de casa", "Egg, whole, raw, fresh", "huevos del corral"} {
		r := searchFood(t, svc, query)
		if r.ResolvedID != own.ID || slices.ContainsFunc(r.Candidates, func(c FoodCandidate) bool { return c.ID == public }) {
			t.Errorf("%q = %+v", query, r)
		}
	}
	after, err := svc.GetFood(ctx, public, nil)
	if err != nil || after.Food.CorrectedBy != own.ID || !approx(after.Food.Per100.Kcal, *before.Food.Per100.Kcal) {
		t.Fatalf("the public food = %+v, %v", after.Food, err)
	}
	// Another person still sees the public one.
	other, _ := newFoodService()
	if r := searchFood(t, other, "huevo crudo"); r.ResolvedID != public {
		t.Fatalf("another person = %+v", r)
	}
	if _, err = svc.SaveFood(ctx, FoodInput{Name: "otro huevo", Basis: "g", Values: Nutrients{Kcal: ptr(1)}, Source: "x", Corrects: public}); !errors.Is(err, ErrValidation) || !strings.Contains(err.Error(), own.ID) {
		t.Fatalf("a second correction = %v", err)
	}
	// Changing it keeps what it corrects.
	if own, err = svc.SaveFood(ctx, FoodInput{ID: own.ID, Name: "huevo de casa", Basis: "g", Values: Nutrients{Kcal: ptr(151)}, Source: "etiqueta"}); err != nil || own.Corrects != public || !approx(own.Per100.Kcal, 151) {
		t.Fatalf("changed = %+v, %v", own, err)
	}
}

func TestSavingAFoodNeverReplacesAnotherSilently(t *testing.T) {
	ctx := context.Background()
	svc, store := newFoodService()
	in := FoodInput{Name: "Pan  de casa", Basis: "g", Values: Nutrients{Kcal: ptr(250), Fiber: ptr(0)}, Source: "etiqueta"}
	first, err := svc.SaveFood(ctx, in)
	if err != nil || first.Name != "Pan de casa" || slices.Contains(first.Missing, "fiber_g") {
		t.Fatalf("first = %+v, %v", first, err)
	}
	if again, err := svc.SaveFood(ctx, in); err != nil || again.ID != first.ID || len(store.foods) != 1 {
		t.Fatalf("the same food again = %+v, %v", again, err)
	}
	in.Name, in.Values.Kcal = "PAN DE CASA", ptr(260)
	if _, err = svc.SaveFood(ctx, in); !errors.Is(err, ErrValidation) || !strings.Contains(err.Error(), first.ID) {
		t.Fatalf("another food under the name = %v", err)
	}
	in.ID = first.ID
	if changed, err := svc.SaveFood(ctx, in); err != nil || changed.ID != first.ID || !approx(changed.Per100.Kcal, 260) {
		t.Fatalf("changed = %+v, %v", changed, err)
	}
	in.ID = "own:99"
	if _, err = svc.SaveFood(ctx, in); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown food = %v", err)
	}
}

func TestSaveFoodRefusesWhatCannotBeTrue(t *testing.T) {
	svc, store := newFoodService()
	for name, change := range map[string]func(*FoodInput){
		"no name":            func(f *FoodInput) { f.Name = " " },
		"no source":          func(f *FoodInput) { f.Source = " " },
		"basis":              func(f *FoodInput) { f.Basis = "oz" },
		"no values":          func(f *FoodInput) { f.Values = Nutrients{} },
		"negative":           func(f *FoodInput) { f.Values.Fat = ptr(-1) },
		"not a number":       func(f *FoodInput) { f.Values.Fat = ptr(math.NaN()) },
		"kJ as kcal":         func(f *FoodInput) { f.Values.Kcal = ptr(1500) },
		"macros over 100 g":  func(f *FoodInput) { f.Values.Protein, f.Values.Carbs = ptr(60), ptr(50) },
		"macros over 100 ml": func(f *FoodInput) { f.Basis, f.Values.Protein = "ml", ptr(1e300) },
		"tiny amount":        func(f *FoodInput) { f.PerAmount = 1e-320 },
		"fiber alone":        func(f *FoodInput) { f.CarbsIncludeFiber, f.Values.Fiber = true, ptr(500) },
		"fiber over carbs":   func(f *FoodInput) { f.CarbsIncludeFiber, f.Values.Carbs, f.Values.Fiber = true, ptr(3), ptr(5) },
		"per amount":         func(f *FoodInput) { f.PerAmount = -5 },
		"portion called g":   func(f *FoodInput) { f.Portions = []FoodPortion{{"G", 5}} },
		"portion twice":      func(f *FoodInput) { f.Portions = []FoodPortion{{"bote", 5}, {"Bote", 6}} },
		"portion of zero":    func(f *FoodInput) { f.Portions = []FoodPortion{{"bote", 0}} },
		"corrects nothing":   func(f *FoodInput) { f.Corrects = "usda:1" },
	} {
		in := FoodInput{Name: "x", Basis: "g", Values: Nutrients{Kcal: ptr(100)}, Source: "etiqueta"}
		change(&in)
		if _, err := svc.SaveFood(context.Background(), in); !errors.Is(err, ErrValidation) {
			t.Errorf("%s = %v", name, err)
		}
	}
	if len(store.foods) != 0 {
		t.Fatalf("stored = %+v", store.foods)
	}
}

func TestFoodAliases(t *testing.T) {
	ctx := context.Background()
	svc, _ := newFoodService()
	greek := searchFood(t, svc, "yogur griego").ResolvedID
	skyr, err := svc.SaveFood(ctx, FoodInput{Name: "skyr", Basis: "g", Values: Nutrients{Kcal: ptr(62)}, Source: "etiqueta"})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{greek, skyr.ID} {
		if _, err = svc.SetFoodAlias(ctx, "Mi yogur", id, nil); err != nil {
			t.Fatal(err)
		}
		if r := searchFood(t, svc, "mi yogur"); r.ResolvedID != id || r.Candidates[0].Match != FoodMatchAlias {
			t.Fatalf("alias to %s = %+v", id, r)
		}
	}
	if _, err = svc.SetFoodAlias(ctx, "x", "own:99", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("alias to nothing = %v", err)
	}
	if r, err := svc.SearchFood(ctx, FoodSearch{Query: "yogur griego", OwnOnly: true}); err != nil || r.Total != 0 {
		t.Fatalf("own only = %+v, %v", r, err)
	}
	// A store without foods still searches, and says it cannot save.
	bare := NewService(newMemoryStore(), time.Now)
	if r := searchFood(t, bare, "yogur griego"); r.ResolvedID != greek {
		t.Fatalf("bare store = %+v", r)
	}
	if _, err = bare.SaveFood(ctx, FoodInput{Name: "x", Basis: "g", Values: Nutrients{Kcal: ptr(1)}, Source: "x"}); !errors.Is(err, ErrNoFoodCatalog) {
		t.Fatalf("saving = %v", err)
	}
	if _, err = bare.SetFoodAlias(ctx, "x", greek, nil); !errors.Is(err, ErrNoFoodCatalog) {
		t.Fatalf("alias = %v", err)
	}
}
