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
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Food catalogue (#119). A food comes from one of two layers:
//
//   - own: foods the person saved, from a label or their own measurement;
//   - public: USDA SR Legacy, vendored, with Spanish names mapped beside it.
//
// Own foods and aliases belong to one person. Correcting a public food saves
// an own one that points at it (copy on write): it takes its place and its
// names in that person's searches, and the public values stay as they were.
//
// Values are per 100 of the food's basis, grams or millilitres. The two are
// never converted into each other: nothing here knows a density. A value the
// source does not give stays missing.

// Units a food's values and amounts are in.
const (
	UnitGram       = "g"
	UnitMillilitre = "ml"
)

// How a food matched a search, best first. Alias and exact name one food;
// the other two are candidates to choose from.
const (
	FoodMatchAlias    = "alias"
	FoodMatchExact    = "exact"
	FoodMatchAllWords = "all_words"
	FoodMatchPartial  = "partial"
)

var foodMatchOrder = map[string]int{FoodMatchAlias: 0, FoodMatchExact: 1, FoodMatchAllWords: 2, FoodMatchPartial: 3}

const (
	publicFoodPrefix = "usda:"
	ownFoodPrefix    = "own:"

	MaxFoodNameLen    = 120
	MaxFoodSourceLen  = 200
	MaxFoodPortions   = 10
	MaxFoodAmount     = 10000
	DefaultFoodLimit  = 8
	MaxFoodLimit      = 20
	maxKcalPer100     = 950 // pure fat is about 900
	maxFoodPerAmount  = 5000
	foodRoundingSlack = 1.05
	// minFoodPerAmount keeps the conversion to 100 finite.
	minFoodPerAmount = 0.01
	// maxFoodDensity is above any food's grams per millilitre.
	maxFoodDensity = 2.0
)

// FoodIDPattern is the shape of a food id.
const FoodIDPattern = `^(usda|own):[1-9][0-9]{0,17}$`

var foodIDPattern = regexp.MustCompile(FoodIDPattern)

// ErrNoFoodCatalog is a catalogue write on a store that keeps no own foods.
var ErrNoFoodCatalog = errors.New("this store keeps no food catalogue")

// Nutrients are energy and macros of some amount of a food. A nil one is
// unknown, which is not zero.
type Nutrients struct {
	Kcal    *float64 `json:"kcal"`
	Protein *float64 `json:"protein_g"`
	Carbs   *float64 `json:"carbs_g"`
	Fat     *float64 `json:"fat_g"`
	Fiber   *float64 `json:"fiber_g"`
}

func (n Nutrients) missing() []string {
	out := []string{}
	for _, f := range []struct {
		name  string
		value *float64
	}{{"kcal", n.Kcal}, {"protein_g", n.Protein}, {"carbs_g", n.Carbs}, {"fat_g", n.Fat}, {"fiber_g", n.Fiber}} {
		if f.value == nil {
			out = append(out, f.name)
		}
	}
	return out
}

func (n Nutrients) times(factor float64) Nutrients {
	scale := func(v *float64) *float64 {
		if v == nil {
			return nil
		}
		scaled := *v * factor
		return &scaled
	}
	return Nutrients{Kcal: scale(n.Kcal), Protein: scale(n.Protein), Carbs: scale(n.Carbs), Fat: scale(n.Fat), Fiber: scale(n.Fiber)}
}

// rounded is what is shown: 2 decimals. Sums and conversions use the values
// before it.
func (n Nutrients) rounded() Nutrients {
	round := func(v *float64) *float64 {
		if v == nil {
			return nil
		}
		r := round2(*v)
		return &r
	}
	return Nutrients{Kcal: round(n.Kcal), Protein: round(n.Protein), Carbs: round(n.Carbs), Fat: round(n.Fat), Fiber: round(n.Fiber)}
}

// FoodPortion is a household measure: one of Name is Amount of the food's
// basis unit.
type FoodPortion struct {
	Name   string  `json:"name"`
	Amount float64 `json:"amount"`
}

// FoodSource says where a food's values come from. An own food has only Name,
// in the person's words.
type FoodSource struct {
	Name    string `json:"name"`
	URL     string `json:"url,omitempty"`
	License string `json:"license,omitempty"`
	Release string `json:"release,omitempty"`
}

// Food is one catalogue entry.
type Food struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// SourceName is the source's own name, when Name is a Spanish one mapped
	// onto it.
	SourceName string    `json:"source_name,omitempty"`
	Layer      string    `json:"layer"`
	Category   string    `json:"category,omitempty"`
	Basis      string    `json:"basis"`
	Per100     Nutrients `json:"per_100"`
	Missing    []string  `json:"missing"`
	// CarbsIncludeFiber: a USDA carbohydrate counts fiber, a European label's
	// does not.
	CarbsIncludeFiber bool          `json:"carbs_include_fiber"`
	Portions          []FoodPortion `json:"portions"`
	Aliases           []string      `json:"aliases"`
	Source            FoodSource    `json:"source"`
	// Corrects is the public food an own one replaces for this person;
	// CorrectedBy is the other way round.
	Corrects    string `json:"corrects,omitempty"`
	CorrectedBy string `json:"corrected_by,omitempty"`
	UpdatedAt   string `json:"updated_at,omitempty"`
}

func (f Food) shown() Food {
	f.Per100 = f.Per100.rounded()
	f.Portions = slices.Clone(f.Portions)
	for i := range f.Portions {
		f.Portions[i].Amount = round2(f.Portions[i].Amount)
	}
	f.Aliases, f.Missing = slices.Clone(f.Aliases), slices.Clone(f.Missing)
	return f
}

// OwnFood is one person's food as stored: Values as given, per PerAmount of
// Basis. Key is the folded name, unique per person.
type OwnFood struct {
	ID                int64
	Key               string
	Name              string
	Basis             string
	PerAmount         float64
	Values            Nutrients
	CarbsIncludeFiber bool
	Portions          []FoodPortion
	Source            string
	Corrects          string
	UpdatedAt         string
}

// FoodAlias points a name the person uses at a food id. Key is the folded
// alias, unique per person.
type FoodAlias struct {
	Key    string
	Alias  string
	FoodID string
}

// FoodStore is the part of a store that keeps a person's foods. A store
// without it still searches the public layer.
type FoodStore interface {
	OwnFoods(context.Context) ([]OwnFood, error)
	// SaveOwnFood adds a food with ID 0 and replaces the one with its ID
	// otherwise, or returns ErrNotFound. It returns the ID.
	SaveOwnFood(context.Context, OwnFood) (int64, error)
	FoodAliases(context.Context) ([]FoodAlias, error)
	// SetFoodAlias adds the alias or replaces the one with its Key.
	SetFoodAlias(context.Context, FoodAlias) error
}

// foodTitle is one name a food is searched by.
type foodTitle struct {
	key   string
	words []string
}

type catalogFood struct {
	Food
	titles []foodTitle
}

func newCatalogFood(f Food, titles []string) catalogFood {
	c := catalogFood{Food: f}
	for _, t := range titles {
		c.titles = append(c.titles, foodTitle{key: FoldExerciseName(t), words: foodWords(t)})
	}
	return c
}

// foodCatalog is what one person sees: their foods and aliases over the
// public layer, read once per call.
type foodCatalog struct {
	public      *publicFoods
	own         []catalogFood
	stored      []OwnFood
	aliases     map[string]FoodAlias
	correctedBy map[string]string
}

func (s *Service) foodCatalog(ctx context.Context) (foodCatalog, error) {
	c := foodCatalog{aliases: map[string]FoodAlias{}, correctedBy: map[string]string{}}
	var err error
	if c.public, err = loadPublicFoods(); err != nil {
		return c, err
	}
	fs, ok := s.store.(FoodStore)
	if !ok {
		return c, nil
	}
	if c.stored, err = fs.OwnFoods(ctx); err != nil {
		return c, err
	}
	for _, o := range c.stored {
		c.own = append(c.own, c.ownFood(o))
		if o.Corrects != "" {
			c.correctedBy[o.Corrects] = ownFoodID(o.ID)
		}
	}
	aliases, err := fs.FoodAliases(ctx)
	for _, a := range aliases {
		c.aliases[a.Key] = a
	}
	return c, err
}

func ownFoodID(id int64) string { return ownFoodPrefix + strconv.FormatInt(id, 10) }

func (c foodCatalog) ownFood(o OwnFood) catalogFood {
	f := Food{
		ID: ownFoodID(o.ID), Name: o.Name, Layer: LayerOwn, Basis: o.Basis, Per100: o.Values.times(100 / o.PerAmount),
		Missing: o.Values.missing(), CarbsIncludeFiber: o.CarbsIncludeFiber, Portions: append([]FoodPortion{}, o.Portions...), Aliases: []string{},
		Source: FoodSource{Name: o.Source}, Corrects: o.Corrects, UpdatedAt: o.UpdatedAt,
	}
	out := newCatalogFood(f, []string{o.Name})
	// A correction answers to the names of the food it corrects.
	if i, ok := c.public.byID[o.Corrects]; ok {
		out.titles = append(out.titles, c.public.foods[i].titles...)
	}
	return out
}

// find is the food with an id, whether or not an own one corrects it.
func (c foodCatalog) find(id string) (Food, bool) {
	if i, ok := c.public.byID[id]; ok {
		f := c.public.foods[i].Food
		f.CorrectedBy = c.correctedBy[id]
		return f, true
	}
	for _, o := range c.own {
		if o.ID == id {
			return o.Food, true
		}
	}
	return Food{}, false
}

// current is find, with a corrected public food replaced by its correction.
func (c foodCatalog) current(id string) (Food, bool) {
	if own, ok := c.correctedBy[id]; ok {
		id = own
	}
	return c.find(id)
}

// FoodSearch is what to look for. OwnOnly leaves the public layer out.
type FoodSearch struct {
	Query   string
	Limit   int
	OwnOnly bool
}

// FoodCandidate is a food a search found, short enough to choose from.
type FoodCandidate struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	SourceName string    `json:"source_name,omitempty"`
	Layer      string    `json:"layer"`
	Source     string    `json:"source"`
	Match      string    `json:"match"`
	Basis      string    `json:"basis"`
	Per100     Nutrients `json:"per_100"`
	Missing    []string  `json:"missing"`
	Corrects   string    `json:"corrects,omitempty"`
}

// FoodSearchResult is the answer to one query. ResolvedID is set only when the
// query is a food's whole name or alias; otherwise the person chooses.
type FoodSearchResult struct {
	Query      string          `json:"query"`
	ResolvedID string          `json:"resolved_id,omitempty"`
	Candidates []FoodCandidate `json:"candidates"`
	// Total counts every match, listed or not.
	Total int `json:"total"`
}

func validFoodName(name string) (string, bool) {
	name = strings.Join(strings.Fields(name), " ")
	return name, FoldExerciseName(name) != "" && len(name) <= MaxFoodNameLen
}

// foodScore says how a title answers a query: the share of its words found
// and how many words the title has beyond them. A word found only as the
// beginning of another counts half. Sharing only a state is no match: a boiled
// egg is not a boiled artichoke.
func foodScore(query, title foodTitle) (match string, share float64, extra int) {
	if query.key == title.key {
		return FoodMatchExact, 1, 0
	}
	found, all, food := 0.0, true, false
	for _, q := range query.words {
		best := 0.0
		for _, t := range title.words {
			if q == t {
				best = 1
				break
			}
			if len(q) >= 4 && strings.HasPrefix(t, q) {
				best = 0.5
			}
		}
		found += best
		all = all && best > 0
		food = food || best > 0 && !foodStateWords[q]
	}
	if !food || found*2 < float64(len(query.words)) {
		return "", 0, 0
	}
	match, share = FoodMatchPartial, found/float64(len(query.words))
	if all {
		match = FoodMatchAllWords
	}
	return match, share, max(0, len(title.words)-len(query.words))
}

// SearchFood finds foods by name, in Spanish or as USDA names them in English.
func (s *Service) SearchFood(ctx context.Context, in FoodSearch) (FoodSearchResult, error) {
	name, ok := validFoodName(in.Query)
	if !ok || in.Limit < 0 || in.Limit > MaxFoodLimit {
		return FoodSearchResult{}, fmt.Errorf("%w: give a food name of at most %d characters and a limit of at most %d", ErrValidation, MaxFoodNameLen, MaxFoodLimit)
	}
	c, err := s.foodCatalog(ctx)
	if err != nil {
		return FoodSearchResult{}, err
	}
	type hit struct {
		food    Food
		match   string
		share   float64
		extra   int
		ranking int
	}
	query := foodTitle{key: FoldExerciseName(name), words: foodWords(name)}
	var hits []hit
	aliased := ""
	if a, ok := c.aliases[query.key]; ok {
		// An alias whose food is gone is skipped, not trusted.
		if f, ok := c.current(a.FoodID); ok && !(in.OwnOnly && f.Layer != LayerOwn) {
			aliased = f.ID
			hits = append(hits, hit{food: f, match: FoodMatchAlias, share: 1})
		}
	}
	consider := func(f catalogFood) {
		if f.ID == aliased || c.correctedBy[f.ID] != "" {
			return
		}
		h := hit{food: f.Food}
		for _, t := range f.titles {
			match, share, extra := foodScore(query, t)
			if match == "" {
				continue
			}
			if h.match == "" || cmp.Or(cmp.Compare(foodMatchOrder[match], foodMatchOrder[h.match]), cmp.Compare(h.share, share), cmp.Compare(extra, h.extra)) < 0 {
				h.match, h.share, h.extra = match, share, extra
			}
		}
		if h.match == "" {
			return
		}
		switch {
		case f.Layer == LayerOwn:
		case f.SourceName != "":
			h.ranking = 1
		default:
			h.ranking = 2
		}
		hits = append(hits, h)
	}
	for _, f := range c.own {
		consider(f)
	}
	if !in.OwnOnly {
		for _, f := range c.public.foods {
			consider(f)
		}
	}
	slices.SortFunc(hits, func(a, b hit) int {
		return cmp.Or(cmp.Compare(foodMatchOrder[a.match], foodMatchOrder[b.match]), cmp.Compare(b.share, a.share), cmp.Compare(a.ranking, b.ranking),
			cmp.Compare(a.extra, b.extra), cmp.Compare(a.food.Name, b.food.Name), cmp.Compare(a.food.ID, b.food.ID))
	})
	out := FoodSearchResult{Query: name, Candidates: []FoodCandidate{}, Total: len(hits)}
	// The person's alias wins, then their own food. A whole name two foods of the
	// same layer share stays open.
	shared := len(hits) > 1 && hits[0].match == FoodMatchExact && hits[1].match == FoodMatchExact &&
		(hits[0].food.Layer == LayerOwn) == (hits[1].food.Layer == LayerOwn)
	if len(hits) > 0 && !shared && foodMatchOrder[hits[0].match] <= foodMatchOrder[FoodMatchExact] {
		out.ResolvedID = hits[0].food.ID
	}
	for _, h := range hits[:min(len(hits), cmp.Or(in.Limit, DefaultFoodLimit))] {
		f := h.food.shown()
		out.Candidates = append(out.Candidates, FoodCandidate{ID: f.ID, Name: f.Name, SourceName: f.SourceName, Layer: f.Layer, Source: f.Source.Name, Match: h.match,
			Basis: f.Basis, Per100: f.Per100, Missing: f.Missing, Corrects: f.Corrects})
	}
	return out, nil
}

// FoodAmount is how much of a food: Unit is g, ml or the name of one of its
// portions.
type FoodAmount struct {
	Amount float64 `json:"amount"`
	Unit   string  `json:"unit"`
}

// FoodServing is a food's values for one amount. Quantity is that amount in
// the food's basis unit.
type FoodServing struct {
	FoodAmount
	Quantity float64   `json:"quantity"`
	Basis    string    `json:"basis"`
	Values   Nutrients `json:"values"`
}

// serving converts an amount. Weight and volume are never exchanged: a food in
// grams takes millilitres only through a portion its source weighed.
func (f Food) serving(in FoodAmount) (FoodServing, error) {
	fail := func(format string, args ...any) (FoodServing, error) {
		return FoodServing{}, fmt.Errorf("%w: "+format, append([]any{ErrValidation}, args...)...)
	}
	if !(in.Amount > 0 && in.Amount <= MaxFoodAmount) {
		return fail("amount must be above 0 and at most %d", MaxFoodAmount)
	}
	quantity := 0.0
	unit := strings.ToLower(strings.TrimSpace(in.Unit))
	switch unit {
	case f.Basis:
		quantity = in.Amount
	case UnitGram, UnitMillilitre:
		return fail("the values of %s are per 100 %s and nothing here says what %s weigh; use %s or one of its portions: %s", f.ID, f.Basis, unit, f.Basis, f.portionNames())
	default:
		for _, p := range f.Portions {
			if FoldExerciseName(p.Name) != FoldExerciseName(unit) || unit == "" {
				continue
			}
			if quantity != 0 && math.Abs(quantity-in.Amount*p.Amount) > 0.005 {
				return fail("%s has several portions called %q; give the amount in %s", f.ID, in.Unit, f.Basis)
			}
			quantity = in.Amount * p.Amount
		}
		if quantity == 0 {
			return fail("%s has no portion called %q; use %s or one of its portions: %s", f.ID, in.Unit, f.Basis, f.portionNames())
		}
	}
	return FoodServing{FoodAmount: FoodAmount{Amount: in.Amount, Unit: strings.TrimSpace(in.Unit)}, Quantity: round2(quantity), Basis: f.Basis, Values: f.Per100.times(quantity / 100).rounded()}, nil
}

func (f Food) portionNames() string {
	if len(f.Portions) == 0 {
		return "none"
	}
	names := make([]string, 0, len(f.Portions))
	for _, p := range f.Portions {
		names = append(names, strconv.Quote(p.Name))
	}
	return strings.Join(names, ", ")
}

// FoodDetail is a food with, when asked for, its values for an amount.
type FoodDetail struct {
	Food    Food         `json:"food"`
	Serving *FoodServing `json:"serving,omitempty"`
}

// GetFood reads a food by id. A corrected public food is returned as its
// source has it, naming the correction.
func (s *Service) GetFood(ctx context.Context, id string, amount *FoodAmount) (FoodDetail, error) {
	if !foodIDPattern.MatchString(id) {
		return FoodDetail{}, fmt.Errorf("%w: a food id looks like usda:171287 or own:3", ErrValidation)
	}
	c, err := s.foodCatalog(ctx)
	if err != nil {
		return FoodDetail{}, err
	}
	f, ok := c.find(id)
	if !ok {
		return FoodDetail{}, ErrNotFound
	}
	out := FoodDetail{Food: f.shown()}
	if amount != nil {
		serving, err := f.serving(*amount)
		if err != nil {
			return FoodDetail{}, err
		}
		out.Serving = &serving
	}
	return out, nil
}

// FoodInput is an own food to save. With ID it replaces that food whole.
// Values are for PerAmount of Basis, 100 when it is 0.
type FoodInput struct {
	ID                string
	Name              string
	Basis             string
	PerAmount         float64
	Values            Nutrients
	CarbsIncludeFiber bool
	Portions          []FoodPortion
	Source            string
	Corrects          string
	// Seen is the OwnFoodVersion the change of ID is based on; empty skips the check.
	Seen string
}

func (in FoodInput) validate() (OwnFood, error) {
	fail := func(format string, args ...any) (OwnFood, error) {
		return OwnFood{}, fmt.Errorf("%w: "+format, append([]any{ErrValidation}, args...)...)
	}
	name, ok := validFoodName(in.Name)
	if !ok {
		return fail("name must have 1 to %d characters", MaxFoodNameLen)
	}
	source := strings.Join(strings.Fields(in.Source), " ")
	if source == "" || len(source) > MaxFoodSourceLen {
		return fail("source is required, at most %d characters: say where the values come from, such as the label", MaxFoodSourceLen)
	}
	if in.Basis != UnitGram && in.Basis != UnitMillilitre {
		return fail("basis must be g or ml")
	}
	per := in.PerAmount
	if per == 0 {
		per = 100
	}
	if !(per > 0 && per <= maxFoodPerAmount) {
		return fail("per_amount must be above 0 and at most %d", maxFoodPerAmount)
	}
	if len(in.Values.missing()) == 5 {
		return fail("give at least one value")
	}
	solids := 0.0
	if per < minFoodPerAmount {
		return fail("per_amount must be at least %g", minFoodPerAmount)
	}
	for name, v := range map[string]*float64{"kcal": in.Values.Kcal, "protein_g": in.Values.Protein, "carbs_g": in.Values.Carbs, "fat_g": in.Values.Fat, "fiber_g": in.Values.Fiber} {
		if v == nil {
			continue
		}
		if !(*v >= 0) || math.IsInf(*v, 0) {
			return fail("%s must not be negative", name)
		}
		// Fiber counted in the carbohydrate is not weighed twice.
		if name != "kcal" && (name != "fiber_g" || !in.CarbsIncludeFiber || in.Values.Carbs == nil) {
			solids += *v
		}
	}
	if in.Values.Kcal != nil && *in.Values.Kcal*100/per > maxKcalPer100 {
		return fail("%g kcal in %g %s is more than pure fat has; check that it is kcal and not kJ", *in.Values.Kcal, per, in.Basis)
	}
	if in.CarbsIncludeFiber && in.Values.Fiber != nil && in.Values.Carbs != nil && *in.Values.Fiber > *in.Values.Carbs {
		return fail("carbs_include_fiber says carbs_g counts the fiber, but fiber_g is larger")
	}
	// A millilitre can weigh more than a gram (honey, 1.4).
	limit := per * foodRoundingSlack
	if in.Basis == UnitMillilitre {
		limit = per * maxFoodDensity
	}
	if solids > limit {
		return fail("the macros weigh %g g, more than %g %s of a food can hold", round2(solids), per, in.Basis)
	}
	if len(in.Portions) > MaxFoodPortions {
		return fail("at most %d portions", MaxFoodPortions)
	}
	portions, seen := []FoodPortion{}, map[string]bool{UnitGram: true, UnitMillilitre: true}
	for _, p := range in.Portions {
		portion, ok := validFoodName(p.Name)
		key := FoldExerciseName(portion)
		if !ok || seen[key] || !(p.Amount > 0 && p.Amount <= maxFoodPerAmount) {
			return fail("portion %q needs its own name and an amount in %s above 0 and at most %d", p.Name, in.Basis, maxFoodPerAmount)
		}
		seen[key] = true
		portions = append(portions, FoodPortion{Name: portion, Amount: p.Amount})
	}
	return OwnFood{Key: FoldExerciseName(name), Name: name, Basis: in.Basis, PerAmount: per, Values: in.Values, CarbsIncludeFiber: in.CarbsIncludeFiber, Portions: portions, Source: source, Corrects: in.Corrects}, nil
}

// version identifies what a stored food says, whenever it was written.
func (o OwnFood) version() string {
	o.UpdatedAt = ""
	if o.Portions == nil {
		o.Portions = []FoodPortion{}
	}
	data, _ := json.Marshal(o)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

var errNotOwnFood = fmt.Errorf("%w: food_id must be one of the person's own foods; to correct a public one, give its id as corrects", ErrNotFound)

// OwnFoodVersion is what a change to one of the person's foods is based on
// (FoodInput.Seen).
func (s *Service) OwnFoodVersion(ctx context.Context, id string) (string, error) {
	c, err := s.foodCatalog(ctx)
	if err != nil {
		return "", err
	}
	for _, o := range c.stored {
		if id == ownFoodID(o.ID) {
			return o.version(), nil
		}
	}
	return "", errNotOwnFood
}

// FoodAliasTarget is the food id a name means now for the person, empty when
// it is not an alias (the was of SetFoodAlias).
func (s *Service) FoodAliasTarget(ctx context.Context, alias string) (string, error) {
	c, err := s.foodCatalog(ctx)
	return c.aliases[FoldExerciseName(alias)].FoodID, err
}

// SaveFood adds a food to the person's catalogue, or replaces one of theirs
// when the input has its id. Saving the same food again changes nothing;
// another food under a name already used is refused, naming the one there. So
// is replacing a food that changed since in.Seen.
func (s *Service) SaveFood(ctx context.Context, in FoodInput) (Food, error) {
	food, err := in.validate()
	if err != nil {
		return Food{}, err
	}
	fs, ok := s.store.(FoodStore)
	if !ok {
		return Food{}, ErrNoFoodCatalog
	}
	c, err := s.foodCatalog(ctx)
	if err != nil {
		return Food{}, err
	}
	if _, public := c.public.byID[food.Corrects]; food.Corrects != "" && !public {
		return Food{}, fmt.Errorf("%w: corrects must be the id of a public food, such as usda:171287", ErrValidation)
	}
	found, stale := in.ID == "", false
	for _, o := range c.stored {
		if in.ID == ownFoodID(o.ID) {
			food.ID, found = o.ID, true
			stale = in.Seen != "" && in.Seen != o.version()
			food.Corrects = cmp.Or(food.Corrects, o.Corrects)
		}
	}
	if !found {
		return Food{}, errNotOwnFood
	}
	for _, o := range c.stored {
		same := o
		same.UpdatedAt = ""
		if food.ID == 0 {
			same.ID = 0
		}
		if o.Portions == nil {
			same.Portions = []FoodPortion{}
		}
		if reflect.DeepEqual(same, food) {
			return c.ownFood(o).shown(), nil
		}
		if o.ID == food.ID {
			continue
		}
		if o.Key == food.Key {
			return Food{}, fmt.Errorf("%w: %s is already called %q; give food_id to change it, or another name", ErrValidation, ownFoodID(o.ID), o.Name)
		}
		if food.Corrects != "" && o.Corrects == food.Corrects {
			return Food{}, fmt.Errorf("%w: %s (%q) already corrects %s; give food_id to change it", ErrValidation, ownFoodID(o.ID), o.Name, food.Corrects)
		}
	}
	if stale {
		return Food{}, fmt.Errorf("%w: %s changed after this was proposed; read it with get_food and send the change again", ErrValidation, in.ID)
	}
	if food.ID, err = fs.SaveOwnFood(ctx, food); err != nil {
		return Food{}, err
	}
	if c, err = s.foodCatalog(ctx); err != nil {
		return Food{}, err
	}
	saved, ok := c.find(ownFoodID(food.ID))
	if !ok {
		return Food{}, ErrNotFound
	}
	return saved.shown(), nil
}

// FoodAliasResult is an alias as saved, with the food it means now.
type FoodAliasResult struct {
	Alias string `json:"alias"`
	Food  Food   `json:"food"`
}

// SetFoodAlias makes a name mean a food for this person, replacing what it
// meant before. An alias to a public food follows its correction. With was, the
// food the alias meant when this was asked, a later change to it is kept.
func (s *Service) SetFoodAlias(ctx context.Context, alias, id string, was *string) (FoodAliasResult, error) {
	alias, ok := validFoodName(alias)
	if !ok || !foodIDPattern.MatchString(id) {
		return FoodAliasResult{}, fmt.Errorf("%w: give an alias of at most %d characters and a food id", ErrValidation, MaxFoodNameLen)
	}
	fs, ok := s.store.(FoodStore)
	if !ok {
		return FoodAliasResult{}, ErrNoFoodCatalog
	}
	c, err := s.foodCatalog(ctx)
	if err != nil {
		return FoodAliasResult{}, err
	}
	f, ok := c.current(id)
	if !ok {
		return FoodAliasResult{}, ErrNotFound
	}
	if now := c.aliases[FoldExerciseName(alias)].FoodID; was != nil && now != *was && now != id {
		return FoodAliasResult{}, fmt.Errorf("%w: %q was pointed at another food after this was proposed; set it again if it is still wanted", ErrValidation, alias)
	}
	if err = fs.SetFoodAlias(ctx, FoodAlias{Key: FoldExerciseName(alias), Alias: alias, FoodID: id}); err != nil {
		return FoodAliasResult{}, err
	}
	return FoodAliasResult{Alias: alias, Food: f.shown()}, nil
}
