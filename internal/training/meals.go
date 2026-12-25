package training

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Meal journal (#120). A meal is a day's entry with one or more items, each a
// catalogue food or something the person described. An item keeps its own copy
// of the name, values and source it was logged with: a food corrected or
// removed later changes no past meal.
//
// Totals add what is known and name what is not. A day without meals has no
// totals: nothing logged is not zero eaten.

// Meal types.
const (
	MealBreakfast = "breakfast"
	MealLunch     = "lunch"
	MealDinner    = "dinner"
	MealSnack     = "snack"
)

// MealTypes are the values a meal's type takes; empty is not said.
var MealTypes = []string{MealBreakfast, MealLunch, MealDinner, MealSnack}

const (
	MaxMealItems            = 30
	MaxMealNote             = 500
	MaxMealUnitLen          = 40
	MaxNutritionDays        = 92
	defaultNutritionDays    = 7
	maxItemKcal             = 20000
	maxItemGrams            = 5000
	maxGoalKcal             = 20000
	maxGoalGrams            = 2000
	mealClock               = "15:04"
	mealDate                = "2006-01-02"
	mealVersionLen          = 8
	errMealChangedInBetween = "meal %d changed after this was prepared; read it again and send the change again"
)

// NutrientNames are the nutrients kept, by their JSON names.
var NutrientNames = []string{"kcal", "protein_g", "carbs_g", "fat_g", "fiber_g"}

// Of is the nutrient with a JSON name, nil when it is unknown.
func (n Nutrients) Of(name string) *float64 {
	switch name {
	case "kcal":
		return n.Kcal
	case "protein_g":
		return n.Protein
	case "carbs_g":
		return n.Carbs
	case "fat_g":
		return n.Fat
	case "fiber_g":
		return n.Fiber
	}
	return nil
}

// Set changes the nutrient with a JSON name.
func (n *Nutrients) Set(name string, v *float64) {
	switch name {
	case "kcal":
		n.Kcal = v
	case "protein_g":
		n.Protein = v
	case "carbs_g":
		n.Carbs = v
	case "fat_g":
		n.Fat = v
	case "fiber_g":
		n.Fiber = v
	}
}

// ErrNoMealJournal is a journal call on a store that keeps none.
var ErrNoMealJournal = errors.New("this store keeps no meal journal")

// MealItem is one thing eaten, as logged.
type MealItem struct {
	ID int64 `json:"item_id"`
	// FoodID is the catalogue food the values were copied from; empty for
	// something the person described.
	FoodID string `json:"food_id,omitempty"`
	Name   string `json:"name"`
	// Amount and Unit are as said; no amount is an unknown portion.
	Amount *float64 `json:"amount"`
	Unit   string   `json:"unit,omitempty"`
	// Quantity is Amount in Basis, for a catalogue food.
	Quantity *float64  `json:"quantity,omitempty"`
	Basis    string    `json:"basis,omitempty"`
	Values   Nutrients `json:"values"`
	Missing  []string  `json:"missing"`
	// CarbsIncludeFiber: see Food.
	CarbsIncludeFiber bool `json:"carbs_include_fiber"`
	// Approximate says the amount or the values are an estimate.
	Approximate bool `json:"approximate"`
	// Source and SourceVersion say where the values came from, and which
	// release or edit of it.
	Source        string `json:"source,omitempty"`
	SourceVersion string `json:"source_version,omitempty"`
}

// Meal is one entry of the journal.
type Meal struct {
	ID   int64  `json:"meal_id"`
	Date string `json:"date"`
	Time string `json:"time,omitempty"`
	// UTCOffset is the local clock's offset then, such as +02:00: at Time, or at
	// noon when no time was said.
	UTCOffset string     `json:"utc_offset"`
	Type      string     `json:"type,omitempty"`
	Note      string     `json:"note,omitempty"`
	Items     []MealItem `json:"items"`
	Intake
}

// Intake is what some items add up to.
type Intake struct {
	// Totals add the known values; nil when no item gives one.
	Totals Nutrients `json:"totals"`
	// Incomplete names the nutrients some item does not give: their totals are
	// a minimum.
	Incomplete []string `json:"incomplete"`
	// UnknownPortions and Approximate count items.
	UnknownPortions int `json:"unknown_portions"`
	Approximate     int `json:"approximate_items"`
	// MixedCarbs: some carbohydrate counts fiber and some does not.
	MixedCarbs bool `json:"mixed_carbs"`
}

func intakeOf(items []MealItem) Intake {
	out := Intake{Incomplete: []string{}}
	withFiber, without := false, false
	for _, name := range NutrientNames {
		sum, known := 0.0, false
		for _, it := range items {
			v := it.Values.Of(name)
			if v == nil {
				if !slices.Contains(out.Incomplete, name) {
					out.Incomplete = append(out.Incomplete, name)
				}
				continue
			}
			sum, known = sum+*v, true
		}
		if known {
			sum = round2(sum)
			out.Totals.Set(name, &sum)
		}
	}
	for _, it := range items {
		if it.Amount == nil {
			out.UnknownPortions++
		}
		if it.Approximate {
			out.Approximate++
		}
		if it.Values.Carbs != nil && *it.Values.Carbs > 0 {
			withFiber, without = withFiber || it.CarbsIncludeFiber, without || !it.CarbsIncludeFiber
		}
	}
	out.MixedCarbs = withFiber && without
	return out
}

// Shown fills in what is worked out from the stored items.
func (m Meal) Shown() Meal {
	if m.Items == nil {
		m.Items = []MealItem{}
	}
	for i := range m.Items {
		m.Items[i].Missing = m.Items[i].Values.missing()
	}
	m.Intake = intakeOf(m.Items)
	return m
}

// Version identifies the parts of a meal a change is based on: its date, time,
// type and note, and the items named.
func (m Meal) Version(header bool, items []int64) string {
	parts := []any{}
	if header {
		parts = append(parts, []string{m.Date, m.Time, m.Type, m.Note})
	}
	items = slices.Clone(items)
	slices.Sort(items)
	for _, id := range slices.Compact(items) {
		// An item already gone has its own version, so its change is refused.
		parts = append(parts, id)
		for _, it := range m.Items {
			if it.ID == id {
				it.Missing = nil
				parts = append(parts, it)
			}
		}
	}
	data, _ := json.Marshal(parts)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:mealVersionLen])
}

// WholeVersion identifies everything in a meal, so a meal that gained, lost or
// changed an item has another one.
func (m Meal) WholeVersion() string {
	ids := make([]int64, len(m.Items))
	for i, it := range m.Items {
		ids[i] = it.ID
	}
	return m.Version(true, ids)
}

// MealItemInput is an item as given. With FoodID the catalogue gives the name
// and values. Without it Name is required, and Values are those of the whole
// amount eaten, with their Source.
type MealItemInput struct {
	FoodID            string    `json:"food_id,omitempty"`
	Name              string    `json:"name,omitempty"`
	Amount            *float64  `json:"amount,omitempty"`
	Unit              string    `json:"unit,omitempty"`
	Values            Nutrients `json:"values"`
	CarbsIncludeFiber bool      `json:"carbs_include_fiber,omitempty"`
	Source            string    `json:"source,omitempty"`
	Approximate       bool      `json:"approximate,omitempty"`
}

// ResolveMealItems turns items as given into the entries they are stored as,
// with their values copied. A write that waits for approval resolves them when
// it is proposed, so what is approved is what was shown.
func (s *Service) ResolveMealItems(ctx context.Context, in []MealItemInput) ([]MealItem, error) {
	c, err := s.foodCatalog(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]MealItem, 0, len(in))
	for i, it := range in {
		resolved, err := c.mealItem(it)
		if err != nil {
			return nil, fmt.Errorf("item %d: %w", i+1, err)
		}
		out = append(out, resolved)
	}
	return out, nil
}

func (c foodCatalog) mealItem(in MealItemInput) (MealItem, error) {
	fail := func(format string, args ...any) (MealItem, error) {
		return MealItem{}, fmt.Errorf("%w: "+format, append([]any{ErrValidation}, args...)...)
	}
	unit := strings.Join(strings.Fields(in.Unit), " ")
	if (in.Amount == nil) != (unit == "") {
		return fail("give amount and unit together, or neither when the portion is unknown")
	}
	if in.Amount != nil && !(*in.Amount > 0 && *in.Amount <= MaxFoodAmount) {
		return fail("amount must be above 0 and at most %d", MaxFoodAmount)
	}
	if utf8.RuneCountInString(unit) > max(MaxMealUnitLen, MaxFoodNameLen) {
		return fail("unit is too long")
	}
	out := MealItem{FoodID: in.FoodID, Amount: in.Amount, Unit: unit, Approximate: in.Approximate}
	if in.FoodID != "" {
		if in.Name != "" || in.Source != "" || in.CarbsIncludeFiber || len(in.Values.missing()) < len(NutrientNames) {
			return fail("food_id already gives the name, values and source; to use others leave food_id out")
		}
		f, ok := c.current(in.FoodID)
		if !ok {
			return MealItem{}, fmt.Errorf("%w: no food %s; find it with search_food", ErrNotFound, in.FoodID)
		}
		out.FoodID, out.Name, out.Basis, out.CarbsIncludeFiber = f.ID, f.Name, f.Basis, f.CarbsIncludeFiber
		out.Source, out.SourceVersion = f.Source.Name, cmp.Or(f.Source.Release, f.UpdatedAt)
		if in.Amount != nil {
			serving, err := f.serving(FoodAmount{Amount: *in.Amount, Unit: unit})
			if err != nil {
				return MealItem{}, err
			}
			out.Quantity, out.Values = &serving.Quantity, serving.Values
		}
		out.Missing = out.Values.missing()
		return out, nil
	}

	name, ok := validFoodName(in.Name)
	if !ok {
		return fail("give food_id, or a name of 1 to %d characters", MaxFoodNameLen)
	}
	out.Name, out.CarbsIncludeFiber = name, in.CarbsIncludeFiber
	out.Source = strings.Join(strings.Fields(in.Source), " ")
	if len(out.Source) > MaxFoodSourceLen {
		return fail("source is at most %d characters", MaxFoodSourceLen)
	}
	known := len(in.Values.missing()) < len(NutrientNames)
	if known && out.Source == "" {
		return fail("say in source where the values of %q come from", name)
	}
	solids := 0.0
	for _, nutrient := range NutrientNames {
		v := in.Values.Of(nutrient)
		if v == nil {
			continue
		}
		limit := float64(maxItemGrams)
		if nutrient == "kcal" {
			limit = maxItemKcal
		}
		if !(*v >= 0 && *v <= limit) {
			return fail("%s must be between 0 and %g", nutrient, limit)
		}
		if nutrient != "kcal" && (nutrient != "fiber_g" || !in.CarbsIncludeFiber || in.Values.Carbs == nil) {
			solids += *v
		}
	}
	if in.CarbsIncludeFiber && in.Values.Fiber != nil && in.Values.Carbs != nil && *in.Values.Fiber > *in.Values.Carbs {
		return fail("carbs_include_fiber says carbs_g counts the fiber, but fiber_g is larger")
	}
	if in.Amount != nil && strings.EqualFold(unit, UnitGram) {
		if solids > *in.Amount*foodRoundingSlack {
			return fail("the macros weigh %g g, more than the %g g eaten", round2(solids), *in.Amount)
		}
		if in.Values.Kcal != nil && *in.Values.Kcal > *in.Amount*maxKcalPer100/100 {
			return fail("%g kcal in %g g is more than pure fat has; check that it is kcal and not kJ", *in.Values.Kcal, *in.Amount)
		}
	}
	out.Values = in.Values.rounded()
	out.Missing = out.Values.missing()
	return out, nil
}

// MealInput is a meal to log. Items may come Resolved already.
type MealInput struct {
	Key  string
	Date string
	// DateAssumed says Date is the day it was said, not one the person gave.
	DateAssumed bool
	Time        string
	Type        string
	Note        string
	Items       []MealItemInput
	Resolved    []MealItem
}

// MealRecord is a validated meal to store.
type MealRecord struct {
	Key         string
	Fingerprint string
	Meal        Meal
}

// MealResult is a stored meal. Replayed says the key had already logged it.
type MealResult struct {
	Meal     Meal `json:"meal"`
	Replayed bool `json:"replayed"`
}

// MealPatch is a change to a meal: only what is given changes. A Change item
// replaces the one with its ID whole.
type MealPatch struct {
	Date *string
	Time *string
	Type *string
	Note *string
	// Change are the items to replace, by their IDs, and Add those to append.
	Change []MealItem
	Add    []MealItem
	Remove []int64
	// Seen is the Meal.Version the change is based on; empty skips the check.
	Seen string
}

func (p MealPatch) header() bool {
	return p.Date != nil || p.Time != nil || p.Type != nil || p.Note != nil
}

func (p MealPatch) touched() []int64 {
	ids := slices.Clone(p.Remove)
	for _, it := range p.Change {
		ids = append(ids, it.ID)
	}
	return ids
}

// Apply is the meal after the patch, or why it cannot be. offset is the local
// clock's at a date and time.
func (p MealPatch) Apply(m Meal, offset func(date, at string) (string, error)) (Meal, error) {
	fail := func(format string, args ...any) (Meal, error) {
		return Meal{}, fmt.Errorf("%w: "+format, append([]any{ErrValidation}, args...)...)
	}
	for _, id := range p.touched() {
		if !slices.ContainsFunc(m.Items, func(it MealItem) bool { return it.ID == id }) {
			return Meal{}, fmt.Errorf("%w: meal %d has no item %d", ErrNotFound, m.ID, id)
		}
	}
	if p.Seen != "" && p.Seen != m.Version(p.header(), p.touched()) {
		return fail(errMealChangedInBetween, m.ID)
	}
	for _, f := range []struct {
		from *string
		to   *string
	}{{p.Date, &m.Date}, {p.Time, &m.Time}, {p.Type, &m.Type}, {p.Note, &m.Note}} {
		if f.from != nil {
			*f.to = *f.from
		}
	}
	if p.Date != nil || p.Time != nil {
		var err error
		if m.UTCOffset, err = offset(m.Date, m.Time); err != nil {
			return Meal{}, err
		}
	}
	items := []MealItem{}
	for _, it := range m.Items {
		if slices.Contains(p.Remove, it.ID) {
			continue
		}
		for _, changed := range p.Change {
			if changed.ID == it.ID {
				it = changed
			}
		}
		items = append(items, it)
	}
	for _, it := range p.Add {
		it.ID = 0
		items = append(items, it)
	}
	if len(items) == 0 {
		return fail("a meal keeps at least one item; delete the meal instead")
	}
	if len(items) > MaxMealItems {
		return fail("a meal holds at most %d items", MaxMealItems)
	}
	m.Items = items
	return m, nil
}

// MealUpdate is a patch as given. ChangeItems and AddItems may come resolved
// already, in the same order.
type MealUpdate struct {
	Key         string
	ID          int64
	Date        *string
	Time        *string
	Type        *string
	Note        *string
	ChangeItems []MealItemChange
	AddItems    []MealItemInput
	RemoveItems []int64
	Resolved    []MealItem
	Seen        string
}

// MealItemChange replaces one item of a meal whole.
type MealItemChange struct {
	ItemID int64 `json:"item_id"`
	MealItemInput
}

// Inputs are the items to resolve: the changed ones, then the added.
func (u MealUpdate) Inputs() []MealItemInput {
	out := make([]MealItemInput, 0, len(u.ChangeItems)+len(u.AddItems))
	for _, it := range u.ChangeItems {
		out = append(out, it.MealItemInput)
	}
	return append(out, u.AddItems...)
}

// VersionIn is the version of what the update touches in a meal (its Seen).
func (u MealUpdate) VersionIn(m Meal) string {
	p := MealPatch{Date: u.Date, Time: u.Time, Type: u.Type, Note: u.Note, Remove: u.RemoveItems}
	for _, it := range u.ChangeItems {
		p.Change = append(p.Change, MealItem{ID: it.ItemID})
	}
	return m.Version(p.header(), p.touched())
}

// MealUpdateRecord is a validated update to store. Apply runs inside the
// store's transaction on the meal as it is then.
type MealUpdateRecord struct {
	Key         string
	Fingerprint string
	ID          int64
	Apply       func(Meal) (Meal, error)
}

// MealStore is the part of a store that keeps the meal journal.
type MealStore interface {
	LogMeal(context.Context, MealRecord) (MealResult, error)
	UpdateMeal(context.Context, MealUpdateRecord) (MealResult, error)
	Meal(context.Context, int64) (Meal, error)
	// Meals are the meals of a date range, by date, then time (those without
	// one last), then id.
	Meals(ctx context.Context, from, to string) ([]Meal, error)
	// DeleteMeal calls check with the meal in the same transaction.
	DeleteMeal(ctx context.Context, id int64, check func(Meal) error) error
	// NutritionGoals are every dated set of targets, oldest first.
	NutritionGoals(context.Context) ([]NutritionGoals, error)
	// PatchNutritionGoals starts a set on a date from the one in force then,
	// if there is none, and changes the named nutrients in it. nil clears one.
	// It calls check with the targets in force in the same transaction.
	PatchNutritionGoals(ctx context.Context, date string, changes map[string]*float64, check func(Nutrients) error) error
}

func (s *Service) meals() (MealStore, error) {
	ms, ok := s.store.(MealStore)
	if !ok {
		return nil, ErrNoMealJournal
	}
	return ms, nil
}

// mealOffset is the local clock's offset at a date and time. A time the clocks
// skipped that day never happened; one they repeated is the first.
func (s *Service) mealOffset(date, at string) (string, error) {
	if !validDate(date) {
		return "", fmt.Errorf("%w: date must be YYYY-MM-DD", ErrValidation)
	}
	if date > s.Today() {
		return "", fmt.Errorf("%w: date must not be in the future", ErrValidation)
	}
	clock := at
	if at == "" {
		clock = "12:00"
	}
	t, err := time.ParseInLocation(mealDate+" "+mealClock, date+" "+clock, s.clock().Location())
	if err != nil || len(clock) != len(mealClock) {
		return "", fmt.Errorf("%w: time must be HH:MM", ErrValidation)
	}
	if t.Format(mealClock) != clock {
		return "", fmt.Errorf("%w: the clocks skipped %s on %s; ask what time it was", ErrValidation, clock, date)
	}
	// On a repeated hour the earlier reading is the one before the change.
	if earlier := t.Add(-time.Hour); at != "" && earlier.Format(mealDate+" "+mealClock) == date+" "+clock {
		t = earlier
	}
	return t.Format("-07:00"), nil
}

func validMealText(kind, note string) (string, error) {
	note = strings.TrimSpace(note)
	if kind != "" && !slices.Contains(MealTypes, kind) {
		return "", fmt.Errorf("%w: type must be one of %s", ErrValidation, strings.Join(MealTypes, ", "))
	}
	if utf8.RuneCountInString(note) > MaxMealNote {
		return "", fmt.Errorf("%w: note is at most %d characters", ErrValidation, MaxMealNote)
	}
	return note, nil
}

func mealFingerprint(request any) (string, error) {
	data, err := json.Marshal(request)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func validMealKey(key string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" || len(key) > 128 {
		return "", fmt.Errorf("%w: idempotency_key is required, at most 128 bytes", ErrValidation)
	}
	return key, nil
}

// LogMeal stores a meal with all its items, or nothing.
func (s *Service) LogMeal(ctx context.Context, in MealInput) (MealResult, error) {
	ms, err := s.meals()
	if err != nil {
		return MealResult{}, err
	}
	key, err := validMealKey(in.Key)
	if err != nil {
		return MealResult{}, err
	}
	if in.Date == "" {
		in.Date, in.DateAssumed = s.Today(), true
	}
	offset, err := s.mealOffset(in.Date, in.Time)
	if err != nil {
		return MealResult{}, err
	}
	note, err := validMealText(in.Type, in.Note)
	if err != nil {
		return MealResult{}, err
	}
	if len(in.Items) == 0 || len(in.Items) > MaxMealItems {
		return MealResult{}, fmt.Errorf("%w: a meal has 1 to %d items", ErrValidation, MaxMealItems)
	}
	items := in.Resolved
	if len(items) != len(in.Items) {
		if items, err = s.ResolveMealItems(ctx, in.Items); err != nil {
			return MealResult{}, err
		}
	}
	// Neither an assumed date nor the copied values are part of the request: a
	// retry after midnight, or after the catalogue changed, is the same one.
	said := in.Date
	if in.DateAssumed {
		said = ""
	}
	fingerprint, err := mealFingerprint([]any{"meal.log", said, in.Time, in.Type, note, in.Items})
	if err != nil {
		return MealResult{}, err
	}
	out, err := ms.LogMeal(ctx, MealRecord{Key: key, Fingerprint: fingerprint,
		Meal: Meal{Date: in.Date, Time: in.Time, UTCOffset: offset, Type: in.Type, Note: note, Items: items}})
	out.Meal = out.Meal.Shown()
	return out, err
}

// UpdateMeal changes only what the update names, all or nothing.
func (s *Service) UpdateMeal(ctx context.Context, in MealUpdate) (MealResult, error) {
	ms, err := s.meals()
	if err != nil {
		return MealResult{}, err
	}
	key, err := validMealKey(in.Key)
	if err != nil {
		return MealResult{}, err
	}
	if in.ID <= 0 {
		return MealResult{}, fmt.Errorf("%w: meal_id must be positive", ErrValidation)
	}
	kind, note := "", ""
	if in.Type != nil {
		kind = *in.Type
	}
	if in.Note != nil {
		note = *in.Note
	}
	if note, err = validMealText(kind, note); err != nil {
		return MealResult{}, err
	}
	p := MealPatch{Date: in.Date, Time: in.Time, Type: in.Type, Remove: in.RemoveItems, Seen: in.Seen}
	if in.Note != nil {
		p.Note = &note
	}
	inputs := in.Inputs()
	if !p.header() && len(inputs) == 0 && len(in.RemoveItems) == 0 {
		return MealResult{}, fmt.Errorf("%w: nothing to change", ErrValidation)
	}
	if len(inputs) > MaxMealItems || len(in.RemoveItems) > MaxMealItems {
		return MealResult{}, fmt.Errorf("%w: a meal holds at most %d items", ErrValidation, MaxMealItems)
	}
	touched := slices.Clone(in.RemoveItems)
	for _, it := range in.ChangeItems {
		touched = append(touched, it.ItemID)
	}
	slices.Sort(touched)
	if len(slices.Compact(slices.Clone(touched))) != len(touched) {
		return MealResult{}, fmt.Errorf("%w: name each item once", ErrValidation)
	}
	items := in.Resolved
	if len(items) != len(inputs) {
		if items, err = s.ResolveMealItems(ctx, inputs); err != nil {
			return MealResult{}, err
		}
	}
	items = slices.Clone(items)
	for i, it := range in.ChangeItems {
		items[i].ID = it.ItemID
	}
	p.Change, p.Add = items[:len(in.ChangeItems)], items[len(in.ChangeItems):]
	fingerprint, err := mealFingerprint([]any{"meal.update", in.ID, in.Date, in.Time, in.Type, p.Note, in.ChangeItems, in.AddItems, touched, len(in.RemoveItems)})
	if err != nil {
		return MealResult{}, err
	}
	out, err := ms.UpdateMeal(ctx, MealUpdateRecord{Key: key, Fingerprint: fingerprint, ID: in.ID,
		Apply: func(m Meal) (Meal, error) { return p.Apply(m, s.mealOffset) }})
	out.Meal = out.Meal.Shown()
	return out, err
}

// Meal reads one meal.
func (s *Service) Meal(ctx context.Context, id int64) (Meal, error) {
	ms, err := s.meals()
	if err != nil {
		return Meal{}, err
	}
	m, err := ms.Meal(ctx, id)
	return m.Shown(), err
}

// DeleteMeal removes a meal with its items. seen is the WholeVersion of the
// meal the person saw: a meal that changed since is not deleted. Empty skips
// the check.
func (s *Service) DeleteMeal(ctx context.Context, id int64, seen string) error {
	ms, err := s.meals()
	if err != nil {
		return err
	}
	if id <= 0 {
		return fmt.Errorf("%w: meal_id must be positive", ErrValidation)
	}
	return ms.DeleteMeal(ctx, id, func(m Meal) error {
		if seen != "" && seen != m.WholeVersion() {
			return fmt.Errorf("%w: the meal changed after this was proposed; read it again and ask before deleting it", ErrValidation)
		}
		return nil
	})
}

// NutritionGoals are the daily targets the person set, in force from Date
// until a later set. A nil one is not set. Nothing here suggests them.
type NutritionGoals struct {
	Date string `json:"since"`
	Nutrients
}

func (g NutritionGoals) set() bool { return len(g.missing()) < len(NutrientNames) }

func goalsOn(all []NutritionGoals, date string) *NutritionGoals {
	for _, g := range slices.Backward(all) {
		if g.Date <= date {
			if !g.set() {
				return nil
			}
			return &g
		}
	}
	return nil
}

// Goals are the targets in force today, nil when none is set.
func (s *Service) Goals(ctx context.Context) (*NutritionGoals, error) {
	ms, err := s.meals()
	if err != nil {
		return nil, err
	}
	all, err := ms.NutritionGoals(ctx)
	return goalsOn(all, s.Today()), err
}

// GoalsInput changes the targets from today on: the values Set, and those
// named in Clear. The rest stay.
type GoalsInput struct {
	Set   Nutrients
	Clear []string
	// Was are the targets the change is based on; nil skips the check.
	Was *Nutrients
}

// SetGoals changes the person's daily targets.
func (s *Service) SetGoals(ctx context.Context, in GoalsInput) (*NutritionGoals, error) {
	ms, err := s.meals()
	if err != nil {
		return nil, err
	}
	changes := map[string]*float64{}
	for _, name := range NutrientNames {
		if v := in.Set.Of(name); v != nil {
			limit := float64(maxGoalGrams)
			if name == "kcal" {
				limit = maxGoalKcal
			}
			if !(*v > 0 && *v <= limit) {
				return nil, fmt.Errorf("%w: %s must be above 0 and at most %g", ErrValidation, name, limit)
			}
			r := round2(*v)
			if r == 0 {
				return nil, fmt.Errorf("%w: %s is too small", ErrValidation, name)
			}
			changes[name] = &r
		}
	}
	for _, name := range in.Clear {
		if _, twice := changes[name]; twice || !slices.Contains(NutrientNames, name) {
			return nil, fmt.Errorf("%w: clear takes %s, each once and without a value", ErrValidation, strings.Join(NutrientNames, ", "))
		}
		changes[name] = nil
	}
	if len(changes) == 0 {
		return nil, fmt.Errorf("%w: give at least one target", ErrValidation)
	}
	current, err := s.Goals(ctx)
	if err != nil {
		return nil, err
	}
	now, same := Nutrients{}, true
	if current != nil {
		now = current.Nutrients
	}
	for name, want := range changes {
		same = same && equalValue(now.Of(name), want)
	}
	if same {
		return current, nil
	}
	err = ms.PatchNutritionGoals(ctx, s.Today(), changes, func(now Nutrients) error {
		for name, want := range changes {
			have := now.Of(name)
			if in.Was == nil || equalValue(have, want) || equalValue(have, in.Was.Of(name)) {
				continue
			}
			return fmt.Errorf("%w: the %s target changed after this was proposed; read it with get_nutrition_goals and send the change again", ErrValidation, name)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.Goals(ctx)
}

func equalValue(a, b *float64) bool {
	return (a == nil) == (b == nil) && (a == nil || math.Abs(*a-*b) < 0.005)
}

// NutritionDay is a day's intake beside its targets.
type NutritionDay struct {
	Date string `json:"date"`
	// Logged is false when the day has no meals: its intake is unknown.
	Logged bool `json:"logged"`
	Count  int  `json:"meal_count"`
	Intake
	// Targets are those in force that day. Remaining is target minus total,
	// negative above it, only for the nutrients every item gives.
	Targets   *NutritionGoals `json:"targets,omitempty"`
	Remaining *Nutrients      `json:"remaining,omitempty"`
}

// NutritionDetail is a day with its meals.
type NutritionDetail struct {
	NutritionDay
	Meals []Meal `json:"meals"`
}

func nutritionDay(date string, meals []Meal, goals []NutritionGoals) NutritionDay {
	var items []MealItem
	for _, m := range meals {
		items = append(items, m.Items...)
	}
	out := NutritionDay{Date: date, Logged: len(meals) > 0, Count: len(meals), Intake: intakeOf(items), Targets: goalsOn(goals, date)}
	if out.Targets == nil || !out.Logged {
		return out
	}
	left := Nutrients{}
	for _, name := range NutrientNames {
		target, total := out.Targets.Of(name), out.Totals.Of(name)
		if target != nil && total != nil && !slices.Contains(out.Incomplete, name) {
			v := round2(*target - *total)
			left.Set(name, &v)
		}
	}
	out.Remaining = &left
	return out
}

// DailyNutrition is one day's intake, today by default.
func (s *Service) DailyNutrition(ctx context.Context, date string) (NutritionDetail, error) {
	ms, err := s.meals()
	if err != nil {
		return NutritionDetail{}, err
	}
	date = cmp.Or(date, s.Today())
	if !validDate(date) || date > s.Today() {
		return NutritionDetail{}, fmt.Errorf("%w: date must be YYYY-MM-DD, not in the future", ErrValidation)
	}
	meals, err := ms.Meals(ctx, date, date)
	if err != nil {
		return NutritionDetail{}, err
	}
	goals, err := ms.NutritionGoals(ctx)
	if err != nil {
		return NutritionDetail{}, err
	}
	out := NutritionDetail{NutritionDay: nutritionDay(date, meals, goals), Meals: []Meal{}}
	for _, m := range meals {
		out.Meals = append(out.Meals, m.Shown())
	}
	return out, nil
}

// NutritionHistory is a range of days.
type NutritionHistory struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Days are the ones with meals, oldest first; Missing are the rest.
	Days    []NutritionDay `json:"days"`
	Missing []string       `json:"days_without_meals"`
	// Average is per nutrient over the days that give it whole, counted in
	// AverageDays. Today, still open, is left out.
	Average     Nutrients      `json:"average"`
	AverageDays map[string]int `json:"average_days"`
}

// NutritionHistory reads from..to, the last 7 days by default.
func (s *Service) NutritionHistory(ctx context.Context, from, to string) (NutritionHistory, error) {
	ms, err := s.meals()
	if err != nil {
		return NutritionHistory{}, err
	}
	today := s.Today()
	to = cmp.Or(to, today)
	// Days are counted on the calendar, so no clock change adds or loses one.
	end, err := time.Parse(mealDate, to)
	if err != nil || to > today {
		return NutritionHistory{}, fmt.Errorf("%w: to must be YYYY-MM-DD, not in the future", ErrValidation)
	}
	from = cmp.Or(from, end.AddDate(0, 0, 1-defaultNutritionDays).Format(mealDate))
	start, err := time.Parse(mealDate, from)
	if err != nil || from > to || end.Sub(start) >= MaxNutritionDays*24*time.Hour {
		return NutritionHistory{}, fmt.Errorf("%w: from must be YYYY-MM-DD, not after to, and the range at most %d days", ErrValidation, MaxNutritionDays)
	}
	meals, err := ms.Meals(ctx, from, to)
	if err != nil {
		return NutritionHistory{}, err
	}
	goals, err := ms.NutritionGoals(ctx)
	if err != nil {
		return NutritionHistory{}, err
	}
	byDate := map[string][]Meal{}
	for _, m := range meals {
		byDate[m.Date] = append(byDate[m.Date], m)
	}
	out := NutritionHistory{From: from, To: to, Days: []NutritionDay{}, Missing: []string{}, AverageDays: map[string]int{}}
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		date := day.Format(mealDate)
		if len(byDate[date]) == 0 {
			out.Missing = append(out.Missing, date)
			continue
		}
		out.Days = append(out.Days, nutritionDay(date, byDate[date], goals))
	}
	for _, name := range NutrientNames {
		sum := 0.0
		for _, d := range out.Days {
			if v := d.Totals.Of(name); v != nil && d.Date != today && !slices.Contains(d.Incomplete, name) {
				sum += *v
				out.AverageDays[name]++
			}
		}
		if n := out.AverageDays[name]; n > 0 {
			mean := round2(sum / float64(n))
			out.Average.Set(name, &mean)
		}
	}
	return out, nil
}
