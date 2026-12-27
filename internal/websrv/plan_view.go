package websrv

import (
	"fmt"
	"strings"
	"time"

	"github.com/fullfran/training-mcp/internal/training"
)

// Display values of the Planificar pages. Nothing here changes stored data.

// shortStamp writes a moment as the app does: "dom 27 dic 15:04".
func shortStamp(t time.Time) string {
	return shortDate(t.Format("2006-01-02")) + " " + t.Format("15:04")
}

// summaryNames is how many exercises a collapsed routine names.
const summaryNames = 3

// RoutineSummary is the line under a routine's name while it is collapsed.
func (pageData) RoutineSummary(p training.Plan) string {
	var names []string
	exercises, sets := 0, 0
	for _, it := range p.Items {
		if it.Exercise == placeholderExercise {
			continue
		}
		exercises++
		sets += it.TargetSets
		if len(names) < summaryNames {
			names = append(names, it.Exercise)
		}
	}
	if exercises == 0 {
		return "Sin ejercicios"
	}
	list := strings.Join(names, ", ")
	if exercises > summaryNames {
		list += "…"
	}
	return fmt.Sprintf("%d %s · %d %s · %s", exercises, plural(exercises, "ejercicio", "ejercicios"),
		sets, plural(sets, "serie", "series"), list)
}

// Tone names the outcome of an answered proposal, so the history can mark it
// with a sign as well as its words.
func (p ProposalView) Tone() string {
	for _, tone := range []struct{ status, name string }{
		{training.ProposalAccepted, "ok"},
		{training.ProposalRejected, "no"},
		{training.ProposalFailed, "failed"},
	} {
		if strings.HasPrefix(p.Status, statusLabels[tone.status]) {
			return tone.name
		}
	}
	return "other"
}
