package websrv

import (
	"errors"
	"net/http"
	"strings"

	"github.com/fullfran/training-mcp/internal/training"
)

// The phone page sends one key per set it tries to log and repeats it on every
// retry, so a set whose response was lost is not stored twice. The key is kept
// with the set in the idempotency_keys table (the one meals and the agent's
// batches use), so it holds across restarts, for 30 days.
const setKeyHeader = "Idempotency-Key"

// setSavedTrigger tells the page that a retry carried other values than the set
// its key had already stored.
const setSavedTrigger = "set-already-saved"

func setKey(r *http.Request) string { return strings.TrimSpace(r.Header.Get(setKeyHeader)) }

// addKeyedSet stores one set of today's session under key, or answers like the
// first request when the key already stored it. It returns the panel's message
// and false when it has already answered with a failure.
func (s *Server) addKeyedSet(w http.ResponseWriter, r *http.Request, key string, in training.AddSetInput) (string, bool) {
	// LogSets would record a missing RPE as imputed; this form requires one.
	if in.RPE == 0 {
		return invalidSet, true
	}
	result, err := s.service(r.Context()).LogSets(r.Context(), training.LogSetsInput{
		Key: key, Exercise: in.Exercise,
		Sets: []training.LoggedSet{{WeightKG: in.WeightKG, Reps: in.Reps, RPE: in.RPE, Technique: in.Technique, Category: in.Category}},
	})
	switch {
	case errors.Is(err, training.ErrIdempotencyConflict):
		w.Header().Set("HX-Trigger", setSavedTrigger)
		return "La serie ya estaba guardada con los valores anteriores. Corrígela en la lista si hace falta.", true
	case errors.Is(err, training.ErrValidation):
		return invalidSet, true
	case err != nil:
		s.fail(w, err)
		return "", false
	}
	if !result.Replayed {
		for _, set := range result.Sets {
			s.notifySetLogged(r, set)
		}
	}
	return "", true
}
