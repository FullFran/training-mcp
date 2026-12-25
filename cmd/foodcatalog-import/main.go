// Command foodcatalog-import writes the public layer of the food catalogue
// from USDA FoodData Central's SR Legacy JSON, trimmed to what the catalogue
// reads, with the release and the file's SHA-256 recorded.
//
// The downloaded file is untrusted input: it is only parsed as JSON and
// checked, never run. Download and unzip it into an empty directory outside
// the repository, then:
//
//	go run ./cmd/foodcatalog-import -in /tmp/x/FoodData_Central_sr_legacy_food_json_2018-04.json \
//	  -release 2018-04 -out internal/training/foodcatalogdata/usda-sr-legacy.json
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/fullfran/training-mcp/internal/training"
)

const (
	repository  = "https://fdc.nal.usda.gov/"
	maxNameLen  = 200
	maxUpstream = 512 << 20
)

var releasePattern = regexp.MustCompile(`^\d{4}-\d{2}$`)

// skippedCategories hold brands, restaurant dishes and foods outside this
// catalogue's use.
var skippedCategories = map[string]bool{
	"Baby Foods": true, "Fast Foods": true, "Restaurant Foods": true, "American Indian/Alaska Native Foods": true,
}

// Nutrient ids of FoodData Central, all per 100 g.
const (
	energyKcal = 1008
	protein    = 1003
	carbs      = 1005
	fat        = 1004
	fiber      = 1079
)

var nutrientUnits = map[int]string{energyKcal: "kcal", protein: "g", carbs: "g", fat: "g", fiber: "g"}

type upstreamFood struct {
	ID          int64  `json:"fdcId"`
	Description string `json:"description"`
	Category    struct {
		Description string `json:"description"`
	} `json:"foodCategory"`
	Nutrients []struct {
		Nutrient struct {
			ID   int    `json:"id"`
			Unit string `json:"unitName"`
		} `json:"nutrient"`
		Amount *float64 `json:"amount"`
	} `json:"foodNutrients"`
	Portions []struct {
		Amount   float64 `json:"amount"`
		Modifier string  `json:"modifier"`
		Grams    float64 `json:"gramWeight"`
	} `json:"foodPortions"`
}

// trim turns the upstream file into the vendored one. It refuses a food
// without an id, a name or its energy and macros, a repeated id, an unknown
// unit and an impossible amount. A missing fiber stays missing.
func trim(upstream []byte, release string) ([]byte, error) {
	if !releasePattern.MatchString(release) {
		return nil, errors.New("release must be YYYY-MM")
	}
	var in struct {
		Foods []upstreamFood `json:"SRLegacyFoods"`
	}
	if err := json.Unmarshal(upstream, &in); err != nil {
		return nil, fmt.Errorf("upstream file: %w", err)
	}
	sum := sha256.Sum256(upstream)
	out := training.PublicFoodDataset{
		Source: "USDA FoodData Central, SR Legacy", URL: repository, License: "CC0-1.0",
		Release: release, UpstreamSHA256: hex.EncodeToString(sum[:]),
	}
	ids := map[int64]bool{}
	for _, f := range in.Foods {
		if skippedCategories[f.Category.Description] {
			continue
		}
		if f.ID < 1 || strings.TrimSpace(f.Description) == "" || len(f.Description) > maxNameLen || ids[f.ID] {
			return nil, fmt.Errorf("food %d %q: needs a unique id and a name of at most %d bytes", f.ID, f.Description, maxNameLen)
		}
		ids[f.ID] = true
		food := training.PublicFood{ID: f.ID, Name: f.Description, Category: f.Category.Description, Portions: []training.PublicFoodPortion{}}
		values := map[int]*float64{}
		for _, n := range f.Nutrients {
			unit, wanted := nutrientUnits[n.Nutrient.ID]
			if !wanted || n.Amount == nil {
				continue
			}
			if n.Nutrient.Unit != unit || values[n.Nutrient.ID] != nil || !(*n.Amount >= 0 && *n.Amount <= 1000) {
				return nil, fmt.Errorf("food %d: nutrient %d is not one amount in %s", f.ID, n.Nutrient.ID, unit)
			}
			values[n.Nutrient.ID] = n.Amount
		}
		for _, id := range []int{energyKcal, protein, carbs, fat} {
			if values[id] == nil {
				return nil, fmt.Errorf("food %d %q has no nutrient %d", f.ID, f.Description, id)
			}
		}
		food.Kcal, food.Protein, food.Carbs, food.Fat, food.Fiber = *values[energyKcal], *values[protein], *values[carbs], *values[fat], values[fiber]
		for _, p := range f.Portions {
			name := strings.Join(strings.Fields(p.Modifier), " ")
			// A portion nobody can name cannot be asked for.
			if name == "" || !(p.Amount > 0) || !(p.Grams > 0) || math.IsInf(p.Grams/p.Amount, 0) {
				continue
			}
			food.Portions = append(food.Portions, training.PublicFoodPortion{Name: name, Amount: p.Amount, Grams: p.Grams})
		}
		out.Foods = append(out.Foods, food)
	}
	if len(out.Foods) == 0 {
		return nil, errors.New("upstream file has no foods")
	}
	sort.Slice(out.Foods, func(i, j int) bool { return out.Foods[i].ID < out.Foods[j].ID })
	return encode(out)
}

// encode writes one food per line, so a re-import reviews as a diff of the
// foods that changed.
func encode(d training.PublicFoodDataset) ([]byte, error) {
	foods := d.Foods
	d.Foods = nil
	head, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	b.Write(bytes.TrimSuffix(head, []byte("\n}")))
	b.WriteString(",\n  \"foods\": [\n")
	for i, f := range foods {
		line, err := json.Marshal(f)
		if err != nil {
			return nil, err
		}
		b.Write(line)
		if i < len(foods)-1 {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	b.WriteString("  ]\n}\n")
	if !json.Valid(b.Bytes()) {
		return nil, errors.New("encoded file is not valid JSON")
	}
	return b.Bytes(), nil
}

func run(in, release, out string) error {
	f, err := os.Open(in)
	if err != nil {
		return err
	}
	defer f.Close()
	upstream, err := io.ReadAll(io.LimitReader(f, maxUpstream+1))
	if err != nil {
		return err
	}
	if len(upstream) > maxUpstream {
		return fmt.Errorf("input is larger than %d MiB", maxUpstream>>20)
	}
	data, err := trim(upstream, release)
	if err != nil {
		return err
	}
	return os.WriteFile(out, data, 0o644)
}

func main() {
	in := flag.String("in", "", "path to the unzipped SR Legacy JSON")
	release := flag.String("release", "", "USDA release of the file, YYYY-MM")
	out := flag.String("out", "", "path of the vendored file to write")
	flag.Parse()
	if *in == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*in, *release, *out); err != nil {
		fmt.Fprintln(os.Stderr, "foodcatalog-import:", err)
		os.Exit(1)
	}
}
