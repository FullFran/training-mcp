package websrv

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/fullfran/training-mcp/internal/training"
)

// Progreso › Cuerpo › Medidas: skinfolds and circumferences with optional
// context. The form adds readings to a day's assessment; each assessment has
// its own page to correct or delete it.

// measureRecent is how many assessments Cuerpo lists.
const measureRecent = 10

var siteLabels = map[string]string{
	"pectoral": "Pectoral", "abdominal": "Abdominal", "anterior_thigh": "Muslo anterior", "triceps": "Tríceps",
	"medial_calf": "Gemelo medial", "suprailiac": "Suprailíaco", "subscapular": "Subescapular", "midaxillary": "Axilar medio",
	"lower_abdomen": "Abdomen bajo", "navel": "Ombligo", "upper_abdomen": "Abdomen alto", "neck": "Cuello",
	"relaxed_arm": "Brazo relajado", "flexed_arm": "Brazo contraído", "mid_thigh": "Muslo medio", "maximal_calf": "Gemelo máximo",
	"chest": "Pecho", "hips": "Cadera",
}

// sidedGirths are the circumferences a side applies to; the rest go around
// the trunk or neck. Every skinfold has a side.
var sidedGirths = []string{"relaxed_arm", "flexed_arm", "mid_thigh", "maximal_calf"}

var sideLabels = map[string]string{training.SideLeft: "izquierdo", training.SideRight: "derecho"}

var metricLabels = map[string]string{
	"body_fat_pct": "Grasa corporal", "fat_mass": "Masa grasa", "fat_free_mass": "Masa libre de grasa", "ffmi": "FFMI",
	training.MetricSkeletalMuscle: "Masa muscular esquelética",
}

var methodLabels = map[string]string{
	"jackson_pollock_3_siri": "Jackson-Pollock 3 + Siri", "us_navy": "US Navy", "lee": "Lee", "device": "aparato", "other": "otro método",
}

// MeasureField is one site's text input: its readings separated by "/".
// Was is the stored value an assessment's page showed, sent back with the form
// so a save writes only what the person changed on it. The log form has none.
type MeasureField struct {
	Name, Label, Value string
	Was                *string
}

// MeasureForm is the fields of a measurements form, blank or as typed.
type MeasureForm struct {
	Key, Date, Time, Fasted, Device, Protocol, MeasuredBy, Note, Side string
	New                                                               bool
	Folds, Girths                                                     []MeasureField
	// Was are the context fields as stored, by name, on an assessment's page.
	Was map[string]string
	// CanForgetFasted offers "sin indicar", which a correction cannot restore.
	CanForgetFasted bool
}

// MeasureStats is Cuerpo's Medidas section.
type MeasureStats struct {
	Form MeasureForm
	// Recent are the latest assessments, newest first; More says older ones
	// are not listed.
	Recent []MeasureEntry
	More   bool
	Trends []MeasureTrend
	Error  string
}

// MeasureEntry is one assessment as shown.
type MeasureEntry struct {
	ID        int64
	Date      string
	WeightKG  *float64
	Context   string
	Sites     []MeasureSite
	Sum       string
	Missing   string
	Estimates []MeasureEstimate
}

// MeasureSite is a site's median and, when repeated, its readings.
type MeasureSite struct{ Label, Value, Readings string }

// MeasureEstimate is a stored estimate, never shown among the readings.
type MeasureEstimate struct {
	Label, Value, Source string
	Stale                bool
}

// MeasureTrend is one measure's first and last value.
type MeasureTrend struct{ Label, First, FirstDate, Last, LastDate, Change string }

// MeasurePage is one assessment's own page.
type MeasurePage struct {
	Entry MeasureEntry
	Form  MeasureForm
	Error string
}

func measureLabel(kind, site, side string) string {
	label := cmp.Or(siteLabels[site], site)
	if side != "" {
		label += " " + sideLabels[side]
	}
	return label
}

func fieldName(key string) string { return "r." + key }

func newMeasureForm(today string) MeasureForm {
	f := MeasureForm{Key: rand.Text(), Date: today, CanForgetFasted: true}
	for _, site := range training.SkinfoldSites {
		f.Folds = append(f.Folds, MeasureField{Name: fieldName(training.KindSkinfold + "." + site), Label: siteLabels[site]})
	}
	for _, site := range training.CircumferenceSites {
		f.Girths = append(f.Girths, MeasureField{Name: fieldName(training.KindCircumference + "." + site), Label: siteLabels[site]})
	}
	return f
}

// typed fills the form with the fields sent, so a refusal loses nothing.
func (f MeasureForm) typed(v url.Values) MeasureForm {
	f.New = v.Get("new") == "1"
	for name, to := range map[string]*string{"key": &f.Key, "date": &f.Date, "time": &f.Time, "fasted": &f.Fasted, "device": &f.Device,
		"protocol": &f.Protocol, "measured_by": &f.MeasuredBy, "note": &f.Note, "side": &f.Side} {
		if v.Has(name) {
			*to = v.Get(name)
		}
	}
	for _, fields := range [][]MeasureField{f.Folds, f.Girths} {
		for i := range fields {
			if v.Has(fields[i].Name) {
				fields[i].Value = v.Get(fields[i].Name)
			}
		}
	}
	return f
}

// measureStats reads every assessment, so the changes span years.
func (s *Server) measureStats(ctx context.Context, svc *training.Service, today string) (MeasureStats, error) {
	out := MeasureStats{Form: newMeasureForm(today)}
	h, err := svc.BodyMeasurements(ctx, "0001-01-01", today)
	if err != nil {
		return out, err
	}
	for i := len(h.Entries) - 1; i >= 0 && len(out.Recent) < measureRecent; i-- {
		out.Recent = append(out.Recent, measureEntry(h.Entries[i]))
	}
	out.More = len(h.Entries) > measureRecent
	for _, t := range h.Trends {
		// Weight has its own card above.
		if t.Count < 2 || t.Measure == training.WeightKey {
			continue
		}
		change := formatNumber(t.Change)
		if t.Change > 0 {
			change = "+" + change
		}
		out.Trends = append(out.Trends, MeasureTrend{Label: trendLabel(t.Measure), First: formatNumber(t.First.Value), FirstDate: t.First.Date,
			Last: formatNumber(t.Last.Value), LastDate: t.Last.Date, Change: change + " " + t.Unit})
	}
	return out, nil
}

func trendLabel(measure string) string {
	parts := strings.SplitN(measure, ".", 4)
	switch {
	case parts[0] == training.Sum3Measure:
		label := "Suma de 3 pliegues"
		if len(parts) > 1 {
			label += " (" + cmp.Or(sideLabels[parts[1]], parts[1]) + ")"
		}
		return label
	case parts[0] == "estimate" && len(parts) == 4:
		return fmt.Sprintf("%s, estimación (%s, %s)", cmp.Or(metricLabels[parts[1]], parts[1]), cmp.Or(methodLabels[parts[2]], parts[2]), parts[3])
	case len(parts) == 3:
		return trendKind(parts[0]) + measureLabel(parts[0], parts[1], parts[2])
	case len(parts) == 2:
		return trendKind(parts[0]) + measureLabel(parts[0], parts[1], "")
	}
	return measure
}

func trendKind(kind string) string {
	if kind == training.KindSkinfold {
		return "Pliegue: "
	}
	return "Perímetro: "
}

func measureEntry(e training.BodyEntry) MeasureEntry {
	out := MeasureEntry{ID: e.ID, Date: e.Date, WeightKG: e.WeightKG}
	var context []string
	if e.Time != "" {
		context = append(context, e.Time)
	}
	if e.Fasted != nil {
		if *e.Fasted {
			context = append(context, "en ayunas")
		} else {
			context = append(context, "sin ayunar")
		}
	}
	switch e.MeasuredBy {
	case training.MeasuredBySelf:
		context = append(context, "medido por ti")
	case training.MeasuredByAssisted:
		context = append(context, "medido por otra persona")
	}
	for _, text := range []string{e.Device, e.Protocol, e.Note} {
		if text != "" {
			context = append(context, text)
		}
	}
	out.Context = strings.Join(context, " · ")
	for _, site := range e.Sites {
		row := MeasureSite{Label: trendKind(site.Kind) + measureLabel(site.Kind, site.Site, site.Side), Value: formatNumber(site.Median) + " " + site.Unit}
		if len(site.Values) > 1 {
			row.Readings = "mediana de " + joinReadings(site.Values)
		}
		out.Sites = append(out.Sites, row)
	}
	if e.Sum3.Available {
		out.Sum = formatNumber(e.Sum3.MM) + " mm"
	} else {
		missing := make([]string, 0, len(e.Sum3.Missing))
		for _, site := range e.Sum3.Missing {
			missing = append(missing, strings.ToLower(siteLabels[site]))
		}
		out.Missing = strings.Join(missing, ", ")
	}
	for _, est := range e.Estimates {
		out.Estimates = append(out.Estimates, MeasureEstimate{Label: cmp.Or(metricLabels[est.Metric], est.Metric), Value: formatNumber(est.Value) + " " + est.Unit,
			Source: cmp.Or(methodLabels[est.Method], est.Method) + ", " + est.FormulaVersion, Stale: est.Stale})
	}
	return out
}

func joinReadings(values []float64) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = strconv.FormatFloat(v, 'f', -1, 64)
	}
	return strings.Join(parts, " / ")
}

// parseReadings reads "9,5 / 10": a comma is a decimal mark, and "/", ";" or
// spaces separate readings.
func parseReadings(text string) ([]float64, bool) {
	var out []float64
	for _, part := range strings.FieldsFunc(text, func(r rune) bool { return r == '/' || r == ';' || r == ' ' || r == '\t' }) {
		v, err := strconv.ParseFloat(strings.Replace(part, ",", ".", 1), 64)
		if err != nil {
			return nil, false
		}
		out = append(out, v)
	}
	return out, true
}

// measureSites reads a form's site fields. have are the sites already stored
// (none when logging): a field equal to what it showed is left alone, and an
// emptied one is removed. side goes to the new sites it applies to.
func measureSites(form url.Values, have []training.BodySite) ([]training.BodySiteInput, string) {
	side := form.Get("side")
	var out []training.BodySiteInput
	read := func(kind, site, siteSide, name string, stored []float64) string {
		if !form.Has(name) {
			return ""
		}
		values, ok := parseReadings(form.Get(name))
		label := measureLabel(kind, site, siteSide)
		unit, low, high := training.BodyUnit(kind), 1.0, 150.0
		if kind == training.KindCircumference {
			low, high = 10, 300
		}
		if !ok {
			return label + ": escribe números separados por «/»."
		}
		if len(values) > training.MaxBodyReadings {
			return fmt.Sprintf("%s: como mucho %d lecturas.", label, training.MaxBodyReadings)
		}
		for _, v := range values {
			if !(v >= low && v <= high) {
				return fmt.Sprintf("%s: tiene que estar entre %s y %s %s.", label, formatNumber(low), formatNumber(high), unit)
			}
		}
		if slices.Equal(values, stored) {
			return ""
		}
		out = append(out, training.BodySiteInput{Kind: kind, Site: site, Side: siteSide, Unit: unit, Values: values})
		return ""
	}
	for _, b := range have {
		if message := read(b.Kind, b.Site, b.Side, fieldName(b.Key()), b.Values); message != "" {
			return nil, message
		}
	}
	for _, group := range []struct {
		kind  string
		sites []string
	}{{training.KindSkinfold, training.SkinfoldSites}, {training.KindCircumference, training.CircumferenceSites}} {
		for _, site := range group.sites {
			name := fieldName(group.kind + "." + site)
			// Blank means not measured. A stored site without a side was read above.
			if strings.TrimSpace(form.Get(name)) == "" || slices.ContainsFunc(have, func(b training.BodySite) bool { return fieldName(b.Key()) == name }) {
				continue
			}
			siteSide := side
			if group.kind == training.KindCircumference && !slices.Contains(sidedGirths, site) {
				siteSide = ""
			}
			if slices.ContainsFunc(have, func(b training.BodySite) bool {
				return b.Kind == group.kind && b.Site == site && b.Side == siteSide
			}) {
				return nil, measureLabel(group.kind, site, siteSide) + ": ya tiene lecturas; cámbialas en su campo."
			}
			if siteSide == "" && slices.ContainsFunc(have, func(b training.BodySite) bool { return b.Kind == group.kind && b.Site == site }) {
				return nil, measureLabel(group.kind, site, "") + ": ya tiene lecturas de un lado; cámbialas en su campo o indica el otro lado."
			}
			if message := read(group.kind, site, siteSide, name, nil); message != "" {
				return nil, message
			}
		}
	}
	return out, ""
}

// measureContextError says what is wrong with a form's date or context.
func measureContextError(form url.Values, today string) string {
	switch {
	case !validFormDate(form.Get("date")):
		return "La fecha no es válida."
	case form.Get("date") > today:
		return "La fecha no puede ser futura."
	case utf8.RuneCountInString(strings.TrimSpace(form.Get("note"))) > training.MaxBodyNote:
		return fmt.Sprintf("La nota admite hasta %d caracteres.", training.MaxBodyNote)
	case utf8.RuneCountInString(strings.TrimSpace(form.Get("device"))) > training.MaxBodyText, utf8.RuneCountInString(strings.TrimSpace(form.Get("protocol"))) > training.MaxBodyText:
		return fmt.Sprintf("El aparato y el protocolo admiten hasta %d caracteres.", training.MaxBodyText)
	}
	return ""
}

func fastedValue(v string) *bool {
	switch v {
	case "si":
		yes := true
		return &yes
	case "no":
		no := false
		return &no
	}
	return nil
}

// logMeasures adds the readings typed in Medidas to the day's assessment, or
// to a separate one.
func (s *Server) logMeasures(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.fail(w, err)
		return
	}
	form := r.PostForm
	message := measureContextError(form, s.todayDate())
	var sites []training.BodySiteInput
	if message == "" {
		sites, message = measureSites(form, nil)
	}
	if message == "" && len(sites) == 0 {
		message = "Escribe al menos una medida."
	}
	if message != "" {
		s.measuresRefused(w, r, message, form)
		return
	}
	_, err := s.service(r.Context()).LogBodyMeasurements(r.Context(), training.BodyLogInput{
		Key: form.Get("key"), NewAssessment: form.Get("new") == "1", Date: form.Get("date"), Sites: sites,
		Context: training.BodyContext{Time: form.Get("time"), Fasted: fastedValue(form.Get("fasted")), Device: form.Get("device"),
			Protocol: form.Get("protocol"), MeasuredBy: form.Get("measured_by"), Note: formText(form.Get("note"))},
	})
	switch {
	case errors.Is(err, training.ErrIdempotencyConflict):
		// The page was sent before with other values: a new key logs these.
		form.Del("key")
		s.measuresRefused(w, r, "Este formulario ya se guardó con otros valores. Revisa la lista y vuelve a guardar si faltan estos.", form)
	case errors.Is(err, training.ErrValidation):
		s.measuresRefused(w, r, "No encaja con la medición de ese día: hay varias, o el contexto es distinto o ya tiene demasiadas lecturas. Marca «Medición aparte» o ábrela en la lista.", form)
	case err != nil:
		s.fail(w, err)
	default:
		s.bodyDone(w, r, "")
	}
}

func (s *Server) measuresRefused(w http.ResponseWriter, r *http.Request, message string, form url.Values) {
	if r.Header.Get("HX-Request") == "" {
		http.Error(w, message, http.StatusBadRequest)
		return
	}
	stats, err := s.statsData(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	stats.Body.Measures.Error = message
	stats.Body.Measures.Form = stats.Body.Measures.Form.typed(form)
	s.render(w, r, "progress-body", pageData{Base: s.base, Today: s.todayDate(), Stats: stats})
}

// measureOf reads the assessment a path names; anything else is a 404.
func (s *Server) measureOf(w http.ResponseWriter, r *http.Request) (training.BodyEntry, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return training.BodyEntry{}, false
	}
	e, err := s.service(r.Context()).BodyMeasurement(r.Context(), id)
	if errors.Is(err, training.ErrNotFound) {
		http.NotFound(w, r)
		return e, false
	}
	if err != nil {
		s.fail(w, err)
		return e, false
	}
	return e, true
}

func (s *Server) measurePage(w http.ResponseWriter, r *http.Request) {
	if e, ok := s.measureOf(w, r); ok {
		s.renderMeasure(w, r, e, http.StatusOK, "", nil)
	}
}

func (s *Server) renderMeasure(w http.ResponseWriter, r *http.Request, e training.BodyEntry, status int, message string, typed url.Values) {
	form := newMeasureForm(e.Date)
	form.Was = shownContext(e)
	form.Time, form.Device, form.Protocol, form.MeasuredBy, form.Note = e.Time, e.Device, e.Protocol, e.MeasuredBy, e.Note
	form.CanForgetFasted, form.Fasted = e.Fasted == nil, form.Was["fasted"]
	// Stored readings go first, before the sites still blank.
	for _, fields := range [][]MeasureField{form.Folds, form.Girths} {
		for i := range fields {
			fields[i].Was = new(string)
		}
	}
	for _, b := range slices.Backward(e.Sites) {
		shown := joinReadings(b.Values)
		fields := &form.Folds
		if b.Kind == training.KindCircumference {
			fields = &form.Girths
		}
		field := MeasureField{Name: fieldName(b.Key()), Label: measureLabel(b.Kind, b.Site, b.Side), Value: shown, Was: &shown}
		if i := slices.IndexFunc(*fields, func(f MeasureField) bool { return f.Name == field.Name }); i >= 0 {
			*fields = slices.Delete(*fields, i, i+1)
		}
		*fields = slices.Insert(*fields, 0, field)
	}
	if typed != nil {
		form = form.typed(typed)
	}
	if status != http.StatusOK {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
	}
	s.render(w, r, "measure.html", pageData{Base: s.base, Today: s.todayDate(), Measure: MeasurePage{Entry: measureEntry(e), Form: form, Error: message}})
}

// shownContext is an assessment's date and context as its page shows them.
func shownContext(e training.BodyEntry) map[string]string {
	out := map[string]string{"date": e.Date, "time": e.Time, "fasted": "", "device": e.Device, "protocol": e.Protocol, "measured_by": e.MeasuredBy, "note": e.Note}
	if e.Fasted != nil {
		out["fasted"] = map[bool]string{true: "si", false: "no"}[*e.Fasted]
	}
	return out
}

// formText is a field as typed. Browsers send line breaks as CRLF.
func formText(v string) string { return strings.TrimSpace(strings.ReplaceAll(v, "\r\n", "\n")) }

// changedFields keeps the fields the person changed on an assessment's page,
// against what it showed them, and names those that something else changed
// since: the coach, or the same page open elsewhere.
func changedFields(form url.Values, e training.BodyEntry) (url.Values, []string) {
	stored := shownContext(e)
	labels := map[string]string{"date": "Fecha", "time": "Hora", "fasted": "En ayunas", "device": "Aparato", "protocol": "Protocolo", "measured_by": "Quién midió", "note": "Nota"}
	blank := newMeasureForm("")
	for _, f := range append(blank.Folds, blank.Girths...) {
		labels[f.Name] = f.Label
	}
	for _, b := range e.Sites {
		stored[fieldName(b.Key())], labels[fieldName(b.Key())] = joinReadings(b.Values), measureLabel(b.Kind, b.Site, b.Side)
	}
	out := url.Values{"side": {form.Get("side")}}
	var conflicts []string
	for _, name := range slices.Sorted(maps.Keys(form)) {
		if _, context := stored[name]; !context && !strings.HasPrefix(name, "r.") {
			continue
		}
		was := stored[name]
		if form.Has("was." + name) {
			was = formText(form.Get("was." + name))
		}
		typed := formText(form.Get(name))
		if typed == was || typed == stored[name] {
			continue
		}
		out.Set(name, typed)
		if was != stored[name] {
			conflicts = append(conflicts, cmp.Or(labels[name], "una medida que ya no está"))
		}
	}
	return out, conflicts
}

// updateMeasure corrects an assessment: only the fields the person changed
// are written.
func (s *Server) updateMeasure(w http.ResponseWriter, r *http.Request) {
	e, ok := s.measureOf(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, err)
		return
	}
	form, conflicts := changedFields(r.PostForm, e)
	if len(conflicts) > 0 {
		s.renderMeasure(w, r, e, http.StatusConflict, "Esta medición cambió desde que abriste la página: "+strings.Join(conflicts, ", ")+". Lo tuyo sigue escrito sin guardar; arriba está lo guardado. Revísalo y vuelve a guardar.", form)
		return
	}
	check := url.Values{"date": {e.Date}, "note": form["note"], "device": form["device"], "protocol": form["protocol"]}
	if form.Has("date") {
		check.Set("date", form.Get("date"))
	}
	message := measureContextError(check, s.todayDate())
	var sites []training.BodySiteInput
	if message == "" {
		sites, message = measureSites(form, e.Sites)
	}
	if message != "" {
		s.renderMeasure(w, r, e, http.StatusBadRequest, message, form)
		return
	}
	changed := func(name string) *string {
		if !form.Has(name) {
			return nil
		}
		v := form.Get(name)
		return &v
	}
	in := training.BodyCorrection{Sites: sites, BodyPatch: training.BodyPatch{
		Date: changed("date"), Time: changed("time"), Fasted: fastedValue(form.Get("fasted")), Device: changed("device"),
		Protocol: changed("protocol"), MeasuredBy: changed("measured_by"), Note: changed("note"),
	}}
	p := in.BodyPatch
	if len(sites) > 0 || p.Date != nil || p.Time != nil || p.Fasted != nil || p.Device != nil || p.Protocol != nil || p.MeasuredBy != nil || p.Note != nil {
		_, err := s.service(r.Context()).CorrectBodyMeasurements(r.Context(), e.ID, in)
		switch {
		case errors.Is(err, training.ErrNotFound):
			http.NotFound(w, r)
			return
		case errors.Is(err, training.ErrValidation):
			s.renderMeasure(w, r, e, http.StatusBadRequest, "Revisa los datos: hay un valor que no vale.", form)
			return
		case err != nil:
			s.fail(w, err)
			return
		}
	}
	s.redirect(w, r, s.base+"/body/"+strconv.FormatInt(e.ID, 10))
}

// deleteMeasure removes an assessment, its readings and estimates; the day's
// weight stays.
func (s *Server) deleteMeasure(w http.ResponseWriter, r *http.Request) {
	e, ok := s.measureOf(w, r)
	if !ok {
		return
	}
	switch err := s.service(r.Context()).DeleteBodyMeasurements(r.Context(), e.ID, 0); {
	case errors.Is(err, training.ErrNotFound):
		http.NotFound(w, r)
	case err != nil:
		s.fail(w, err)
	default:
		s.redirect(w, r, s.base+"/?modo=progreso")
	}
}
