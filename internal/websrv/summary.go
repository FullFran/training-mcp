package websrv

import (
	"cmp"
	"encoding/json"
	"fmt"
	"github.com/fullfran/training-mcp/internal/training"
	"strconv"
	"strings"
)

// relationLabels say in the app's language how two facts relate.
var relationLabels = map[string]string{
	"supersedes":     "sustituye al anterior",
	"conflicts_with": "se contradicen",
	"related":        "están relacionados",
	"compatible":     "son compatibles",
	"scoped":         "cada uno vale en su contexto",
	"not_conflict":   "no se contradicen",
}

// proposalSummary says in one sentence what a proposal of a write tool would
// do, built from its payload only, so it is the same every time and costs no
// model. The payload shapes mirror the MCP tools' inputs. An unknown tool or a
// payload that does not read as expected gives "", and the page falls back to
// listing the payload's fields.
func proposalSummary(tool string, payload json.RawMessage, unit string) string {
	summarise, ok := summaries[tool]
	if !ok {
		return ""
	}
	return summarise(payload, unit)
}

type prescription struct {
	Exercise   string  `json:"exercise"`
	TargetSets int     `json:"target_sets"`
	RepMin     int     `json:"rep_min"`
	RepMax     int     `json:"rep_max"`
	TargetRPE  float64 `json:"target_rpe"`
}

// rxText is "3 series", or "3 × 8-12 reps @8.5" with a rep range.
func (p prescription) rxText() string {
	var b strings.Builder
	if p.RepMin > 0 || p.RepMax > 0 {
		fmt.Fprintf(&b, "%d × %s reps", p.TargetSets, repRange(p.RepMin, p.RepMax))
	} else {
		fmt.Fprintf(&b, "%d %s", p.TargetSets, plural(p.TargetSets, "serie", "series"))
	}
	if p.TargetRPE > 0 {
		b.WriteString(" @" + kg(p.TargetRPE))
	}
	return b.String()
}

func repRange(low, high int) string {
	switch {
	case low > 0 && high > 0 && low != high:
		return fmt.Sprintf("%d-%d", low, high)
	case low > 0:
		return strconv.Itoa(low)
	default:
		return strconv.Itoa(high)
	}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// kg prints a number the way the app does: 80, 82.5, 8.5.
func kg(v float64) string { return formatNumber(v) }

// warmupText marks a warm-up set's text, so accepting a proposal shows which
// sets will not count.
func warmupText(set, category string) string {
	if strings.EqualFold(strings.TrimSpace(category), "warmup") {
		return set + " (calentamiento)"
	}
	return set
}

// setText is "80 kg × 8 @9", without the RPE when there is none, with a
// payload's kg weight shown in unit.
func setText(weight float64, reps int, rpe float64, unit string) string {
	s := weightText(weight, unit) + " × " + strconv.Itoa(reps)
	if rpe > 0 {
		s += " @" + kg(rpe)
	}
	return s
}

// decode reads the payload into T; a payload that does not fit gives ok false.
func decode[T any](payload json.RawMessage) (T, bool) {
	var v T
	err := json.Unmarshal(payload, &v)
	return v, err == nil
}

// weightText is a payload's kg weight in unit: "80 kg", "176.4 lb".
func weightText(weightKG float64, unit string) string {
	if unit != training.UnitLB {
		unit = training.UnitKG
	}
	return formatNumber(training.FromKG(weightKG, unit)) + " " + unit
}

// summary builds a summariser for one payload shape. say returns "" when the
// payload lacks what the sentence needs.
func summary[T any](say func(T) string) func(json.RawMessage, string) string {
	return summaryIn(func(v T, _ string) string { return say(v) })
}

// summaryIn is summary for a payload with weights, shown in the person's unit.
func summaryIn[T any](say func(T, string) string) func(json.RawMessage, string) string {
	return func(payload json.RawMessage, unit string) string {
		v, ok := decode[T](payload)
		if !ok {
			return ""
		}
		return say(v, unit)
	}
}

var summaries = map[string]func(json.RawMessage, string) string{
	"create_plan": summary(func(in struct {
		Name  string         `json:"name"`
		Items []prescription `json:"items"`
	}) string {
		if in.Name == "" || len(in.Items) == 0 {
			return ""
		}
		items := make([]string, len(in.Items))
		for i, it := range in.Items {
			items[i] = it.Exercise + " " + it.rxText()
		}
		return fmt.Sprintf("Crear rutina «%s»: %s", in.Name, strings.Join(items, ", "))
	}),
	"save_session_as_plan": summary(func(in struct {
		SessionID int64  `json:"session_id"`
		Name      string `json:"name"`
	}) string {
		if in.Name == "" {
			return ""
		}
		return fmt.Sprintf("Crear rutina «%s» a partir de la sesión %d", in.Name, in.SessionID)
	}),
	"update_plan": summary(func(in struct {
		PlanID int64   `json:"plan_id"`
		Name   *string `json:"name"`
		Notes  *string `json:"notes"`
	}) string {
		var changes []string
		if in.Name != nil {
			changes = append(changes, "nombre «"+*in.Name+"»")
		}
		if in.Notes != nil {
			changes = append(changes, "notas «"+*in.Notes+"»")
		}
		if len(changes) == 0 {
			return ""
		}
		return fmt.Sprintf("Editar la rutina %d: %s", in.PlanID, strings.Join(changes, ", "))
	}),
	"set_plan_exercise": summary(func(in struct {
		PlanID int64 `json:"plan_id"`
		prescription
	}) string {
		if in.Exercise == "" {
			return ""
		}
		return fmt.Sprintf("Poner %s en la rutina %d: %s", in.Exercise, in.PlanID, in.rxText())
	}),
	"remove_plan_exercise": summary(func(in struct {
		PlanID   int64  `json:"plan_id"`
		Exercise string `json:"exercise"`
	}) string {
		if in.Exercise == "" {
			return ""
		}
		return fmt.Sprintf("Quitar %s de la rutina %d", in.Exercise, in.PlanID)
	}),
	"move_plan_exercise": summary(func(in struct {
		PlanID    int64  `json:"plan_id"`
		Exercise  string `json:"exercise"`
		Direction string `json:"direction"`
	}) string {
		verb := map[string]string{"up": "Subir", "down": "Bajar"}[in.Direction]
		if verb == "" || in.Exercise == "" {
			return ""
		}
		return fmt.Sprintf("%s %s en la rutina %d", verb, in.Exercise, in.PlanID)
	}),
	"delete_plan": summary(func(in struct {
		PlanID int64 `json:"plan_id"`
	}) string {
		return fmt.Sprintf("Borrar la rutina %d", in.PlanID)
	}),
	"start_session": summary(func(in struct {
		Date   string `json:"date"`
		PlanID int64  `json:"plan_id"`
	}) string {
		s := "Empezar la sesión de hoy"
		if in.Date != "" {
			s = "Empezar la sesión del " + in.Date
		}
		if in.PlanID > 0 {
			s += fmt.Sprintf(" con la rutina %d", in.PlanID)
		}
		return s
	}),
	"add_set": summaryIn(func(in struct {
		SessionID int64   `json:"session_id"`
		Exercise  string  `json:"exercise"`
		WeightKG  float64 `json:"weight_kg"`
		Reps      int     `json:"reps"`
		RPE       float64 `json:"rpe"`
		Category  string  `json:"category"`
	}, unit string) string {
		if in.Exercise == "" {
			return ""
		}
		return fmt.Sprintf("Registrar %s: %s en la sesión %d", in.Exercise, warmupText(setText(in.WeightKG, in.Reps, in.RPE, unit), in.Category), in.SessionID)
	}),
	"log_set": summaryIn(func(in struct {
		Exercise string  `json:"exercise"`
		WeightKG float64 `json:"weight_kg"`
		Reps     int     `json:"reps"`
		RPE      float64 `json:"rpe"`
		Count    int     `json:"count"`
		Category string  `json:"category"`
	}, unit string) string {
		if in.Exercise == "" {
			return ""
		}
		set := setText(in.WeightKG, in.Reps, in.RPE, unit)
		if in.Count > 1 {
			set = fmt.Sprintf("%d series de %s", in.Count, set)
		}
		set = warmupText(set, in.Category)
		return fmt.Sprintf("Registrar %s: %s", in.Exercise, set)
	}),
	"log_sets": summaryIn(func(in struct {
		Exercise string `json:"exercise"`
		Sets     []struct {
			WeightKG float64 `json:"weight_kg"`
			Reps     int     `json:"reps"`
			RPE      float64 `json:"rpe"`
			Category string  `json:"category"`
		} `json:"sets"`
	}, unit string) string {
		if in.Exercise == "" || len(in.Sets) == 0 {
			return ""
		}
		sets := make([]string, len(in.Sets))
		for i, s := range in.Sets {
			sets[i] = warmupText(setText(s.WeightKG, s.Reps, s.RPE, unit), s.Category)
		}
		return fmt.Sprintf("Registrar %s: %s", in.Exercise, strings.Join(sets, ", "))
	}),
	"update_set": summaryIn(func(in struct {
		SetID     int64    `json:"set_id"`
		Exercise  *string  `json:"exercise"`
		WeightKG  *float64 `json:"weight_kg"`
		Reps      *int     `json:"reps"`
		RPE       *float64 `json:"rpe"`
		Technique *string  `json:"technique"`
		Category  *string  `json:"category"`
	}, unit string) string {
		var changes []string
		if in.Exercise != nil {
			changes = append(changes, *in.Exercise)
		}
		if in.WeightKG != nil {
			changes = append(changes, weightText(*in.WeightKG, unit))
		}
		if in.Reps != nil {
			changes = append(changes, strconv.Itoa(*in.Reps)+" reps")
		}
		if in.RPE != nil {
			changes = append(changes, "RPE "+kg(*in.RPE))
		}
		if in.Technique != nil {
			changes = append(changes, "técnica «"+*in.Technique+"»")
		}
		if in.Category != nil {
			if strings.EqualFold(strings.TrimSpace(*in.Category), "warmup") {
				changes = append(changes, "calentamiento")
			} else {
				changes = append(changes, "serie efectiva")
			}
		}
		if len(changes) == 0 {
			return ""
		}
		return fmt.Sprintf("Corregir la serie %d: %s", in.SetID, strings.Join(changes, ", "))
	}),
	"delete_set": summary(func(in struct {
		SetID int64 `json:"set_id"`
	}) string {
		return fmt.Sprintf("Borrar la serie %d", in.SetID)
	}),
	"delete_session": summary(func(in struct {
		SessionID int64 `json:"session_id"`
	}) string {
		return fmt.Sprintf("Borrar la sesión %d y todas sus series", in.SessionID)
	}),
	"add_session_exercise": summary(func(in prescription) string {
		if in.Exercise == "" {
			return ""
		}
		return fmt.Sprintf("Añadir %s a la sesión: %s", in.Exercise, in.rxText())
	}),
	"adjust_session_exercise": summary(func(in struct {
		Exercise   string   `json:"exercise"`
		TargetSets *int     `json:"target_sets"`
		RepMin     *int     `json:"rep_min"`
		RepMax     *int     `json:"rep_max"`
		TargetRPE  *float64 `json:"target_rpe"`
		Skipped    *bool    `json:"skipped"`
	}) string {
		var changes []string
		if in.TargetSets != nil {
			changes = append(changes, fmt.Sprintf("%d %s", *in.TargetSets, plural(*in.TargetSets, "serie", "series")))
		}
		if in.RepMin != nil || in.RepMax != nil {
			low, high := 0, 0
			if in.RepMin != nil {
				low = *in.RepMin
			}
			if in.RepMax != nil {
				high = *in.RepMax
			}
			changes = append(changes, repRange(low, high)+" reps")
		}
		if in.TargetRPE != nil {
			changes = append(changes, "@"+kg(*in.TargetRPE))
		}
		if in.Skipped != nil {
			changes = append(changes, map[bool]string{true: "saltado", false: "retomado"}[*in.Skipped])
		}
		if in.Exercise == "" || len(changes) == 0 {
			return ""
		}
		return fmt.Sprintf("Ajustar %s: %s", in.Exercise, strings.Join(changes, ", "))
	}),
	"swap_session_exercise": summary(func(in struct {
		Exercise    string `json:"exercise"`
		Replacement string `json:"replacement"`
	}) string {
		if in.Exercise == "" || in.Replacement == "" {
			return ""
		}
		return fmt.Sprintf("Cambiar %s por %s", in.Exercise, in.Replacement)
	}),
	"remove_session_exercise": summary(func(in struct {
		Exercise string `json:"exercise"`
	}) string {
		if in.Exercise == "" {
			return ""
		}
		return fmt.Sprintf("Quitar %s de la sesión", in.Exercise)
	}),
	"set_exercise_note": summary(func(in struct {
		Exercise string `json:"exercise"`
		Note     string `json:"note"`
	}) string {
		switch {
		case in.Exercise == "":
			return ""
		case strings.TrimSpace(in.Note) == "":
			return "Borrar la nota de " + in.Exercise
		default:
			return fmt.Sprintf("Nota de %s: «%s»", in.Exercise, in.Note)
		}
	}),
	"set_exercise_group": summary(func(in struct {
		Exercise    string `json:"exercise"`
		MuscleGroup string `json:"muscle_group"`
	}) string {
		if in.Exercise == "" || in.MuscleGroup == "" {
			return ""
		}
		return fmt.Sprintf("Contar %s en el grupo %s", in.Exercise, in.MuscleGroup)
	}),
	"record_feedback": summary(func(in struct {
		MuscleGroup string `json:"muscle_group"`
		Fatigue     int    `json:"fatigue"`
		Pump        int    `json:"pump"`
		Recovery    int    `json:"recovery"`
	}) string {
		if in.MuscleGroup == "" {
			return ""
		}
		return fmt.Sprintf("Valorar %s: fatiga %d, bombeo %d, recuperación %d", in.MuscleGroup, in.Fatigue, in.Pump, in.Recovery)
	}),
	"set_volume_landmarks": summary(func(in struct {
		MuscleGroup string `json:"muscle_group"`
		MEV         int    `json:"mev"`
		MRV         int    `json:"mrv"`
	}) string {
		if in.MuscleGroup == "" {
			return ""
		}
		return fmt.Sprintf("Fijar los límites de %s: MEV %d, MRV %d series por semana", in.MuscleGroup, in.MEV, in.MRV)
	}),
	"memory_save": summary(func(in struct {
		Type  string `json:"type"`
		Title string `json:"title"`
		Body  string `json:"body"`
	}) string {
		if in.Title == "" || in.Body == "" {
			return ""
		}
		kind := in.Type
		if kind == "" {
			kind = "note"
		}
		return fmt.Sprintf("Recordar (%s) «%s»: %s", strings.ToLower(memoryTypeLabel(kind)), in.Title, in.Body)
	}),
	"memory_forget": summary(func(in struct {
		MemoryID int64 `json:"memory_id"`
	}) string {
		return fmt.Sprintf("Olvidar el recuerdo %d", in.MemoryID)
	}),
	"memory_judge": summary(func(in struct {
		RelationID int64  `json:"relation_id"`
		Relation   string `json:"relation"`
		Reason     string `json:"reason"`
	}) string {
		label, ok := relationLabels[in.Relation]
		if !ok {
			return ""
		}
		out := fmt.Sprintf("Relación %d: %s", in.RelationID, label)
		if in.Reason != "" {
			out += " (" + in.Reason + ")"
		}
		return out
	}),
	"memory_confirm": summary(func(in struct {
		MemoryID int64 `json:"memory_id"`
	}) string {
		return fmt.Sprintf("Confirmar que el recuerdo %d sigue vigente", in.MemoryID)
	}),
	"memory_consolidate": summary(func(in struct {
		MemoryIDs []int64 `json:"memory_ids"`
		Title     string  `json:"title"`
		Body      string  `json:"body"`
	}) string {
		if len(in.MemoryIDs) < 2 || in.Title == "" || in.Body == "" {
			return ""
		}
		ids := make([]string, len(in.MemoryIDs))
		for i, id := range in.MemoryIDs {
			ids[i] = strconv.FormatInt(id, 10)
		}
		return fmt.Sprintf("Fusionar los recuerdos %s en «%s»: %s", strings.Join(ids, ", "), in.Title, in.Body)
	}),
	"log_meal":    summary(mealSummary),
	"update_meal": summary(mealUpdateSummary),
	"delete_meal": summary(func(in struct {
		MealID int64    `json:"meal_id"`
		OnDate string   `json:"on_date"`
		Was    []string `json:"was"`
	}) string {
		if in.MealID == 0 {
			return ""
		}
		if in.OnDate == "" {
			return fmt.Sprintf("Borrar la comida %d", in.MealID)
		}
		return fmt.Sprintf("Borrar la comida del %s: %s", in.OnDate, strings.Join(in.Was, ", "))
	}),
	"set_nutrition_goals": summary(func(in struct {
		training.Nutrients
		Clear []string `json:"clear"`
	}) string {
		var parts []string
		if values := nutrientsText(in.Nutrients); values != "" {
			parts = append(parts, "Objetivos al día desde hoy: "+values)
		}
		if len(in.Clear) > 0 {
			names := make([]string, len(in.Clear))
			for i, name := range in.Clear {
				names[i] = cmp.Or(nutrientLabels[name], name)
			}
			parts = append(parts, "quitar el objetivo de "+strings.Join(names, ", "))
		}
		return strings.Join(parts, "; ")
	}),
	"save_food": summary(foodSummary),
	"set_food_alias": summary(func(in struct {
		Alias  string `json:"alias"`
		FoodID string `json:"food_id"`
	}) string {
		if in.Alias == "" {
			return ""
		}
		return fmt.Sprintf("Llamar «%s» al alimento %s", in.Alias, in.FoodID)
	}),
	"log_body_measurements": summary(func(in bodyReadingsPayload) string {
		if len(in.Readings) == 0 {
			return ""
		}
		text := "Apuntar medidas"
		if in.Date != "" {
			text += " del " + in.Date
		}
		return text + ": " + in.text()
	}),
	"correct_body_measurements": summary(func(in bodyReadingsPayload) string {
		if len(in.Readings) == 0 {
			return "Corregir los datos de una medición corporal"
		}
		return "Corregir medidas: " + in.text()
	}),
	"save_body_estimate": summary(func(in struct {
		Metric  string  `json:"metric"`
		Value   float64 `json:"value"`
		Method  string  `json:"method"`
		Version string  `json:"formula_version"`
	}) string {
		if in.Metric == "" {
			return ""
		}
		return fmt.Sprintf("Guardar estimación: %s %s %s (%s, %s)", strings.ToLower(cmp.Or(metricLabels[in.Metric], in.Metric)), formatNumber(in.Value),
			training.BodyMetricUnit(in.Metric), cmp.Or(methodLabels[in.Method], in.Method), in.Version)
	}),
	"delete_body_measurements": summary(func(in struct {
		EstimateID int64 `json:"estimate_id"`
	}) string {
		if in.EstimateID > 0 {
			return "Borrar una estimación corporal"
		}
		return "Borrar una medición corporal entera"
	}),
	"correct_lb_sets": summary(func(in struct {
		SetIDs []int64 `json:"set_ids"`
	}) string {
		if len(in.SetIDs) == 0 {
			return ""
		}
		ids := make([]string, len(in.SetIDs))
		for i, id := range in.SetIDs {
			ids[i] = strconv.FormatInt(id, 10)
		}
		return fmt.Sprintf("Leer como lb y pasar a kg %d %s: %s", len(in.SetIDs), plural(len(in.SetIDs), "serie", "series"), strings.Join(ids, ", "))
	}),
	"set_rest_target": summary(func(in struct {
		RestSeconds int `json:"rest_seconds"`
	}) string {
		if in.RestSeconds <= 0 {
			return ""
		}
		return fmt.Sprintf("Descanso objetivo: %d:%02d", in.RestSeconds/60, in.RestSeconds%60)
	}),
}

// bodyReadingsPayload is the readings of a measurements proposal.
type bodyReadingsPayload struct {
	Date     string `json:"date"`
	Readings []struct {
		Kind   string    `json:"kind"`
		Site   string    `json:"site"`
		Side   string    `json:"side"`
		Values []float64 `json:"values"`
	} `json:"readings"`
}

func (in bodyReadingsPayload) text() string {
	parts := make([]string, len(in.Readings))
	for i, r := range in.Readings {
		parts[i] = strings.ToLower(trendKind(r.Kind) + measureLabel(r.Kind, r.Site, r.Side))
		if len(r.Values) == 0 {
			parts[i] += ", quitar"
		} else {
			parts[i] += " " + joinReadings(r.Values) + " " + training.BodyUnit(r.Kind)
		}
	}
	return strings.Join(parts, "; ")
}

type foodPayload struct {
	FoodID    string   `json:"food_id"`
	Name      string   `json:"name"`
	Basis     string   `json:"basis"`
	PerAmount float64  `json:"per_amount"`
	Kcal      *float64 `json:"kcal"`
	Protein   *float64 `json:"protein_g"`
	Carbs     *float64 `json:"carbs_g"`
	Fat       *float64 `json:"fat_g"`
	Fiber     *float64 `json:"fiber_g"`
	Source    string   `json:"source"`
	Corrects  string   `json:"corrects"`
	// CarbsIncludeFiber and Portions change what the values mean.
	CarbsIncludeFiber bool                   `json:"carbs_include_fiber"`
	Portions          []training.FoodPortion `json:"portions"`
}

// foodSummary shows every value given, so the person checks them against the
// label before accepting.
func foodSummary(in foodPayload) string {
	if in.Name == "" {
		return ""
	}
	verb := "Guardar alimento"
	if in.FoodID != "" {
		verb = "Cambiar alimento"
	} else if in.Corrects != "" {
		verb = "Corregir alimento"
	}
	var values []string
	for _, v := range []struct {
		value *float64
		unit  string
	}{{in.Kcal, "kcal"}, {in.Protein, "g proteína"}, {in.Carbs, "g hidratos"}, {in.Fat, "g grasa"}, {in.Fiber, "g fibra"}} {
		if v.value != nil {
			values = append(values, formatNumber(*v.value)+" "+v.unit)
		}
	}
	out := fmt.Sprintf("%s: %s, por %s %s: %s (%s)", verb, in.Name, formatNumber(cmp.Or(in.PerAmount, 100)), in.Basis, strings.Join(values, ", "), in.Source)
	if in.CarbsIncludeFiber {
		out += "; los hidratos incluyen la fibra"
	}
	for _, p := range in.Portions {
		out += fmt.Sprintf("; 1 %s = %s %s", p.Name, formatNumber(p.Amount), in.Basis)
	}
	if in.Corrects != "" {
		out += "; sustituye para ti a " + cmp.Or(training.PublicFoodName(in.Corrects), in.Corrects)
	}
	return out
}
