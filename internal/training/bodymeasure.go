package training

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Body measurements: skinfolds in mm and circumferences in cm, grouped in
// dated assessments. Weight is not stored here: it is the day's bodyweight
// entry, joined by date when read. Values derived from measurements are
// estimates, kept apart from what was observed.

const (
	KindSkinfold      = "skinfold"
	KindCircumference = "circumference"

	SideLeft  = "left"
	SideRight = "right"

	MeasuredBySelf     = "self"
	MeasuredByAssisted = "assisted"

	// MaxBodyReadings is how many repeated readings one site holds.
	MaxBodyReadings = 10
	// MaxBodyText is the longest device, protocol or formula version.
	MaxBodyText = 120
	// MaxBodyNote is the longest note or provenance, in characters.
	MaxBodyNote = 500
	// MaxBodyHistory is how many assessments one history read returns.
	MaxBodyHistory = 100
	// BodyHistoryDefaultDays is the range read when none is given.
	BodyHistoryDefaultDays = 366

	// WeightKey names the day's bodyweight among an estimate's inputs.
	WeightKey = "weight"
	// Sum3Measure is the pectoral + abdominal + anterior thigh sum.
	Sum3Measure = "skinfold_sum_3"
)

// SkinfoldSites and CircumferenceSites are the sites a reading may name.
var (
	SkinfoldSites = []string{"pectoral", "abdominal", "anterior_thigh", "triceps", "medial_calf", "suprailiac", "subscapular", "midaxillary"}

	CircumferenceSites = []string{"lower_abdomen", "navel", "upper_abdomen", "neck", "relaxed_arm", "flexed_arm", "mid_thigh", "maximal_calf", "chest", "hips"}

	sum3Sites = []string{"pectoral", "abdominal", "anterior_thigh"}
)

// Plausible ranges. They only catch typos and unit mix-ups.
var bodyRange = map[string]struct {
	unit     string
	min, max float64
}{
	KindSkinfold:      {"mm", 1, 150},
	KindCircumference: {"cm", 10, 300},
}

// BodyContext is what the person said about how an assessment was taken.
type BodyContext struct {
	Time       string `json:"time,omitempty"`
	Fasted     *bool  `json:"fasted,omitempty"`
	Device     string `json:"device,omitempty"`
	Protocol   string `json:"protocol,omitempty"`
	MeasuredBy string `json:"measured_by,omitempty"`
	Note       string `json:"note,omitempty"`
}

// BodySite is the readings of one site on one side, in the order taken.
type BodySite struct {
	Kind   string    `json:"kind"`
	Site   string    `json:"site"`
	Side   string    `json:"side,omitempty"`
	Unit   string    `json:"unit"`
	Values []float64 `json:"values"`
	Median float64   `json:"median"`
}

// Key names the measure across assessments: kind, site and side.
func (b BodySite) Key() string { return bodyKey(b.Kind, b.Site, b.Side) }

func bodyKey(kind, site, side string) string {
	key := kind + "." + site
	if side != "" {
		key += "." + side
	}
	return key
}

// BodyAssessment is one stored assessment. Sites are in the order first taken.
type BodyAssessment struct {
	ID   int64  `json:"assessment_id"`
	Date string `json:"date"`
	BodyContext
	Sites     []BodySite     `json:"sites"`
	Estimates []BodyEstimate `json:"estimates,omitempty"`
}

// BodyEntry is an assessment as read: with its date's weight, if one was
// logged that day, and the three-site sum.
type BodyEntry struct {
	BodyAssessment
	WeightKG *float64 `json:"weight_kg,omitempty"`
	Sum3     BodySum  `json:"skinfold_sum_3"`
}

// BodySum is the pectoral + abdominal + anterior thigh sum of medians, all
// on one side. Without the three it is unavailable and Missing says which.
type BodySum struct {
	Available bool     `json:"available"`
	MM        float64  `json:"mm,omitempty"`
	Side      string   `json:"side,omitempty"`
	Missing   []string `json:"missing,omitempty"`
}

// BodyTrend is one measure's first and last value in a range. Different
// sides, methods and formula versions are different measures.
type BodyTrend struct {
	Measure string    `json:"measure"`
	Unit    string    `json:"unit"`
	Count   int       `json:"count"`
	First   BodyPoint `json:"first"`
	Last    BodyPoint `json:"last"`
	Change  float64   `json:"change"`
}

// BodyPoint is a dated value.
type BodyPoint struct {
	Date  string  `json:"date"`
	Value float64 `json:"value"`
}

// BodyHistory is a range's assessments, oldest first. Truncated means older
// ones in the range were left out.
type BodyHistory struct {
	From      string      `json:"from"`
	To        string      `json:"to"`
	Entries   []BodyEntry `json:"entries"`
	Trends    []BodyTrend `json:"trends"`
	Truncated bool        `json:"truncated"`
}

// BodySiteInput is one site's readings as the person gave them.
type BodySiteInput struct {
	Kind   string
	Site   string
	Side   string
	Unit   string
	Values []float64
}

// BodyLogInput adds readings to an assessment. With no AssessmentID they go to
// the date's only assessment, or to a new one when the date has none; a date
// with several is refused. NewAssessment always starts another one.
type BodyLogInput struct {
	Key           string
	AssessmentID  int64
	NewAssessment bool
	Date          string
	// DateAssumed says Date is the day of the call, not one the person gave.
	DateAssumed bool
	Context     BodyContext
	Sites       []BodySiteInput
}

// BodyLogRecord is a validated BodyLogInput. Date is empty when the record
// names its assessment and no date.
type BodyLogRecord struct {
	Key, Fingerprint string
	AssessmentID     int64
	NewAssessment    bool
	Date             string
	Context          BodyContext
	Sites            []BodySite
}

// BodyLogResult is the assessment after the write.
type BodyLogResult struct {
	Assessment BodyAssessment `json:"assessment"`
	Created    bool           `json:"created"`
	Replayed   bool           `json:"replayed"`
}

// BodyPatch corrects an assessment: nil fields stay, "" clears a text. Each
// site given has all its readings replaced; one with no values is removed.
type BodyPatch struct {
	Date       *string
	Time       *string
	Fasted     *bool
	Device     *string
	Protocol   *string
	MeasuredBy *string
	Note       *string
	Sites      []BodySite
}

// BodyEstimate is a value derived from an assessment. Stale is computed when
// read: an input it was derived from has changed or is gone.
type BodyEstimate struct {
	ID             int64       `json:"estimate_id"`
	AssessmentID   int64       `json:"assessment_id"`
	Metric         string      `json:"metric"`
	Value          float64     `json:"value"`
	Unit           string      `json:"unit"`
	Method         string      `json:"method"`
	FormulaVersion string      `json:"formula_version"`
	Provenance     string      `json:"provenance,omitempty"`
	Inputs         []BodyInput `json:"inputs"`
	Stale          bool        `json:"stale"`
}

// BodyInput is one value an estimate was computed from. Observed inputs are
// the assessment's own (a site's key, or weight); the others, such as height
// or age, are what the caller stated.
type BodyInput struct {
	Name     string  `json:"name"`
	Value    float64 `json:"value"`
	Unit     string  `json:"unit"`
	Observed bool    `json:"observed"`
}

// BodyReadingUsed is an observation an estimate was computed from: its key and
// the value the computation used (a site's median, or the weight in kg).
type BodyReadingUsed struct {
	Name  string
	Value float64
}

// BodyEstimateInput is an estimate to store. FromReadings must match the
// assessment's current values.
type BodyEstimateInput struct {
	AssessmentID   int64
	Metric         string
	Value          float64
	Method         string
	FormulaVersion string
	Provenance     string
	FromReadings   []BodyReadingUsed
	OtherInputs    []BodyInput
}

// MetricSkeletalMuscle is its own metric: fat-free mass also holds bone,
// organs and water.
const MetricSkeletalMuscle = "skeletal_muscle_mass"

var bodyMetrics = map[string]struct {
	unit     string
	min, max float64
}{
	"body_fat_pct":       {"%", 1, 80},
	"fat_mass":           {"kg", 0.1, 350},
	"fat_free_mass":      {"kg", 5, 200},
	"ffmi":               {"kg/m2", 5, 60},
	MetricSkeletalMuscle: {"kg", 1, 120},
}

// BodyMetrics and BodyMethods are the values an estimate accepts.
var (
	BodyMetrics = []string{"body_fat_pct", "fat_mass", "fat_free_mass", "ffmi", MetricSkeletalMuscle}
	BodyMethods = []string{"jackson_pollock_3_siri", "us_navy", "lee", "device", "other"}
)

// BodyStore keeps one user's body assessments.
type BodyStore interface {
	// LogBodyReadings stores a record, all or nothing. A key already recorded
	// returns its original result.
	LogBodyReadings(context.Context, BodyLogRecord) (BodyLogResult, error)
	// CorrectBodyAssessment applies a patch; ErrNotFound for an assessment or a
	// site to remove that is not there.
	CorrectBodyAssessment(ctx context.Context, id int64, patch BodyPatch) (BodyAssessment, error)
	BodyAssessment(ctx context.Context, id int64) (BodyAssessment, error)
	// BodyAssessments are the assessments of from..to, both included, oldest
	// first.
	BodyAssessments(ctx context.Context, from, to string) ([]BodyAssessment, error)
	// DeleteBodyAssessment removes an assessment, its readings and estimates.
	DeleteBodyAssessment(ctx context.Context, id int64) error
	// PutBodyEstimate stores an estimate, replacing the one with the same
	// metric, method and formula version.
	PutBodyEstimate(context.Context, BodyEstimate) (BodyEstimate, error)
	DeleteBodyEstimate(ctx context.Context, assessmentID, estimateID int64) error
}

// LogBodyMeasurements adds readings to an assessment, creating it if needed.
func (s *Service) LogBodyMeasurements(ctx context.Context, in BodyLogInput) (BodyLogResult, error) {
	key := strings.TrimSpace(in.Key)
	if key == "" || len(key) > 128 {
		return BodyLogResult{}, fmt.Errorf("%w: idempotency_key is required, at most 128 bytes", ErrValidation)
	}
	if in.AssessmentID < 0 || (in.AssessmentID > 0 && in.NewAssessment) {
		return BodyLogResult{}, fmt.Errorf("%w: give assessment_id or new_assessment, not both", ErrValidation)
	}
	if in.Date == "" && in.AssessmentID == 0 {
		in.Date, in.DateAssumed = s.Today(), true
	}
	if in.Date != "" {
		if err := s.checkBodyDate(in.Date); err != nil {
			return BodyLogResult{}, err
		}
	}
	c, err := normalizeBodyContext(in.Context)
	if err != nil {
		return BodyLogResult{}, err
	}
	sites, err := normalizeBodySites(in.Sites, false)
	if err != nil {
		return BodyLogResult{}, err
	}
	if len(sites) == 0 && c == (BodyContext{}) {
		return BodyLogResult{}, fmt.Errorf("%w: give at least one reading", ErrValidation)
	}
	// An assumed date stays out: a retry after midnight is the same request. A
	// date the person gave is part of what they asked.
	said := in.Date
	if in.DateAssumed {
		said = ""
	}
	canonical, err := json.Marshal(struct {
		Op    string      `json:"op"`
		ID    int64       `json:"id"`
		New   bool        `json:"new"`
		Date  string      `json:"date"`
		C     BodyContext `json:"context"`
		Sites []BodySite  `json:"sites"`
	}{"body.log", in.AssessmentID, in.NewAssessment, said, c, sites})
	if err != nil {
		return BodyLogResult{}, err
	}
	sum := sha256.Sum256(canonical)
	return s.store.LogBodyReadings(ctx, BodyLogRecord{Key: key, Fingerprint: hex.EncodeToString(sum[:]),
		AssessmentID: in.AssessmentID, NewAssessment: in.NewAssessment, Date: in.Date, Context: c, Sites: sites})
}

func (s *Service) checkBodyDate(date string) error {
	if !validDate(date) {
		return fmt.Errorf("%w: date must be YYYY-MM-DD", ErrValidation)
	}
	if date > s.Today() {
		return fmt.Errorf("%w: date must not be in the future", ErrValidation)
	}
	return nil
}

// BodyCorrection is a patch as given, before validation.
type BodyCorrection struct {
	BodyPatch
	Sites []BodySiteInput
}

// CorrectBodyMeasurements changes only what the correction names.
func (s *Service) CorrectBodyMeasurements(ctx context.Context, id int64, in BodyCorrection) (BodyAssessment, error) {
	if id <= 0 {
		return BodyAssessment{}, fmt.Errorf("%w: assessment_id must be positive", ErrValidation)
	}
	p := in.BodyPatch
	if p.Date != nil {
		if err := s.checkBodyDate(*p.Date); err != nil {
			return BodyAssessment{}, err
		}
	}
	c := BodyContext{}
	for _, f := range []struct {
		from *string
		to   *string
	}{{p.Time, &c.Time}, {p.Device, &c.Device}, {p.Protocol, &c.Protocol}, {p.MeasuredBy, &c.MeasuredBy}, {p.Note, &c.Note}} {
		if f.from != nil {
			*f.to = *f.from
		}
	}
	c, err := normalizeBodyContext(c)
	if err != nil {
		return BodyAssessment{}, err
	}
	keep := func(given *string, v string) *string {
		if given == nil {
			return nil
		}
		return &v
	}
	p.Time, p.Device, p.Protocol = keep(p.Time, c.Time), keep(p.Device, c.Device), keep(p.Protocol, c.Protocol)
	p.MeasuredBy, p.Note = keep(p.MeasuredBy, c.MeasuredBy), keep(p.Note, c.Note)
	if p.Sites, err = normalizeBodySites(in.Sites, true); err != nil {
		return BodyAssessment{}, err
	}
	if len(p.Sites) == 0 && p.Date == nil && p.Time == nil && p.Fasted == nil && p.Device == nil && p.Protocol == nil && p.MeasuredBy == nil && p.Note == nil {
		return BodyAssessment{}, fmt.Errorf("%w: nothing to correct", ErrValidation)
	}
	return s.store.CorrectBodyAssessment(ctx, id, p)
}

// BodyMeasurement is one assessment as read.
func (s *Service) BodyMeasurement(ctx context.Context, id int64) (BodyEntry, error) {
	a, err := s.store.BodyAssessment(ctx, id)
	if err != nil {
		return BodyEntry{}, err
	}
	weights, err := s.store.Bodyweights(ctx, a.Date, a.Date)
	if err != nil {
		return BodyEntry{}, err
	}
	return bodyEntry(a, weights), nil
}

// BodyMeasurements reads the assessments of from..to. To defaults to today and
// from to the 366 days ending on to; any length is allowed, so years compare,
// and only the latest MaxBodyHistory assessments are returned. The trends
// cover the whole range.
func (s *Service) BodyMeasurements(ctx context.Context, from, to string) (BodyHistory, error) {
	if to == "" {
		to = s.Today()
	}
	end, err := time.Parse("2006-01-02", to)
	if err != nil {
		return BodyHistory{}, fmt.Errorf("%w: to must be YYYY-MM-DD", ErrValidation)
	}
	if from == "" {
		from = end.AddDate(0, 0, 1-BodyHistoryDefaultDays).Format("2006-01-02")
	}
	if !validDate(from) {
		return BodyHistory{}, fmt.Errorf("%w: from must be YYYY-MM-DD", ErrValidation)
	}
	if from > to {
		return BodyHistory{}, fmt.Errorf("%w: from must not be after to", ErrValidation)
	}
	list, err := s.store.BodyAssessments(ctx, from, to)
	if err != nil {
		return BodyHistory{}, err
	}
	out := BodyHistory{From: from, To: to, Entries: []BodyEntry{}}
	if len(list) > 0 {
		weights, err := s.store.Bodyweights(ctx, list[0].Date, to)
		if err != nil {
			return BodyHistory{}, err
		}
		for _, a := range list {
			out.Entries = append(out.Entries, bodyEntry(a, weights))
		}
	}
	out.Trends = bodyTrends(out.Entries)
	if n := len(out.Entries); n > MaxBodyHistory {
		out.Truncated, out.Entries = true, out.Entries[n-MaxBodyHistory:]
	}
	return out, nil
}

// DeleteBodyMeasurements removes an assessment, or only one of its estimates.
func (s *Service) DeleteBodyMeasurements(ctx context.Context, assessmentID, estimateID int64) error {
	if assessmentID <= 0 || estimateID < 0 {
		return fmt.Errorf("%w: ids must be positive", ErrValidation)
	}
	if estimateID > 0 {
		return s.store.DeleteBodyEstimate(ctx, assessmentID, estimateID)
	}
	return s.store.DeleteBodyAssessment(ctx, assessmentID)
}

// SaveBodyEstimate stores a value derived from an assessment with a snapshot
// of its inputs. It computes nothing.
func (s *Service) SaveBodyEstimate(ctx context.Context, in BodyEstimateInput) (BodyEstimate, error) {
	fail := func(format string, args ...any) (BodyEstimate, error) {
		return BodyEstimate{}, fmt.Errorf("%w: "+format, append([]any{ErrValidation}, args...)...)
	}
	metric, ok := bodyMetrics[in.Metric]
	if !ok {
		return fail("metric must be one of %s", strings.Join(BodyMetrics, ", "))
	}
	if !slices.Contains(BodyMethods, in.Method) {
		return fail("method must be one of %s", strings.Join(BodyMethods, ", "))
	}
	value := round2(in.Value)
	if !(value >= metric.min && value <= metric.max) {
		return fail("%s must be between %g and %g %s", in.Metric, metric.min, metric.max, metric.unit)
	}
	formula := in.Method != "device" && in.Method != "other"
	switch {
	case in.Method == "lee" && in.Metric != MetricSkeletalMuscle:
		return fail("lee estimates only %s", MetricSkeletalMuscle)
	case formula && in.Method != "lee" && in.Metric == MetricSkeletalMuscle:
		return fail("%s does not estimate skeletal muscle; fat-free mass is not skeletal muscle", in.Method)
	}
	in.FormulaVersion, in.Provenance = strings.TrimSpace(in.FormulaVersion), strings.TrimSpace(in.Provenance)
	switch {
	case in.FormulaVersion == "" || utf8.RuneCountInString(in.FormulaVersion) > MaxBodyText:
		return fail("formula_version is required, at most %d characters", MaxBodyText)
	case utf8.RuneCountInString(in.Provenance) > MaxBodyNote:
		return fail("provenance is at most %d characters", MaxBodyNote)
	case !formula && in.Provenance == "":
		return fail("provenance is required for %s: name the device or the formula", in.Method)
	case formula && len(in.FromReadings) == 0:
		return fail("from_readings must name the readings %s used", in.Method)
	case len(in.FromReadings)+len(in.OtherInputs) > 30:
		return fail("at most 30 inputs")
	}
	entry, err := s.BodyMeasurement(ctx, in.AssessmentID)
	if err != nil {
		return BodyEstimate{}, err
	}
	current := entry.observed()
	inputs := []BodyInput{}
	seen := map[string]bool{}
	for _, used := range in.FromReadings {
		name := used.Name
		got, ok := current[name]
		if !ok {
			return fail("the assessment has no %q; missing inputs are not filled in", name)
		}
		if seen[name] {
			return fail("input %q is repeated", name)
		}
		// An approval can come after a correction: a value computed from what
		// the reading used to be is not stored as current.
		if !(math.Abs(got.Value-used.Value) < 0.01) {
			return fail("%q is now %g %s, not %g; compute the estimate again", name, got.Value, got.Unit, used.Value)
		}
		seen[name] = true
		inputs = append(inputs, got)
	}
	for _, o := range in.OtherInputs {
		o.Name, o.Unit, o.Observed = strings.TrimSpace(o.Name), strings.TrimSpace(o.Unit), false
		if o.Name == "" || o.Unit == "" || len(o.Name) > MaxBodyText || len(o.Unit) > MaxBodyText || math.IsNaN(o.Value) || math.IsInf(o.Value, 0) {
			return fail("every other input needs a name, a value and a unit")
		}
		if seen[o.Name] {
			return fail("input %q is repeated", o.Name)
		}
		seen[o.Name] = true
		inputs = append(inputs, o)
	}
	return s.store.PutBodyEstimate(ctx, BodyEstimate{AssessmentID: in.AssessmentID, Metric: in.Metric, Value: value, Unit: metric.unit,
		Method: in.Method, FormulaVersion: in.FormulaVersion, Provenance: in.Provenance, Inputs: inputs})
}

// BodyMetricUnit is the unit a metric is stored in.
func BodyMetricUnit(metric string) string { return bodyMetrics[metric].unit }

// BodyUnit is the unit a kind of reading is stored in.
func BodyUnit(kind string) string { return bodyRange[kind].unit }

// AddTo merges the context of a later message into an assessment's: what was
// not said before is filled in and notes accumulate. A different answer to
// something already said is refused, because it may be another assessment.
func (c BodyContext) AddTo(prior BodyContext) (BodyContext, error) {
	out := prior
	for _, f := range []struct {
		name string
		from string
		to   *string
	}{{"time", c.Time, &out.Time}, {"device", c.Device, &out.Device}, {"protocol", c.Protocol, &out.Protocol}, {"measured_by", c.MeasuredBy, &out.MeasuredBy}} {
		if f.from == "" || f.from == *f.to {
			continue
		}
		if *f.to != "" {
			return out, fmt.Errorf("%w: the assessment already has %s %q; correct it, or set new_assessment for a separate one", ErrValidation, f.name, *f.to)
		}
		*f.to = f.from
	}
	if c.Fasted != nil {
		if prior.Fasted != nil && *prior.Fasted != *c.Fasted {
			return out, fmt.Errorf("%w: the assessment already has fasted %t; correct it, or set new_assessment for a separate one", ErrValidation, *prior.Fasted)
		}
		out.Fasted = c.Fasted
	}
	if c.Note != "" && c.Note != prior.Note {
		if prior.Note != "" {
			out.Note = prior.Note + "\n" + c.Note
		} else {
			out.Note = c.Note
		}
		if utf8.RuneCountInString(out.Note) > MaxBodyNote {
			return out, fmt.Errorf("%w: the assessment's note is at most %d characters", ErrValidation, MaxBodyNote)
		}
	}
	return out, nil
}

// NewBodySite is a site with its unit and median.
func NewBodySite(kind, site, side string, values []float64) BodySite {
	return BodySite{Kind: kind, Site: site, Side: side, Unit: BodyUnit(kind), Values: values, Median: median(values)}
}

func normalizeBodyContext(c BodyContext) (BodyContext, error) {
	c.Time, c.Device, c.Protocol, c.Note = strings.TrimSpace(c.Time), strings.TrimSpace(c.Device), strings.TrimSpace(c.Protocol), strings.TrimSpace(c.Note)
	if c.Time != "" {
		if t, err := time.Parse("15:04", c.Time); err != nil || t.Format("15:04") != c.Time {
			return c, fmt.Errorf("%w: time must be HH:MM", ErrValidation)
		}
	}
	if utf8.RuneCountInString(c.Device) > MaxBodyText || utf8.RuneCountInString(c.Protocol) > MaxBodyText {
		return c, fmt.Errorf("%w: device and protocol are at most %d characters", ErrValidation, MaxBodyText)
	}
	if c.MeasuredBy != "" && c.MeasuredBy != MeasuredBySelf && c.MeasuredBy != MeasuredByAssisted {
		return c, fmt.Errorf("%w: measured_by must be self or assisted", ErrValidation)
	}
	if utf8.RuneCountInString(c.Note) > MaxBodyNote {
		return c, fmt.Errorf("%w: note is at most %d characters", ErrValidation, MaxBodyNote)
	}
	return c, nil
}

func normalizeBodySites(in []BodySiteInput, correcting bool) ([]BodySite, error) {
	out := make([]BodySite, 0, len(in))
	seen := map[string]bool{}
	for _, r := range in {
		sites := SkinfoldSites
		if r.Kind == KindCircumference {
			sites = CircumferenceSites
		} else if r.Kind != KindSkinfold {
			return nil, fmt.Errorf("%w: kind must be skinfold or circumference", ErrValidation)
		}
		if !slices.Contains(sites, r.Site) {
			return nil, fmt.Errorf("%w: %s site must be one of %s", ErrValidation, r.Kind, strings.Join(sites, ", "))
		}
		if r.Side != "" && r.Side != SideLeft && r.Side != SideRight {
			return nil, fmt.Errorf("%w: side must be left or right", ErrValidation)
		}
		key := bodyKey(r.Kind, r.Site, r.Side)
		if seen[key] {
			return nil, fmt.Errorf("%w: %s is repeated; put its readings in one values list", ErrValidation, key)
		}
		seen[key] = true
		bounds := bodyRange[r.Kind]
		if r.Unit != bounds.unit && !(correcting && len(r.Values) == 0) {
			return nil, fmt.Errorf("%w: %s unit must be %s", ErrValidation, r.Kind, bounds.unit)
		}
		if len(r.Values) == 0 && !correcting {
			return nil, fmt.Errorf("%w: %s needs at least one value", ErrValidation, key)
		}
		if len(r.Values) > MaxBodyReadings {
			return nil, fmt.Errorf("%w: %s holds at most %d readings", ErrValidation, key, MaxBodyReadings)
		}
		values := make([]float64, 0, len(r.Values))
		for _, v := range r.Values {
			if !(v >= bounds.min && v <= bounds.max) {
				return nil, fmt.Errorf("%w: %s must be between %g and %g %s", ErrValidation, key, bounds.min, bounds.max, bounds.unit)
			}
			values = append(values, round2(v))
		}
		out = append(out, NewBodySite(r.Kind, r.Site, r.Side, values))
	}
	return out, nil
}

// observed is the entry's current observations by input name.
func (e BodyEntry) observed() map[string]BodyInput {
	out := map[string]BodyInput{}
	for _, s := range e.Sites {
		out[s.Key()] = BodyInput{Name: s.Key(), Value: s.Median, Unit: s.Unit, Observed: true}
	}
	if e.WeightKG != nil {
		out[WeightKey] = BodyInput{Name: WeightKey, Value: *e.WeightKG, Unit: "kg", Observed: true}
	}
	return out
}

func bodyEntry(a BodyAssessment, weights []Bodyweight) BodyEntry {
	e := BodyEntry{BodyAssessment: a, Sum3: sumOf3(a.Sites)}
	for _, w := range weights {
		if w.Date == a.Date {
			e.WeightKG = &w.WeightKG
		}
	}
	current := e.observed()
	e.Estimates = slices.Clone(a.Estimates)
	for i, est := range e.Estimates {
		for _, in := range est.Inputs {
			if now, ok := current[in.Name]; in.Observed && (!ok || now.Value != in.Value) {
				e.Estimates[i].Stale = true
			}
		}
	}
	return e
}

// sumOf3 adds the medians of one side. When no side has the three sites, it
// reports what the side closest to complete lacks.
func sumOf3(sites []BodySite) BodySum {
	best := BodySum{Missing: sum3Sites}
	for _, side := range []string{"", SideRight, SideLeft} {
		sum := BodySum{Side: side}
		for _, site := range sum3Sites {
			i := slices.IndexFunc(sites, func(s BodySite) bool { return s.Kind == KindSkinfold && s.Site == site && s.Side == side })
			if i < 0 {
				sum.Missing = append(sum.Missing, site)
				continue
			}
			sum.MM += sites[i].Median
		}
		if len(sum.Missing) == 0 {
			sum.Available, sum.MM = true, round2(sum.MM)
			return sum
		}
		if len(sum.Missing) < len(best.Missing) {
			best = BodySum{Side: side, Missing: sum.Missing}
		}
	}
	return best
}

func bodyTrends(entries []BodyEntry) []BodyTrend {
	out := []BodyTrend{}
	at := map[string]int{}
	add := func(measure, unit, date string, value float64) {
		p := BodyPoint{Date: date, Value: value}
		i, ok := at[measure]
		if !ok {
			at[measure] = len(out)
			out = append(out, BodyTrend{Measure: measure, Unit: unit, Count: 1, First: p, Last: p})
			return
		}
		t := &out[i]
		t.Count, t.Last, t.Change = t.Count+1, p, round2(value-t.First.Value)
	}
	weighed := ""
	for _, e := range entries {
		// Two assessments of one day share its weight: it counts once.
		if e.WeightKG != nil && weighed != e.Date {
			weighed = e.Date
			add(WeightKey, "kg", e.Date, *e.WeightKG)
		}
		if e.Sum3.Available {
			measure := Sum3Measure
			if e.Sum3.Side != "" {
				measure += "." + e.Sum3.Side
			}
			add(measure, "mm", e.Date, e.Sum3.MM)
		}
		for _, s := range e.Sites {
			add(s.Key(), s.Unit, e.Date, s.Median)
		}
		for _, est := range e.Estimates {
			if !est.Stale {
				add("estimate."+est.Metric+"."+est.Method+"."+est.FormulaVersion, est.Unit, e.Date, est.Value)
			}
		}
	}
	return out
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	v := slices.Sorted(slices.Values(values))
	mid := len(v) / 2
	if len(v)%2 == 1 {
		return v[mid]
	}
	return round2((v[mid-1] + v[mid]) / 2)
}
