package training

import (
	"embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

// The public layer of the food catalogue ships inside the binary: USDA SR
// Legacy as cmd/foodcatalog-import trims it, and beside it the Spanish names,
// a separate mapping edited by pull request that never touches a value.
//
//go:embed foodcatalogdata/usda-sr-legacy.json foodcatalogdata/names-es.json
var foodCatalogFS embed.FS

// PublicFoodDataset is the vendored USDA file: its provenance and foods.
type PublicFoodDataset struct {
	Source         string       `json:"source"`
	URL            string       `json:"url"`
	License        string       `json:"license"`
	Release        string       `json:"release"`
	UpstreamSHA256 string       `json:"upstream_sha256"`
	Foods          []PublicFood `json:"foods,omitempty"`
}

// PublicFood is one USDA food, its values per 100 g. Fiber is nil when USDA
// has none; the others are always there.
type PublicFood struct {
	ID       int64               `json:"id"`
	Name     string              `json:"name"`
	Category string              `json:"category"`
	Kcal     float64             `json:"kcal"`
	Protein  float64             `json:"protein"`
	Carbs    float64             `json:"carbs"`
	Fat      float64             `json:"fat"`
	Fiber    *float64            `json:"fiber,omitempty"`
	Portions []PublicFoodPortion `json:"portions"`
}

// PublicFoodPortion is a household measure: Amount of Name weighs Grams.
type PublicFoodPortion struct {
	Name   string  `json:"name"`
	Amount float64 `json:"amount"`
	Grams  float64 `json:"grams"`
}

// foodNameES is the Spanish name and synonyms of one USDA food. Description
// repeats USDA's, so a mapping that points at the wrong id fails to load.
type foodNameES struct {
	SourceID    int64    `json:"source_id"`
	Description string   `json:"description"`
	Name        string   `json:"name"`
	Aliases     []string `json:"aliases"`
}

type publicFoods struct {
	foods   []catalogFood
	byID    map[string]int
	dataset PublicFoodDataset
}

// loadPublicFoods parses the embedded files once, on the first lookup.
var loadPublicFoods = sync.OnceValues(func() (*publicFoods, error) {
	out := &publicFoods{byID: map[string]int{}}
	raw, err := foodCatalogFS.ReadFile("foodcatalogdata/usda-sr-legacy.json")
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &out.dataset); err != nil {
		return nil, fmt.Errorf("food catalogue: public data: %w", err)
	}
	var names struct {
		Foods []foodNameES `json:"foods"`
	}
	if raw, err = foodCatalogFS.ReadFile("foodcatalogdata/names-es.json"); err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &names); err != nil {
		return nil, fmt.Errorf("food catalogue: Spanish names: %w", err)
	}
	spanish := map[int64]foodNameES{}
	for _, n := range names.Foods {
		if _, dup := spanish[n.SourceID]; dup || FoldExerciseName(n.Name) == "" {
			return nil, fmt.Errorf("food catalogue: Spanish name %q: needs a name and its own food", n.Name)
		}
		spanish[n.SourceID] = n
	}
	source := FoodSource{Name: out.dataset.Source, URL: out.dataset.URL, License: out.dataset.License, Release: out.dataset.Release}
	for _, p := range out.dataset.Foods {
		f := Food{
			ID: publicFoodPrefix + strconv.FormatInt(p.ID, 10), Name: p.Name, Layer: LayerPublic, Category: p.Category, Basis: UnitGram,
			Per100:            Nutrients{Kcal: &p.Kcal, Protein: &p.Protein, Carbs: &p.Carbs, Fat: &p.Fat, Fiber: p.Fiber},
			CarbsIncludeFiber: true, Aliases: []string{}, Portions: []FoodPortion{}, Source: source,
		}
		for _, q := range p.Portions {
			f.Portions = append(f.Portions, FoodPortion{Name: q.Name, Amount: q.Grams / q.Amount})
		}
		titles := []string{p.Name}
		if n, ok := spanish[p.ID]; ok {
			if n.Description != p.Name {
				return nil, fmt.Errorf("food catalogue: Spanish name %q is mapped to %q, but food %d is %q", n.Name, n.Description, p.ID, p.Name)
			}
			f.Name, f.SourceName, f.Aliases = n.Name, p.Name, append(f.Aliases, n.Aliases...)
			titles = append([]string{n.Name, p.Name}, n.Aliases...)
			delete(spanish, p.ID)
		}
		f.Missing = f.Per100.missing()
		out.byID[f.ID] = len(out.foods)
		out.foods = append(out.foods, newCatalogFood(f, titles))
	}
	for _, n := range spanish {
		return nil, fmt.Errorf("food catalogue: Spanish name %q is mapped to food %d, which is not in the data", n.Name, n.SourceID)
	}
	return out, nil
})

// PublicFoodInfo is the vendored dataset's provenance and its number of foods.
func PublicFoodInfo() (PublicFoodDataset, int, error) {
	p, err := loadPublicFoods()
	if err != nil {
		return PublicFoodDataset{}, 0, err
	}
	info := p.dataset
	info.Foods = nil
	return info, len(p.foods), nil
}

func foodStopword(w string) bool {
	switch w {
	case "de", "del", "la", "las", "el", "los", "un", "una", "y", "en", "al", "a", "of", "the", "and", "or", "in":
		return true
	}
	return false
}

// PublicFoodName is the name of a public food, empty when there is none.
func PublicFoodName(id string) string {
	p, err := loadPublicFoods()
	if err != nil {
		return ""
	}
	i, ok := p.byID[id]
	if !ok {
		return ""
	}
	return p.foods[i].Name
}

// foodStateWords say how a food is prepared or kept, not which food it is.
var foodStateWords = func() map[string]bool {
	out := map[string]bool{}
	for _, w := range foodWords(`crudo cocido hervido asado frito fresco seco seca tostado congelado cocinado ahumado guisado estofado vapor plancha horno lata bote conserva
escurrido entero natural con sin sal raw cooked boiled roasted toasted frozen smoked grilled baked fried fresh dry dried canned drained whole with without salt`) {
		out[w] = true
	}
	return out
}()

// foodWords are the words a title is searched by: folded, without articles
// and prepositions, and reduced to a stem that Spanish number and gender do
// not change ("huevos cocidos", "huevo cocido"). "con" and "sin" stay: they
// tell two foods apart.
func foodWords(v string) []string {
	var out []string
	for _, w := range strings.Fields(FoldExerciseName(v)) {
		if foodStopword(w) {
			continue
		}
		if len(w) >= 4 {
			w = strings.TrimSuffix(w, "s")
		}
		if len(w) >= 5 {
			w = strings.TrimRight(w, "aeo")
		}
		out = append(out, w)
	}
	return out
}
