package websrv_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/fullfran/training-mcp/internal/training"
)

type shellPage struct {
	path, title, nav string
	// back is the parent the back button leads to; empty on the four tabs.
	back string
}

// shellPages seeds one of everything that has a page and lists every page.
func shellPages(t *testing.T) (func(string) string, []shellPage) {
	t.Helper()
	h, service := newServer(t)
	_, _, _, as := newConnectorWorld(t)
	connected := as(1)
	plan, err := service.CreatePlan(t.Context(), training.Plan{Name: "Empuje", Items: []training.PlanItem{{Exercise: "banca", TargetSets: 3, RepMin: 5}}})
	if err != nil {
		t.Fatal(err)
	}
	post(t, h, base+"/sets", setForm("banca", "80", "5", "8"), true)
	session := regexp.MustCompile(`data-session-id="(\d+)"`).FindStringSubmatch(get(t, h, base+"/").Body.String())
	if session == nil {
		t.Fatal("no session")
	}
	s := base + "/s/" + session[1]
	const plans, progress, you = "/?modo=planificar", "/?modo=progreso", "/?modo=tu"
	pages := []shellPage{
		{base + "/", "Entrenar", "Entrenar", ""},
		{base + "/?modo=entrenar", "Entreno en curso", "Entrenar", ""},
		{base + plans, "Planificar", "Planificar", ""},
		{base + progress, "Progreso", "Progreso", ""},
		{base + you, "Tú", "Tú", ""},
		{base + "/plans", "Rutinas", "Planificar", plans},
		{base + "/plans?nueva=1", "Nueva rutina", "Planificar", plans},
		{base + "/plans?rutina=" + itoa(plan.ID), "Editar Empuje", "Planificar", plans},
		{base + "/review", "Revisar", "Planificar", plans},
		{base + "/memory", "Memoria", "Planificar", plans},
		{base + "/blocks", "Bloques", "Planificar", plans},
		{base + "/coach/connectors", "Conectores", "Planificar", plans},
		{s, "Entreno libre · ", "Progreso", progress},
		{s + "?editar=1", "Editar series · ", "Progreso", strings.TrimPrefix(s, base)},
		{base + "/sessions/past", "Añadir sesión pasada", "Progreso", progress},
		{base + "/progress/exercise?name=banca", "banca", "Progreso", progress},
		{base + "/meals", "Comidas", "Tú", you},
		{base + "/meals?fecha=2025-12-31", "Comidas del mié 31 dic", "Tú", you},
		{base + "/catalogue", "Ejercicios", "Tú", you},
		{base + "/landmarks", "Límites de volumen", "Tú", you},
		{base + "/import", "Importar historial", "Tú", you},
		{base + "/units/fix", "Corregir pesos en lb", "Tú", you},
	}
	return func(path string) string {
		from := h
		if strings.Contains(path, "/coach/") {
			from = connected
		}
		w := get(t, from, path)
		if w.Code != 200 {
			t.Fatalf("%s = %d", path, w.Code)
		}
		return w.Body.String()
	}, pages
}

// Every page has the same head, a title of its own, a skip link to its main
// content, and the bottom bar with its section marked.
func TestEveryPageSharesTheShell(t *testing.T) {
	load, pages := shellPages(t)
	titles := map[string]string{}
	for _, p := range pages {
		body := load(p.path)
		for _, want := range []string{
			`<html lang="es">`,
			`<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">`,
			`<meta name="theme-color"`,
			`rel="preload" href="` + base + `/static/fonts/`,
			`<link rel="stylesheet" href="` + base + `/static/app.css">`,
			`class="skip-link"`,
			`<nav id="tabs" class="tabs" aria-label="Principal">`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s lacks %s", p.path, want)
			}
		}
		title := regexp.MustCompile(`<title>([^<]*)</title>`).FindStringSubmatch(body)
		if title == nil || !strings.HasPrefix(title[1], p.title) || !strings.HasSuffix(title[1], " · Entreno") {
			t.Errorf("%s title = %v, want %q", p.path, title, p.title)
			continue
		}
		if other, ok := titles[title[1]]; ok {
			t.Errorf("%s and %s share the title %q", p.path, other, title[1])
		}
		titles[title[1]] = p.path

		current := regexp.MustCompile(`aria-current="page"><svg[^\n]*?<span>([^<]*)</span>`).FindAllStringSubmatch(section(t, body, `id="tabs"`, "</nav>"), -1)
		if len(current) != 1 || current[0][1] != p.nav {
			t.Errorf("%s marks %v in the bar, want %s", p.path, current, p.nav)
		}
		skip := regexp.MustCompile(`class="skip-link" href="#([^"]+)"`).FindStringSubmatch(body)
		if skip == nil || !regexp.MustCompile(`<(main|section) id="`+skip[1]+`"[^>]*tabindex="-1"`).MatchString(body) {
			t.Errorf("%s: the skip link %v has no target", p.path, skip)
		}
	}
}

// Pages below the four tabs have one h1, one main and a back button that is a
// real link to their parent, so it works without scripts.
func TestPagesBelowTheTabsHaveAWayBack(t *testing.T) {
	load, pages := shellPages(t)
	for _, p := range pages {
		if p.back == "" {
			continue
		}
		body := load(p.path)
		if n := strings.Count(body, "<h1"); n != 1 {
			t.Errorf("%s has %d h1", p.path, n)
		}
		if n := strings.Count(body, "<main"); n != 1 {
			t.Errorf("%s has %d main", p.path, n)
		}
		back := regexp.MustCompile(`<a class="icon-btn page-back" href="([^"]*)" aria-label="Volver a [^"]+">`).FindStringSubmatch(body)
		if back == nil || back[1] != base+p.back {
			t.Errorf("%s goes back to %v, want %s", p.path, back, base+p.back)
		}
	}
}

// The running workout stays one tap away from every page, and dates in the
// header read as the app writes them.
func TestPagesKeepTheRunningWorkoutInReach(t *testing.T) {
	load, pages := shellPages(t)
	for _, p := range pages {
		if strings.Contains(p.path, "/coach/") {
			continue // that world has no workout running
		}
		body := load(p.path)
		if !strings.Contains(body, `id="workout-pill" class="workout-pill" href="`+base+`/?modo=entrenar"`) {
			t.Errorf("%s has no way back to the workout", p.path)
		}
		if p.back != "" && !strings.Contains(body, base+"/static/page.js") {
			t.Errorf("%s does not keep the pill", p.path)
		}
		if strings.HasPrefix(p.title, "Entreno libre · ") {
			header := section(t, body, `class="page-head"`, "</header>")
			if regexp.MustCompile(`\d{4}-\d{2}-\d{2}`).MatchString(header) || !regexp.MustCompile(`(?s)<h1>Entreno libre · (lun|mar|mié|jue|vie|sáb|dom) \d+ [a-z]{3}</h1>\s*<span class="date-chip">hoy</span>`).MatchString(header) {
				t.Errorf("session header date: %s", header)
			}
		}
	}
}

func TestPagesHaveNoPillWithNothingRunning(t *testing.T) {
	h, _ := newServer(t)
	if body := get(t, h, base+"/plans").Body.String(); strings.Contains(body, "workout-pill") {
		t.Error("a pill with no workout")
	}
}

// Navigation is the browser's own: no page opens in a frame.
func TestPagesAreNeverFramed(t *testing.T) {
	load, pages := shellPages(t)
	for _, p := range pages {
		if body := load(p.path); strings.Contains(body, "<iframe") || strings.Contains(body, "data-panel") {
			t.Errorf("%s still opens pages in a frame", p.path)
		}
	}
}

// connectors.css was folded into pages-plan.css: nothing may still ask for it.
func TestNoScriptLoadsARemovedStylesheet(t *testing.T) {
	h, _ := newServer(t)
	script := get(t, h, base+"/static/coach-approvals.js").Body.String()
	if strings.Contains(script, "connectors.css") {
		t.Error("coach-approvals.js still loads connectors.css")
	}
}

// The menu is a modal dialog, and a short cross-fade joins the pages unless
// the person asked for less motion.
func TestMenuIsModalAndNavigationCrossFades(t *testing.T) {
	h, _ := newServer(t)
	if !strings.Contains(get(t, h, base+"/").Body.String(), `<dialog id="drawer" class="drawer" aria-modal="true" aria-label="Menú">`) {
		t.Error("the menu is not a labelled modal dialog")
	}
	if !strings.Contains(get(t, h, base+"/static/shell.js").Body.String(), "drawer.showModal()") {
		t.Error("shell.js does not open the menu as a modal")
	}
	css := get(t, h, base+"/static/app.css").Body.String()
	if !regexp.MustCompile(`@media \(prefers-reduced-motion: no-preference\) \{\s*@view-transition \{ navigation: auto; \}`).MatchString(css) {
		t.Error("no view transition between pages")
	}
	worker := get(t, h, base+"/sw.js").Body.String()
	for _, asset := range []string{"/static/pages-plan.css", "/static/pages-data.css", "/static/page.js"} {
		if !strings.Contains(worker, asset) {
			t.Errorf("%s is not precached", asset)
		}
	}
}
