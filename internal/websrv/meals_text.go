package websrv

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/fullfran/training-mcp/internal/training"
)

// Meals in words: the approval summaries, and the texts the Comidas page shares
// with them.

var mealTypeLabels = map[string]string{
	training.MealBreakfast: "Desayuno", training.MealLunch: "Comida", training.MealDinner: "Cena", training.MealSnack: "Entre horas",
}

var nutrientLabels = map[string]string{"kcal": "energía", "protein_g": "proteína", "carbs_g": "hidratos", "fat_g": "grasa", "fiber_g": "fibra"}

func nutrientUnit(name string) string {
	if name == "kcal" {
		return "kcal"
	}
	return "g"
}

// nutrientsText lists the known values: "450 kcal, 30 g proteína".
func nutrientsText(n training.Nutrients) string {
	var out []string
	for _, name := range training.NutrientNames {
		v := n.Of(name)
		switch {
		case v == nil:
		case name == "kcal":
			out = append(out, formatNumber(*v)+" kcal")
		default:
			out = append(out, formatNumber(*v)+" g "+nutrientLabels[name])
		}
	}
	return strings.Join(out, ", ")
}

// portionText is an item's amount: "150 g", "unos 150 g" or "cantidad sin indicar".
func portionText(it training.MealItem) string {
	if it.Amount == nil {
		if it.Approximate {
			return "cantidad sin indicar, aprox."
		}
		return "cantidad sin indicar"
	}
	text := formatNumber(*it.Amount) + " " + it.Unit
	if it.Quantity != nil && it.Unit != it.Basis {
		text += " (" + formatNumber(*it.Quantity) + " " + it.Basis + ")"
	}
	if it.Approximate {
		text += " aprox."
	}
	return text
}

func mealItemText(it training.MealItem) string {
	source := ""
	if it.FoodID == "" && it.CarbsIncludeFiber && it.Values.Carbs != nil {
		source = "; los hidratos incluyen la fibra"
	}
	if it.Source != "" {
		source += "; " + it.Source
	}
	return fmt.Sprintf("%s, %s (%s%s)", it.Name, portionText(it), cmp.Or(nutrientsText(it.Values), "sin valores"), source)
}

func mealItemsText(items []training.MealItem) string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = mealItemText(it)
	}
	return strings.Join(out, "; ")
}

type mealPayload struct {
	Date     string              `json:"date"`
	Time     string              `json:"time"`
	Type     string              `json:"type"`
	Note     string              `json:"note"`
	Resolved []training.MealItem `json:"resolved"`
}

func mealSummary(in mealPayload) string {
	if len(in.Resolved) == 0 {
		return ""
	}
	when := in.Date
	if in.Time != "" {
		when += " " + in.Time
	}
	out := fmt.Sprintf("%s del %s: %s", cmp.Or(mealTypeLabels[in.Type], "Comida"), when, mealItemsText(in.Resolved))
	if in.Note != "" {
		out += "; nota: " + in.Note
	}
	return out
}

type mealUpdatePayload struct {
	MealID      int64   `json:"meal_id"`
	Date        *string `json:"date"`
	Time        *string `json:"time"`
	Type        *string `json:"type"`
	Note        *string `json:"note"`
	ChangeItems []struct {
		ItemID int64 `json:"item_id"`
	} `json:"change_items"`
	RemoveItems []int64             `json:"remove_items"`
	Resolved    []training.MealItem `json:"resolved"`
	OnDate      string              `json:"on_date"`
	Was         map[int64]string    `json:"was"`
}

func mealUpdateSummary(in mealUpdatePayload) string {
	if in.MealID == 0 || len(in.Resolved) < len(in.ChangeItems) {
		return ""
	}
	name := func(id int64) string { return cmp.Or(in.Was[id], fmt.Sprintf("elemento %d", id)) }
	var parts []string
	for i, it := range in.ChangeItems {
		parts = append(parts, "cambiar "+name(it.ItemID)+" por "+mealItemText(in.Resolved[i]))
	}
	for _, it := range in.Resolved[len(in.ChangeItems):] {
		parts = append(parts, "añadir "+mealItemText(it))
	}
	for _, id := range in.RemoveItems {
		parts = append(parts, "quitar "+name(id))
	}
	for _, f := range []struct {
		value *string
		label string
	}{{in.Date, "fecha"}, {in.Time, "hora"}, {in.Type, "tipo"}, {in.Note, "nota"}} {
		switch {
		case f.value == nil:
		case strings.TrimSpace(*f.value) == "":
			parts = append(parts, "quitar "+f.label)
		case f.label == "tipo":
			parts = append(parts, "tipo: "+strings.ToLower(cmp.Or(mealTypeLabels[*f.value], *f.value)))
		default:
			parts = append(parts, f.label+": "+*f.value)
		}
	}
	return fmt.Sprintf("Corregir la comida del %s: %s", cmp.Or(in.OnDate, fmt.Sprint(in.MealID)), strings.Join(parts, "; "))
}
