package websrv

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/fullfran/training-mcp/internal/training"
)

// actionLabels name each action type in the app's language. A type added later
// without a label shows its own name, so it is never hidden.
var actionLabels = map[string]string{
	"session.start":           "Empezar sesión",
	"session.delete":          "Borrar sesión",
	"set.log":                 "Registrar series",
	"set.update":              "Corregir serie",
	"set.correct_lb":          "Corregir pesos de lb a kg",
	"set.delete":              "Borrar serie",
	"plan.create":             "Crear rutina",
	"plan.update":             "Editar rutina",
	"plan.delete":             "Borrar rutina",
	"plan.exercise.set":       "Poner ejercicio en rutina",
	"plan.exercise.remove":    "Quitar ejercicio de rutina",
	"plan.exercise.move":      "Mover ejercicio de rutina",
	"session.exercise.set":    "Añadir ejercicio a la sesión",
	"session.exercise.adjust": "Ajustar ejercicio de la sesión",
	"session.exercise.swap":   "Cambiar ejercicio de la sesión",
	"session.exercise.remove": "Quitar ejercicio de la sesión",
	"exercise.note.set":       "Guardar nota de ejercicio",
	"exercise.note.remove":    "Borrar nota de ejercicio",
	"exercise.group.set":      "Asignar grupo muscular",
	"feedback.record":         "Valorar grupo muscular",
	"landmarks.set":           "Fijar MEV/MRV",
	"rest.set":                "Cambiar descanso objetivo",
	"rest.stop":               "Parar descanso",
	"memory.save":             "Recordar",
	"memory.forget":           "Olvidar recuerdo",
	"memory.judge":            "Relacionar recuerdos",
	"memory.confirm":          "Confirmar recuerdo",
	"memory.consolidate":      "Fusionar recuerdos",
	"bodyweight.log":          "Registrar peso corporal",
	"bodyweight.delete":       "Borrar peso corporal",
	"body.log":                "Registrar medidas corporales",
	"body.correct":            "Corregir medidas corporales",
	"body.reading.remove":     "Quitar medidas corporales",
	"body.estimate.save":      "Guardar estimación corporal",
	"body.delete":             "Borrar medidas corporales",
	"session.notes.set":       "Guardar notas de la sesión",
	"session.notes.remove":    "Borrar notas de la sesión",
	training.UndoAction:       "Deshacer",
	"meal.log":                "Registrar comida",
	"meal.update":             "Corregir comida",
	"meal.item.remove":        "Quitar algo de una comida",
	"meal.delete":             "Borrar comida",
	"nutrition.goals.set":     "Fijar objetivos de nutrición",
	"nutrition.goals.remove":  "Quitar objetivos de nutrición",
	"food.save":               "Guardar alimento",
	"food.alias.set":          "Poner otro nombre a un alimento",
	"exercise.library.save":   "Guardar ejercicio en tu biblioteca",
	"exercise.alias.set":      "Poner otro nombre a un ejercicio",

	// Periodization (#41).
	"goal.create":               "Crear objetivo",
	"goal.update":               "Editar objetivo",
	"block.create":              "Crear bloque",
	"block.update":              "Editar bloque",
	"block.shorten":             "Acortar bloque",
	"block.activate":            "Activar bloque",
	"block.microcycle.complete": "Completar microciclo",
	"block.microcycle.skip":     "Saltar microciclo",
	"block.close":               "Cerrar bloque",
	"session.block.assign":      "Colocar sesión en el bloque",
}

func actionLabel(actionType string) string {
	if label, ok := actionLabels[actionType]; ok {
		return label
	}
	return actionType
}

var statusLabels = map[string]string{
	training.ProposalAccepted: "Aceptada",
	training.ProposalRejected: "Rechazada",
	training.ProposalFailed:   "Falló",
	training.ProposalApplying: "Aplicándose",
}

var decidedByLabels = map[string]string{
	training.DecidedByPerson:             "tú",
	training.DecidedBySessionGrant:       "aceptado siempre en esa sesión",
	training.DecidedByDenial:             "rechazado siempre en esa sesión",
	training.DecidedByAcceptAll:          "aceptar todo",
	training.DecidedByAcceptExceptDelete: "aceptar todo salvo borrar",
	// Proposals decided before answers became session-limited.
	training.DecidedBySession: "recordado 12 h",
	training.DecidedByAlways:  "recordado siempre",
}

// The answers a person can give a pending proposal, in the app's language.
// The always ones only last for the session the proposal was asked in.
var answerLabels = map[string]string{
	training.AnswerAllowOnce:    "Aceptar una vez",
	training.AnswerRejectOnce:   "Rechazar",
	training.AnswerAllowAlways:  "Aceptar siempre en esta sesión",
	training.AnswerRejectAlways: "Rechazar siempre en esta sesión",
}

// sessionLabel names the agent session a stored answer is limited to.
func sessionLabel(session string) string {
	if strings.HasPrefix(session, training.CoachSessionPrefix) {
		return "esta conversación con el coach"
	}
	if session == training.ExternalSession {
		return "clientes MCP externos"
	}
	return session
}

// ProposalField is one value of what a proposal would change.
type ProposalField struct{ Name, Value string }

// ProposalView is a proposal as the review page shows it.
type ProposalView struct {
	ID         int64
	ActionType string
	Label      string
	// Summary says in words what the proposal does; empty for a type without
	// one, which shows Fields instead.
	Summary   string
	Fields    []ProposalField
	Status    string
	DecidedBy string
	When      string
	Error     string
	// InSession says the proposal was asked inside an agent session, so the
	// always answers, which last for that session, can be offered.
	InSession bool
	// Undoable says the person can undo it; Undone that they already did.
	Undoable bool
	Undone   bool
	// Draft is set for a routine the coach proposes: Planificar shows it as
	// a draft to review and save.
	Draft *DraftView
	// Simulation is the week a pending plan proposal would prescribe.
	Simulation *SimulationView
}

// RuleView is a stored always answer as the review page shows it.
type RuleView struct {
	ID       int64
	Label    string
	Remember string
}

// ReviewData is what the review page shows.
type ReviewData struct {
	Pending  []ProposalView
	Answered []ProposalView
	Mode     string
	Modes    []ModeOption
	Rules    []RuleView
	Answers  map[string]string
}

// proposalFields lists the payload's values, nested ones as compact JSON, so the
// person sees exactly what the agent sent.
func proposalFields(payload json.RawMessage) []ProposalField {
	var values map[string]json.RawMessage
	if err := json.Unmarshal(payload, &values); err != nil {
		return []ProposalField{{Name: "datos", Value: string(payload)}}
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]ProposalField, 0, len(names))
	for _, name := range names {
		raw := values[name]
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			var compact bytes.Buffer
			if json.Compact(&compact, raw) == nil {
				text = compact.String()
			} else {
				text = string(raw)
			}
		}
		out = append(out, ProposalField{Name: strings.ReplaceAll(name, "_", " "), Value: text})
	}
	return out
}

func (s *Server) proposalView(p training.Proposal, unit string) ProposalView {
	when := p.CreatedAt
	if !p.DecidedAt.IsZero() {
		when = p.DecidedAt
	}
	summary := proposalSummary(p.Tool, p.Payload, unit)
	if p.Tool == training.UndoTool {
		var undone struct {
			ProposalID int64 `json:"proposal_id"`
		}
		if json.Unmarshal(p.Payload, &undone) == nil && undone.ProposalID > 0 {
			summary = "Deshizo la propuesta " + strconv.FormatInt(undone.ProposalID, 10) + "."
		}
	}
	status := statusLabels[p.Status]
	if p.UndoneBy != 0 {
		status += ", deshecha"
	}
	return ProposalView{
		ID: p.ID, ActionType: p.ActionType, Label: actionLabel(p.ActionType), Summary: summary,
		Fields: proposalFields(p.Payload),
		Status: status, DecidedBy: decidedByLabels[p.DecidedBy],
		When: when.In(s.clock().Location()).Format("02/01 15:04"), Error: p.Error, InSession: p.Session != "",
		Undoable: p.Undoable, Undone: p.UndoneBy != 0,
		Draft: routineDraft(p),
	}
}

func (s *Server) reviewData(r *http.Request) (ReviewData, error) {
	ctx := r.Context()
	svc := s.service(ctx)
	unit := s.unitOf(ctx)
	pending, err := svc.ListProposals(ctx, training.ProposalFilter{Pending: true, Limit: 100})
	if err != nil {
		return ReviewData{}, err
	}
	answered, err := svc.ListProposals(ctx, training.ProposalFilter{Limit: 30})
	if err != nil {
		return ReviewData{}, err
	}
	perms, err := svc.Permissions(ctx)
	if err != nil {
		return ReviewData{}, err
	}
	data := ReviewData{Mode: perms.Mode, Modes: modeOptions, Answers: answerLabels}
	for _, p := range pending {
		v := s.proposalView(p, unit)
		v.Simulation = s.planSimulation(ctx, p)
		data.Pending = append(data.Pending, v)
	}
	for _, p := range answered {
		data.Answered = append(data.Answered, s.proposalView(p, unit))
	}
	for _, rule := range perms.Rules {
		verb := "aceptar"
		if rule.Effect == training.EffectDeny {
			verb = "rechazar"
		}
		remember := verb + " en " + sessionLabel(rule.Session) + " hasta las " + rule.ExpiresAt.In(s.clock().Location()).Format("15:04 del 02/01")
		data.Rules = append(data.Rules, RuleView{ID: rule.ID, Label: actionLabel(rule.ActionType), Remember: remember})
	}
	return data, nil
}

func (s *Server) reviewPage(w http.ResponseWriter, r *http.Request) {
	s.renderReview(w, r, http.StatusOK, "")
}

func (s *Server) renderReview(w http.ResponseWriter, r *http.Request, status int, message string) {
	review, err := s.reviewData(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	data := pageData{Base: s.base, Today: s.todayDate(), Review: review, Error: message}
	if status != http.StatusOK {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
	}
	s.render(w, r, "review.html", data)
}

// reviewDone answers a successful change: htmx gets the page back, a plain form
// is sent back to the page so reloading does not post again.
func (s *Server) reviewDone(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("HX-Request") == "true" {
		s.renderReview(w, r, http.StatusOK, "")
		return
	}
	http.Redirect(w, r, s.base+"/review", http.StatusSeeOther)
}

// reviewFailed shows a refused answer. Another user's proposal gets what a
// missing one gets.
func (s *Server) reviewFailed(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, training.ErrNotFound):
		s.renderReview(w, r, http.StatusOK, "Esa propuesta ya no existe.")
	case errors.Is(err, training.ErrNotPending):
		s.renderReview(w, r, http.StatusConflict, "Esa propuesta ya estaba respondida.")
	case errors.Is(err, training.ErrValidation):
		s.renderReview(w, r, http.StatusBadRequest, "No se pudo responder: los datos de la propuesta no son válidos o no tiene una sesión que recordar.")
	case errors.Is(err, training.ErrStale):
		s.renderReview(w, r, http.StatusConflict, "No se pudo aplicar: los recuerdos cambiaron desde la vista previa. Pide al entrenador que la repita.")
	case errors.Is(err, training.ErrIdempotencyConflict):
		s.renderReview(w, r, http.StatusConflict, "No se pudo aplicar: esas series ya se registraron con otros datos.")
	default:
		s.fail(w, err)
	}
}

func (s *Server) proposalID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		s.renderReview(w, r, http.StatusBadRequest, "No se pudo identificar la propuesta.")
		return 0, false
	}
	return id, true
}

func (s *Server) acceptProposal(w http.ResponseWriter, r *http.Request) {
	id, ok := s.proposalID(w, r)
	if !ok {
		return
	}
	answer := r.PostFormValue("answer")
	// A page cached before the four answers posts the old field; refuse it
	// rather than read "always" as once.
	if old := r.PostFormValue("remember"); old != "" && old != "once" {
		answer = "remember:" + old
	}
	switch answer {
	case "", training.AnswerAllowOnce, training.AnswerAllowAlways:
	default:
		s.renderReview(w, r, http.StatusBadRequest, "Elige aceptar una vez o siempre en esta sesión.")
		return
	}
	if s.opts.Apply == nil {
		s.renderReview(w, r, http.StatusServiceUnavailable, "Aquí no se pueden aplicar propuestas.")
		return
	}
	if _, err := s.service(r.Context()).AcceptProposal(r.Context(), id, answer, s.opts.Apply); err != nil {
		s.reviewFailed(w, r, err)
		return
	}
	s.reviewDone(w, r)
}

func (s *Server) rejectProposal(w http.ResponseWriter, r *http.Request) {
	id, ok := s.proposalID(w, r)
	if !ok {
		return
	}
	answer := r.PostFormValue("answer")
	switch answer {
	case "", training.AnswerRejectOnce, training.AnswerRejectAlways:
	default:
		s.renderReview(w, r, http.StatusBadRequest, "Elige rechazar una vez o siempre en esta sesión.")
		return
	}
	if _, err := s.service(r.Context()).RejectProposal(r.Context(), id, answer); err != nil {
		s.reviewFailed(w, r, err)
		return
	}
	s.reviewDone(w, r)
}

// undoRows names, in the app's language, the kind of row a refused undo points
// at.
var undoRows = map[string]string{
	"sets":                   "una serie",
	"sessions":               "la sesión",
	"plans":                  "la rutina",
	"plan_items":             "un ejercicio de la rutina",
	"session_items":          "un ejercicio de la sesión",
	"session_feedback":       "una valoración",
	"exercise_notes":         "una nota de ejercicio",
	"exercise_groups":        "un grupo muscular",
	"volume_landmarks":       "un MEV/MRV",
	"users":                  "el descanso objetivo",
	"idempotency_keys":       "un registro de series",
	"imported_sets":          "una serie importada",
	"coach_memory":           "un recuerdo",
	"coach_memory_revisions": "un recuerdo",
	"coach_memory_relations": "una relación entre recuerdos",
	"bodyweight":             "un registro de peso corporal",
	"body_assessments":       "una medición corporal",
	"body_readings":          "una medida corporal",
	"body_estimates":         "una estimación corporal",
	"meals":                  "una comida",
	"meal_items":             "algo de una comida",
	"nutrition_goals":        "tus objetivos de nutrición",
	"foods":                  "un alimento",
	"food_aliases":           "el nombre de un alimento",
}

// undoRefusal explains why an undo was refused.
func undoRefusal(c *training.UndoConflict) string {
	row := undoRows[c.Table]
	if row == "" {
		row = "un dato"
	}
	switch c.Reason {
	case training.UndoDepended:
		return "No se puede deshacer: algo que hiciste después depende de " + row + " que quitaría."
	case training.UndoOccupied:
		return "No se puede deshacer: " + row + " que volvería ocupa ya el sitio de otra cosa que hiciste después."
	}
	return "No se puede deshacer: " + row + " cambió después."
}

// undoProposal is the person undoing an accepted proposal. It is their own
// action, so it applies at once and goes to the history.
func (s *Server) undoProposal(w http.ResponseWriter, r *http.Request) {
	id, ok := s.proposalID(w, r)
	if !ok {
		return
	}
	_, err := s.service(r.Context()).UndoProposal(r.Context(), id)
	var conflict *training.UndoConflict
	switch {
	case err == nil:
		s.reviewDone(w, r)
	case errors.As(err, &conflict):
		s.renderReview(w, r, http.StatusConflict, undoRefusal(conflict))
	case errors.Is(err, training.ErrUndone):
		s.renderReview(w, r, http.StatusConflict, "Esa propuesta ya estaba deshecha.")
	case errors.Is(err, training.ErrNotUndoable):
		s.renderReview(w, r, http.StatusConflict, "Esa propuesta no se puede deshacer.")
	default:
		s.reviewFailed(w, r, err)
	}
}

// UndoableView is a proposal the chat can offer to undo.
type UndoableView struct {
	ID      int64  `json:"id"`
	Label   string `json:"label"`
	Summary string `json:"summary"`
	When    string `json:"when"`
	UndoURL string `json:"undo_url"`
}

// undoableLimit is how many undoable proposals the chat offers at once.
const undoableLimit = 5

// undoableProposals lists, as JSON for the chat, the proposals the person can
// still undo that were accepted within the session window: newest first, at
// most undoableLimit. Undoing goes through POST /review/{id}/undo.
func (s *Server) undoableProposals(w http.ResponseWriter, r *http.Request) {
	answered, err := s.service(r.Context()).ListProposals(r.Context(), training.ProposalFilter{Limit: 100})
	if err != nil {
		s.fail(w, err)
		return
	}
	unit := s.unitOf(r.Context())
	since := s.clock().Add(-training.SessionWindow)
	out := struct {
		Proposals []UndoableView `json:"proposals"`
	}{Proposals: []UndoableView{}}
	for _, p := range answered {
		if len(out.Proposals) == undoableLimit {
			break
		}
		if !p.Undoable || p.DecidedAt.Before(since) {
			continue
		}
		v := s.proposalView(p, unit)
		out.Proposals = append(out.Proposals, UndoableView{ID: p.ID, Label: v.Label, Summary: v.Summary, When: v.When,
			UndoURL: s.base + "/review/" + strconv.FormatInt(p.ID, 10) + "/undo"})
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

// ModeOption is one choice of the approval mode selector.
type ModeOption struct {
	Value   string
	Label   string
	Details string
	Risky   bool
}

// modeOptions are the approval modes in the order the selector shows them,
// from the most to the least careful. The mode is only ever set from this page.
var modeOptions = []ModeOption{
	{training.ApprovalReviewAll, "Revisar todo", "El agente te pregunta antes de cada cambio.", false},
	{training.ApprovalAcceptExceptDelete, "Aceptar todo salvo borrar", "Aplica los cambios al momento; borrar siempre te lo pregunta.", false},
	{training.ApprovalAcceptAll, "Aceptar todo", "Aplica cualquier cambio sin preguntar, también borrar.", true},
}

func (s *Server) setApprovalMode(w http.ResponseWriter, r *http.Request) {
	mode := r.PostFormValue("mode")
	if !training.ValidApprovalMode(mode) {
		s.renderReview(w, r, http.StatusBadRequest, "Modo de aprobación inválido.")
		return
	}
	if err := s.service(r.Context()).SetApprovalMode(r.Context(), mode); err != nil {
		s.fail(w, err)
		return
	}
	s.reviewDone(w, r)
}

func (s *Server) forgetRule(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PostFormValue("rule_id"), 10, 64)
	if err != nil || id <= 0 {
		s.renderReview(w, r, http.StatusBadRequest, "No se pudo identificar la respuesta recordada.")
		return
	}
	if err := s.service(r.Context()).ForgetRule(r.Context(), id); err != nil {
		if errors.Is(err, training.ErrNotFound) {
			s.renderReview(w, r, http.StatusOK, "Esa respuesta recordada ya no existe.")
			return
		}
		s.fail(w, err)
		return
	}
	s.reviewDone(w, r)
}

// pendingProposals are the proposals waiting for an answer, shown as cards in
// the chat and counted on the link to the review page. A failed read shows
// none rather than failing the home: the review page still lists them.
func (s *Server) pendingProposals(r *http.Request) []ProposalView {
	unit := s.unitOf(r.Context())
	pending, err := s.service(r.Context()).ListProposals(r.Context(), training.ProposalFilter{Pending: true, Limit: 100})
	if err != nil {
		return nil
	}
	views := make([]ProposalView, 0, len(pending))
	for _, p := range pending {
		v := s.proposalView(p, unit)
		v.Simulation = s.planSimulation(r.Context(), p)
		views = append(views, v)
	}
	return views
}
