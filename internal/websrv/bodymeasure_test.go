package websrv_test

import (
	"context"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/fullfran/training-mcp/internal/training"
)

func measuresOf(t *testing.T, svc *training.Service) []training.BodyEntry {
	t.Helper()
	h, err := svc.BodyMeasurements(context.Background(), "2020-01-01", "2026-12-31")
	if err != nil {
		t.Fatal(err)
	}
	return h.Entries
}

var measureKey = regexp.MustCompile(`name="key" value="([^"]+)"`)

func formKey(t *testing.T, body string) string {
	t.Helper()
	m := measureKey.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no form key:\n%s", body)
	}
	return m[1]
}

func testMeasurePageTreatsAnotherUsersIDAsMissing(t *testing.T) {
	world := newWebWorld(t)
	foreign, missing := get(t, world.second, base+"/body/"+world.assessment), get(t, world.second, base+"/body/"+missingWebID)
	if foreign.Code != http.StatusNotFound || foreign.Code != missing.Code || foreign.Body.String() != missing.Body.String() {
		t.Fatalf("foreign = %d %s, missing = %d %s", foreign.Code, foreign.Body, missing.Code, missing.Body)
	}
	if own := get(t, world.owner, base+"/body/"+world.assessment); own.Code != http.StatusOK || !strings.Contains(own.Body.String(), secretMemory) {
		t.Fatalf("owner = %d", own.Code)
	}
	if body := getFragment(t, world.second, base+"/progress").Body.String(); strings.Contains(body, secretMemory) {
		t.Fatal("Cuerpo shows another user's assessment")
	}
}

// Weight, folds and girths typed at different moments show as one record.
func TestMeasuresTypedAtDifferentMomentsShowAsOneRecord(t *testing.T) {
	h, svc := newServer(t)
	seedProgress(t, svc)
	post(t, h, base+"/bodyweight", url.Values{"weight": {"80"}, "weight_unit": {"kg"}, "date": {"2026-08-05"}}, true)
	key := formKey(t, getFragment(t, h, base+"/progress").Body.String())
	folds := url.Values{"key": {key}, "date": {"2026-08-05"}, "side": {"right"}, "fasted": {"si"}, "device": {"Harpenden"}, "r.skinfold.pectoral": {"9,5 / 10"}, "r.skinfold.abdominal": {"17"}, "r.skinfold.anterior_thigh": {"12"}, "r.skinfold.triceps": {""}}
	w := post(t, h, base+"/body", folds, true)
	if w.Code != http.StatusOK || formKey(t, w.Body.String()) == key {
		t.Fatalf("status %d, or the form kept its key", w.Code)
	}
	// Sending the same form again, as after a lost answer, stores nothing new.
	post(t, h, base+"/body", folds, true)
	body := post(t, h, base+"/body", url.Values{"key": {formKey(t, w.Body.String())}, "date": {"2026-08-05"}, "side": {"right"}, "r.circumference.navel": {"82"}, "r.circumference.flexed_arm": {"37"}}, true).Body.String()

	got := measuresOf(t, svc)
	if len(got) != 1 || len(got[0].Sites) != 5 || !reflect.DeepEqual(got[0].Sites[0].Values, []float64{9.5, 10}) || got[0].Fasted == nil || !*got[0].Fasted {
		t.Fatalf("stored = %+v", got)
	}
	sides := map[string]string{}
	for _, s := range got[0].Sites {
		sides[s.Site] = s.Side
	}
	if sides["navel"] != "" || sides["flexed_arm"] != "right" || sides["pectoral"] != "right" {
		t.Fatalf("sides = %v", sides)
	}
	pane := cuerpo(t, body)
	for _, want := range []string{"Medición del 2026-08-05", "80 kg", "en ayunas · Harpenden", "Pliegue: Pectoral derecho", "9.75 mm", "mediana de 9.5 / 10", "38.75 mm", "Perímetro: Ombligo", "82 cm"} {
		if !strings.Contains(pane, want) {
			t.Errorf("Cuerpo lacks %q", want)
		}
	}
	if t.Failed() {
		t.Log(pane)
	}
}

func TestMeasuresShowChangesAndNeverAPartialSum(t *testing.T) {
	h, svc := newServer(t)
	for i, date := range []string{"2023-05-01", "2026-08-01"} {
		value := []string{"15", "9"}[i]
		post(t, h, base+"/body", url.Values{"key": {date}, "date": {date}, "r.skinfold.pectoral": {value}}, true)
	}
	pane := cuerpo(t, getFragment(t, h, base+"/progress").Body.String())
	if !strings.Contains(pane, "-6 mm") || !strings.Contains(pane, "no disponible: falta abdominal, muslo anterior") {
		t.Fatalf("changes or the unavailable sum are missing:\n%s", pane)
	}
	if n := len(measuresOf(t, svc)); n != 2 {
		t.Fatalf("%d assessments", n)
	}
}

func TestARefusedMeasureFormKeepsWhatWasTyped(t *testing.T) {
	h, svc := newServer(t)
	for name, tc := range map[string]struct {
		field, value, want string
	}{
		"letters":    {"r.skinfold.triceps", "once", "Tríceps: escribe números"},
		"too large":  {"r.skinfold.triceps", "500", "Tríceps: tiene que estar entre 1 y 150 mm"},
		"girth":      {"r.circumference.navel", "2", "Ombligo: tiene que estar entre 10 y 300 cm"},
		"empty":      {"r.skinfold.triceps", " ", "Escribe al menos una medida"},
		"future day": {"date", "2027-01-01", "no puede ser futura"},
	} {
		form := url.Values{"key": {"k"}, "date": {"2026-08-05"}, "note": {"tras viaje"}}
		form.Set(tc.field, tc.value)
		body := post(t, h, base+"/body", form, true).Body.String()
		if !strings.Contains(body, tc.want) || !strings.Contains(body, `value="tras viaje"`) || !strings.Contains(body, `name="`+tc.field+`"`) {
			t.Errorf("%s: want %q and the typed values back:\n%s", name, tc.want, cuerpo(t, body))
		}
		if w := post(t, h, base+"/body", form, false); w.Code != http.StatusBadRequest {
			t.Errorf("%s: plain form = %d, want 400", name, w.Code)
		}
	}
	if got := measuresOf(t, svc); len(got) != 0 {
		t.Fatalf("stored = %+v", got)
	}
}

func TestCorrectingAndDeletingAMeasureFromItsPage(t *testing.T) {
	h, svc := newServer(t)
	post(t, h, base+"/bodyweight", url.Values{"weight": {"80"}, "weight_unit": {"kg"}, "date": {"2026-08-05"}}, true)
	post(t, h, base+"/body", url.Values{"key": {"a"}, "date": {"2026-08-05"}, "side": {"left"}, "device": {"cinta"}, "r.skinfold.abdominal": {"17 / 18"}, "r.circumference.navel": {"82"}, "r.circumference.relaxed_arm": {"34"}}, true)
	post(t, h, base+"/body", url.Values{"key": {"b"}, "date": {"2026-08-05"}, "new": {"1"}, "r.circumference.navel": {"83"}}, true)
	// With two that day, adding needs to say to which.
	if body := post(t, h, base+"/body", url.Values{"key": {"c"}, "date": {"2026-08-05"}, "r.circumference.navel": {"84"}}, true).Body.String(); !strings.Contains(body, "Marca «Medición aparte»") {
		t.Fatalf("ambiguous day was not explained:\n%s", cuerpo(t, body))
	}
	entries := measuresOf(t, svc)
	if len(entries) != 2 {
		t.Fatalf("entries = %+v", entries)
	}
	path := base + "/body/" + itoa(entries[0].ID)
	page := get(t, h, path).Body.String()
	for _, want := range []string{`name="r.skinfold.abdominal.left" inputmode="text" maxlength="120" value="17 / 18"`, `name="r.circumference.navel" inputmode="text" maxlength="120" value="82"`, `value="cinta"`, path + "/delete"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q:\n%s", want, page)
		}
	}
	// One value changes, one is emptied, one is added, the rest is sent as shown.
	w := post(t, h, path+"/update", url.Values{"date": {"2026-08-05"}, "device": {"cinta"}, "side": {"left"}, "r.skinfold.abdominal.left": {"17 / 18"}, "r.circumference.navel": {"81"}, "r.circumference.relaxed_arm.left": {""}, "r.circumference.neck": {"38"}}, false)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != path {
		t.Fatalf("update = %d %s", w.Code, w.Body)
	}
	got := map[string][]float64{}
	entries = measuresOf(t, svc)
	for _, s := range entries[0].Sites {
		got[s.Key()] = s.Values
	}
	want := map[string][]float64{"skinfold.abdominal.left": {17, 18}, "circumference.navel": {81}, "circumference.neck": {38}}
	if !reflect.DeepEqual(got, want) || entries[0].Device != "cinta" || entries[1].Sites[0].Median != 83 {
		t.Fatalf("after correcting: %v, %+v", got, entries)
	}
	if w = post(t, h, path+"/update", url.Values{"date": {"2026-08-05"}, "r.circumference.navel": {"nada"}}, false); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `value="nada"`) {
		t.Fatalf("a refused correction = %d", w.Code)
	}
	if w = post(t, h, path+"/delete", url.Values{}, false); w.Code != http.StatusSeeOther {
		t.Fatalf("delete = %d", w.Code)
	}
	if entries = measuresOf(t, svc); len(entries) != 1 || entries[0].WeightKG == nil {
		t.Fatalf("after deleting: %+v, want the other assessment and the day's weight", entries)
	}
}

func TestAMeasuresPageListsStoredReadingsBeforeBlankSites(t *testing.T) {
	h, svc := newServer(t)
	post(t, h, base+"/body", url.Values{"key": {"a"}, "date": {"2026-08-05"}, "side": {"left"}, "r.skinfold.triceps": {"11"}, "r.skinfold.suprailiac": {"14"}}, true)
	page := get(t, h, base+"/body/"+itoa(measuresOf(t, svc)[0].ID)).Body.String()
	at := -1
	for _, name := range []string{"r.skinfold.triceps.left", "r.skinfold.suprailiac.left", "r.skinfold.pectoral"} {
		i := strings.Index(page, `name="`+name+`"`)
		if i <= at {
			t.Fatalf("%s is missing or out of order:\n%s", name, page)
		}
		at = i
	}
}
