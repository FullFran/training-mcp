package mcpsrv

import (
	"context"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/fullfran/training-mcp/internal/training"
)

// BodyReadingsInput is one site's readings as the person gave them.
type BodyReadingsInput struct {
	Kind   string    `json:"kind" jsonschema:"skinfold (a caliper fold, in mm) or circumference (a tape measurement, in cm)."`
	Site   string    `json:"site" jsonschema:"Skinfold sites: pectoral, abdominal, anterior_thigh, triceps, medial_calf, suprailiac, subscapular, midaxillary. Circumference sites: lower_abdomen, navel, upper_abdomen, neck, relaxed_arm, flexed_arm, mid_thigh, maximal_calf, chest, hips. Ask when the person's words fit more than one, such as an arm not said to be relaxed or flexed."`
	Side   string    `json:"side,omitempty" jsonschema:"left or right, only when the person said it."`
	Unit   string    `json:"unit" jsonschema:"mm for a skinfold, cm for a circumference."`
	Values []float64 `json:"values" jsonschema:"Every reading taken at the site, in order. Do not average repeats: the median is computed."`
}

func bodySiteInputs(in []BodyReadingsInput) []training.BodySiteInput {
	out := make([]training.BodySiteInput, 0, len(in))
	for _, r := range in {
		out = append(out, training.BodySiteInput{Kind: r.Kind, Site: r.Site, Side: r.Side, Unit: r.Unit, Values: r.Values})
	}
	return out
}

type LogBodyMeasurementsInput struct {
	IdempotencyKey string              `json:"idempotency_key" jsonschema:"A unique value you generate once for this request, such as a UUID. Send the exact same value if you retry after an error or timeout, so nothing is recorded twice. Never reuse it for other readings."`
	AssessmentID   int64               `json:"assessment_id,omitempty" jsonschema:"The assessment to add to. Omit to use the date's only one, or to start one when the date has none."`
	NewAssessment  bool                `json:"new_assessment,omitempty" jsonschema:"True to start a separate assessment on a date that already has one. Only when the person says it is another one."`
	Date           string              `json:"date,omitempty" jsonschema:"Day of the measurements, YYYY-MM-DD. Omit for today."`
	Time           string              `json:"time,omitempty" jsonschema:"Local time, HH:MM, if the person said it."`
	Fasted         *bool               `json:"fasted,omitempty" jsonschema:"Only if the person said it."`
	Device         string              `json:"device,omitempty" jsonschema:"Caliper, tape or scale, if the person named it; at most 120 characters."`
	Protocol       string              `json:"protocol,omitempty" jsonschema:"Measurement protocol, if the person named it; at most 120 characters."`
	MeasuredBy     string              `json:"measured_by,omitempty" jsonschema:"self, or assisted when someone else measured; only if the person said it."`
	Note           string              `json:"note,omitempty" jsonschema:"Other context the person gave; at most 500 characters. Added to the assessment's note."`
	Readings       []BodyReadingsInput `json:"readings" jsonschema:"One item per site and side."`
	// DateAssumed is set by resolve, never by the caller: it is not in the schema.
	DateAssumed bool `json:"date_assumed,omitempty"`
}

func (in LogBodyMeasurementsInput) idempotencyKeyed() bool { return in.IdempotencyKey != "" }

// resolve fixes a dateless record to the day it was said.
func (in *LogBodyMeasurementsInput) resolve(_ context.Context, svc *training.Service) error {
	if in.Date == "" && in.AssessmentID == 0 {
		in.Date, in.DateAssumed = svc.Today(), true
	}
	return nil
}

// BodyEntryOut is an assessment with its weight also in the person's unit.
type BodyEntryOut struct {
	training.BodyEntry
	Weight     *float64 `json:"weight,omitempty" jsonschema:"weight_kg in weight_unit: the date's bodyweight entry. Absent when none was logged that day."`
	WeightUnit string   `json:"weight_unit" jsonschema:"The person's unit: kg or lb."`
}

type LogBodyMeasurementsOut struct {
	Assessment *BodyEntryOut `json:"assessment,omitempty" jsonschema:"The whole assessment as stored, with its assessment_id for later messages."`
	Created    bool          `json:"created,omitempty" jsonschema:"True when this call started the assessment; false when it added to one."`
	Replayed   bool          `json:"replayed,omitempty" jsonschema:"True when the key was already recorded and nothing new was stored."`
	ProposalRef
}

type CorrectBodyMeasurementsInput struct {
	AssessmentID int64               `json:"assessment_id" jsonschema:"The assessment to correct, from body_measurement_history."`
	Date         *string             `json:"date,omitempty" jsonschema:"Corrected day, YYYY-MM-DD."`
	Time         *string             `json:"time,omitempty" jsonschema:"Corrected time, HH:MM. Empty clears it."`
	Fasted       *bool               `json:"fasted,omitempty"`
	Device       *string             `json:"device,omitempty" jsonschema:"Empty clears it."`
	Protocol     *string             `json:"protocol,omitempty" jsonschema:"Empty clears it."`
	MeasuredBy   *string             `json:"measured_by,omitempty" jsonschema:"self or assisted. Empty clears it."`
	Note         *string             `json:"note,omitempty" jsonschema:"Replaces the note. Empty clears it."`
	Readings     []BodyReadingsInput `json:"readings,omitempty" jsonschema:"The sites to correct. values replaces every reading of that site and side; an empty list removes the site. Sites not listed stay as they are."`
}

type CorrectBodyMeasurementsOut struct {
	Assessment *BodyEntryOut `json:"assessment,omitempty" jsonschema:"The whole assessment after the correction. An estimate whose inputs changed has stale true."`
	ProposalRef
}

type BodyMeasurementHistoryInput struct {
	From string `json:"from,omitempty" jsonschema:"First day, YYYY-MM-DD, inclusive. Default: 365 days before to. Any length of range is allowed."`
	To   string `json:"to,omitempty" jsonschema:"Last day, YYYY-MM-DD, inclusive. Default: today."`
}

type BodyMeasurementHistoryOut struct {
	From       string               `json:"from"`
	To         string               `json:"to"`
	WeightUnit string               `json:"weight_unit"`
	Entries    []BodyEntryOut       `json:"entries" jsonschema:"Oldest first."`
	Trends     []training.BodyTrend `json:"trends" jsonschema:"First, last and change (last minus first) of each measure over the whole range, older assessments left out of entries included. Weight is in kg. A side, or an estimate's method and formula version, is part of the measure."`
	Truncated  bool                 `json:"truncated" jsonschema:"True when older assessments in the range were left out: ask for an earlier to."`
}

type BodyEstimateOtherInput struct {
	Name  string  `json:"name" jsonschema:"Such as height or age."`
	Value float64 `json:"value"`
	Unit  string  `json:"unit" jsonschema:"Such as cm or years."`
}

type BodyEstimateReading struct {
	Name  string  `json:"name" jsonschema:"kind.site or kind.site.side, such as skinfold.pectoral or circumference.relaxed_arm.left; or weight for the day's bodyweight."`
	Value float64 `json:"value" jsonschema:"The value you computed with: the site's median, or the weight in kg."`
}

type SaveBodyEstimateInput struct {
	AssessmentID   int64                    `json:"assessment_id"`
	Metric         string                   `json:"metric" jsonschema:"body_fat_pct (%), fat_mass (kg), fat_free_mass (kg), ffmi (kg/m2) or skeletal_muscle_mass (kg). Fat-free mass is not skeletal muscle."`
	Value          float64                  `json:"value" jsonschema:"The estimate, in the metric's unit."`
	Method         string                   `json:"method" jsonschema:"jackson_pollock_3_siri, us_navy, lee (skeletal muscle only), device (a scale's own reading) or other."`
	FormulaVersion string                   `json:"formula_version" jsonschema:"The exact equation, such as 'JP3 men 1978 + Siri 1961', or the device model. Values with different versions are never compared."`
	Provenance     string                   `json:"provenance,omitempty" jsonschema:"Who or what produced the value. Required for device and other."`
	FromReadings   []BodyEstimateReading    `json:"from_readings,omitempty" jsonschema:"The assessment's observations the value was computed from, with the values used. Refused when one no longer matches the assessment. Required for a formula."`
	OtherInputs    []BodyEstimateOtherInput `json:"other_inputs,omitempty" jsonschema:"Inputs that are not observations of the assessment, as the person stated them."`
}

type SaveBodyEstimateOut struct {
	Estimate *training.BodyEstimate `json:"estimate,omitempty"`
	ProposalRef
}

type DeleteBodyMeasurementsInput struct {
	AssessmentID int64 `json:"assessment_id"`
	EstimateID   int64 `json:"estimate_id,omitempty" jsonschema:"Deletes only this estimate and keeps the assessment."`
}

type DeleteBodyMeasurementsOut struct {
	AssessmentID int64 `json:"assessment_id,omitempty"`
	EstimateID   int64 `json:"estimate_id,omitempty"`
	ProposalRef
}

// addBodyMeasureTools record skinfolds and circumferences, and the estimates
// someone derived from them. No tool computes an estimate or judges a value.
func addBodyMeasureTools(s *mcp.Server, w *writes, service training.ServiceFor) {
	readings := func(schema *jsonschema.Schema, minValues int) {
		item := schema.Properties["readings"].Items
		item.Properties["kind"].Enum = []any{training.KindSkinfold, training.KindCircumference}
		sites := []any{}
		for _, site := range append(append([]string{}, training.SkinfoldSites...), training.CircumferenceSites...) {
			sites = append(sites, site)
		}
		item.Properties["site"].Enum = sites
		item.Properties["side"].Enum = []any{training.SideLeft, training.SideRight}
		item.Properties["unit"].Enum = []any{"mm", "cm"}
		item.Properties["values"].MinItems = jsonschema.Ptr(minValues)
		item.Properties["values"].MaxItems = jsonschema.Ptr(training.MaxBodyReadings)
	}

	logSchema := mustInputSchema[LogBodyMeasurementsInput]()
	delete(logSchema.Properties, "date_assumed")
	logSchema.Properties["idempotency_key"].Pattern = `.*\S.*`
	logSchema.Properties["idempotency_key"].MaxLength = jsonschema.Ptr(128)
	logSchema.Properties["date"].Pattern = datePattern
	logSchema.Properties["measured_by"].Enum = []any{training.MeasuredBySelf, training.MeasuredByAssisted}
	readings(logSchema, 1)
	addWrite(w, &mcp.Tool{Name: "log_body_measurements", Description: "Record skinfolds (mm) and circumferences (cm) the person gives, on any day, with or without a workout. Several messages build one assessment: readings go to the date's assessment, or to assessment_id, and add to what it has without replacing it. A date with several assessments needs assessment_id. Bodyweight goes in log_bodyweight and appears in the assessment of its date. To fix a wrong value use correct_body_measurements, not this. Never fill in a site the person did not give.", InputSchema: logSchema}, "body.log", func(ctx context.Context, svc *training.Service, in LogBodyMeasurementsInput) (LogBodyMeasurementsOut, error) {
		result, err := svc.LogBodyMeasurements(ctx, training.BodyLogInput{Key: in.IdempotencyKey, AssessmentID: in.AssessmentID, NewAssessment: in.NewAssessment, Date: in.Date, DateAssumed: in.DateAssumed,
			Context: training.BodyContext{Time: in.Time, Fasted: in.Fasted, Device: in.Device, Protocol: in.Protocol, MeasuredBy: in.MeasuredBy, Note: in.Note},
			Sites:   bodySiteInputs(in.Readings)})
		if err != nil {
			return LogBodyMeasurementsOut{}, err
		}
		entry, err := bodyEntryOut(ctx, svc, result.Assessment.ID)
		if err != nil {
			return LogBodyMeasurementsOut{}, err
		}
		return LogBodyMeasurementsOut{Assessment: entry, Created: result.Created, Replayed: result.Replayed}, nil
	})

	correctSchema := mustInputSchema[CorrectBodyMeasurementsInput]()
	setPositiveID(correctSchema.Properties["assessment_id"])
	readings(correctSchema, 0)
	addWriteBy(w, &mcp.Tool{Name: "correct_body_measurements", Description: "Correct a recorded assessment: replace the readings of the sites given, or its date and context. Everything not given stays as it is. A site recorded with a side needs its side. Estimates computed from a corrected value become stale; nothing is recomputed.", InputSchema: correctSchema}, correctBodyAction, func(ctx context.Context, svc *training.Service, in CorrectBodyMeasurementsInput) (CorrectBodyMeasurementsOut, error) {
		_, err := svc.CorrectBodyMeasurements(ctx, in.AssessmentID, training.BodyCorrection{
			BodyPatch: training.BodyPatch{Date: in.Date, Time: in.Time, Fasted: in.Fasted, Device: in.Device, Protocol: in.Protocol, MeasuredBy: in.MeasuredBy, Note: in.Note},
			Sites:     bodySiteInputs(in.Readings)})
		if err != nil {
			return CorrectBodyMeasurementsOut{}, err
		}
		entry, err := bodyEntryOut(ctx, svc, in.AssessmentID)
		return CorrectBodyMeasurementsOut{Assessment: entry}, err
	})

	historySchema := mustInputSchema[BodyMeasurementHistoryInput]()
	historySchema.Properties["from"].Pattern = datePattern
	historySchema.Properties["to"].Pattern = datePattern
	addTool(s, &mcp.Tool{Name: "body_measurement_history", Description: "Get the person's body assessments in a date range (default the last 366 days, latest 100), oldest first: every reading and its median per site, the bodyweight logged that same day, the pectoral + abdominal + anterior thigh skinfold sum and the stored estimates, plus each measure's first, last and change. A sum without its three sites is unavailable, and nothing is carried over from another date. Estimates are not observations; do not use a stale one. Report the numbers; they carry no target or verdict.", InputSchema: historySchema}, func(ctx context.Context, _ *mcp.CallToolRequest, in BodyMeasurementHistoryInput) (*mcp.CallToolResult, BodyMeasurementHistoryOut, error) {
		svc := service(ctx)
		unit, err := svc.WeightUnit(ctx)
		if err != nil {
			return nil, BodyMeasurementHistoryOut{}, toolError(err)
		}
		h, err := svc.BodyMeasurements(ctx, in.From, in.To)
		if err != nil {
			return nil, BodyMeasurementHistoryOut{}, toolError(err)
		}
		out := BodyMeasurementHistoryOut{From: h.From, To: h.To, WeightUnit: unit, Entries: make([]BodyEntryOut, 0, len(h.Entries)), Trends: h.Trends, Truncated: h.Truncated}
		for _, e := range h.Entries {
			out.Entries = append(out.Entries, bodyEntryIn(e, unit))
		}
		return nil, out, nil
	})

	estimateSchema := mustInputSchema[SaveBodyEstimateInput]()
	setPositiveID(estimateSchema.Properties["assessment_id"])
	estimateSchema.Properties["metric"].Enum = anys(training.BodyMetrics)
	estimateSchema.Properties["method"].Enum = anys(training.BodyMethods)
	addWrite(w, &mcp.Tool{Name: "save_body_estimate", Description: "Store a body composition estimate the person gives or asks to keep, with its method, exact formula version and inputs, apart from the measurements it came from. It computes nothing. The same metric, method and version replaces the stored value; another method or version is kept beside it.", InputSchema: estimateSchema}, "body.estimate.save", func(ctx context.Context, svc *training.Service, in SaveBodyEstimateInput) (SaveBodyEstimateOut, error) {
		other := make([]training.BodyInput, 0, len(in.OtherInputs))
		for _, o := range in.OtherInputs {
			other = append(other, training.BodyInput{Name: o.Name, Value: o.Value, Unit: o.Unit})
		}
		used := make([]training.BodyReadingUsed, 0, len(in.FromReadings))
		for _, r := range in.FromReadings {
			used = append(used, training.BodyReadingUsed{Name: r.Name, Value: r.Value})
		}
		e, err := svc.SaveBodyEstimate(ctx, training.BodyEstimateInput{AssessmentID: in.AssessmentID, Metric: in.Metric, Value: in.Value, Method: in.Method,
			FormulaVersion: in.FormulaVersion, Provenance: in.Provenance, FromReadings: used, OtherInputs: other})
		if err != nil {
			return SaveBodyEstimateOut{}, err
		}
		return SaveBodyEstimateOut{Estimate: &e}, nil
	})

	deleteSchema := mustInputSchema[DeleteBodyMeasurementsInput]()
	setPositiveID(deleteSchema.Properties["assessment_id"])
	addWrite(w, &mcp.Tool{Name: "delete_body_measurements", Description: "Delete a whole body assessment recorded by mistake, with its readings and estimates, or only one of its estimates with estimate_id. The day's bodyweight entry stays. To remove one site use correct_body_measurements.", InputSchema: deleteSchema}, "body.delete", func(ctx context.Context, svc *training.Service, in DeleteBodyMeasurementsInput) (DeleteBodyMeasurementsOut, error) {
		if err := svc.DeleteBodyMeasurements(ctx, in.AssessmentID, in.EstimateID); err != nil {
			return DeleteBodyMeasurementsOut{}, err
		}
		return DeleteBodyMeasurementsOut{AssessmentID: in.AssessmentID, EstimateID: in.EstimateID}, nil
	})
}

// correctBodyAction tells a correction from one that removes a site or clears
// what the person had said.
func correctBodyAction(in CorrectBodyMeasurementsInput) string {
	for _, r := range in.Readings {
		if len(r.Values) == 0 {
			return "body.reading.remove"
		}
	}
	for _, text := range []*string{in.Time, in.Device, in.Protocol, in.MeasuredBy, in.Note} {
		if text != nil && strings.TrimSpace(*text) == "" {
			return "body.reading.remove"
		}
	}
	return "body.correct"
}

func bodyEntryOut(ctx context.Context, svc *training.Service, id int64) (*BodyEntryOut, error) {
	unit, err := svc.WeightUnit(ctx)
	if err != nil {
		return nil, err
	}
	e, err := svc.BodyMeasurement(ctx, id)
	if err != nil {
		return nil, err
	}
	out := bodyEntryIn(e, unit)
	return &out, nil
}

func bodyEntryIn(e training.BodyEntry, unit string) BodyEntryOut {
	out := BodyEntryOut{BodyEntry: e, WeightUnit: unit}
	if e.WeightKG != nil {
		w := training.FromKG(*e.WeightKG, unit)
		out.Weight = &w
	}
	return out
}

func anys(values []string) []any {
	out := make([]any, 0, len(values))
	for _, v := range values {
		out = append(out, v)
	}
	return out
}
