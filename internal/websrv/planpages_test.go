package websrv_test

import (
	"context"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/fullfran/training-mcp/internal/training"
)

var (
	planControl = regexp.MustCompile(`<(input|select|textarea)\b[^>]*>`)
	planLabel   = regexp.MustCompile(`(?s)<label\b[^>]*>.*?</label>`)
)

func addOnePlan(t *testing.T, service *training.Service, name string, item training.PlanItem) training.Plan {
	t.Helper()
	plan, err := service.CreatePlan(context.Background(), training.Plan{Name: name, Items: []training.PlanItem{item}})
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

// planUnlabelled lists the visible controls of a page that no <label> wraps or
// points at.
func planUnlabelled(body string) []string {
	rest := planLabel.ReplaceAllString(body, "")
	var out []string
	for _, tag := range planControl.FindAllString(rest, -1) {
		if strings.Contains(tag, `type="hidden"`) {
			continue
		}
		if id := regexp.MustCompile(`\bid="([^"]+)"`).FindStringSubmatch(tag); id != nil && strings.Contains(body, `for="`+id[1]+`"`) {
			continue
		}
		out = append(out, tag)
	}
	return out
}

// The routine editor shows each routine as a collapsed row with a summary, and
// every field of an exercise is labelled and keeps its posted name.
func TestRoutinesAreCollapsedRowsWithLabelledFields(t *testing.T) {
	f := newReviewFixture(t)
	plan := addOnePlan(t, f.service, "Torso", training.PlanItem{Exercise: "press banca", TargetSets: 3, RepMin: 5, RepMax: 8, TargetRPE: 8, Notes: "pausa"})

	body := get(t, f.handler, "/plans").Body.String()
	for _, want := range []string{
		`<details class="routine" data-key="rutina-`,
		`<h2 class="row-title">Torso</h2>`,
		`1 ejercicio · 3 series · press banca`,
		`aria-label="Subir press banca"`, `aria-label="Bajar press banca"`, `aria-label="Quitar press banca"`,
		`name="exercise" value="press banca"`, `name="notes" maxlength="2000" value="pausa"`,
		`hx-confirm="¿Quitar «press banca» de la rutina «Torso»?"`,
		`RPE es el esfuerzo`,
		`<dialog id="confirm"`, `/static/confirm.js`, `/static/plan-pages.js`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/plans lacks %q", want)
		}
	}
	if strings.Contains(body, `<details class="routine" data-key="rutina-`+strconv.FormatInt(plan.ID, 10)+`" open`) {
		t.Error("a routine is open in the list")
	}
	if found := planUnlabelled(body); found != nil {
		t.Errorf("unlabelled controls: %q", found)
	}
}

// Saving one exercise of a routine keeps what the form carries, notes included.
func TestExerciseEditFormKeepsEveryField(t *testing.T) {
	f := newReviewFixture(t)
	addOnePlan(t, f.service, "Torso", training.PlanItem{Exercise: "press banca", TargetSets: 3, Superset: "A"})

	body := get(t, f.handler, "/plans").Body.String()
	form := section(t, body, `<details class="plan-item"`, "</form>")
	for _, name := range []string{"plan_id", "exercise", "target_sets", "rep_min", "rep_max", "target_rpe", "superset", "notes"} {
		if !strings.Contains(form, `name="`+name+`"`) {
			t.Errorf("the edit form drops %s", name)
		}
	}
}

// Every Planificar page has labelled controls, and the destructive forms ask in
// the app's dialog.
func TestPlanificarPagesLabelControlsAndConfirm(t *testing.T) {
	h, _ := memoryWeb(t)
	for _, path := range []string{"/memory", "/review", "/blocks"} {
		body := get(t, h, base+path).Body.String()
		if found := planUnlabelled(body); found != nil {
			t.Errorf("%s: unlabelled controls: %q", path, found)
		}
		if !strings.Contains(body, "/static/plan-pages.js") || !strings.Contains(body, `id="toast"`) {
			t.Errorf("%s has no saved message", path)
		}
	}
	script, err := os.ReadFile("static/plan-pages.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"window.appConfirm(", "htmx:confirm", "Reintentar", "aria-invalid"} {
		if !strings.Contains(string(script), want) {
			t.Errorf("plan-pages.js lacks %q", want)
		}
	}
}

// The app never asks through the browser's own dialogs, and a reply that is in
// progress when the chat is reopened is read from the stored conversation.
func TestCoachScriptAsksInPageAndWaitsForAReply(t *testing.T) {
	script, err := os.ReadFile("static/coach.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{"window.prompt(", "window.confirm("} {
		if strings.Contains(string(script), unwanted) {
			t.Errorf("coach.js uses %s", unwanted)
		}
	}
	for _, want := range []string{"coach-pending", "waitForReply()", "text.dispatchEvent(new Event('input'"} {
		if !strings.Contains(string(script), want) {
			t.Errorf("coach.js lacks %q", want)
		}
	}
}

// Dates on these pages are the app's short Spanish ones.
func TestPlanificarDatesAreShortSpanish(t *testing.T) {
	f := newReviewFixture(t)
	f.propose(t, "pierna")
	body := get(t, f.handler, "/review").Body.String()
	if !regexp.MustCompile(`(lun|mar|mié|jue|vie|sáb|dom) \d{1,2} (ene|feb|mar|abr|may|jun|jul|ago|sept?|oct|nov|dic) \d{2}:\d{2} · sin aplicar`).MatchString(body) {
		t.Error("/review dates are not in the short Spanish form")
	}
}
