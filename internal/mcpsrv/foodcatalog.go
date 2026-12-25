package mcpsrv

import (
	"context"
	"fmt"

	"github.com/fullfran/training-mcp/internal/training"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The food catalogue tools (#119): two reads, and two writes, each its own
// action type.
const (
	foodSaveAction     = "food.save"
	foodAliasSetAction = "food.alias.set"
)

type SearchFoodInput struct {
	Query   string `json:"query" jsonschema:"Food as the person says it, in Spanish or English, with its state when known: 'arroz blanco cocido', not 'arroz'."`
	Limit   int    `json:"limit,omitempty" jsonschema:"How many candidates to return, 1 to 20. Default 8."`
	OwnOnly bool   `json:"own_only,omitempty" jsonschema:"Search only the foods this person saved."`
}
type SearchFoodOut struct {
	training.FoodSearchResult
}
type GetFoodInput struct {
	FoodID string   `json:"food_id" jsonschema:"Id from search_food, such as usda:171287 or own:3."`
	Amount *float64 `json:"amount,omitempty" jsonschema:"Amount to work the values out for, with unit."`
	Unit   string   `json:"unit,omitempty" jsonschema:"g, ml or the exact name of one of the food's portions. Required with amount."`
}
type GetFoodOut struct {
	training.FoodDetail
}
type FoodPortionInput struct {
	Name   string  `json:"name" jsonschema:"One of it, e.g. 'rebanada' or 'bote'."`
	Amount float64 `json:"amount" jsonschema:"What one weighs or holds, in the food's basis unit."`
}
type SaveFoodInput struct {
	FoodID            string             `json:"food_id,omitempty" jsonschema:"The person's own food to replace whole, such as own:3. Leave out for a new one."`
	Name              string             `json:"name" jsonschema:"Name in the person's words, with brand and state when they matter: 'arroz basmati crudo'."`
	Basis             string             `json:"basis" jsonschema:"Unit the values are given in: g or ml, as the label says."`
	PerAmount         float64            `json:"per_amount,omitempty" jsonschema:"Amount of basis the values are for. Default 100; a label that gives only a 30 g serving is 30."`
	Kcal              *float64           `json:"kcal,omitempty" jsonschema:"Energy in kcal, not kJ. Leave out any value the source does not give: missing is not zero."`
	Protein           *float64           `json:"protein_g,omitempty" jsonschema:"Protein in grams."`
	Carbs             *float64           `json:"carbs_g,omitempty" jsonschema:"Carbohydrate in grams, as the source gives it."`
	Fat               *float64           `json:"fat_g,omitempty" jsonschema:"Fat in grams."`
	Fiber             *float64           `json:"fiber_g,omitempty" jsonschema:"Fiber in grams."`
	CarbsIncludeFiber bool               `json:"carbs_include_fiber,omitempty" jsonschema:"True when carbs_g counts the fiber, as in US labels and USDA data. A European label does not: leave it out."`
	Portions          []FoodPortionInput `json:"portions,omitempty" jsonschema:"Portions the source or the person weighed. Never guess one."`
	Source            string             `json:"source" jsonschema:"Where the values come from, e.g. 'etiqueta' or a web page. An estimate says so."`
	Corrects          string             `json:"corrects,omitempty" jsonschema:"Public food this one replaces for the person, such as usda:171287."`
	// Seen is set by resolve, never by the caller: it is not in the schema.
	Seen string `json:"seen,omitempty"`
}

// resolve ties a change to the food as it is now, so approving it later never
// overwrites a newer one.
func (in *SaveFoodInput) resolve(ctx context.Context, svc *training.Service) (err error) {
	if in.FoodID != "" {
		in.Seen, err = svc.OwnFoodVersion(ctx, in.FoodID)
	}
	return err
}

type SaveFoodOut struct {
	Food *training.Food `json:"food,omitempty"`
	ProposalRef
}
type SetFoodAliasInput struct {
	Alias  string `json:"alias" jsonschema:"What the person calls it, e.g. 'mi yogur'. Setting it again points it at another food."`
	FoodID string `json:"food_id" jsonschema:"Id of the food it means, from search_food."`
	// Was is set by resolve, never by the caller: it is not in the schema.
	Was *string `json:"was,omitempty"`
}

// resolve ties the alias to what it means now, as SaveFoodInput's does.
func (in *SetFoodAliasInput) resolve(ctx context.Context, svc *training.Service) error {
	was, err := svc.FoodAliasTarget(ctx, in.Alias)
	in.Was = &was
	return err
}

type SetFoodAliasOut struct {
	Alias string         `json:"alias,omitempty"`
	Food  *training.Food `json:"food,omitempty"`
	ProposalRef
}

func addFoodCatalogTools(s *mcp.Server, w *writes, service training.ServiceFor) {
	text := func(schema *jsonschema.Schema, field string, limit int) {
		schema.Properties[field].Pattern = `.*\S.*`
		schema.Properties[field].MaxLength = jsonschema.Ptr(limit)
	}
	searchSchema := mustInputSchema[SearchFoodInput]()
	text(searchSchema, "query", training.MaxFoodNameLen)
	searchSchema.Properties["limit"].Minimum = jsonschema.Ptr(1.0)
	searchSchema.Properties["limit"].Maximum = jsonschema.Ptr(float64(training.MaxFoodLimit))
	addTool(s, &mcp.Tool{Name: "search_food", Description: "Find a food and its energy and macros per 100 g or ml, in the person's own foods and in USDA SR Legacy (generic foods, few brands and those from the US, with Spanish names for common ones). resolved_id is set only when the query is a food's whole name or alias. Otherwise candidates are guesses, best first: raw and cooked, or with and without skin, are different foods, so ask the person when the difference matters. With no candidates, say so and offer to save the food from its label; never fill in values from memory.", InputSchema: searchSchema}, func(ctx context.Context, _ *mcp.CallToolRequest, in SearchFoodInput) (*mcp.CallToolResult, SearchFoodOut, error) {
		v, err := service(ctx).SearchFood(ctx, training.FoodSearch{Query: in.Query, Limit: in.Limit, OwnOnly: in.OwnOnly})
		return nil, SearchFoodOut{FoodSearchResult: v}, toolError(err)
	})

	getSchema := mustInputSchema[GetFoodInput]()
	getSchema.Properties["food_id"].Pattern = training.FoodIDPattern
	setNonNullableType(getSchema.Properties["amount"], "number")
	getSchema.Properties["amount"].ExclusiveMinimum = jsonschema.Ptr(0.0)
	getSchema.Properties["amount"].Maximum = jsonschema.Ptr(float64(training.MaxFoodAmount))
	addTool(s, &mcp.Tool{Name: "get_food", Description: "Read one food: values per 100 of its basis (g or ml), which ones its source does not give (missing, not zero), portions, source and license. With amount and unit, serving has the values for that amount; use it instead of multiplying. Grams and millilitres are never converted into each other. corrected_by names the person's own version, which is the one to use.", InputSchema: getSchema}, func(ctx context.Context, _ *mcp.CallToolRequest, in GetFoodInput) (*mcp.CallToolResult, GetFoodOut, error) {
		if (in.Amount == nil) != (in.Unit == "") {
			return nil, GetFoodOut{}, toolError(fmt.Errorf("%w: give amount and unit together", training.ErrValidation))
		}
		var amount *training.FoodAmount
		if in.Amount != nil {
			amount = &training.FoodAmount{Amount: *in.Amount, Unit: in.Unit}
		}
		v, err := service(ctx).GetFood(ctx, in.FoodID, amount)
		return nil, GetFoodOut{FoodDetail: v}, toolError(err)
	})

	saveSchema := mustInputSchema[SaveFoodInput]()
	delete(saveSchema.Properties, "seen")
	text(saveSchema, "name", training.MaxFoodNameLen)
	text(saveSchema, "source", training.MaxFoodSourceLen)
	saveSchema.Properties["food_id"].Pattern = `^own:[1-9][0-9]{0,17}$`
	saveSchema.Properties["corrects"].Pattern = `^usda:[1-9][0-9]{0,17}$`
	saveSchema.Properties["basis"].Enum = []any{training.UnitGram, training.UnitMillilitre}
	saveSchema.Properties["per_amount"].ExclusiveMinimum = jsonschema.Ptr(0.0)
	for _, field := range []string{"kcal", "protein_g", "carbs_g", "fat_g", "fiber_g"} {
		setNonNullableType(saveSchema.Properties[field], "number")
		saveSchema.Properties[field].Minimum = jsonschema.Ptr(0.0)
	}
	setNonNullableType(saveSchema.Properties["portions"], "array")
	saveSchema.Properties["portions"].MaxItems = jsonschema.Ptr(training.MaxFoodPortions)
	addWrite(w, &mcp.Tool{Name: "save_food", Description: "Save a food to the person's own catalogue with the values of its label or another source they give; nothing is worked out or filled in. With food_id it replaces that food whole, so send every value again. To correct a public food give its id as corrects: the person's version takes its place in their searches and the public one stays as it was. Saving the same food twice changes nothing.", InputSchema: saveSchema}, foodSaveAction, func(ctx context.Context, svc *training.Service, in SaveFoodInput) (SaveFoodOut, error) {
		food := training.FoodInput{ID: in.FoodID, Name: in.Name, Basis: in.Basis, PerAmount: in.PerAmount, CarbsIncludeFiber: in.CarbsIncludeFiber, Source: in.Source, Corrects: in.Corrects, Seen: in.Seen,
			Values: training.Nutrients{Kcal: in.Kcal, Protein: in.Protein, Carbs: in.Carbs, Fat: in.Fat, Fiber: in.Fiber}}
		for _, p := range in.Portions {
			food.Portions = append(food.Portions, training.FoodPortion(p))
		}
		v, err := svc.SaveFood(ctx, food)
		if err != nil {
			return SaveFoodOut{}, err
		}
		return SaveFoodOut{Food: &v}, nil
	})

	aliasSchema := mustInputSchema[SetFoodAliasInput]()
	delete(aliasSchema.Properties, "was")
	text(aliasSchema, "alias", training.MaxFoodNameLen)
	aliasSchema.Properties["food_id"].Pattern = training.FoodIDPattern
	addWrite(w, &mcp.Tool{Name: "set_food_alias", Description: "Make what the person calls a food mean one entry, for them only, e.g. 'mi yogur' for own:3. search_food then resolves it. If they later correct a public food, its alias reaches the correction.", InputSchema: aliasSchema}, foodAliasSetAction, func(ctx context.Context, svc *training.Service, in SetFoodAliasInput) (SetFoodAliasOut, error) {
		v, err := svc.SetFoodAlias(ctx, in.Alias, in.FoodID, in.Was)
		if err != nil {
			return SetFoodAliasOut{}, err
		}
		return SetFoodAliasOut{Alias: v.Alias, Food: &v.Food}, nil
	})
}
