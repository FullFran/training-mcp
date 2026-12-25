package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/fullfran/training-mcp/internal/training"
)

func nutrient(id, unit, amount string) string {
	return `{"nutrient":{"id":` + id + `,"unitName":"` + unit + `"},"amount":` + amount + `}`
}

func food(id, name, category string, nutrients ...string) string {
	return `{"fdcId":` + id + `,"description":"` + name + `","foodCategory":{"description":"` + category + `"},"foodNutrients":[` + strings.Join(nutrients, ",") +
		`],"foodPortions":[{"amount":3,"modifier":"oz","gramWeight":85},{"amount":1,"modifier":"","gramWeight":10}]}`
}

func file(foods ...string) []byte {
	return []byte(`{"SRLegacyFoods":[` + strings.Join(foods, ",") + `]}`)
}

var macros = []string{nutrient("1008", "kcal", "52"), nutrient("1062", "kJ", "218"), nutrient("1003", "g", "0.26"), nutrient("1005", "g", "13.8"), nutrient("1004", "g", "0")}

func TestTrimKeepsValuesAndProvenance(t *testing.T) {
	in := file(food("9", "Zucchini", "Vegetables", append(macros, nutrient("1079", "g", "1"))...), food("5", "Apple", "Fruits", macros...), food("7", "Burger", "Fast Foods"))
	out, err := trim(in, "2018-04")
	if err != nil {
		t.Fatal(err)
	}
	var d training.PublicFoodDataset
	if err = json.Unmarshal(out, &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Foods) != 2 || d.Foods[0].Name != "Apple" || d.Release != "2018-04" || d.License != "CC0-1.0" || len(d.UpstreamSHA256) != 64 {
		t.Fatalf("dataset = %+v", d)
	}
	a := d.Foods[0]
	if a.Kcal != 52 || a.Carbs != 13.8 || a.Fat != 0 || a.Fiber != nil || *d.Foods[1].Fiber != 1 {
		t.Fatalf("values = %+v", a)
	}
	if len(a.Portions) != 1 || a.Portions[0] != (training.PublicFoodPortion{Name: "oz", Amount: 3, Grams: 85}) {
		t.Fatalf("portions = %+v", a.Portions)
	}
	if again, err := trim(in, "2018-04"); err != nil || string(again) != string(out) {
		t.Fatalf("a second import differs: %v", err)
	}
}

func TestTrimRefusesWhatItCannotTrust(t *testing.T) {
	good := food("5", "Apple", "Fruits", macros...)
	for name, tc := range map[string]struct {
		in      []byte
		release string
	}{
		"release":       {file(good), "latest"},
		"not json":      {[]byte("<html>"), "2018-04"},
		"empty":         {file(), "2018-04"},
		"repeated id":   {file(good, good), "2018-04"},
		"no name":       {file(food("5", " ", "Fruits", macros...)), "2018-04"},
		"missing macro": {file(food("5", "Apple", "Fruits", macros[:4]...)), "2018-04"},
		"energy in kJ":  {file(food("5", "Apple", "Fruits", append(macros[1:], nutrient("1008", "kJ", "218"))...)), "2018-04"},
		"negative":      {file(food("5", "Apple", "Fruits", append(macros[1:], nutrient("1008", "kcal", "-1"))...)), "2018-04"},
	} {
		if out, err := trim(tc.in, tc.release); err == nil {
			t.Errorf("%s: accepted: %s", name, out)
		}
	}
}

// The vendored file is exactly what the importer writes: nobody edited it.
func TestVendoredFileIsInTheImportersForm(t *testing.T) {
	raw, err := os.ReadFile("../../internal/training/foodcatalogdata/usda-sr-legacy.json")
	if err != nil {
		t.Fatal(err)
	}
	var d training.PublicFoodDataset
	if err = json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	if again, err := encode(d); err != nil || string(again) != string(raw) {
		t.Fatalf("the vendored file is not in the importer's form: %v", err)
	}
}
