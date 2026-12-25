package sqlitestore

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/fullfran/training-mcp/internal/training"
)

// The person's own layer of the food catalogue (migration 036). The public
// layer is embedded in the training package.

var _ training.FoodStore = (*userStore)(nil)

func (s *userStore) OwnFoods(ctx context.Context) ([]training.OwnFood, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,match_key,name,basis,per_amount,kcal,protein_g,carbs_g,fat_g,fiber_g,carbs_include_fiber,portions,source,corrects,updated_at
FROM foods WHERE user_id=? ORDER BY id`, s.userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []training.OwnFood
	for rows.Next() {
		var f training.OwnFood
		var portions string
		if err = rows.Scan(&f.ID, &f.Key, &f.Name, &f.Basis, &f.PerAmount, &f.Values.Kcal, &f.Values.Protein, &f.Values.Carbs, &f.Values.Fat, &f.Values.Fiber,
			&f.CarbsIncludeFiber, &portions, &f.Source, &f.Corrects, &f.UpdatedAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(portions), &f.Portions); err != nil {
			return nil, fmt.Errorf("food %d portions: %w", f.ID, err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *userStore) SaveOwnFood(ctx context.Context, f training.OwnFood) (int64, error) {
	if f.Portions == nil {
		f.Portions = []training.FoodPortion{}
	}
	portions, err := json.Marshal(f.Portions)
	if err != nil {
		return 0, err
	}
	defer s.writing(ctx)()
	values := []any{f.Key, f.Name, f.Basis, f.PerAmount, f.Values.Kcal, f.Values.Protein, f.Values.Carbs, f.Values.Fat, f.Values.Fiber, f.CarbsIncludeFiber, string(portions), f.Source, f.Corrects}
	if f.ID == 0 {
		result, err := s.db.ExecContext(ctx, `INSERT INTO foods(match_key,name,basis,per_amount,kcal,protein_g,carbs_g,fat_g,fiber_g,carbs_include_fiber,portions,source,corrects,user_id,updated_at)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,CURRENT_TIMESTAMP)`, append(values, s.userID)...)
		if err != nil {
			return 0, err
		}
		return result.LastInsertId()
	}
	result, err := s.db.ExecContext(ctx, `UPDATE foods SET match_key=?,name=?,basis=?,per_amount=?,kcal=?,protein_g=?,carbs_g=?,fat_g=?,fiber_g=?,carbs_include_fiber=?,portions=?,source=?,corrects=?,updated_at=CURRENT_TIMESTAMP
WHERE user_id=? AND id=?`, append(values, s.userID, f.ID)...)
	if err != nil {
		return 0, err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		if err == nil {
			err = training.ErrNotFound
		}
		return 0, err
	}
	return f.ID, nil
}

func (s *userStore) FoodAliases(ctx context.Context) ([]training.FoodAlias, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT match_key,alias,food_id FROM food_aliases WHERE user_id=? ORDER BY match_key`, s.userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []training.FoodAlias
	for rows.Next() {
		var a training.FoodAlias
		if err = rows.Scan(&a.Key, &a.Alias, &a.FoodID); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *userStore) SetFoodAlias(ctx context.Context, a training.FoodAlias) error {
	defer s.writing(ctx)()
	_, err := s.db.ExecContext(ctx, `
INSERT INTO food_aliases(user_id,match_key,alias,food_id,updated_at) VALUES (?,?,?,?,CURRENT_TIMESTAMP)
ON CONFLICT(user_id,match_key) DO UPDATE SET alias=excluded.alias, food_id=excluded.food_id, updated_at=CURRENT_TIMESTAMP`,
		s.userID, a.Key, a.Alias, a.FoodID)
	return err
}
