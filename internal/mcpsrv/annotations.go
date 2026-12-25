package mcpsrv

import (
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// serverInstructions is cross-tool guidance sent to clients on connect. ChatGPT
// only guarantees the first 512 characters count, so it must stay under that.
const serverInstructions = `Personal strength-training log. To record training call log_sets: it needs no session id, its sets may differ, and it creates today's session. Omit rpe unless the user stated it. Generate one idempotency_key per request and resend it when retrying. Call start_session first only to follow a plan. To judge progress use exercise_history and weekly_volume. Call suggest_load before proposing a weight and volume_recommendation before changing weekly sets. Weights are kilograms. For theory call list_skills.`

// toolBehavior is what a tool declares to the client. Hosts use it to decide
// when to ask the user for confirmation; it never replaces server validation.
type toolBehavior struct {
	title       string
	readOnly    bool
	destructive bool
	idempotent  bool
}

func read(title string) toolBehavior {
	return toolBehavior{title: title, readOnly: true, idempotent: true}
}

// additive tools only add or reorder data: nothing stored is lost.
func additive(title string) toolBehavior { return toolBehavior{title: title} }

// keyed tools only add data and are safe to repeat, because a repeated call with
// the same idempotency key stores nothing new.
func keyed(title string) toolBehavior { return toolBehavior{title: title, idempotent: true} }

// overwriting tools delete or replace stored data, so the previous value is
// gone, though repeating the same call changes nothing further.
func overwriting(title string) toolBehavior {
	return toolBehavior{title: title, destructive: true, idempotent: true}
}

var toolBehaviors = map[string]toolBehavior{
	"get_session":                read("Get session"),
	"preview_lb_correction":      read("Preview lb correction"),
	"list_sessions":              read("List sessions"),
	"list_plans":                 read("List plans"),
	"get_plan":                   read("Get plan"),
	"session_progress":           read("Get session progress"),
	"suggest_load":               read("Suggest next weight"),
	"performance_dropoff":        read("Analyse set drop-off"),
	"list_exercise_notes":        read("List exercise notes"),
	"list_volume_landmarks":      read("List volume landmarks"),
	"volume_recommendation":      read("Recommend weekly volume"),
	"simulate_plan":              read("Simulate plan"),
	"exercise_history":           read("Get exercise history"),
	"weekly_volume":              read("Get weekly volume"),
	"list_exercise_groups":       read("List exercise groups"),
	"volume_by_muscle":           read("Get volume by muscle"),
	"live_workout":               read("Get live workout"),
	"render_rest_timer":          read("Show rest timer"),
	"memory_search":              read("Search memory"),
	"memory_get":                 read("Get memory"),
	"memory_context":             read("Get memory context"),
	"memory_consolidate_preview": read("Preview memory merge"),
	"list_skills":                read("List skills"),
	"load_skill":                 read("Load skill"),
	"bodyweight_history":         read("Get bodyweight history"),
	"search_evidence":            read("Search evidence"),
	"get_evidence":               read("Get evidence"),

	"start_session":        additive("Start session"),
	"add_set":              additive("Add set"),
	"log_set":              additive("Log set"),
	"log_sets":             keyed("Log sets"),
	"create_plan":          additive("Create plan"),
	"move_plan_exercise":   additive("Move plan exercise"),
	"save_session_as_plan": additive("Save session as plan"),

	"update_set": overwriting("Update set"),
	// Repeating it is refused: a set is never converted twice.
	"correct_lb_sets":         overwriting("Correct sets from lb"),
	"delete_set":              overwriting("Delete set"),
	"delete_session":          overwriting("Delete session"),
	"update_plan":             overwriting("Update plan"),
	"set_plan_exercise":       overwriting("Set plan exercise"),
	"remove_plan_exercise":    overwriting("Remove plan exercise"),
	"delete_plan":             overwriting("Delete plan"),
	"add_session_exercise":    overwriting("Add session exercise"),
	"adjust_session_exercise": overwriting("Adjust session exercise"),
	"swap_session_exercise":   overwriting("Swap session exercise"),
	"remove_session_exercise": overwriting("Remove session exercise"),
	"set_exercise_note":       overwriting("Set exercise note"),
	"record_feedback":         overwriting("Record feedback"),
	"set_volume_landmarks":    overwriting("Set volume landmarks"),
	"set_exercise_group":      overwriting("Set exercise group"),
	"set_rest_target":         overwriting("Set rest target"),
	"stop_rest":               keyed("Stop rest"),
	"memory_save":             overwriting("Save memory"),
	"memory_forget":           overwriting("Forget memory"),
	"memory_judge":            overwriting("Judge memory relation"),
	"memory_confirm":          overwriting("Confirm memory"),
	"memory_consolidate":      overwriting("Merge memories"),

	"lookup_exercise":                read("Look up exercise"),
	"list_exercises_needing_mapping": read("List exercises needing mapping"),
	"save_exercise_entry":            overwriting("Save exercise library entry"),
	"set_exercise_alias":             overwriting("Set exercise alias"),
	// Food catalogue (#119).
	"search_food":    read("Search foods"),
	"get_food":       read("Get food"),
	"save_food":      overwriting("Save food"),
	"set_food_alias": overwriting("Set food alias"),

	// Meal journal (#120).
	"log_meal":              keyed("Log meal"),
	"update_meal":           overwriting("Update meal"),
	"delete_meal":           overwriting("Delete meal"),
	"get_daily_nutrition":   read("Get daily nutrition"),
	"get_nutrition_history": read("Get nutrition history"),
	"get_nutrition_goals":   read("Get nutrition goals"),
	"set_nutrition_goals":   overwriting("Set nutrition goals"),

	// One entry per day: logging a day again replaces it.
	"log_bodyweight":    overwriting("Log bodyweight"),
	"delete_bodyweight": overwriting("Delete bodyweight"),
	"set_session_notes": overwriting("Set session notes"),

	// Body measurements (#150).
	"log_body_measurements":     keyed("Log body measurements"),
	"correct_body_measurements": overwriting("Correct body measurements"),
	"body_measurement_history":  read("Get body measurement history"),
	"save_body_estimate":        overwriting("Save body estimate"),
	"delete_body_measurements":  overwriting("Delete body measurements"),

	// Periodization (#41).
	"training_status":      read("Get training status"),
	"list_blocks":          read("List blocks"),
	"get_block":            read("Get block"),
	"set_goal":             overwriting("Set goal"),
	"save_block":           overwriting("Save block"),
	"advance_block":        additive("Advance block"),
	"assign_session_block": overwriting("Assign session to block"),
	"review_microcycle":    read("Review microcycle"),
}

// addTool registers a tool with its declared behavior. A tool missing from
// toolBehaviors panics at startup, the same way mcp.AddTool treats a bad tool:
// left undeclared, the protocol defaults would call it destructive and open-world.
func addTool[In, Out any](s *mcp.Server, t *mcp.Tool, h mcp.ToolHandlerFor[In, Out]) {
	b, ok := toolBehaviors[t.Name]
	if !ok {
		panic(fmt.Sprintf("mcpsrv: tool %q has no entry in toolBehaviors", t.Name))
	}
	t.Title = b.title
	t.Annotations = &mcp.ToolAnnotations{
		ReadOnlyHint:    b.readOnly,
		DestructiveHint: &b.destructive,
		IdempotentHint:  b.idempotent,
		OpenWorldHint:   new(bool),
	}
	mcp.AddTool(s, t, h)
}
