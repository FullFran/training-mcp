package websrv_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/fullfran/training-mcp/internal/sqlitestore"
	"github.com/fullfran/training-mcp/internal/sqlitestore/sqlitestoretest"
	"github.com/fullfran/training-mcp/internal/training"
	"github.com/fullfran/training-mcp/internal/websrv"
)

// keyedServer serves one user over the database at path, so a second call with
// the same path is a restarted server and another user is a second account.
func keyedServer(t *testing.T, path string, user int64) (http.Handler, *training.Service) {
	t.Helper()
	store, err := sqlitestore.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	services := training.NewServices(store, webClock)
	service := services.ForUser(user)
	server, err := websrv.New(func(context.Context) *training.Service { return service }, services.Snapshot, webClock, base)
	if err != nil {
		t.Fatal(err)
	}
	return server.Handler(), service
}

func postKeyed(h http.Handler, key string, form url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, base+"/sets", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("HX-Request", "true")
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func storedSets(t *testing.T, service *training.Service) []training.Set {
	t.Helper()
	ctx := context.Background()
	sessions, err := service.ListSessions(ctx, training.ListFilter{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	var sets []training.Set
	for _, s := range sessions {
		session, err := service.GetSession(ctx, s.ID)
		if err != nil {
			t.Fatal(err)
		}
		sets = append(sets, session.Sets...)
	}
	return sets
}

func mustSave(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, "data-last-exercise=\"remo\"") || strings.Contains(body, `role="alert"`) {
		t.Fatalf("not a successful save: status = %d\n%s", w.Code, body)
	}
	return body
}

func TestKeyedSetPostStoresOneSetPerKey(t *testing.T) {
	form := setForm("remo", "70", "10", "8")
	for _, tc := range []struct {
		name string
		keys []string
		want int
	}{
		{"same key twice", []string{"a", "a"}, 1},
		{"two keys", []string{"a", "b"}, 2},
		{"no key twice", []string{"", ""}, 2},
		{"blank key twice", []string{"  ", "  "}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, service := keyedServer(t, sqlitestoretest.Path(t), 1)
			for _, key := range tc.keys {
				mustSave(t, postKeyed(h, key, form))
			}
			if got := len(storedSets(t, service)); got != tc.want {
				t.Fatalf("stored sets = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestKeyedSetPostDoesNotCollideAcrossUsers(t *testing.T) {
	path := sqlitestoretest.Path(t)
	first, firstService := keyedServer(t, path, 1)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`INSERT INTO users(id,created_at) VALUES (2,CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	second, secondService := keyedServer(t, path, 2)
	mustSave(t, postKeyed(first, "shared", setForm("remo", "70", "10", "8")))
	mustSave(t, postKeyed(second, "shared", setForm("remo", "70", "10", "8")))
	if a, b := len(storedSets(t, firstService)), len(storedSets(t, secondService)); a != 1 || b != 1 {
		t.Fatalf("stored sets = %d and %d, want 1 and 1", a, b)
	}
}

func TestConcurrentKeyedSetPostsStoreOneSet(t *testing.T) {
	h, service := keyedServer(t, sqlitestoretest.Path(t), 1)
	responses := make([]*httptest.ResponseRecorder, 8)
	var wg sync.WaitGroup
	for i := range responses {
		wg.Add(1)
		go func() {
			defer wg.Done()
			responses[i] = postKeyed(h, "once", setForm("remo", "70", "10", "8"))
		}()
	}
	wg.Wait()
	for _, w := range responses {
		mustSave(t, w)
	}
	if got := len(storedSets(t, service)); got != 1 {
		t.Fatalf("stored sets = %d, want 1", got)
	}
}

// The key is stored with the set, so a retry after a restart is still one set,
// until the store drops keys older than 30 days.
func TestSetKeySurvivesARestartAndExpires(t *testing.T) {
	path := sqlitestoretest.Path(t)
	form := setForm("remo", "70", "10", "8")
	before, _ := keyedServer(t, path, 1)
	mustSave(t, postKeyed(before, "old", form))

	after, service := keyedServer(t, path, 1)
	mustSave(t, postKeyed(after, "old", form))
	if got := len(storedSets(t, service)); got != 1 {
		t.Fatalf("stored sets after a restart = %d, want 1", got)
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`UPDATE idempotency_keys SET created_at=datetime('now','-31 days')`); err != nil {
		t.Fatal(err)
	}
	// Expired keys are dropped when the next one is stored.
	mustSave(t, postKeyed(after, "new", form))
	mustSave(t, postKeyed(after, "old", form))
	if got := len(storedSets(t, service)); got != 3 {
		t.Fatalf("stored sets after expiry = %d, want 3", got)
	}
}

// A person who edits the values before retrying a set that had been stored is
// told so; neither a second set nor a silent loss of the edit.
func TestSetKeyReusedWithOtherValuesSaysItWasSaved(t *testing.T) {
	h, service := keyedServer(t, sqlitestoretest.Path(t), 1)
	mustSave(t, postKeyed(h, "a", setForm("remo", "70", "10", "8")))
	w := postKeyed(h, "a", setForm("remo", "75", "10", "8"))
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, "ya estaba guardada") || !strings.Contains(w.Header().Get("HX-Trigger"), "set-already-saved") {
		t.Fatalf("status = %d, trigger = %q\n%s", w.Code, w.Header().Get("HX-Trigger"), body)
	}
	if sets := storedSets(t, service); len(sets) != 1 || sets[0].WeightKG != 70 {
		t.Fatalf("stored sets = %+v, want only the first one", sets)
	}
}

func TestKeyedSetPostValidatesLikeAnUnkeyedOne(t *testing.T) {
	for name, tc := range map[string]struct {
		key  string
		form url.Values
	}{
		"key over 128 bytes": {strings.Repeat("k", 129), setForm("remo", "70", "10", "8")},
		"rpe zero":           {"a", setForm("remo", "70", "10", "0")},
		"no exercise":        {"a", setForm(" ", "70", "10", "8")},
	} {
		t.Run(name, func(t *testing.T) {
			h, service := keyedServer(t, sqlitestoretest.Path(t), 1)
			w := postKeyed(h, tc.key, tc.form)
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Datos inválidos") {
				t.Fatalf("status = %d\n%s", w.Code, w.Body.String())
			}
			if got := len(storedSets(t, service)); got != 0 {
				t.Fatalf("stored sets = %d, want 0", got)
			}
		})
	}
}

// A keyed set is stored like an unkeyed one: warm-up mark, unit and the
// superset round of the session's plan.
func TestKeyedSetPostStoresTheSameFields(t *testing.T) {
	h, service := keyedServer(t, sqlitestoretest.Path(t), 1)
	ctx := context.Background()
	plan, err := service.CreatePlan(ctx, training.Plan{Name: "tirón", Items: []training.PlanItem{
		{Exercise: "remo", TargetSets: 3, Superset: "A"}, {Exercise: "curl", TargetSets: 3, Superset: "A"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.StartPlannedSession(ctx, "2026-08-06", plan.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = service.StartPlannedSession(ctx, webClock().Format("2006-01-02"), plan.ID); err != nil {
		t.Fatal(err)
	}
	form := setForm("Remo", "100", "10", "8")
	form.Set("weight_unit", "lb")
	form.Set("category", "warmup")
	form.Set("technique", "pausa")
	// A warm-up does not become the panel's last set, so only the store says
	// what was saved.
	postKeyed(h, "", form)
	postKeyed(h, "a", form)
	sets := storedSets(t, service)
	if len(sets) != 2 {
		t.Fatalf("stored sets = %d, want 2", len(sets))
	}
	a, b := sets[0], sets[1]
	a.ID, a.Position, b.ID, b.Position = 0, 0, 0, 0
	if a != b || b.Superset == "" {
		t.Fatalf("unkeyed %+v\nkeyed   %+v", a, b)
	}
}
