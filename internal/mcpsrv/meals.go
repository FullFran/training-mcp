package mcpsrv

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/fullfran/training-mcp/internal/training"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The meal journal tools (#120): three writes to a meal, one to the targets,
// and three reads.
const (
	mealLogAction        = "meal.log"
	mealUpdateAction     = "meal.update"
	mealItemRemoveAction = "meal.item.remove"
	mealDeleteAction     = "meal.delete"
	goalsSetAction       = "nutrition.goals.set"
	goalsRemoveAction    = "nutrition.goals.remove"
)

// MealItemInput is one thing eaten, as the person gave it.
type MealItemInput struct {
	FoodID            string   `json:"food_id,omitempty" jsonschema:"Catalogue food from search_food, such as usda:168878 or own:3: it gives the name and values. Leave it out for something not in the catalogue."`
	Name              string   `json:"name,omitempty" jsonschema:"What it was, in the person's words. Only without food_id."`
	Amount            *float64 `json:"amount,omitempty" jsonschema:"How much, as the person said it. Leave amount and unit out when they do not know: never guess grams."`
	Unit              string   `json:"unit,omitempty" jsonschema:"With food_id: g, ml or the exact name of one of its portions. Without it: g, ml or a word such as plato."`
	Kcal              *float64 `json:"kcal,omitempty" jsonschema:"Only without food_id: energy of the whole amount eaten, from a source the person gives. Leave out what is not known: missing is not zero."`
	Protein           *float64 `json:"protein_g,omitempty" jsonschema:"Only without food_id: protein in the whole amount, in grams."`
	Carbs             *float64 `json:"carbs_g,omitempty" jsonschema:"Only without food_id: carbohydrate in the whole amount, in grams."`
	Fat               *float64 `json:"fat_g,omitempty" jsonschema:"Only without food_id: fat in the whole amount, in grams."`
	Fiber             *float64 `json:"fiber_g,omitempty" jsonschema:"Only without food_id: fiber in the whole amount, in grams."`
	CarbsIncludeFiber bool     `json:"carbs_include_fiber,omitempty" jsonschema:"Only without food_id: true when carbs_g counts the fiber, as in US labels."`
	Source            string   `json:"source,omitempty" jsonschema:"Where the values come from, such as 'carta' or 'etiqueta'. Required with any value, only without food_id."`
	Approximate       bool     `json:"approximate,omitempty" jsonschema:"True when the person gave the amount or values as an estimate ('unos 150 g')."`
}

func (in MealItemInput) domain() training.MealItemInput {
	return training.MealItemInput{FoodID: in.FoodID, Name: in.Name, Amount: in.Amount, Unit: in.Unit, CarbsIncludeFiber: in.CarbsIncludeFiber, Source: in.Source, Approximate: in.Approximate,
		Values: training.Nutrients{Kcal: in.Kcal, Protein: in.Protein, Carbs: in.Carbs, Fat: in.Fat, Fiber: in.Fiber}}
}

func mealItemInputs(in []MealItemInput) []training.MealItemInput {
	out := make([]training.MealItemInput, 0, len(in))
	for _, it := range in {
		out = append(out, it.domain())
	}
	return out
}

type LogMealInput struct {
	IdempotencyKey string          `json:"idempotency_key" jsonschema:"A unique value you generate once for this meal, such as a UUID. Send the exact same value if you retry after an error or timeout, so nothing is logged twice. Never reuse it for another meal."`
	Date           string          `json:"date,omitempty" jsonschema:"Local day it was eaten, YYYY-MM-DD. Omit for today."`
	Time           string          `json:"time,omitempty" jsonschema:"Local time, HH:MM, only if the person said it."`
	Type           string          `json:"type,omitempty" jsonschema:"Only if the person said it or it is plain: breakfast (desayuno), lunch (comida), dinner (cena) or snack (almuerzo, merienda, picoteo)."`
	Note           string          `json:"note,omitempty" jsonschema:"Other context the person gave; at most 500 characters."`
	Items          []MealItemInput `json:"items" jsonschema:"Everything in the meal, one item each, in one call."`
	// DateAssumed and Resolved are set by resolve, never by the caller: they are
	// not in the schema.
	DateAssumed bool                `json:"date_assumed,omitempty"`
	Resolved    []training.MealItem `json:"resolved,omitempty"`
}

func (in LogMealInput) idempotencyKeyed() bool { return in.IdempotencyKey != "" }

// resolve fixes the day it was said and the values of each item, so what the
// person approves is what is stored.
func (in *LogMealInput) resolve(ctx context.Context, svc *training.Service) (err error) {
	in.DateAssumed = in.Date == ""
	if in.DateAssumed {
		in.Date = svc.Today()
	}
	in.Resolved, err = svc.ResolveMealItems(ctx, mealItemInputs(in.Items))
	return err
}

type MealOut struct {
	Meal     *training.Meal `json:"meal,omitempty"`
	Replayed bool           `json:"replayed,omitempty" jsonschema:"True when this idempotency_key had already done it: nothing new was written."`
	Deleted  bool           `json:"deleted,omitempty" jsonschema:"True when this retry's meal has been deleted since: it is not logged now. Tell the person."`
	// Day is the meal's day after the write.
	Day *training.NutritionDay `json:"day,omitempty" jsonschema:"The totals of the meal's day after this, only once accepted."`
}
type LogMealOut struct {
	MealOut
	ProposalRef
}
type UpdateMealOut struct {
	MealOut
	ProposalRef
}

type MealItemChangeInput struct {
	ItemID int64 `json:"item_id" jsonschema:"The item to replace, from the meal."`
	MealItemInput
}
type UpdateMealInput struct {
	IdempotencyKey string                `json:"idempotency_key" jsonschema:"A unique value you generate once for this change. Send the exact same value if you retry it."`
	MealID         int64                 `json:"meal_id" jsonschema:"The meal, from get_daily_nutrition or log_meal."`
	Date           *string               `json:"date,omitempty" jsonschema:"New local day, YYYY-MM-DD."`
	Time           *string               `json:"time,omitempty" jsonschema:"New local time, HH:MM; empty clears it."`
	Type           *string               `json:"type,omitempty" jsonschema:"New type: breakfast, lunch, dinner or snack; empty clears it."`
	Note           *string               `json:"note,omitempty" jsonschema:"New note, replacing the one there; empty clears it."`
	ChangeItems    []MealItemChangeInput `json:"change_items,omitempty" jsonschema:"Items to replace. Each is replaced whole: send its food_id or name again with the right amount."`
	AddItems       []MealItemInput       `json:"add_items,omitempty" jsonschema:"Items to add to the meal."`
	RemoveItems    []int64               `json:"remove_items,omitempty" jsonschema:"item_id of the items to take out."`
	// Resolved, Seen, OnDate and Was are set by resolve, never by the caller:
	// they are not in the schema. OnDate and Was (item names by id) tell the
	// person what the change is about.
	Resolved []training.MealItem `json:"resolved,omitempty"`
	Seen     string              `json:"seen,omitempty"`
	OnDate   string              `json:"on_date,omitempty"`
	Was      map[string]string   `json:"was,omitempty"`
}

func (in UpdateMealInput) idempotencyKeyed() bool { return in.IdempotencyKey != "" }

func (in UpdateMealInput) domain() training.MealUpdate {
	out := training.MealUpdate{Key: in.IdempotencyKey, ID: in.MealID, Date: in.Date, Time: in.Time, Type: in.Type, Note: in.Note,
		AddItems: mealItemInputs(in.AddItems), RemoveItems: in.RemoveItems, Resolved: in.Resolved, Seen: in.Seen}
	for _, it := range in.ChangeItems {
		out.ChangeItems = append(out.ChangeItems, training.MealItemChange{ItemID: it.ItemID, MealItemInput: it.MealItemInput.domain()})
	}
	return out
}

// resolve fixes the items' values, and ties the change to the parts of the
// meal it touches as they are now: approving it later never overwrites a newer
// change to them.
func (in *UpdateMealInput) resolve(ctx context.Context, svc *training.Service) error {
	m, err := svc.Meal(ctx, in.MealID)
	if err != nil {
		return err
	}
	u := in.domain()
	in.Seen, in.OnDate, in.Was = u.VersionIn(m), m.Date, map[string]string{}
	touched := slices.Clone(in.RemoveItems)
	for _, it := range in.ChangeItems {
		touched = append(touched, it.ItemID)
	}
	for _, it := range m.Items {
		if slices.Contains(touched, it.ID) {
			in.Was[strconv.FormatInt(it.ID, 10)] = it.Name
		}
	}
	in.Resolved, err = svc.ResolveMealItems(ctx, u.Inputs())
	return err
}

type DeleteMealInput struct {
	MealID int64 `json:"meal_id" jsonschema:"The meal, from get_daily_nutrition."`
	// OnDate, Was and Seen are set by resolve, never by the caller, so the person
	// sees what would go and nothing else does: they are not in the schema.
	OnDate string   `json:"on_date,omitempty"`
	Was    []string `json:"was,omitempty"`
	Seen   string   `json:"seen,omitempty"`
}

func (in *DeleteMealInput) resolve(ctx context.Context, svc *training.Service) error {
	m, err := svc.Meal(ctx, in.MealID)
	if err != nil {
		return err
	}
	in.OnDate, in.Was, in.Seen = m.Date, nil, m.WholeVersion()
	for _, it := range m.Items {
		in.Was = append(in.Was, it.Name)
	}
	return nil
}

type DeleteMealOut struct {
	MealID int64 `json:"meal_id,omitempty"`
	ProposalRef
}
type GetDailyNutritionInput struct {
	Date string `json:"date,omitempty" jsonschema:"Local day, YYYY-MM-DD. Omit for today."`
}
type GetDailyNutritionOut struct {
	training.NutritionDetail
}
type GetNutritionHistoryInput struct {
	From string `json:"from,omitempty" jsonschema:"First local day, YYYY-MM-DD. Default 6 days before to."`
	To   string `json:"to,omitempty" jsonschema:"Last local day, YYYY-MM-DD. Default today. At most 92 days in all."`
}
type GetNutritionHistoryOut struct {
	training.NutritionHistory
}
type GetNutritionGoalsInput struct{}
type GetNutritionGoalsOut struct {
	Targets *training.NutritionGoals `json:"targets,omitempty" jsonschema:"The person's daily targets; null values are not set. Absent when they set none."`
}
type SetNutritionGoalsInput struct {
	Kcal    *float64 `json:"kcal,omitempty" jsonschema:"Daily energy in kcal."`
	Protein *float64 `json:"protein_g,omitempty" jsonschema:"Daily protein in grams."`
	Carbs   *float64 `json:"carbs_g,omitempty" jsonschema:"Daily carbohydrate in grams."`
	Fat     *float64 `json:"fat_g,omitempty" jsonschema:"Daily fat in grams."`
	Fiber   *float64 `json:"fiber_g,omitempty" jsonschema:"Daily fiber in grams."`
	Clear   []string `json:"clear,omitempty" jsonschema:"Targets the person no longer wants."`
	// Was is set by resolve, never by the caller: it is not in the schema.
	Was *training.Nutrients `json:"was,omitempty"`
}

// resolve ties the change to the targets as they are now, as
// UpdateMealInput's does.
func (in *SetNutritionGoalsInput) resolve(ctx context.Context, svc *training.Service) error {
	now, err := svc.Goals(ctx)
	in.Was = &training.Nutrients{}
	if now != nil {
		*in.Was = now.Nutrients
	}
	return err
}

type SetNutritionGoalsOut struct {
	Targets *training.NutritionGoals `json:"targets,omitempty"`
	ProposalRef
}

// updateMealAction tells a change from one that takes something out.
func updateMealAction(in UpdateMealInput) string {
	if len(in.RemoveItems) > 0 {
		return mealItemRemoveAction
	}
	for _, text := range []*string{in.Time, in.Type, in.Note} {
		if text != nil && strings.TrimSpace(*text) == "" {
			return mealItemRemoveAction
		}
	}
	return mealUpdateAction
}

func setGoalsAction(in SetNutritionGoalsInput) string {
	if len(in.Clear) > 0 {
		return goalsRemoveAction
	}
	return goalsSetAction
}

// mealOut is a write's meal as it is now, with its day.
func mealOut(ctx context.Context, svc *training.Service, r training.MealResult, err error) (MealOut, error) {
	if err != nil {
		return MealOut{}, err
	}
	deleted := false
	if r.Replayed {
		// The first answer may be old: say so when its meal is gone.
		if _, err = svc.Meal(ctx, r.Meal.ID); errors.Is(err, training.ErrNotFound) {
			deleted = true
		} else if err != nil {
			return MealOut{}, err
		}
	}
	day, err := svc.DailyNutrition(ctx, r.Meal.Date)
	if err != nil {
		return MealOut{}, err
	}
	return MealOut{Meal: &r.Meal, Replayed: r.Replayed, Deleted: deleted, Day: &day.NutritionDay}, nil
}

func addMealTools(s *mcp.Server, w *writes, service training.ServiceFor) {
	hide := func(schema *jsonschema.Schema, fields ...string) {
		for _, f := range fields {
			delete(schema.Properties, f)
		}
	}
	key := func(schema *jsonschema.Schema) {
		schema.Properties["idempotency_key"].Pattern = `.*\S.*`
		schema.Properties["idempotency_key"].MaxLength = jsonschema.Ptr(128)
	}
	nutrients := func(schema *jsonschema.Schema) {
		for _, name := range training.NutrientNames {
			setNonNullableType(schema.Properties[name], "number")
			schema.Properties[name].Minimum = jsonschema.Ptr(0.0)
		}
	}
	items := func(schema *jsonschema.Schema, field string) {
		list := schema.Properties[field]
		setNonNullableType(list, "array")
		list.MinItems, list.MaxItems = jsonschema.Ptr(1), jsonschema.Ptr(training.MaxMealItems)
		item := list.Items
		nutrients(item)
		item.Properties["food_id"].Pattern = training.FoodIDPattern
		item.Properties["name"].MaxLength = jsonschema.Ptr(training.MaxFoodNameLen)
		item.Properties["source"].MaxLength = jsonschema.Ptr(training.MaxFoodSourceLen)
		setNonNullableType(item.Properties["amount"], "number")
		item.Properties["amount"].ExclusiveMinimum = jsonschema.Ptr(0.0)
		item.Properties["amount"].Maximum = jsonschema.Ptr(float64(training.MaxFoodAmount))
	}

	logSchema := mustInputSchema[LogMealInput]()
	hide(logSchema, "date_assumed", "resolved")
	key(logSchema)
	items(logSchema, "items")
	logSchema.Properties["date"].Pattern = datePattern
	logSchema.Properties["type"].Enum = anys(training.MealTypes)
	addWrite(w, &mcp.Tool{Name: "log_meal", Description: "Log a meal the person ate, with all its items, stored together or not at all. Find each food with search_food first. When a name fits several foods, or raw or cooked, or the amount is unclear, ask before logging: never guess grams, foods or values. What is not in the catalogue goes by name, with only the values the person gives; an unknown portion is logged without an amount. Values are copied from the catalogue now, so later corrections to a food do not change the meal. day has the day's totals once accepted; while pending nothing is logged, so give no totals.", InputSchema: logSchema}, mealLogAction, func(ctx context.Context, svc *training.Service, in LogMealInput) (LogMealOut, error) {
		r, err := svc.LogMeal(ctx, training.MealInput{Key: in.IdempotencyKey, Date: in.Date, DateAssumed: in.DateAssumed, Time: in.Time, Type: in.Type, Note: in.Note,
			Items: mealItemInputs(in.Items), Resolved: in.Resolved})
		out, err := mealOut(ctx, svc, r, err)
		return LogMealOut{MealOut: out}, err
	})

	updateSchema := mustInputSchema[UpdateMealInput]()
	hide(updateSchema, "resolved", "seen", "on_date", "was")
	key(updateSchema)
	setPositiveID(updateSchema.Properties["meal_id"])
	items(updateSchema, "change_items")
	setPositiveID(updateSchema.Properties["change_items"].Items.Properties["item_id"])
	items(updateSchema, "add_items")
	for _, field := range []string{"date", "time", "type", "note"} {
		setNonNullableType(updateSchema.Properties[field], "string")
	}
	updateSchema.Properties["date"].Pattern = datePattern
	updateSchema.Properties["type"].Enum = append([]any{""}, anys(training.MealTypes)...)
	setNonNullableType(updateSchema.Properties["remove_items"], "array")
	addWriteBy(w, &mcp.Tool{Name: "update_meal", Description: "Correct a logged meal: its day, time, type or note, and the items to replace, add or take out, all or nothing. What is not given stays as it is, with the values it was logged with. Read the meal first to get its item ids. To remove the whole meal use delete_meal.", InputSchema: updateSchema}, updateMealAction, func(ctx context.Context, svc *training.Service, in UpdateMealInput) (UpdateMealOut, error) {
		r, err := svc.UpdateMeal(ctx, in.domain())
		out, err := mealOut(ctx, svc, r, err)
		return UpdateMealOut{MealOut: out}, err
	})

	deleteSchema := mustInputSchema[DeleteMealInput]()
	hide(deleteSchema, "on_date", "was", "seen")
	setPositiveID(deleteSchema.Properties["meal_id"])
	addWrite(w, &mcp.Tool{Name: "delete_meal", Description: "Delete a whole meal logged by mistake, with its items. To take out one item use update_meal.", InputSchema: deleteSchema}, mealDeleteAction, func(ctx context.Context, svc *training.Service, in DeleteMealInput) (DeleteMealOut, error) {
		if err := svc.DeleteMeal(ctx, in.MealID, in.Seen); err != nil {
			return DeleteMealOut{}, err
		}
		return DeleteMealOut{MealID: in.MealID}, nil
	})

	daySchema := mustInputSchema[GetDailyNutritionInput]()
	daySchema.Properties["date"].Pattern = datePattern
	addTool(s, &mcp.Tool{Name: "get_daily_nutrition", Description: "Get what the person logged eating on a day (default today): each meal and item with its values and source, and the day's totals. logged false means no meals were recorded, not that they ate nothing. incomplete names nutrients some item does not give: their totals are a minimum, so say so. unknown_portions and approximate_items count uncertain items. targets are only those the person set, and remaining is given only for complete nutrients. mixed_carbs: some items count fiber as carbohydrate and others do not. Report these numbers; do not add up or estimate your own.", InputSchema: daySchema}, func(ctx context.Context, _ *mcp.CallToolRequest, in GetDailyNutritionInput) (*mcp.CallToolResult, GetDailyNutritionOut, error) {
		v, err := service(ctx).DailyNutrition(ctx, in.Date)
		return nil, GetDailyNutritionOut{NutritionDetail: v}, toolError(err)
	})

	historySchema := mustInputSchema[GetNutritionHistoryInput]()
	historySchema.Properties["from"].Pattern = datePattern
	historySchema.Properties["to"].Pattern = datePattern
	addTool(s, &mcp.Tool{Name: "get_nutrition_history", Description: "Get the daily totals of a range (default the last 7 days, at most 92), without the meals. days_without_meals were not logged: they are unknown, not zero. average covers, per nutrient, the logged days that give it whole (average_days), leaving out today. A logged day may still lack meals the person did not mention.", InputSchema: historySchema}, func(ctx context.Context, _ *mcp.CallToolRequest, in GetNutritionHistoryInput) (*mcp.CallToolResult, GetNutritionHistoryOut, error) {
		v, err := service(ctx).NutritionHistory(ctx, in.From, in.To)
		return nil, GetNutritionHistoryOut{NutritionHistory: v}, toolError(err)
	})

	addTool(s, &mcp.Tool{Name: "get_nutrition_goals", Description: "Get the daily energy and macro targets the person set, if any."}, func(ctx context.Context, _ *mcp.CallToolRequest, _ GetNutritionGoalsInput) (*mcp.CallToolResult, GetNutritionGoalsOut, error) {
		v, err := service(ctx).Goals(ctx)
		return nil, GetNutritionGoalsOut{Targets: v}, toolError(err)
	})

	goalsSchema := mustInputSchema[SetNutritionGoalsInput]()
	hide(goalsSchema, "was")
	nutrients(goalsSchema)
	for _, name := range training.NutrientNames {
		goalsSchema.Properties[name].Minimum, goalsSchema.Properties[name].ExclusiveMinimum = nil, jsonschema.Ptr(0.0)
	}
	setNonNullableType(goalsSchema.Properties["clear"], "array")
	goalsSchema.Properties["clear"].Items.Enum = anys(training.NutrientNames)
	addWriteBy(w, &mcp.Tool{Name: "set_nutrition_goals", Description: "Set the daily targets the person asks for, from today on; earlier days keep theirs. Only what is given changes, and clear removes a target. Use only numbers the person states or explicitly accepts: never propose a target, a deficit or a restriction on your own.", InputSchema: goalsSchema}, setGoalsAction, func(ctx context.Context, svc *training.Service, in SetNutritionGoalsInput) (SetNutritionGoalsOut, error) {
		v, err := svc.SetGoals(ctx, training.GoalsInput{Clear: in.Clear, Was: in.Was,
			Set: training.Nutrients{Kcal: in.Kcal, Protein: in.Protein, Carbs: in.Carbs, Fat: in.Fat, Fiber: in.Fiber}})
		return SetNutritionGoalsOut{Targets: v}, err
	})
}
