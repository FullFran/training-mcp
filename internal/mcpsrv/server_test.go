package mcpsrv

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/fullfran/training-mcp/internal/httpsrv"
	"github.com/fullfran/training-mcp/internal/sqlitestore"
	"github.com/fullfran/training-mcp/internal/sqlitestore/sqlitestoretest"
	"github.com/fullfran/training-mcp/internal/training"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestServerProtocolRegistrationTypedSchemasAndCRUDFlow(t *testing.T) {
	store, err := sqlitestore.Open(sqlitestoretest.Path(t))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	s := New(only(training.NewService(store.ForUser(1), time.Now)))
	h := httptest.NewServer(httpsrv.Routes(s.Handler(), false, "secret"))
	defer h.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	transport := &mcp.StreamableClientTransport{Endpoint: h.URL + "/mcp", HTTPClient: &http.Client{Transport: bearerTransport{base: http.DefaultTransport}}}
	session, err := client.Connect(context.Background(), transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	tools, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(sortedToolNames(tools), []string{"add_session_exercise", "add_set", "adjust_session_exercise", "advance_block", "assign_session_block", "body_measurement_history", "bodyweight_history", "correct_body_measurements", "correct_lb_sets", "create_plan", "delete_body_measurements", "delete_bodyweight", "delete_meal", "delete_plan", "delete_session", "delete_set", "exercise_history", "get_block", "get_daily_nutrition", "get_evidence", "get_food", "get_nutrition_goals", "get_nutrition_history", "get_plan", "get_session", "list_blocks", "list_exercise_groups", "list_exercise_notes", "list_exercises_needing_mapping", "list_plans", "list_sessions", "list_skills", "list_volume_landmarks", "live_workout", "load_skill", "log_body_measurements", "log_bodyweight", "log_meal", "log_set", "log_sets", "lookup_exercise", "memory_confirm", "memory_consolidate", "memory_consolidate_preview", "memory_context", "memory_forget", "memory_get", "memory_judge", "memory_save", "memory_search", "move_plan_exercise", "performance_dropoff", "preview_lb_correction", "record_feedback", "remove_plan_exercise", "remove_session_exercise", "render_rest_timer", "review_microcycle", "save_block", "save_body_estimate", "save_exercise_entry", "save_food", "save_session_as_plan", "search_evidence", "search_food", "session_progress", "set_exercise_alias", "set_exercise_group", "set_exercise_note", "set_food_alias", "set_goal", "set_nutrition_goals", "set_plan_exercise", "set_rest_target", "set_session_notes", "set_volume_landmarks", "simulate_plan", "start_session", "stop_rest", "suggest_load", "swap_session_exercise", "training_status", "update_meal", "update_plan", "update_set", "volume_by_muscle", "volume_recommendation", "weekly_volume"}) {
		t.Fatalf("tools=%v", toolNames(tools))
	}
	for _, tool := range tools.Tools {
		if tool.InputSchema == nil {
			t.Fatalf("tool %q has no typed input schema", tool.Name)
		}
	}
	start := call(t, session, "start_session", map[string]any{"date": "2026-08-06"})
	var started SessionOut
	decode(t, start, &started)
	add := call(t, session, "add_set", map[string]any{"session_id": started.Session.ID, "exercise": " Bench ", "weight_kg": 80, "reps": 5, "rpe": 8})
	var added SetOut
	decode(t, add, &added)
	if added.Set.Exercise != "bench" || added.TotalSI != added.Set.SI || added.TotalSI != 1 {
		t.Fatalf("add=%#v", added)
	}
	add2 := call(t, session, "add_set", map[string]any{"session_id": started.Session.ID, "exercise": "row", "weight_kg": 50, "reps": 5, "rpe": 10})
	var added2 SetOut
	decode(t, add2, &added2)
	if added2.TotalSI != 2.4 {
		t.Fatalf("second add total=%v", added2.TotalSI)
	}
	updated := call(t, session, "update_set", map[string]any{"set_id": added.Set.ID, "rpe": 2})
	var corrected SetOut
	decode(t, updated, &corrected)
	if corrected.Set.SI != 0 || corrected.TotalSI != 1.4 {
		t.Fatalf("update=%#v", corrected)
	}
	got := call(t, session, "get_session", map[string]any{"session_id": started.Session.ID})
	var retrieved SessionOut
	decode(t, got, &retrieved)
	if len(retrieved.Session.Sets) != 2 || retrieved.Session.TotalSI != 1.4 {
		t.Fatalf("get=%#v", retrieved)
	}
	deleted := call(t, session, "delete_set", map[string]any{"set_id": added.Set.ID})
	var removed DeleteOut
	decode(t, deleted, &removed)
	if removed.Remaining != 1 || removed.TotalSI != 1.4 {
		t.Fatalf("delete=%#v", removed)
	}
	listed := call(t, session, "list_sessions", map[string]any{})
	var summaries ListOut
	decode(t, listed, &summaries)
	if len(summaries.Sessions) != 1 || summaries.Sessions[0].SetCount != 1 || summaries.Sessions[0].TotalSI != 1.4 {
		t.Fatalf("list=%#v", summaries)
	}
	// Invalid input comes back as a tool error the model can read and correct.
	rejected := call(t, session, "update_set", map[string]any{"set_id": added2.Set.ID, "rpe": 99})
	if !rejected.IsError {
		t.Fatal("update_set accepted RPE outside its declared range")
	}
	stored, err := store.ForUser(1).GetSession(context.Background(), started.Session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.TotalSI != 1.4 {
		t.Fatalf("rejected update changed the stored total SI: %v", stored.TotalSI)
	}
}

func TestServerToolsDeclareHowTheyBehave(t *testing.T) {
	session := mustConnect(t, New(only(training.NewService(testStore{}, nil))).Handler())
	result, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	readOnly := map[string]bool{
		"get_session": true, "list_sessions": true, "list_plans": true, "get_plan": true,
		"session_progress": true, "suggest_load": true, "performance_dropoff": true, "list_exercise_notes": true,
		"list_volume_landmarks": true, "volume_recommendation": true, "exercise_history": true,
		"weekly_volume": true, "list_exercise_groups": true, "volume_by_muscle": true,
		"live_workout": true, "render_rest_timer": true, "simulate_plan": true, "preview_lb_correction": true, "memory_search": true, "memory_get": true, "memory_context": true, "memory_consolidate_preview": true,
		"list_skills": true, "load_skill": true,
		"search_food": true, "get_food": true,
		"get_daily_nutrition": true, "get_nutrition_history": true, "get_nutrition_goals": true,
		"lookup_exercise": true, "list_exercises_needing_mapping": true,
		"bodyweight_history": true, "body_measurement_history": true,
		"search_evidence": true, "get_evidence": true,
		"training_status": true, "list_blocks": true, "get_block": true,
		"review_microcycle": true,
	}
	additive := map[string]bool{
		"start_session": true, "add_set": true, "log_set": true, "create_plan": true,
		"move_plan_exercise": true, "save_session_as_plan": true,
		"advance_block": true,
	}
	nonDestructive := func(name string) bool {
		return additive[name] || name == "log_sets" || name == "stop_rest" || name == "log_body_measurements" || name == "log_meal"
	}
	if len(result.Tools) != 88 {
		t.Fatalf("got %d tools, want 88", len(result.Tools))
	}
	for _, tool := range result.Tools {
		a := tool.Annotations
		if a == nil {
			t.Errorf("%s has no annotations", tool.Name)
			continue
		}
		if tool.Title == "" {
			t.Errorf("%s has no title", tool.Name)
		}
		if a.ReadOnlyHint != readOnly[tool.Name] {
			t.Errorf("%s readOnlyHint=%v", tool.Name, a.ReadOnlyHint)
		}
		wantDestructive := !readOnly[tool.Name] && !nonDestructive(tool.Name)
		if a.DestructiveHint == nil || *a.DestructiveHint != wantDestructive {
			t.Errorf("%s destructiveHint=%v, want %v", tool.Name, a.DestructiveHint, wantDestructive)
		}
		if a.OpenWorldHint == nil || *a.OpenWorldHint {
			t.Errorf("%s openWorldHint=%v, want false", tool.Name, a.OpenWorldHint)
		}
		if a.IdempotentHint != !additive[tool.Name] {
			t.Errorf("%s idempotentHint=%v", tool.Name, a.IdempotentHint)
		}
	}
}

func rawMCP(t *testing.T, url, method, host string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"raw","version":"1"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if host != "" {
		req.Host = host
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestStatelessServerIssuesNoSessions(t *testing.T) {
	server := httptest.NewServer(New(only(training.NewService(testStore{}, nil))).Handler())
	defer server.Close()
	initialized := rawMCP(t, server.URL, http.MethodPost, "")
	if initialized.StatusCode != http.StatusOK {
		t.Fatalf("initialize status = %d", initialized.StatusCode)
	}
	if id := initialized.Header.Get("Mcp-Session-Id"); id != "" {
		t.Fatalf("stateless server issued session id %q", id)
	}
	if got := rawMCP(t, server.URL, http.MethodDelete, "").StatusCode; got != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE status = %d, want 405", got)
	}
}

func TestLoopbackConnectionRejectsAForeignHost(t *testing.T) {
	server := httptest.NewServer(New(only(training.NewService(testStore{}, nil))).Handler())
	defer server.Close()
	if got := rawMCP(t, server.URL, http.MethodPost, "training.example.com").StatusCode; got != http.StatusForbidden {
		t.Fatalf("foreign Host over loopback status = %d, want 403", got)
	}
	if got := rawMCP(t, server.URL, http.MethodPost, "localhost").StatusCode; got != http.StatusOK {
		t.Fatalf("localhost Host over loopback status = %d, want 200", got)
	}
}

func TestServerInstructionsLeadWithTheLoggingPath(t *testing.T) {
	session := mustConnect(t, New(only(training.NewService(testStore{}, nil))).Handler())
	got := session.InitializeResult().Instructions
	if !strings.Contains(got, "log_set") {
		t.Fatalf("instructions do not name log_set: %q", got)
	}
	if len(got) > 512 {
		t.Fatalf("instructions are %d characters; only the first 512 are guaranteed to count", len(got))
	}
}

func TestServerToolsDescribeTheirInputsAndValidationContract(t *testing.T) {
	session := mustConnect(t, New(only(training.NewService(testStore{}, time.Now))).Handler())
	result, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name        string
		description string
		required    []string
		properties  map[string]map[string]any
		minProps    float64
	}{
		{
			name:        "start_session",
			description: "Start a training session on an optional date, optionally following a plan. Omit date to use the server's current local date. Inside an active block, a session from a routine that lands in a microcycle with modifiers gets them applied to its own copy of the routine (never the routine): sets + sets_delta kept within 1-20, target RPE + effort_delta kept within 1-10 only where one is set; block_modifiers shows the base, the delta and the result with the block and microcycle." + pendingNote,
			properties: map[string]map[string]any{
				"date": {"description": "Training date in exact YYYY-MM-DD format.", "pattern": `^\d{4}-\d{2}-\d{2}$`},
			},
		},
		{
			name:        "add_set",
			description: "Add a set to an existing training session and return the set plus the session's recalculated total SI." + pendingNote,
			required:    []string{"session_id", "exercise", "weight_kg", "reps", "rpe"},
			properties: map[string]map[string]any{
				"session_id": {"description": "Positive ID of the existing training session.", "minimum": float64(1)},
				"exercise":   {"description": "Non-empty exercise name; it is trimmed and lowercased before storage.", "pattern": `.*\S.*`},
				"weight_kg":  {"description": "Weight in kilograms; must be strictly positive.", "exclusiveMinimum": float64(0)},
				"reps":       {"description": "Repetition count; must be strictly positive.", "minimum": float64(1)},
				"rpe":        {"description": "Numeric rate of perceived exertion from 1 through 10; determines the set's SI.", "minimum": float64(1), "maximum": float64(10)},
			},
		},
		{
			name:        "update_set",
			description: "Update one or more fields of an existing set. Omitted fields remain unchanged; RPE changes recalculate SI. Set category to 'warmup' when the user says a logged set was a warm-up, or to 'working' to undo that." + pendingNote,
			required:    []string{"set_id"},
			minProps:    2,
			properties: map[string]map[string]any{
				"set_id":    {"description": "Positive ID of the existing set to update.", "minimum": float64(1)},
				"exercise":  {"description": "Non-empty replacement exercise name; it is trimmed and lowercased before storage.", "type": "string", "pattern": `.*\S.*`},
				"weight_kg": {"description": "Replacement weight in kilograms; must be strictly positive.", "type": "number", "exclusiveMinimum": float64(0)},
				"reps":      {"description": "Replacement repetition count; must be strictly positive.", "type": "integer", "minimum": float64(1)},
				"rpe":       {"description": "Replacement numeric RPE from 1 through 10; recalculates the set's SI.", "type": "number", "minimum": float64(1), "maximum": float64(10)},
			},
		},
		{
			name:        "delete_set",
			description: "Permanently delete an existing set and compact the remaining set positions to a dense sequence." + pendingNote,
			required:    []string{"set_id"},
			properties: map[string]map[string]any{
				"set_id": {"description": "Positive ID of the existing set to delete.", "minimum": float64(1)},
			},
		},
		{
			name:        "get_session",
			description: "Get an existing training session with its ordered sets and total SI.",
			required:    []string{"session_id"},
			properties: map[string]map[string]any{
				"session_id": {"description": "Positive ID of the existing training session to retrieve.", "minimum": float64(1)},
			},
		},
		{
			name:        "list_sessions",
			description: "List training sessions newest first, optionally filtered by inclusive date bounds. From must not be after to.",
			properties: map[string]map[string]any{
				"limit": {"description": "Maximum sessions to return; defaults to 20 and accepts 1 through 100.", "default": float64(20), "minimum": float64(1), "maximum": float64(100)},
				"from":  {"description": "Inclusive earliest training date in exact YYYY-MM-DD format.", "pattern": `^\d{4}-\d{2}-\d{2}$`},
				"to":    {"description": "Inclusive latest training date in exact YYYY-MM-DD format.", "pattern": `^\d{4}-\d{2}-\d{2}$`},
			},
		},
	}

	toolsByName := make(map[string]*mcp.Tool, len(result.Tools))
	for _, tool := range result.Tools {
		toolsByName[tool.Name] = tool
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tool := toolsByName[tt.name]
			if tool == nil {
				t.Fatalf("tool %q is not registered", tt.name)
			}
			if tool.Description != tt.description {
				t.Fatalf("description = %q, want %q", tool.Description, tt.description)
			}
			schema := schemaMap(t, tool.InputSchema)
			if got := stringSlice(schema["required"]); !reflect.DeepEqual(got, tt.required) {
				t.Fatalf("required = %v, want %v", got, tt.required)
			}
			if tt.minProps > 0 && schema["minProperties"] != tt.minProps {
				t.Fatalf("minProperties = %v, want %v", schema["minProperties"], tt.minProps)
			}
			properties, ok := schema["properties"].(map[string]any)
			if !ok {
				t.Fatalf("properties = %#v", schema["properties"])
			}
			for property, expected := range tt.properties {
				actual, ok := properties[property].(map[string]any)
				if !ok {
					t.Fatalf("property %q = %#v", property, properties[property])
				}
				for keyword, want := range expected {
					if actual[keyword] != want {
						t.Errorf("property %q %s = %#v, want %#v", property, keyword, actual[keyword], want)
					}
				}
			}
		})
	}
}

func TestListSessionsRejectsInvertedDateRangeThroughMCP(t *testing.T) {
	session := mustConnect(t, New(only(training.NewService(testStore{}, time.Now))).Handler())
	result := call(t, session, "list_sessions", map[string]any{
		"from": "2026-08-07",
		"to":   "2026-08-06",
	})
	message := stringContent(result)

	if !result.IsError {
		t.Fatalf("result IsError = false, want true: %#v", result)
	}
	if !strings.Contains(message, "from must not be after to") {
		t.Fatalf("error message = %q, want date range guidance", message)
	}
	if strings.Contains(strings.ToLower(message), "sql") || strings.Contains(message, "internal tool error") {
		t.Fatalf("error message exposes internal details: %q", message)
	}
}

func TestListSessionsSerializesEmptyResultsAsArray(t *testing.T) {
	session := mustConnect(t, New(only(training.NewService(testStore{}, time.Now))).Handler())
	result := call(t, session, "list_sessions", map[string]any{})

	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"sessions":[]}` {
		t.Fatalf("MCP output = %s, want empty sessions array", data)
	}
}

func TestUnexpectedStartSessionErrorUsesGenericMCPError(t *testing.T) {
	s := New(only(training.NewService(errorStore{}, time.Now)))
	result := call(t, mustConnect(t, s.Handler()), "start_session", map[string]any{"date": "2026-08-06"})
	if !result.IsError || stringContent(result) != "internal tool error" {
		t.Fatalf("result=%#v content=%q", result, stringContent(result))
	}
}

func TestServerSerializesNormalizedSIValuesAndTotal(t *testing.T) {
	store, err := sqlitestore.Open(sqlitestoretest.Path(t))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	session := mustConnect(t, New(only(training.NewService(store.ForUser(1), time.Now))).Handler())
	startedResult := call(t, session, "start_session", map[string]any{"date": "2026-08-06"})
	var started SessionOut
	decode(t, startedResult, &started)

	var result *mcp.CallToolResult
	for i, rpe := range []float64{9, 9, 10} {
		result = call(t, session, "add_set", map[string]any{
			"session_id": started.Session.ID,
			"exercise":   "press",
			"weight_kg":  50,
			"reps":       5,
			"rpe":        rpe,
		})
		if i == 0 {
			var first SetOut
			decode(t, result, &first)
			if first.Set.SI != 1.2 || first.TotalSI != 1.2 {
				t.Fatalf("first MCP result = %#v, want SI and total 1.2", first)
			}
		}
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("3.8000000000000003")) {
		t.Fatalf("MCP output contains floating-point artifact: %s", data)
	}
	if !bytes.Contains(data, []byte(`"si":1.4`)) || !bytes.Contains(data, []byte(`"total_si":3.8`)) {
		t.Fatalf("MCP output = %s, want SI 1.4 and total 3.8", data)
	}
}

// only answers every request with one service.
func only(service *training.Service) training.ServiceFor {
	return func(context.Context) *training.Service { return service }
}

// testStore accepts every proposal at once and records nothing.
type testStore struct{ acceptAllProposals }

type errorStore struct{ testStore }

func (errorStore) Start(context.Context, training.Session) (training.Session, error) {
	return training.Session{}, context.DeadlineExceeded
}

func (testStore) Start(context.Context, training.Session) (training.Session, error) {
	return training.Session{}, nil
}
func (testStore) LogSets(context.Context, training.LogSetsRecord) (training.LogSetsResult, error) {
	return training.LogSetsResult{}, nil
}
func (testStore) AddSet(context.Context, training.AddSetInput) (training.Set, float64, error) {
	return training.Set{}, 0, nil
}
func (testStore) UpdateSet(context.Context, int64, training.SetPatch) (training.Set, float64, error) {
	return training.Set{}, 0, nil
}
func (testStore) DeleteSet(context.Context, int64) (int64, float64, int, error) { return 0, 0, 0, nil }
func (testStore) GetSession(context.Context, int64) (training.Session, error) {
	return training.Session{}, nil
}
func (testStore) ListSessions(context.Context, training.ListFilter) ([]training.SessionSummary, error) {
	return nil, nil
}
func (testStore) RecentExercises(context.Context, int) ([]training.ExerciseMemory, error) {
	return nil, nil
}

type bearerTransport struct{ base http.RoundTripper }

func (t bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer secret")
	return t.base.RoundTrip(r)
}

func toolNames(result *mcp.ListToolsResult) []string {
	names := make([]string, 0, len(result.Tools))
	for _, tool := range result.Tools {
		names = append(names, tool.Name)
	}
	return names
}

func sortedToolNames(result *mcp.ListToolsResult) []string {
	names := toolNames(result)
	sort.Strings(names)
	return names
}
func call(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	return result
}
func decode(t *testing.T, result *mcp.CallToolResult, out any) {
	t.Helper()
	if result.IsError {
		t.Fatalf("tool error: %q", stringContent(result))
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatal(err)
	}
}
func stringContent(result *mcp.CallToolResult) string {
	if len(result.Content) == 0 {
		return ""
	}
	if text, ok := result.Content[0].(*mcp.TextContent); ok {
		return text.Text
	}
	return ""
}

func schemaMap(t *testing.T, schema any) map[string]any {
	t.Helper()
	data, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func stringSlice(value any) []string {
	values, ok := value.([]any)
	if !ok {
		return nil
	}
	result := make([]string, 0, len(values))
	for _, value := range values {
		result = append(result, value.(string))
	}
	return result
}

func mustConnect(t *testing.T, handler http.Handler) *mcp.ClientSession {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := mcp.NewClient(&mcp.Implementation{Name: "error-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: server.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return session
}

func (testStore) SetExerciseGroup(context.Context, training.ExerciseGroup) error { return nil }
func (testStore) ExerciseGroups(context.Context) ([]training.ExerciseGroup, error) {
	return nil, nil
}
func (testStore) VolumeByGroup(context.Context, training.ListFilter) ([]training.GroupVolume, error) {
	return nil, nil
}

func (testStore) DeleteSession(context.Context, int64) (int, error) { return 0, nil }
func (testStore) LastSetAt(context.Context, int64) (int64, time.Time, error) {
	return 0, time.Time{}, training.ErrNotFound
}
func (testStore) ClaimWorkoutSummary(context.Context, int64, time.Time) (bool, error) {
	return false, training.ErrNotFound
}
func (testStore) RestTarget(context.Context) (int, error)      { return 0, nil }
func (testStore) SetRestTarget(context.Context, int) error     { return nil }
func (testStore) RecordRest(context.Context, int64, int) error { return nil }
func (testStore) WeightUnit(context.Context) (string, error)   { return "", nil }
func (testStore) SetWeightUnit(context.Context, string) error  { return nil }
func (testStore) LbSets(context.Context, training.LbScope) ([]training.LbSet, error) {
	return nil, nil
}
func (testStore) CorrectLbSets(context.Context, []training.LbSet, time.Time) error { return nil }
func (testStore) ExerciseHistory(context.Context, string, int) (training.ExerciseHistory, error) {
	return training.ExerciseHistory{}, nil
}
func (testStore) WeeklyVolume(context.Context, training.ListFilter) ([]training.WeeklyVolume, error) {
	return nil, nil
}

func (testStore) CreatePlan(_ context.Context, p training.Plan) (training.Plan, error) {
	p.ID = 1
	return p, nil
}
func (testStore) ListPlans(context.Context) ([]training.Plan, error) { return nil, nil }
func (testStore) GetPlan(context.Context, int64) (training.Plan, error) {
	return training.Plan{}, nil
}
func (testStore) DeletePlan(context.Context, int64) error { return nil }
func (testStore) SessionProgress(context.Context, int64) ([]training.PlanProgress, error) {
	return nil, nil
}

func (testStore) SetSessionItem(context.Context, int64, training.PlanItem) error { return nil }
func (testStore) PatchSessionItem(context.Context, int64, string, training.SessionItemPatch) error {
	return nil
}
func (testStore) SwapSessionItem(context.Context, int64, string, string) error { return nil }
func (testStore) RemoveSessionItem(context.Context, int64, string) error       { return nil }

func (testStore) SetFeedback(context.Context, int64, training.Feedback) error { return nil }
func (testStore) SessionFeedback(context.Context, int64) ([]training.Feedback, error) {
	return nil, nil
}
func (testStore) LatestFeedback(context.Context) (map[string]training.Feedback, error) {
	return nil, nil
}

func (testStore) SetExerciseNote(context.Context, training.ExerciseNote) error { return nil }
func (testStore) ExerciseNotes(context.Context) ([]training.ExerciseNote, error) {
	return nil, nil
}
func (testStore) SupersetFor(context.Context, int64, string) (string, error) { return "", nil }

func (testStore) UpdatePlan(context.Context, int64, training.PlanPatch) error { return nil }

func (testStore) SetPlanItem(context.Context, int64, training.PlanItem) error { return nil }
func (testStore) RemovePlanItem(context.Context, int64, string) error         { return nil }
func (testStore) MovePlanItem(context.Context, int64, string, int) error      { return nil }

func (testStore) RecentFeedback(context.Context, int) (map[string][]training.Feedback, error) {
	return nil, nil
}
func (testStore) SetLandmarks(context.Context, training.Landmarks) error { return nil }
func (testStore) AllLandmarks(context.Context) (map[string]training.Landmarks, error) {
	return nil, nil
}

// acceptAllProposals is a ProposalStore with accept-all on and no memory.
type acceptAllProposals struct{}

func (acceptAllProposals) CreateProposal(_ context.Context, p training.Proposal) (training.Proposal, error) {
	p.ID = 1
	return p, nil
}
func (acceptAllProposals) GetProposal(context.Context, int64) (training.Proposal, error) {
	return training.Proposal{}, training.ErrNotFound
}
func (acceptAllProposals) ListProposals(context.Context, training.ProposalFilter) ([]training.Proposal, error) {
	return nil, nil
}
func (acceptAllProposals) ClaimProposal(context.Context, int64) error { return nil }
func (acceptAllProposals) FinishProposal(_ context.Context, id int64, out training.ProposalOutcome) (training.Proposal, error) {
	return training.Proposal{ID: id, Status: out.Status, DecidedBy: out.DecidedBy, Result: out.Result, Error: out.Error}, nil
}
func (acceptAllProposals) RejectProposal(context.Context, int64, string, time.Time) (training.Proposal, error) {
	return training.Proposal{}, training.ErrNotFound
}
func (acceptAllProposals) Permissions(context.Context) (training.Permissions, error) {
	return training.Permissions{Mode: training.ApprovalAcceptAll}, nil
}
func (acceptAllProposals) SetAcceptAll(context.Context, bool) error      { return nil }
func (acceptAllProposals) SetApprovalMode(context.Context, string) error { return nil }
func (acceptAllProposals) AddRule(context.Context, training.AnswerRule) (int64, error) {
	return 0, nil
}
func (acceptAllProposals) ForgetRule(context.Context, int64) (training.AnswerRule, error) {
	return training.AnswerRule{}, training.ErrNotFound
}
func (acceptAllProposals) RecordDecision(context.Context, training.DecisionRecord) (int64, error) {
	return 1, nil
}
func (acceptAllProposals) Decisions(context.Context, int) ([]training.DecisionRecord, error) {
	return nil, nil
}

func (testStore) SaveMemory(_ context.Context, m training.Memory, _ *bool) (training.MemorySaved, error) {
	return training.MemorySaved{Memory: m}, nil
}
func (testStore) GetMemory(context.Context, int64) (training.Memory, error) {
	return training.Memory{}, nil
}
func (testStore) ListMemory(context.Context, training.MemoryQuery) ([]training.Memory, error) {
	return []training.Memory{}, nil
}
func (testStore) MemoryHistory(context.Context, int64) ([]training.MemoryRevision, error) {
	return []training.MemoryRevision{}, nil
}
func (testStore) UpdateMemory(context.Context, int64, training.MemoryPatch) (training.Memory, error) {
	return training.Memory{}, nil
}
func (testStore) ConfirmMemory(context.Context, int64, time.Time) (training.Memory, error) {
	return training.Memory{}, nil
}
func (testStore) ForgetMemory(context.Context, int64, string, time.Time) (training.Memory, error) {
	return training.Memory{}, nil
}
func (testStore) DeleteMemory(context.Context, int64) (training.Memory, error) {
	return training.Memory{}, nil
}
func (testStore) DeleteAllMemory(context.Context) (int, error) { return 0, nil }
func (testStore) JudgeMemory(context.Context, int64, string, string, time.Time) (training.MemoryRelation, error) {
	return training.MemoryRelation{}, nil
}
func (testStore) ListMemoryConflicts(context.Context) ([]training.MemoryConflict, error) {
	return []training.MemoryConflict{}, nil
}
func (testStore) ResolveMemoryConflict(context.Context, int64, string, time.Time) error { return nil }
func (testStore) ConsolidateMemory(_ context.Context, c training.MemoryConsolidation) (training.Memory, error) {
	return c.Survivor, nil
}
