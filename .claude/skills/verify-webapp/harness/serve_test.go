package websrv_test

// Injected into internal/websrv with `go test -overlay` by launch.sh. It is not
// part of the product build: the directory starts with a dot, so go ignores it.

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fullfran/training-mcp/internal/mcpsrv"
	"github.com/fullfran/training-mcp/internal/sqlitestore"
	"github.com/fullfran/training-mcp/internal/training"
	"github.com/fullfran/training-mcp/internal/websrv"
)

// verifyBase is the instant the app believes it is at first launch.
var verifyBase = time.Date(2026, 1, 14, 10, 0, 0, 0, time.UTC)

const (
	verifySeededUser int64 = 1
	// Both accounts are users rows, so keyed writes work for them.
	verifyEmptySubject = "verify-empty"
)

func TestVerifyWebappServe(t *testing.T) {
	dir := os.Getenv("VERIFY_DIR")
	if dir == "" {
		t.Skip("VERIFY_DIR not set")
	}
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	// The clock starts at verifyBase on the first launch over a data dir and
	// keeps running across restarts, so writes after a restart sort later.
	epochFile := dir + "/epoch"
	raw, err := os.ReadFile(epochFile)
	if err != nil {
		raw = []byte(strconv.FormatInt(time.Now().UnixNano(), 10))
		must(os.WriteFile(epochFile, raw, 0o600))
	}
	nanos, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	must(err)
	clock := func() time.Time { return verifyBase.Add(time.Since(time.Unix(0, nanos))) }

	store, err := sqlitestore.Open(dir + "/verify.db")
	must(err)
	defer store.Close()
	services := training.NewServices(store, clock)
	mcp := mcpsrv.New(services.ForRequest)
	server, err := websrv.NewWithOptions(services.ForRequest, services.Snapshot, clock, "", websrv.Options{
		Apply:      mcp.Apply,
		Coach:      newFakeCoach(),
		Connectors: &fakeConnectors{callers: map[int64]bool{}},
		CSRFToken:  func(*http.Request) string { return "tok" },
	})
	must(err)

	if _, err := os.Stat(dir + "/seed.json"); err != nil {
		seed := verifySeed(t, services.ForUser(verifySeededUser), mcp)
		out, err := json.Marshal(seed)
		must(err)
		must(os.WriteFile(dir+"/seed.json", out, 0o600))
	}

	h := server.Handler()
	serve := func(user int64) net.Listener {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		must(err)
		go http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.ServeHTTP(w, r.WithContext(training.WithUser(r.Context(), user)))
		}))
		return l
	}
	emptyUser, err := store.ProvisionUser(context.Background(), verifyEmptySubject)
	must(err)
	if emptyUser == verifySeededUser {
		t.Fatal("the empty account is the seeded one")
	}
	seeded, empty := serve(verifySeededUser), serve(emptyUser)
	ready, err := json.Marshal(map[string]any{
		"seeded": "http://" + seeded.Addr().String(),
		"empty":  "http://" + empty.Addr().String(),
		"pid":    os.Getpid(),
	})
	must(err)
	must(os.WriteFile(dir+"/ready.tmp", ready, 0o600))
	must(os.Rename(dir+"/ready.tmp", dir+"/ready.json"))

	for deadline := time.Now().Add(25 * time.Minute); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if _, err := os.Stat(dir + "/stop"); err == nil {
			return
		}
	}
}

// verifySeed writes the same account on every run: dates are relative to
// verifyBase, and any failure stops the launch.
func verifySeed(t *testing.T, svc *training.Service, mcp *mcpsrv.Server) map[string]any {
	t.Helper()
	ctx := context.Background()
	must := func(err error) {
		if err != nil {
			t.Fatal("seed: ", err)
		}
	}
	day := func(ago int) string { return verifyBase.AddDate(0, 0, -ago).Format("2006-01-02") }

	must(svc.SetExerciseGroup(ctx, "press banca", "pecho"))
	plan, err := svc.CreatePlan(ctx, training.Plan{Name: "Torso A", Items: []training.PlanItem{
		{Exercise: "press banca", TargetSets: 3, RepMin: 6, RepMax: 8, TargetRPE: 8},
		{Exercise: "remo con barra agarre prono ancho", TargetSets: 3, RepMin: 8, RepMax: 12, TargetRPE: 8},
		{Exercise: "press militar mancuernas", TargetSets: 3, RepMin: 8, RepMax: 10},
	}})
	must(err)
	_, err = svc.CreatePlan(ctx, training.Plan{Name: "Pierna", Items: []training.PlanItem{{Exercise: "sentadilla", TargetSets: 4, RepMin: 5, RepMax: 8}}})
	must(err)
	for i, ago := range []int{21, 14, 9, 7, 2} {
		s, err := svc.StartPlannedSession(ctx, day(ago), plan.ID)
		must(err)
		for _, ex := range []string{"press banca", "remo con barra agarre prono ancho"} {
			for n := 0; n < 3; n++ {
				_, _, err := svc.AddSet(ctx, training.AddSetInput{SessionID: s.ID, Exercise: ex, WeightKG: 70 + float64(i)*2.5, Reps: 8 - n, RPE: 8})
				must(err)
			}
		}
	}
	today, err := svc.StartPlannedSession(ctx, day(0), plan.ID)
	must(err)
	_, _, err = svc.AddSet(ctx, training.AddSetInput{SessionID: today.ID, Exercise: "press banca", WeightKG: 82.5, Reps: 7, RPE: 8})
	must(err)

	_, err = svc.LogBodyweight(ctx, training.BodyweightInput{Date: day(1), Weight: 78.4, Unit: "kg"})
	must(err)
	body, err := svc.LogBodyMeasurements(ctx, training.BodyLogInput{Key: "verify-body", Date: day(1), NewAssessment: true,
		Sites: []training.BodySiteInput{{Kind: "circumference", Site: "chest", Unit: "cm", Values: []float64{101.5}}}})
	must(err)
	_, err = svc.SaveMemory(ctx, training.MemoryInput{Type: training.MemoryLimitation, Title: "Hombro derecho",
		Body: "Molestia al press militar por encima de 30 kg; preferir mancuernas con agarre neutro."})
	must(err)

	grams, kcal, protein := 125.0, 121.0, 12.5
	meal, err := svc.LogMeal(ctx, training.MealInput{Key: "verify-meal", Date: day(0), Type: training.MealBreakfast,
		Items: []training.MealItemInput{{Name: "Yogur griego natural sin azúcar añadido", Amount: &grams, Unit: "g",
			Values: training.Nutrients{Kcal: &kcal, Protein: &protein}, Source: "etiqueta"}}})
	must(err)

	must(svc.SetApprovalMode(ctx, training.ApprovalReviewAll))
	payload, err := json.Marshal(map[string]any{"name": "Full body propuesta", "items": []map[string]any{{"exercise": "sentadilla", "target_sets": 3}}})
	must(err)
	_, err = svc.Propose(training.WithAgentSession(ctx, coachSession), training.ProposalInput{Tool: "create_plan", ActionType: "plan.create", Payload: payload},
		func(ctx context.Context) (json.RawMessage, error) { return mcp.Apply(ctx, svc, "create_plan", payload) })
	must(err)

	return map[string]any{"today": day(0), "todaySession": today.ID, "body": body, "meal": meal.Meal.ID}
}
