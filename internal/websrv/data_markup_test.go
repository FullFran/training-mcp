package websrv_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/fullfran/training-mcp/internal/training"
)

// dataUnlabelled returns the form controls a person fills in that sit outside a
// label and carry no name of their own.
var (
	dataControls = regexp.MustCompile(`<(input|select|textarea)\b[^>]*>`)
	dataLabelRun = regexp.MustCompile(`(?s)<label\b.*?</label>`)
)

func dataUnlabelled(main string) []string {
	rest := dataLabelRun.ReplaceAllString(main, "")
	var found []string
	for _, c := range dataControls.FindAllString(rest, -1) {
		if !strings.Contains(c, `type="hidden"`) && !strings.Contains(c, "aria-label=") {
			found = append(found, c)
		}
	}
	return found
}

// seedPages fills one of everything the pages below Progreso and Tú show.
func seedPages(t *testing.T) (load func(path string) string) {
	t.Helper()
	h, service := newServer(t)
	post(t, h, base+"/sets", setForm("banca", "80", "8", "8"), true)
	if err := service.SetExerciseGroup(t.Context(), "banca", "pecho"); err != nil {
		t.Fatal(err)
	}
	return func(path string) string {
		t.Helper()
		w := get(t, h, base+path)
		if w.Code != 200 {
			t.Fatalf("%s = %d", path, w.Code)
		}
		return w.Body.String()
	}
}

func TestDataPagesLabelEveryControl(t *testing.T) {
	load := seedPages(t)
	for _, path := range []string{
		"/s/1", "/s/1?editar=1", "/sessions/past", "/meals", "/meals?mano=1",
		"/catalogue", "/landmarks", "/import", "/units/fix", "/progress",
	} {
		body := load(path)
		if i := strings.Index(body, "<main"); i >= 0 {
			body = section(t, body, "<main", "</main>")
		}
		if found := dataUnlabelled(body); len(found) > 0 {
			t.Errorf("%s has controls without a label: %v", path, found)
		}
	}
}

// The session page is named by its routine and a readable day, and nothing is
// deleted without the shared dialog asking first.
func TestSessionPageNamesTheDayAndConfirmsDeletes(t *testing.T) {
	load := seedPages(t)
	view := load("/s/1")
	if !regexp.MustCompile(`<h1>Entreno libre · (lun|mar|mié|jue|vie|sáb|dom) \d+ [a-z]{3}</h1>`).MatchString(view) {
		t.Error("the heading does not name the session and its day")
	}
	for _, page := range []string{view, load("/s/1?editar=1")} {
		for _, form := range regexp.MustCompile(`<form[^>]*/delete"[^>]*>`).FindAllString(page, -1) {
			if !strings.Contains(form, `data-confirm="¿Borrar `) {
				t.Errorf("delete without a question: %s", form)
			}
		}
		for _, want := range []string{`<dialog id="confirm"`, "/static/progress.js", "RPE"} {
			if !strings.Contains(page, want) {
				t.Errorf("session page lacks %s", want)
			}
		}
	}
	edit := load("/s/1?editar=1")
	for _, want := range []string{"<h2 class=\"cap-first\">banca</h2>", "Borrar serie 1", "<span>Peso</span>", "<span>Reps</span>", "<span>RPE</span>"} {
		if !strings.Contains(edit, want) {
			t.Errorf("set editor lacks %s", want)
		}
	}
}

func TestProgressTabsChartsAndTablesHaveTextAlternatives(t *testing.T) {
	load := seedPages(t)
	progress := load("/progress")
	for _, want := range []string{
		`role="tablist"`, `tabindex="-1"`, "entrenado, hoy</span>",
		"SI: índice de estímulo", `class="scroll-x" role="region" aria-labelledby="pg-weekly" tabindex="0"`,
	} {
		if !strings.Contains(progress, want) {
			t.Errorf("progress lacks %s", want)
		}
	}
	exercise := load("/progress/exercise?name=banca")
	for _, want := range []string{"Último e1RM", `class="stat-value"`} {
		if !strings.Contains(exercise, want) {
			t.Errorf("exercise page lacks %s", want)
		}
	}
}

func TestLandmarksExplainThemselvesAndMarkTheRefusedRow(t *testing.T) {
	h, _ := newServer(t)
	body := get(t, h, base+"/landmarks").Body.String()
	for _, want := range []string{"volumen mínimo eficaz", "volumen máximo recuperable", "<span>MEV (series)</span>"} {
		if !strings.Contains(body, want) {
			t.Errorf("landmarks lacks %s", want)
		}
	}
	form := setForm("banca", "80", "8", "8")
	form.Set("muscle_group", "pecho")
	form.Set("mev", "20")
	form.Set("mrv", "10")
	refused := post(t, h, base+"/landmarks", form, false).Body.String()
	for _, want := range []string{`<details class="edit-row" name="landmark" open>`, `aria-invalid="true" aria-describedby="lm-error"`} {
		if !strings.Contains(refused, want) {
			t.Errorf("refused landmarks lack %s:\n%s", want, refused)
		}
	}
}

func TestMealsUseShortDates(t *testing.T) {
	load := seedPages(t)
	week := section(t, load("/meals"), `id="week-h"`, "</section>")
	rows := regexp.MustCompile(`<strong>([^<]*)</strong>`).FindAllStringSubmatch(week, -1)
	if len(rows) != 7 {
		t.Fatalf("week rows = %d", len(rows))
	}
	for _, r := range rows {
		if !regexp.MustCompile(`^(lun|mar|mié|jue|vie|sáb|dom) \d+ [a-z]{3}$`).MatchString(r[1]) {
			t.Errorf("week date %q", r[1])
		}
	}
}

func TestPastFormMarksTheFieldInError(t *testing.T) {
	h, service := newServer(t)
	if _, _, err := service.AddSet(t.Context(), training.AddSetInput{Exercise: "banca", WeightKG: 80, Reps: 8, RPE: 8}); err != nil {
		t.Skip(err)
	}
	form := setForm("banca", "80", "8", "8")
	form.Set("date", "2999-01-01")
	body := post(t, h, base+"/sessions/past", form, false).Body.String()
	if !strings.Contains(body, `aria-invalid="true" aria-describedby="past-error"`) {
		t.Errorf("the refused date is not marked:\n%s", body)
	}
}
