package websrv

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fullfran/training-mcp/internal/training"
)

// MealsPage is Comidas: a day's meals and totals, and the form that adds to
// them.
type MealsPage struct {
	Date, Prev, Next string
	Error            string
	Logged           bool
	Totals           []NutrientRow
	Warnings         []string
	Meals            []MealView
	Add              MealAddForm
	Goals            []MealField
	GoalsSince       string
	Week             []MealDay
	Average          string
}

// NutrientRow is one nutrient of a day: what was eaten, and against the target.
type NutrientRow struct{ Label, Total, Target string }

// MealDay is one of the last days. Text says so when it has no meals.
type MealDay struct {
	Date, Text string
	Logged     bool
}

type MealView struct {
	ID    int64
	Title string
	Note  string
	Items []MealItemView
}

type MealItemView struct {
	ID                             int64
	Name, Portion, Values, Source  string
	Manual, Approximate, WithFiber bool
	Amount, Unit                   string
	Units                          []string
	Fields                         []MealField
	Seen, Key                      string
}

// MealField is a number input. Was is the stored value its form is based on.
type MealField struct{ Name, Label, Value, Was string }

// MealAddForm is the form to add one item: a search, then the chosen food or
// something typed by hand.
type MealAddForm struct {
	Key, Query     string
	Searched, More bool
	Results        []FoodResult
	Food           *FoodResult
	Manual         bool
	Units          []string
	// Meal is the meal it goes to, "" for a new one.
	Meal                       string
	Name, Amount, Unit, Source string
	Type, Time                 string
	Approximate, WithFiber     bool
	Fields                     []MealField
}

type FoodResult struct{ ID, Name, Detail string }

// MealPage is one meal, to correct or delete.
type MealPage struct {
	ID                           int64
	Error                        string
	Whole                        string
	Day                          string
	Date, Time, Type, Note, Seen string
	Key                          string
	Items                        []MealItemView
}

// MealTypeOption is an entry of the type select.
type MealTypeOption struct{ Value, Label string }

func mealTypeOptions() []MealTypeOption {
	out := make([]MealTypeOption, len(training.MealTypes))
	for i, v := range training.MealTypes {
		out[i] = MealTypeOption{Value: v, Label: mealTypeLabels[v]}
	}
	return out
}

func capital(v string) string { return strings.ToUpper(v[:1]) + v[1:] }

func numberText(v *float64) string {
	if v == nil {
		return ""
	}
	return formatNumber(*v)
}

func nutrientFields(n training.Nutrients) []MealField {
	out := make([]MealField, len(training.NutrientNames))
	for i, name := range training.NutrientNames {
		out[i] = MealField{Name: name, Label: capital(nutrientLabels[name]) + " (" + nutrientUnit(name) + ")", Value: numberText(n.Of(name))}
	}
	return out
}

// typedFields are the nutrient inputs as the person left them.
func typedFields(form url.Values) []MealField {
	out := nutrientFields(training.Nutrients{})
	for i := range out {
		out[i].Value = form.Get(out[i].Name)
	}
	return out
}

// thousands is a number that could be thousands written the Spanish way, 2.000,
// or a decimal: it is refused, never read as 2.
var thousands = regexp.MustCompile(`^[1-9]\d{0,2}([.,]\d{3})+$`)

// mealNumber reads a number with a comma or a point; blank is nil.
func mealNumber(v string) (*float64, bool) {
	if thousands.MatchString(strings.TrimSpace(v)) {
		return nil, false
	}
	v = strings.ReplaceAll(strings.TrimSpace(v), ",", ".")
	if v == "" {
		return nil, true
	}
	n, err := strconv.ParseFloat(v, 64)
	return &n, err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) && n >= 0
}

func formNutrients(form url.Values) (training.Nutrients, bool) {
	var out training.Nutrients
	for _, name := range training.NutrientNames {
		v, ok := mealNumber(form.Get(name))
		if !ok {
			return out, false
		}
		out.Set(name, v)
	}
	return out, true
}

const badMealNumber = "Escribe los números sin letras ni puntos de millares, como 2000 o 9,5. Si no lo sabes, déjalo vacío."

// formMealItem reads the item of an add or a correction, and says what is
// wrong with it.
func formMealItem(form url.Values) (training.MealItemInput, string) {
	in := training.MealItemInput{FoodID: form.Get("food_id"), Unit: strings.TrimSpace(form.Get("unit")), Approximate: form.Get("approximate") == "1"}
	amount, ok := mealNumber(form.Get("amount"))
	if !ok {
		return in, badMealNumber
	}
	if amount != nil && *amount == 0 {
		return in, "La cantidad tiene que ser mayor que cero. Si no la sabes, déjala vacía."
	}
	if in.Amount = amount; amount == nil {
		in.Unit = ""
	} else if in.Unit == "" {
		return in, "Di en qué unidad está la cantidad: g, ml, plato…"
	}
	if in.FoodID != "" {
		return in, ""
	}
	if in.Name = strings.TrimSpace(form.Get("name")); in.Name == "" {
		return in, "Escribe qué comiste."
	}
	if in.Values, ok = formNutrients(form); !ok {
		return in, badMealNumber
	}
	in.Source, in.CarbsIncludeFiber = strings.TrimSpace(form.Get("source")), form.Get("with_fiber") == "1"
	if in.Source == "" && in.Values != (training.Nutrients{}) {
		return in, "Di de dónde salen los valores: la etiqueta, la carta…"
	}
	return in, ""
}

func mealsURL(b, date string) string { return b + "/meals?fecha=" + url.QueryEscape(date) }

func mealTitle(m training.Meal) string {
	title := cmp.Or(mealTypeLabels[m.Type], "Comida")
	if m.Time != "" {
		title += " · " + m.Time
	}
	return title
}

func mealItemView(it training.MealItem) MealItemView {
	return MealItemView{ID: it.ID, Name: it.Name, Portion: portionText(it), Values: cmp.Or(nutrientsText(it.Values), "valores sin indicar"), Source: it.Source,
		Manual: it.FoodID == "", Approximate: it.Approximate, WithFiber: it.CarbsIncludeFiber, Amount: numberText(it.Amount), Unit: it.Unit, Fields: nutrientFields(it.Values)}
}

func foodUnits(f training.Food) []string {
	out := []string{f.Basis}
	for _, p := range f.Portions {
		out = append(out, p.Name)
	}
	return out
}

// totalRows are a day's totals. A total some item does not give is a minimum,
// never presented as whole.
func totalRows(d training.NutritionDay) []NutrientRow {
	var out []NutrientRow
	for _, name := range training.NutrientNames {
		row := NutrientRow{Label: capital(nutrientLabels[name]), Total: "sin dato"}
		unit := " " + nutrientUnit(name)
		if v := d.Totals.Of(name); v != nil {
			row.Total = formatNumber(*v) + unit
			if slices.Contains(d.Incomplete, name) {
				row.Total = "al menos " + row.Total
			}
		}
		if d.Targets != nil {
			if target := d.Targets.Of(name); target != nil {
				row.Target = "objetivo " + formatNumber(*target) + unit
				if d.Remaining != nil {
					if left := d.Remaining.Of(name); left != nil && *left >= 0 {
						row.Target += ", quedan " + formatNumber(*left)
					} else if left != nil {
						row.Target += ", " + formatNumber(-*left) + " por encima"
					}
				}
			}
		}
		out = append(out, row)
	}
	return out
}

func dayWarnings(d training.NutritionDay) []string {
	var out []string
	if d.UnknownPortions > 0 {
		out = append(out, counted(d.UnknownPortions, "alimento sin cantidad", "alimentos sin cantidad")+".")
	}
	if len(d.Incomplete) > 0 {
		names := make([]string, len(d.Incomplete))
		for i, name := range d.Incomplete {
			names[i] = nutrientLabels[name]
		}
		out = append(out, "Totales incompletos, porque algún alimento no da el dato: "+strings.Join(names, ", ")+".")
	}
	if d.Approximate > 0 {
		out = append(out, counted(d.Approximate, "alimento es aproximado", "alimentos son aproximados")+".")
	}
	if d.MixedCarbs {
		out = append(out, "Los hidratos mezclan alimentos que cuentan la fibra y otros que no.")
	}
	return out
}

func counted(n int, one, many string) string { return strconv.Itoa(n) + " " + plural(n, one, many) }

func foodResult(id, name, source, basis string, per100 training.Nutrients) FoodResult {
	return FoodResult{ID: id, Name: name, Detail: "Por 100 " + basis + ": " + cmp.Or(nutrientsText(per100), "sin valores") + " · " + source}
}

func (s *Server) mealsPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	form := url.Values{"meal": {q.Get("comida")}, "food_id": {q.Get("alimento")}, "q": {q.Get("q")}}
	if q.Get("mano") == "1" {
		form.Set("manual", "1")
	}
	s.renderMeals(w, r, q.Get("fecha"), http.StatusOK, "", form)
}

// renderMeals shows a day. form is what the add form holds: the search and the
// food chosen, or what was typed when it was refused. Goals typed and refused
// come back in it too, marked by "goals".
func (s *Server) renderMeals(w http.ResponseWriter, r *http.Request, date string, status int, message string, form url.Values) {
	ctx, svc := r.Context(), s.service(r.Context())
	if date != "" && date < "1900" {
		date = "0"
	}
	day, err := svc.DailyNutrition(ctx, date)
	if errors.Is(err, training.ErrValidation) {
		status, message = http.StatusBadRequest, "Esa fecha no vale, así que esto es hoy: comprueba el día antes de guardar."
		day, err = svc.DailyNutrition(ctx, "")
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	at, err := time.Parse(time.DateOnly, day.Date)
	if err != nil {
		s.fail(w, err)
		return
	}
	page := MealsPage{Date: day.Date, Prev: at.AddDate(0, 0, -1).Format(time.DateOnly), Error: message, Logged: day.Logged, Totals: totalRows(day.NutritionDay), Warnings: dayWarnings(day.NutritionDay)}
	if next := at.AddDate(0, 0, 1).Format(time.DateOnly); next <= s.todayDate() {
		page.Next = next
	}
	for _, m := range day.Meals {
		view := MealView{ID: m.ID, Title: mealTitle(m), Note: m.Note}
		for _, it := range m.Items {
			view.Items = append(view.Items, mealItemView(it))
		}
		page.Meals = append(page.Meals, view)
	}
	if page.Add, err = s.mealAddForm(ctx, svc, form); err != nil {
		s.fail(w, err)
		return
	}
	if !slices.ContainsFunc(page.Meals, func(m MealView) bool { return strconv.FormatInt(m.ID, 10) == page.Add.Meal }) {
		page.Add.Meal = ""
	}
	goals, err := svc.Goals(ctx)
	if err != nil {
		s.fail(w, err)
		return
	}
	page.Goals = nutrientFields(training.Nutrients{})
	if goals != nil {
		page.Goals, page.GoalsSince = nutrientFields(goals.Nutrients), goals.Date
	}
	for i := range page.Goals {
		f := &page.Goals[i]
		f.Was = f.Value
		// A refused form keeps what the person changed, over what is stored now.
		if typed := strings.TrimSpace(form.Get(f.Name)); form.Get("goals") == "1" && typed != form.Get("was."+f.Name) {
			f.Value = typed
		}
	}
	week, err := svc.NutritionHistory(ctx, "", day.Date)
	if err != nil {
		s.fail(w, err)
		return
	}
	page.Week, page.Average = weekDays(week)
	if status != http.StatusOK {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
	}
	s.render(w, r, "meals.html", pageData{Base: s.base, Today: s.todayDate(), Meals: page, MealTypes: mealTypeOptions()})
}

// weekDays are a range's days, newest first, and its averages in words.
func weekDays(h training.NutritionHistory) ([]MealDay, string) {
	var out []MealDay
	for _, d := range h.Days {
		var parts []string
		for _, name := range []string{"kcal", "protein_g"} {
			if v := d.Totals.Of(name); v != nil {
				text := formatNumber(*v) + " kcal"
				if name != "kcal" {
					text = formatNumber(*v) + " g proteína"
				}
				if slices.Contains(d.Incomplete, name) {
					text = "al menos " + text
				}
				parts = append(parts, text)
			}
		}
		out = append(out, MealDay{Date: d.Date, Logged: true, Text: cmp.Or(strings.Join(parts, ", "), "sin valores")})
	}
	for _, date := range h.Missing {
		out = append(out, MealDay{Date: date, Text: "sin registro"})
	}
	slices.SortFunc(out, func(a, b MealDay) int { return strings.Compare(b.Date, a.Date) })
	var average []string
	for _, name := range training.NutrientNames {
		if v := h.Average.Of(name); v != nil {
			average = append(average, formatNumber(*v)+" "+nutrientUnit(name)+" de "+nutrientLabels[name]+" ("+counted(h.AverageDays[name], "día", "días")+")")
		}
	}
	return out, strings.Join(average, ", ")
}

func (s *Server) mealAddForm(ctx context.Context, svc *training.Service, form url.Values) (MealAddForm, error) {
	add := MealAddForm{Key: cmp.Or(form.Get("key"), rand.Text()), Query: strings.TrimSpace(form.Get("q")), Meal: form.Get("meal"), Manual: form.Get("manual") == "1",
		Name: form.Get("name"), Amount: form.Get("amount"), Unit: form.Get("unit"), Source: form.Get("source"), Type: form.Get("type"), Time: form.Get("time"),
		Approximate: form.Get("approximate") == "1", WithFiber: form.Get("with_fiber") == "1", Fields: typedFields(form)}
	if id := form.Get("food_id"); id != "" {
		switch d, err := svc.GetFood(ctx, id, nil); {
		case errors.Is(err, training.ErrNotFound) || errors.Is(err, training.ErrValidation):
		case err != nil:
			return add, err
		default:
			f := foodResult(d.Food.ID, d.Food.Name, d.Food.Source.Name, d.Food.Basis, d.Food.Per100)
			add.Food, add.Units, add.Manual = &f, foodUnits(d.Food), false
			return add, nil
		}
	}
	if add.Query == "" || add.Manual {
		return add, nil
	}
	found, err := svc.SearchFood(ctx, training.FoodSearch{Query: add.Query, Limit: 12})
	if err != nil && !errors.Is(err, training.ErrValidation) {
		return add, err
	}
	add.Searched, add.More = true, found.Total > len(found.Candidates)
	for _, c := range found.Candidates {
		add.Results = append(add.Results, foodResult(c.ID, c.Name, c.Source, c.Basis, c.Per100))
	}
	return add, nil
}

const refusedMeal = "No se ha guardado: hay una cantidad, un valor, una fecha o una hora que no vale."

const staleMeal = "Esta comida cambió desde que abriste la página. Revisa lo que hay ahora y vuelve a guardar."

// addMealItem logs one item, in a new meal or in one of the day's.
func (s *Server) addMealItem(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.fail(w, err)
		return
	}
	form, date := r.PostForm, r.PostForm.Get("date")
	if form.Get("food_id") == "" {
		form.Set("manual", "1")
	}
	item, message := formMealItem(form)
	if message != "" {
		s.renderMeals(w, r, date, http.StatusBadRequest, message, form)
		return
	}
	svc := s.service(r.Context())
	var result training.MealResult
	var err error
	if meal := form.Get("meal"); meal == "" {
		result, err = svc.LogMeal(r.Context(), training.MealInput{Key: form.Get("key"), Date: date, Time: form.Get("time"), Type: form.Get("type"), Items: []training.MealItemInput{item}})
	} else {
		id, parseErr := strconv.ParseInt(meal, 10, 64)
		if parseErr != nil {
			http.NotFound(w, r)
			return
		}
		result, err = svc.UpdateMeal(r.Context(), training.MealUpdate{Key: form.Get("key"), ID: id, AddItems: []training.MealItemInput{item}})
	}
	switch {
	case errors.Is(err, training.ErrIdempotencyConflict):
		form.Del("key")
		s.renderMeals(w, r, date, http.StatusConflict, "Este formulario ya se guardó con otros datos. Mira la lista y vuelve a guardar si falta este.", form)
	case errors.Is(err, training.ErrNotFound):
		s.renderMeals(w, r, date, http.StatusNotFound, "Esa comida o ese alimento ya no está. Elige otra vez.", form)
	case errors.Is(err, training.ErrValidation):
		s.renderMeals(w, r, date, http.StatusBadRequest, refusedMeal, form)
	case err != nil:
		s.fail(w, err)
	default:
		s.redirect(w, r, mealsURL(s.base, result.Meal.Date)+"&comida="+strconv.FormatInt(result.Meal.ID, 10))
	}
}

// saveNutritionGoals changes the targets the person changed on the page: one
// left blank is removed. Those that changed since are not overwritten.
func (s *Server) saveNutritionGoals(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.fail(w, err)
		return
	}
	form, date := r.PostForm, r.PostForm.Get("date")
	refuse := func(status int, message string) {
		form.Set("goals", "1")
		s.renderMeals(w, r, date, status, message, form)
	}
	base := url.Values{}
	for _, name := range training.NutrientNames {
		base.Set(name, form.Get("was."+name))
	}
	was, ok := formNutrients(base)
	if !ok {
		http.Error(w, "Petición inválida.", http.StatusBadRequest)
		return
	}
	values, ok := formNutrients(form)
	if !ok {
		refuse(http.StatusBadRequest, badMealNumber)
		return
	}
	in := training.GoalsInput{Was: &was}
	for _, name := range training.NutrientNames {
		typed, before := values.Of(name), was.Of(name)
		switch {
		case numberText(typed) == numberText(before):
		case typed == nil:
			in.Clear = append(in.Clear, name)
		default:
			in.Set.Set(name, typed)
		}
	}
	if len(in.Clear) == 0 && in.Set == (training.Nutrients{}) {
		s.redirect(w, r, mealsURL(s.base, date))
		return
	}
	svc := s.service(r.Context())
	switch _, err := svc.SetGoals(r.Context(), in); {
	case errors.Is(err, training.ErrValidation):
		// Without the check it is refused for its values, or not at all.
		now, readErr := svc.Goals(r.Context())
		if readErr != nil {
			s.fail(w, readErr)
			return
		}
		stored := training.Nutrients{}
		if now != nil {
			stored = now.Nutrients
		}
		if nutrientsText(stored) != nutrientsText(was) {
			refuse(http.StatusConflict, "Tus objetivos cambiaron desde que abriste la página. Lo que has escrito sigue aquí sin guardar: revísalo y vuelve a guardar.")
			return
		}
		refuse(http.StatusBadRequest, "Un objetivo tiene que ser mayor que cero y razonable para un día. Déjalo vacío para no tenerlo.")
	case err != nil:
		s.fail(w, err)
	default:
		s.redirect(w, r, mealsURL(s.base, date))
	}
}

// mealOf reads the meal a path names; anything else is a 404.
func (s *Server) mealOf(w http.ResponseWriter, r *http.Request) (training.Meal, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return training.Meal{}, false
	}
	m, err := s.service(r.Context()).Meal(r.Context(), id)
	if errors.Is(err, training.ErrNotFound) {
		http.NotFound(w, r)
		return m, false
	}
	if err != nil {
		s.fail(w, err)
		return m, false
	}
	return m, true
}

func (s *Server) mealPage(w http.ResponseWriter, r *http.Request) {
	if m, ok := s.mealOf(w, r); ok {
		s.renderMeal(w, r, m, http.StatusOK, "", nil)
	}
}

// renderMeal shows a meal's forms. typed is a refused form: its part of the
// page keeps what the person wrote.
func (s *Server) renderMeal(w http.ResponseWriter, r *http.Request, m training.Meal, status int, message string, typed url.Values) {
	page := MealPage{ID: m.ID, Error: message, Day: m.Date, Date: m.Date, Time: m.Time, Type: m.Type, Note: m.Note, Seen: m.Version(true, nil), Whole: m.WholeVersion(), Key: rand.Text()}
	if typed.Get("part") == "meal" {
		page.Date, page.Time, page.Type, page.Note = typed.Get("date"), typed.Get("time"), typed.Get("type"), typed.Get("note")
	}
	for _, it := range m.Items {
		view := mealItemView(it)
		view.Seen, view.Key = m.Version(false, []int64{it.ID}), rand.Text()
		if !view.Manual {
			switch d, err := s.service(r.Context()).GetFood(r.Context(), it.FoodID, nil); {
			case err == nil:
				view.Units = foodUnits(d.Food)
			case !errors.Is(err, training.ErrNotFound):
				s.fail(w, err)
				return
			}
			if it.Unit != "" && !slices.Contains(view.Units, it.Unit) {
				view.Units = append(view.Units, it.Unit)
			}
		}
		if typed.Get("part") == "item" && typed.Get("item") == strconv.FormatInt(it.ID, 10) {
			view.Amount, view.Unit, view.Approximate = typed.Get("amount"), typed.Get("unit"), typed.Get("approximate") == "1"
			if view.Manual {
				view.Name, view.Source, view.WithFiber, view.Fields = typed.Get("name"), typed.Get("source"), typed.Get("with_fiber") == "1", typedFields(typed)
			}
		}
		page.Items = append(page.Items, view)
	}
	if status != http.StatusOK {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
	}
	s.render(w, r, "meal.html", pageData{Base: s.base, Today: s.todayDate(), Meal: page, MealTypes: mealTypeOptions()})
}

// updateMeal corrects one part of a meal: its header ("meal"), an item
// ("item") or taking an item out ("remove").
func (s *Server) updateMeal(w http.ResponseWriter, r *http.Request) {
	m, ok := s.mealOf(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, err)
		return
	}
	form := r.PostForm
	in := training.MealUpdate{Key: form.Get("key"), ID: m.ID, Seen: form.Get("seen")}
	if part := form.Get("part"); part == "meal" {
		changed := func(name, stored string) *string {
			v := formText(form.Get(name))
			if v == stored {
				return nil
			}
			return &v
		}
		in.Date, in.Time, in.Type, in.Note = changed("date", m.Date), changed("time", m.Time), changed("type", m.Type), changed("note", m.Note)
		if in.Date == nil && in.Time == nil && in.Type == nil && in.Note == nil {
			s.redirect(w, r, mealsURL(s.base, m.Date))
			return
		}
	} else {
		id, err := strconv.ParseInt(form.Get("item"), 10, 64)
		if err != nil || (part != "item" && part != "remove") {
			http.Error(w, "Petición inválida.", http.StatusBadRequest)
			return
		}
		if part == "remove" {
			in.RemoveItems = []int64{id}
		} else {
			// The food is the item's own, never one the form names.
			form.Del("food_id")
			i := slices.IndexFunc(m.Items, func(it training.MealItem) bool { return it.ID == id })
			if i < 0 {
				s.renderMeal(w, r, m, http.StatusConflict, staleMeal, form)
				return
			}
			stored := m.Items[i]
			if stored.FoodID != "" {
				form.Set("food_id", stored.FoodID)
			}
			item, message := formMealItem(form)
			if message != "" {
				s.renderMeal(w, r, m, http.StatusBadRequest, message, form)
				return
			}
			in.ChangeItems = []training.MealItemChange{{ItemID: id, MealItemInput: item}}
			// The same portion keeps the values it was logged with.
			if stored.FoodID != "" && numberText(item.Amount) == numberText(stored.Amount) && item.Unit == stored.Unit {
				stored.Approximate = item.Approximate
				in.Resolved = []training.MealItem{stored}
			}
		}
	}
	switch result, err := s.service(r.Context()).UpdateMeal(r.Context(), in); {
	case errors.Is(err, training.ErrNotFound):
		s.renderMeal(w, r, m, http.StatusNotFound, "Ese alimento ya no está en el catálogo. Quítalo y añádelo otra vez.", form)
	case errors.Is(err, training.ErrIdempotencyConflict):
		s.renderMeal(w, r, m, http.StatusConflict, "Este formulario ya se guardó con otros datos. Revisa la comida y vuelve a guardar.", form)
	case errors.Is(err, training.ErrValidation):
		if in.Seen != in.VersionIn(m) {
			s.renderMeal(w, r, m, http.StatusConflict, staleMeal, form)
			return
		}
		message := refusedMeal
		if len(in.RemoveItems) > 0 {
			message = "Es lo único que queda en la comida: bórrala entera."
		}
		s.renderMeal(w, r, m, http.StatusBadRequest, message, form)
	case err != nil:
		s.fail(w, err)
	default:
		if form.Get("part") == "meal" {
			s.redirect(w, r, mealsURL(s.base, result.Meal.Date))
			return
		}
		s.redirect(w, r, s.base+"/meals/"+strconv.FormatInt(m.ID, 10))
	}
}

func (s *Server) deleteMeal(w http.ResponseWriter, r *http.Request) {
	m, ok := s.mealOf(w, r)
	if !ok {
		return
	}
	switch err := s.service(r.Context()).DeleteMeal(r.Context(), m.ID, r.PostFormValue("seen")); {
	case errors.Is(err, training.ErrValidation):
		s.renderMeal(w, r, m, http.StatusConflict, staleMeal, nil)
	case errors.Is(err, training.ErrNotFound):
		http.NotFound(w, r)
	case err != nil:
		s.fail(w, err)
	default:
		s.redirect(w, r, mealsURL(s.base, m.Date))
	}
}
