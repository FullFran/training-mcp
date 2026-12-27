package websrv_test

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/fullfran/training-mcp/internal/training"
)

// Every tab has its own page title, so history, task switchers and screen
// readers can tell them apart; the script keeps it in step when switching.
func TestEachTabHasItsOwnTitle(t *testing.T) {
	h, _ := newServer(t)
	for query, title := range map[string]string{
		"/":                 "Entrenar · Entreno",
		"/?modo=entrenar":   "Entreno en curso · Entreno",
		"/?modo=planificar": "Planificar · Entreno",
		"/?modo=progreso":   "Progreso · Entreno",
		"/?modo=tu":         "Tú · Entreno",
	} {
		if body := get(t, h, base+query).Body.String(); !strings.Contains(body, "<title>"+title+"</title>") {
			t.Errorf("%s lacks title %q", query, title)
		}
		if script := get(t, h, base+"/static/modes.js").Body.String(); !strings.Contains(script, strings.TrimSuffix(title, " · Entreno")) {
			t.Errorf("modes.js does not set %q", title)
		}
	}
}

func TestLiveWorkoutHasAHeadingAndAThumbFinish(t *testing.T) {
	h, _ := newServer(t)
	body := get(t, h, base+"/?modo=entrenar").Body.String()
	if !strings.Contains(section(t, body, `class="bar train-bar"`, "</header>"), `<h1 class="wk-plan"`) {
		t.Error("the live workout has no h1")
	}
	if !strings.Contains(section(t, body, `<footer class="dock">`, "</footer>"), `id="finish-open"`) {
		t.Error("finishing is not in the bottom action area")
	}
}

// The finish summary is a modal dialog: the browser then moves focus into it,
// closes it on Escape and keeps the page behind it inert.
func TestFinishSummaryIsAModalDialog(t *testing.T) {
	h, _ := newServer(t)
	body := get(t, h, base+"/?modo=entrenar").Body.String()
	if !strings.Contains(body, `<dialog id="finish" class="finish" aria-modal="true" aria-labelledby="finish-title">`) {
		t.Fatal("the finish summary is not a labelled modal dialog")
	}
	script := get(t, h, base+"/static/modes.js").Body.String()
	for _, want := range []string{".showModal()", ".focus()"} {
		if !strings.Contains(script, want) {
			t.Errorf("modes.js lacks %s", want)
		}
	}
}

func TestSetRowsHaveVisibleLabelsAndKeypads(t *testing.T) {
	h, service := newServer(t)
	plan, err := service.CreatePlan(t.Context(), training.Plan{Name: "P", Items: []training.PlanItem{{Exercise: "banca", TargetSets: 2, RepMin: 5}}})
	if err != nil {
		t.Fatal(err)
	}
	post(t, h, base+"/plan", map[string][]string{"plan_id": {itoa(plan.ID)}}, false)
	row := section(t, get(t, h, base+"/?modo=entrenar").Body.String(), `class="set-row pending live"`, "</form>")
	for _, want := range []string{
		`>Peso</span>`, `>Reps</span>`, `>RPE</span>`,
		`name="weight_kg" type="number" inputmode="decimal"`, `name="reps" type="number" inputmode="numeric"`,
		`data-field="weight_kg" data-delta="1"`, `data-field="reps" data-delta="1"`,
		`hx-sync="this:drop"`, `hx-disabled-elt="find .check"`, `Registrar serie</span>`,
	} {
		if !strings.Contains(row, want) {
			t.Errorf("live row lacks %s", want)
		}
	}
}

// A set that did not reach the server is never silent.
func TestFailedSetsAreAnnounced(t *testing.T) {
	h, _ := newServer(t)
	body := get(t, h, base+"/").Body.String()
	if !strings.Contains(body, `id="toast" class="toast" role="status"`) {
		t.Error("no persistent live region")
	}
	script := get(t, h, base+"/static/app.js").Body.String()
	for _, want := range []string{
		"htmx:sendError", "htmx:responseError", "htmx:timeout", "htmx.config.timeout",
		"No se ha podido guardar la serie. Inténtalo de nuevo.", "Reintentar", "Serie guardada", "Descanso terminado.",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("app.js lacks %s", want)
		}
	}
}

// Colours live in the tokens layer only: a hardcoded background would not
// follow the theme, and there is a single, dark theme.
func TestStylesheetColoursComeFromTokens(t *testing.T) {
	raw, err := os.ReadFile("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(raw)
	if !strings.Contains(css, "@layer reset, tokens, base, layout, legacy, components, utilities;") {
		t.Fatal("layer order not declared")
	}
	if strings.Contains(css, "prefers-color-scheme") {
		t.Error("the light theme is still there")
	}
	start := strings.Index(css, "@layer tokens {")
	end := strings.Index(css, "/* end tokens */")
	if start < 0 || end < start {
		t.Fatal("tokens layer not delimited")
	}
	rest := css[:start] + css[end:]
	if found := regexp.MustCompile(`:[^;{}]*(#[0-9a-fA-F]{3,8}\b|rgba?\()`).FindAllString(rest, 5); found != nil {
		t.Errorf("colours outside the tokens layer: %q", found)
	}
}
