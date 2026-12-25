package websrv_test

import (
	"context"
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/fullfran/training-mcp/internal/training"
)

func testMealPageTreatsAnotherUsersIDAsMissing(t *testing.T) {
	world := newWebWorld(t)
	foreign, missing := get(t, world.second, base+"/meals/"+world.meal), get(t, world.second, base+"/meals/"+missingWebID)
	if foreign.Code != http.StatusNotFound || foreign.Code != missing.Code || foreign.Body.String() != missing.Body.String() {
		t.Fatalf("foreign = %d %s, missing = %d", foreign.Code, foreign.Body, missing.Code)
	}
	if own := get(t, world.owner, base+"/meals/"+world.meal); own.Code != http.StatusOK || !strings.Contains(own.Body.String(), secretMemory) {
		t.Fatalf("owner = %d", own.Code)
	}
	// Nor does adding to it, or naming it in the address.
	if w := post(t, world.second, base+"/meals", url.Values{"key": {"k"}, "date": {"2026-08-07"}, "meal": {world.meal}, "name": {"x"}}, false); w.Code != http.StatusNotFound {
		t.Fatalf("adding to another user's meal = %d", w.Code)
	}
	if body := get(t, world.second, base+"/meals?comida="+world.meal).Body.String(); strings.Contains(body, secretMemory) {
		t.Fatal("Comidas shows another user's meal")
	}
}

// formWith is the page's form that has a hidden field with a value, as a
// browser would send it back.
func formWith(t *testing.T, body, marker string) url.Values {
	t.Helper()
	for _, form := range strings.Split(body, "<form")[1:] {
		form, _, _ = strings.Cut(form, "</form>")
		if !strings.Contains(form, marker) {
			continue
		}
		out := url.Values{}
		for _, tag := range strings.Split(form, "<input ")[1:] {
			tag, _, _ = strings.Cut(tag, ">")
			name, value := attr(tag, "name"), attr(tag, "value")
			if strings.Contains(tag, `type="checkbox"`) && !strings.Contains(tag, " checked") {
				continue
			}
			out.Set(name, value)
		}
		for _, sel := range strings.Split(form, "<select ")[1:] {
			sel, _, _ = strings.Cut(sel, "</select>")
			for i, opt := range strings.Split(sel, "<option")[1:] {
				if i == 0 || strings.Contains(opt, " selected") {
					value := attr(opt, "value")
					if !strings.Contains(opt, "value=") {
						_, value, _ = strings.Cut(opt, ">")
						value, _, _ = strings.Cut(value, "<")
						value = html.UnescapeString(value)
					}
					out.Set(attr(sel, "name"), value)
				}
			}
		}
		if _, area, ok := strings.Cut(form, "<textarea "); ok {
			_, value, _ := strings.Cut(area, ">")
			value, _, _ = strings.Cut(value, "<")
			out.Set("note", html.UnescapeString(value))
		}
		return out
	}
	t.Fatalf("no form with %q:\n%s", marker, body)
	return nil
}

func attr(tag, name string) string {
	_, v, _ := strings.Cut(tag, name+`="`)
	v, _, _ = strings.Cut(v, `"`)
	return html.UnescapeString(v)
}

func sent(form url.Values, pairs ...string) url.Values {
	for i := 0; i < len(pairs); i += 2 {
		form.Set(pairs[i], pairs[i+1])
	}
	return form
}

func wants(t *testing.T, body string, texts ...string) {
	t.Helper()
	body = html.UnescapeString(body)
	for _, want := range texts {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if t.Failed() {
		t.Fatal(body)
	}
}

func dayOf(t *testing.T, svc *training.Service, date string) training.NutritionDetail {
	t.Helper()
	d, err := svc.DailyNutrition(context.Background(), date)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// follow sends a form and opens the page it leads to.
func follow(t *testing.T, h http.Handler, path string, form url.Values) string {
	t.Helper()
	w := post(t, h, base+path, form, false)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("POST %s = %d %s", path, w.Code, w.Body)
	}
	return get(t, h, w.Header().Get("Location")).Body.String()
}

func TestAMealFromSearchToCorrection(t *testing.T) {
	h, svc := newServer(t)
	today := svc.Today()
	if home := get(t, h, base+"/").Body.String(); !strings.Contains(home, `href="`+base+`/meals"`) {
		t.Fatal("Tú does not link Comidas")
	}
	wants(t, get(t, h, base+"/meals").Body.String(), "Sin comidas registradas", "sin registro")

	page := get(t, h, base+"/meals?q=arroz+blanco+cocido").Body.String()
	link := attr(page[strings.Index(page, `aria-label="Alimentos encontrados"`):], "href")
	page = get(t, h, strings.Split(link, "#")[0]).Body.String()
	form := sent(formWith(t, page, `name="food_id"`), "amount", "150", "unit", "g", "type", "lunch", "time", "14:30")
	page = follow(t, h, "/meals", form)
	wants(t, page, "Comida · 14:30", "150 g", "Energía", "USDA")
	// The same form sent twice stores one meal.
	follow(t, h, "/meals", form)
	if d := dayOf(t, svc, ""); len(d.Meals) != 1 || len(d.Meals[0].Items) != 1 {
		t.Fatalf("day = %+v", d)
	}
	// What is added next goes to the same meal.
	add := formWith(t, page, `name="q"`)
	page = get(t, h, base+"/meals?mano=1&comida="+add.Get("comida")+"&fecha="+add.Get("fecha")).Body.String()
	form = sent(formWith(t, page, `name="with_fiber"`), "name", "salsa <b>", "amount", "9,5", "unit", "g", "kcal", "40", "source", "etiqueta", "approximate", "1")
	page = follow(t, h, "/meals", form)
	d := dayOf(t, svc, "")
	if len(d.Meals) != 1 || len(d.Meals[0].Items) != 2 || *d.Meals[0].Items[1].Amount != 9.5 {
		t.Fatalf("day = %+v", d)
	}
	wants(t, page, "9.5 g aprox.", "Totales incompletos", "1 alimento es aproximado", "al menos")
	if strings.Contains(page, "salsa <b>") {
		t.Fatal("the name is not escaped")
	}

	// Correct the amount, take the other out, move the meal, then delete it.
	m := d.Meals[0]
	path := "/meals/" + itoa(m.ID)
	edit := get(t, h, base+path).Body.String()
	page = follow(t, h, path+"/update", sent(formWith(t, edit, `name="item" value="`+itoa(m.Items[0].ID)+`"`), "amount", "200"))
	page = follow(t, h, path+"/update", formWith(t, page[strings.Index(page, `name="part" value="remove"`)+30:], `name="part" value="remove"`))
	page = follow(t, h, path+"/update", sent(formWith(t, page, `name="part" value="meal"`), "date", "2026-08-01", "note", "tarde", "time", ""))
	wants(t, page, "2026-08-01", "tarde", "200 g")
	if d = dayOf(t, svc, "2026-08-01"); len(d.Meals) != 1 || len(d.Meals[0].Items) != 1 || d.Meals[0].Time != "" || d.Meals[0].Type != "lunch" || dayOf(t, svc, today).Logged {
		t.Fatalf("day = %+v", d)
	}
	follow(t, h, path+"/delete", url.Values{})
	if dayOf(t, svc, "2026-08-01").Logged || get(t, h, base+path).Code != http.StatusNotFound {
		t.Fatal("the meal is still there")
	}
}

func TestRefusedMealFormsKeepWhatWasTyped(t *testing.T) {
	h, svc := newServer(t)
	refused := func(path string, code int, form url.Values, texts ...string) {
		t.Helper()
		w := post(t, h, base+path, form, false)
		if w.Code != code {
			t.Fatalf("%s %v = %d, want %d", path, form, w.Code, code)
		}
		wants(t, w.Body.String(), texts...)
	}
	food := url.Values{"key": {"a"}, "date": {svc.Today()}, "food_id": {"usda:173424"}, "unit": {"large"}, "amount": {"dos"}}
	refused("/meals", http.StatusBadRequest, food, "Escribe los números sin letras", `value="dos"`, "<option selected>large")
	food.Set("amount", "0")
	refused("/meals", http.StatusBadRequest, food, "mayor que cero")
	manual := url.Values{"key": {"a"}, "date": {svc.Today()}, "name": {"guiso"}, "kcal": {"300"}}
	refused("/meals", http.StatusBadRequest, manual, "de dónde salen", `value="guiso"`, `value="300"`)
	refused("/meals", http.StatusBadRequest, url.Values{"key": {"a"}, "date": {"2099-01-01"}, "name": {"guiso"}}, "Esa fecha no vale, así que esto es hoy", `value="guiso"`)
	refused("/meals", http.StatusBadRequest, url.Values{"key": {"a"}, "date": {svc.Today()}, "name": {""}}, "Escribe qué comiste")
	refused("/meals/goals", http.StatusBadRequest, url.Values{"date": {svc.Today()}, "kcal": {"0"}, "fat_g": {"70"}}, "mayor que cero", `value="70"`)
	refused("/meals/goals", http.StatusBadRequest, url.Values{"date": {svc.Today()}, "kcal": {"2.000"}}, "puntos de millares", `value="2.000"`)
	if w := get(t, h, base+"/meals?fecha=0000-01-01"); w.Code != http.StatusBadRequest {
		t.Fatalf("year 0 = %d", w.Code)
	}
	if dayOf(t, svc, "").Logged {
		t.Fatal("a refused form was stored")
	}
	if w := get(t, h, base+"/meals?fecha=2099-01-01"); w.Code != http.StatusBadRequest {
		t.Fatalf("a future day = %d", w.Code)
	}
}

// Something changed the item after the page was opened: what was typed is kept
// and nothing is overwritten.
func TestStaleMealFormOverwritesNothing(t *testing.T) {
	h, svc := newServer(t)
	follow(t, h, "/meals", url.Values{"key": {"a"}, "date": {svc.Today()}, "food_id": {"usda:173424"}, "unit": {"large"}, "amount": {"2"}})
	m := dayOf(t, svc, "").Meals[0]
	path, item := "/meals/"+itoa(m.ID), `name="item" value="`+itoa(m.Items[0].ID)+`"`
	first := formWith(t, get(t, h, base+path).Body.String(), item)
	second := formWith(t, get(t, h, base+path).Body.String(), item)
	follow(t, h, path+"/update", sent(first, "amount", "3"))
	w := post(t, h, base+path+"/update", sent(second, "amount", "1"), false)
	if w.Code != http.StatusConflict || *dayOf(t, svc, "").Meals[0].Items[0].Amount != 3 {
		t.Fatalf("stale = %d", w.Code)
	}
	wants(t, w.Body.String(), "cambió desde que abriste")
	// The answered page can be sent as it is.
	follow(t, h, path+"/update", formWith(t, w.Body.String(), item))
	if got := *dayOf(t, svc, "").Meals[0].Items[0].Amount; got != 1 {
		t.Fatalf("amount = %v", got)
	}
	remove := formWith(t, get(t, h, base+path).Body.String(), `name="part" value="remove"`)
	if w = post(t, h, base+path+"/update", remove, false); w.Code != http.StatusBadRequest {
		t.Fatalf("removing the last item = %d", w.Code)
	}
	wants(t, w.Body.String(), "bórrala entera")
}

// A page opened before another change neither deletes nor clears what it did
// not show.
func TestStaleDeleteAndTargetsLoseNothing(t *testing.T) {
	ctx := context.Background()
	h, svc := newServer(t)
	page := follow(t, h, "/meals", url.Values{"key": {"a"}, "date": {svc.Today()}, "name": {"pan"}})
	m := dayOf(t, svc, "").Meals[0]
	path := "/meals/" + itoa(m.ID)
	edit := get(t, h, base+path).Body.String()
	_, last, _ := strings.Cut(edit, path+"/delete")
	seen := url.Values{"seen": {attr(last[strings.Index(last, `name="seen"`):], "value")}}
	removed := formWith(t, edit, `name="part" value="item"`)
	if _, err := svc.UpdateMeal(ctx, training.MealUpdate{Key: "b", ID: m.ID, AddItems: []training.MealItemInput{{Name: "queso"}}, RemoveItems: []int64{m.Items[0].ID}}); err != nil {
		t.Fatal(err)
	}
	for action, form := range map[string]url.Values{"/delete": seen, "/update": removed} {
		if w := post(t, h, base+path+action, form, false); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "cambió desde") {
			t.Fatalf("stale %s = %d", action, w.Code)
		}
	}
	if !dayOf(t, svc, "").Logged {
		t.Fatal("the meal is gone")
	}

	kcal := 2000.0
	if _, err := svc.SetGoals(ctx, training.GoalsInput{Set: training.Nutrients{Kcal: &kcal}}); err != nil {
		t.Fatal(err)
	}
	// Only what the person changed on the old page is written.
	follow(t, h, "/meals/goals", sent(formWith(t, page, "Objetivos al día"), "protein_g", "120"))
	if g, _ := svc.Goals(ctx); g.Kcal == nil || *g.Kcal != 2000 || *g.Protein != 120 {
		t.Fatalf("goals = %+v", g)
	}
	w := post(t, h, base+"/meals/goals", sent(formWith(t, page, "Objetivos al día"), "kcal", "1800"), false)
	if g, _ := svc.Goals(ctx); w.Code != http.StatusConflict || *g.Kcal != 2000 {
		t.Fatalf("stale target = %d, %+v", w.Code, g)
	}
	// The answered page keeps the change and what it did not know.
	follow(t, h, "/meals/goals", formWith(t, w.Body.String(), "Objetivos al día"))
	if g, _ := svc.Goals(ctx); *g.Kcal != 1800 || *g.Protein != 120 {
		t.Fatalf("goals = %+v", g)
	}
}

// Marking an old item as approximate does not bring in today's values.
func TestTheSamePortionKeepsItsValues(t *testing.T) {
	ctx := context.Background()
	h, svc := newServer(t)
	kcal := 250.0
	in := training.FoodInput{Name: "pan mío", Basis: "g", Values: training.Nutrients{Kcal: &kcal}, Source: "etiqueta"}
	food, err := svc.SaveFood(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	follow(t, h, "/meals", url.Values{"key": {"a"}, "date": {svc.Today()}, "food_id": {food.ID}, "amount": {"100"}, "unit": {"g"}})
	now := 400.0
	in.ID, in.Values.Kcal = food.ID, &now
	if _, err = svc.SaveFood(ctx, in); err != nil {
		t.Fatal(err)
	}
	path := "/meals/" + itoa(dayOf(t, svc, "").Meals[0].ID)
	save := func(pairs ...string) training.MealItem {
		t.Helper()
		follow(t, h, path+"/update", sent(formWith(t, get(t, h, base+path).Body.String(), `name="part" value="item"`), pairs...))
		return dayOf(t, svc, "").Meals[0].Items[0]
	}
	if it := save("approximate", "1"); *it.Values.Kcal != 250 || !it.Approximate {
		t.Fatalf("item = %+v", it)
	}
	if it := save("amount", "200"); *it.Values.Kcal != 800 {
		t.Fatalf("item = %+v", it)
	}
}

func TestTargetsShowOnlyWhenSet(t *testing.T) {
	h, svc := newServer(t)
	follow(t, h, "/meals", url.Values{"key": {"a"}, "date": {svc.Today()}, "name": {"menú"}, "kcal": {"900"}, "protein_g": {"60"}, "source": {"carta"}})
	page := get(t, h, base+"/meals").Body.String()
	if strings.Contains(page, "(objetivo") {
		t.Fatal("a target nobody set")
	}
	page = follow(t, h, "/meals/goals", sent(formWith(t, page, "Objetivos al día"), "kcal", "2000", "protein_g", "50"))
	wants(t, page, "objetivo 2000 kcal, quedan 1100", "objetivo 50 g, 10 por encima")
	page = follow(t, h, "/meals/goals", sent(formWith(t, page, "Objetivos al día"), "protein_g", ""))
	if g, err := svc.Goals(context.Background()); err != nil || *g.Kcal != 2000 || g.Protein != nil {
		t.Fatalf("goals = %+v, %v", g, err)
	}
	if strings.Contains(page, "por encima") {
		t.Fatal("the cleared target still shows")
	}
}
