package mcpsrv

import (
	"context"
	_ "embed"
	"fmt"
	"time"

	"github.com/fullfran/training-mcp/internal/training"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCP Apps (extension io.modelcontextprotocol/ui, specification 2026-01-26):
// a tool names an HTML view through _meta.ui.resourceUri, the host reads that
// ui:// resource and renders the tool's result in a sandboxed iframe. The
// views are built from ui/ (TypeScript on the official ext-apps SDK) into
// self-contained files under apps/, committed, and embedded here. See
// docs/apps.md.
//
// The server is stateless, so tools/list cannot see whether the client
// declared the extension: the tool always carries its _meta.ui, hosts without
// MCP Apps ignore it, and every result carries a readable text as well.

const (
	appMIMEType  = "text/html;profile=mcp-app"
	restTimerURI = "ui://vibetraining/rest-timer/v5"
)

// retiredAppURIs maps every URI a view was deployed under to its current one.
// A host keeps the tool list, and the URI in it, until the person refreshes the
// connection (ChatGPT) or opens a new chat, so an old URI must keep answering:
// without it, moving a view to a new version leaves those chats with no view.
// Add the old URI here whenever a view's URI moves.
var retiredAppURIs = map[string]string{
	"ui://vibetraining/rest-timer/v1": restTimerURI,
	"ui://vibetraining/rest-timer/v2": restTimerURI,
	"ui://vibetraining/rest-timer/v4": restTimerURI,
}

// serveRetiredAppURIs answers resources/read of a retired URI with the current
// view, labelled with the URI that was asked for. Retired URIs are not listed.
func serveRetiredAppURIs(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		read, ok := req.(*mcp.ReadResourceRequest)
		if !ok || read.Params == nil {
			return next(ctx, method, req)
		}
		asked := read.Params.URI
		current, retired := retiredAppURIs[asked]
		if !retired {
			return next(ctx, method, req)
		}
		read.Params.URI = current
		result, err := next(ctx, method, req)
		if out, ok := result.(*mcp.ReadResourceResult); ok && err == nil {
			for _, content := range out.Contents {
				content.URI = asked
			}
		}
		return result, err
	}
}

//go:embed apps/rest-timer.html
var restTimerHTML string

// appToolMeta is the tool _meta for a view: the current nested key and the
// deprecated flat key the official registerAppTool still sends for hosts that
// read only that one.
func appToolMeta(uri string) mcp.Meta {
	return mcp.Meta{"ui": map[string]any{"resourceUri": uri}, "ui/resourceUri": uri}
}

// RestTimerSet is the last logged set, as the timer shows it. The view edits it
// with update_set and stops the rest after it with stop_rest, by its id.
type RestTimerSet struct {
	ID       int64   `json:"id"`
	Exercise string  `json:"exercise"`
	WeightKG float64 `json:"weight_kg"`
	Reps     int     `json:"reps"`
}

// The two presentations of the rest-timer view. Both read the same rest state;
// the person can expand or collapse the view without asking again.
const (
	RestTimerCompact = "compact"
	RestTimerFull    = "full"
)

// RestTimerIn is render_rest_timer's one optional argument.
type RestTimerIn struct {
	Mode string `json:"mode,omitempty" jsonschema:"How the view starts: 'compact' shows only the countdown, for when the person asks just for the timer (e.g. 'ponme solo el crono'); 'full' shows the last set, the next set and the progress. Omit it for 'full'. The person can expand or collapse the view either way."`
}

// RestTimerOut is what the rest-timer view starts from. The view counts down
// locally from Rest.ElapsedSeconds; the server's clock stays the truth.
type RestTimerOut struct {
	Now              string         `json:"now"`
	Rest             training.Rest  `json:"rest"`
	IdleAfterSeconds int            `json:"idle_after_seconds"`
	LastSet          *RestTimerSet  `json:"last_set,omitempty"`
	NextExercise     string         `json:"next_exercise,omitempty"`
	NextSuperset     bool           `json:"next_superset,omitempty"`
	NextSet          *RestTimerNext `json:"next_set,omitempty"`
	WeightUnit       string         `json:"weight_unit"`
	// Mode is how the view starts: compact or full (the default).
	Mode string `json:"mode"`
	// Exercises is what the next-set picker offers: today's plan with its
	// progress, then the other exercises done today.
	Exercises []RestTimerExercise `json:"exercises,omitempty"`
}

// RestTimerExercise is one exercise of today the person can switch the next set
// to: its progress and the last weight and reps today, which the card refills
// from. A planned exercise with nothing done yet starts from the top of its rep
// range and no weight.
type RestTimerExercise struct {
	Exercise   string  `json:"exercise"`
	WeightKG   float64 `json:"weight_kg,omitempty"`
	Reps       int     `json:"reps,omitempty"`
	DoneSets   int     `json:"done_sets"`
	TargetSets int     `json:"target_sets,omitempty"`
	Planned    bool    `json:"planned,omitempty"`
}

// restTimerExercises lists today's plan items (skipped ones left out) in plan
// order, then the other exercises done today: the one just done first, the rest
// in the order they were first done. Without a plan only the second part exists.
func restTimerExercises(live training.LiveWorkout) []RestTimerExercise {
	var sets []training.Set
	if live.Session != nil {
		sets = live.Session.Sets
	}
	lastToday := func(name string) (training.Set, bool) {
		var found training.Set
		var ok bool
		for _, set := range sets {
			if set.Exercise == name {
				found, ok = set, true
			}
		}
		return found, ok
	}
	var out []RestTimerExercise
	listed := map[string]bool{}
	for _, p := range live.Progress {
		if p.Skipped {
			continue
		}
		item := RestTimerExercise{Exercise: p.Exercise, Reps: p.RepMax, DoneSets: p.DoneSets, TargetSets: p.TargetSets, Planned: true}
		if set, ok := lastToday(p.Exercise); ok {
			item.WeightKG, item.Reps = set.WeightKG, set.Reps
		}
		listed[p.Exercise] = true
		out = append(out, item)
	}
	var names []string
	if live.LastSet != nil {
		names = append(names, live.LastSet.Set.Exercise)
	}
	for _, set := range sets {
		names = append(names, set.Exercise)
	}
	for _, name := range names {
		if listed[name] {
			continue
		}
		item := RestTimerExercise{Exercise: name}
		for _, set := range sets {
			if set.Exercise == name && set.Category != training.SetWarmup {
				item.DoneSets++
			}
		}
		if set, ok := lastToday(name); ok {
			item.WeightKG, item.Reps = set.WeightKG, set.Reps
		}
		listed[name] = true
		out = append(out, item)
	}
	return out
}

// RestTimerNext is the set the view offers to log next, which the person can
// change before logging it with log_sets. Weight and reps start from the last
// set of that exercise today; with none yet, from the top of the planned rep
// range and no weight.
type RestTimerNext struct {
	Exercise   string  `json:"exercise"`
	WeightKG   float64 `json:"weight_kg,omitempty"`
	Reps       int     `json:"reps,omitempty"`
	DoneSets   int     `json:"done_sets,omitempty"`
	TargetSets int     `json:"target_sets,omitempty"`
}

func restTimerNext(live training.LiveWorkout) *RestTimerNext {
	var next RestTimerNext
	switch {
	case live.Next != nil:
		next = RestTimerNext{Exercise: live.Next.Exercise, Reps: live.Next.RepMax, DoneSets: live.Next.DoneSets, TargetSets: live.Next.TargetSets}
	case live.LastSet != nil:
		// No plan: another set of the exercise just done.
		next = RestTimerNext{Exercise: live.LastSet.Set.Exercise}
	default:
		return nil
	}
	if live.Session != nil {
		for _, set := range live.Session.Sets {
			if set.Exercise == next.Exercise {
				next.WeightKG, next.Reps = set.WeightKG, set.Reps
			}
		}
	}
	return &next
}

func restTimerOut(live training.LiveWorkout) RestTimerOut {
	out := RestTimerOut{
		Now:              live.Now,
		Rest:             live.Rest,
		IdleAfterSeconds: int(training.RestIdleAfter / time.Second),
		WeightUnit:       live.WeightUnit,
	}
	if live.LastSet != nil {
		out.LastSet = &RestTimerSet{ID: live.LastSet.Set.ID, Exercise: live.LastSet.Set.Exercise, WeightKG: live.LastSet.Set.WeightKG, Reps: live.LastSet.Set.Reps}
	}
	if live.Next != nil {
		out.NextExercise = live.Next.Exercise
		out.NextSuperset = live.Rest.State == training.RestSuperset
	}
	out.NextSet = restTimerNext(live)
	out.Exercises = restTimerExercises(live)
	if live.Next == nil && out.NextSet != nil {
		// Repeating the last exercise: show the same progress as the picker.
		for _, item := range out.Exercises {
			if item.Exercise == out.NextSet.Exercise {
				out.NextSet.DoneSets, out.NextSet.TargetSets = item.DoneSets, item.TargetSets
			}
		}
	}
	return out
}

// restTimerText is the result's text: what a host that cannot render the view
// shows, and what the model reads.
func restTimerText(out RestTimerOut) string {
	r := out.Rest
	after := ""
	if out.LastSet != nil {
		after = " after " + out.LastSet.Exercise
	}
	var text string
	switch r.State {
	case training.RestResting:
		text = fmt.Sprintf("Resting: %s left of %s%s.", clock(r.RemainingSeconds), clock(r.TargetSeconds), after)
	case training.RestReady:
		text = fmt.Sprintf("Rest done: %s target reached %s ago%s.", clock(r.TargetSeconds), clock(r.OverBySeconds), after)
	case training.RestSuperset:
		if out.NextExercise != "" {
			return fmt.Sprintf("Superset: go straight to %s, no rest.", out.NextExercise)
		}
		return "Superset: next exercise, no rest."
	case training.RestStopped:
		text = fmt.Sprintf("Rest stopped: rested %s%s.", clock(r.RestedSeconds), after)
	case training.RestIdle:
		return fmt.Sprintf("No rest running: the last set was over %d minutes ago.", int(training.RestIdleAfter/time.Minute))
	default:
		return fmt.Sprintf("No set logged today yet. Rest target %s.", clock(r.TargetSeconds))
	}
	if out.NextExercise != "" {
		text += " Next: " + out.NextExercise + "."
	}
	return text
}

// clock formats seconds as m:ss, as the view does.
func clock(seconds int) string {
	if seconds < 0 {
		seconds = 0
	}
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

func addApps(s *mcp.Server, service training.ServiceFor) {
	s.AddReceivingMiddleware(serveRetiredAppURIs)
	s.AddResource(&mcp.Resource{
		URI:         restTimerURI,
		Name:        "rest-timer",
		Title:       "Rest timer",
		Description: "Interactive rest countdown after a logged set, for hosts that support MCP Apps.",
		MIMEType:    appMIMEType,
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		if req.Params.URI != restTimerURI {
			return nil, mcp.ResourceNotFoundError(req.Params.URI)
		}
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: restTimerURI, MIMEType: appMIMEType, Text: restTimerHTML}}}, nil
	})

	restTimerSchema := mustInputSchema[RestTimerIn]()
	restTimerSchema.Properties["mode"].Enum = []any{RestTimerCompact, RestTimerFull}
	addTool(s, &mcp.Tool{
		Name:        "render_rest_timer",
		Description: "Show the person's rest countdown since their last logged set, as an interactive timer in chats that support MCP Apps and as text elsewhere. Call it right after logging sets during a workout. The structured result also lists today's exercises with their progress, so the view can switch the next set to another one. Pass mode \"compact\" when the person asks only for the countdown (for example \"just the timer\", \"ponme solo el crono\"): the view then shows nothing but the clock, and the person can expand it. Leave mode out for the full workout view with the last set, the next set and the progress. It reads only; it records nothing.",
		Meta:        appToolMeta(restTimerURI),
		InputSchema: restTimerSchema,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in RestTimerIn) (*mcp.CallToolResult, RestTimerOut, error) {
		live, err := service(ctx).LiveWorkout(ctx)
		if err != nil {
			return nil, RestTimerOut{}, toolError(err)
		}
		out := restTimerOut(live)
		out.Mode = in.Mode
		if out.Mode == "" {
			out.Mode = RestTimerFull
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: restTimerText(out)}}}, out, nil
	})
}
