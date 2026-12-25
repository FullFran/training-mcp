package sqlitestore

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

	"github.com/fullfran/training-mcp/internal/training"
)

// The meal journal and the daily targets (migration 037).

var _ training.MealStore = (*userStore)(nil)

const mealItemCols = `food_id,name,amount,unit,quantity,basis,kcal,protein_g,carbs_g,fat_g,fiber_g,carbs_include_fiber,approximate,source,source_version`

func mealItemValues(it training.MealItem) []any {
	v := it.Values
	return []any{it.FoodID, it.Name, it.Amount, it.Unit, it.Quantity, it.Basis, v.Kcal, v.Protein, v.Carbs, v.Fat, v.Fiber, it.CarbsIncludeFiber, it.Approximate, it.Source, it.SourceVersion}
}

// keyedMeal runs write under an idempotency key, in one transaction, and
// returns the meal it names. A key used before returns its first result.
func (s *userStore) keyedMeal(ctx context.Context, key, fingerprint string, write func(*sql.Tx) (int64, error)) (training.MealResult, error) {
	defer s.writing(ctx)()
	var none, out training.MealResult
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return none, err
	}
	defer tx.Rollback()
	stored, replayed, err := s.claimKey(ctx, tx, key, fingerprint)
	if err != nil {
		return none, err
	}
	if replayed {
		if err = json.Unmarshal([]byte(stored), &out); err != nil {
			return none, err
		}
		out.Replayed = true
		return out, nil
	}
	id, err := write(tx)
	if err != nil {
		return none, err
	}
	if s.failpoint != nil {
		if err = s.failpoint("meal-written"); err != nil {
			return none, err
		}
	}
	if out.Meal, err = s.meal(ctx, tx, id); err != nil {
		return none, err
	}
	if err = s.finishKey(ctx, tx, key, out); err != nil {
		return none, err
	}
	return out, tx.Commit()
}

func (s *userStore) LogMeal(ctx context.Context, in training.MealRecord) (training.MealResult, error) {
	return s.keyedMeal(ctx, in.Key, in.Fingerprint, func(tx *sql.Tx) (int64, error) {
		m := in.Meal
		res, err := tx.ExecContext(ctx, `INSERT INTO meals(user_id,date,time,utc_offset,type,note,created_at,updated_at) VALUES (?,?,?,?,?,?,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`,
			s.userID, m.Date, m.Time, m.UTCOffset, m.Type, m.Note)
		if err != nil {
			return 0, err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return 0, err
		}
		for _, it := range m.Items {
			if err = s.addMealItem(ctx, tx, id, it); err != nil {
				return 0, err
			}
		}
		return id, nil
	})
}

func (s *userStore) addMealItem(ctx context.Context, tx *sql.Tx, mealID int64, it training.MealItem) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO meal_items(user_id,meal_id,`+mealItemCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		append([]any{s.userID, mealID}, mealItemValues(it)...)...)
	return err
}

func (s *userStore) UpdateMeal(ctx context.Context, in training.MealUpdateRecord) (training.MealResult, error) {
	return s.keyedMeal(ctx, in.Key, in.Fingerprint, func(tx *sql.Tx) (int64, error) {
		current, err := s.meal(ctx, tx, in.ID)
		if err != nil {
			return 0, err
		}
		// Apply returns a new item list; current keeps the stored one.
		next, err := in.Apply(current)
		if err != nil {
			return 0, err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE meals SET date=?,time=?,utc_offset=?,type=?,note=?,updated_at=CURRENT_TIMESTAMP WHERE id=? AND user_id=?`,
			next.Date, next.Time, next.UTCOffset, next.Type, next.Note, in.ID, s.userID); err != nil {
			return 0, err
		}
		for _, it := range current.Items {
			if slices.ContainsFunc(next.Items, func(n training.MealItem) bool { return n.ID == it.ID }) {
				continue
			}
			if _, err = tx.ExecContext(ctx, `DELETE FROM meal_items WHERE id=? AND meal_id=? AND user_id=?`, it.ID, in.ID, s.userID); err != nil {
				return 0, err
			}
		}
		for _, it := range next.Items {
			if it.ID == 0 {
				err = s.addMealItem(ctx, tx, in.ID, it)
			} else {
				_, err = tx.ExecContext(ctx, `UPDATE meal_items SET (`+mealItemCols+`)=(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) WHERE id=? AND meal_id=? AND user_id=?`,
					append(mealItemValues(it), it.ID, in.ID, s.userID)...)
			}
			if err != nil {
				return 0, err
			}
		}
		return in.ID, nil
	})
}

func (s *userStore) Meal(ctx context.Context, id int64) (training.Meal, error) {
	return s.meal(ctx, s.db, id)
}

func (s *userStore) meal(ctx context.Context, q queryer, id int64) (training.Meal, error) {
	list, err := s.mealsWhere(ctx, q, `m.id=?`, id)
	if err != nil {
		return training.Meal{}, err
	}
	if len(list) == 0 {
		return training.Meal{}, training.ErrNotFound
	}
	return list[0], nil
}

func (s *userStore) Meals(ctx context.Context, from, to string) ([]training.Meal, error) {
	return s.mealsWhere(ctx, s.db, `m.date BETWEEN ? AND ?`, from, to)
}

// mealsWhere reads the user's meals a condition selects, with their items.
func (s *userStore) mealsWhere(ctx context.Context, q queryer, where string, args ...any) ([]training.Meal, error) {
	rows, err := q.QueryContext(ctx, `SELECT m.id,m.date,m.time,m.utc_offset,m.type,m.note,i.id,i.`+
		`food_id,i.name,i.amount,i.unit,i.quantity,i.basis,i.kcal,i.protein_g,i.carbs_g,i.fat_g,i.fiber_g,i.carbs_include_fiber,i.approximate,i.source,i.source_version
FROM meals m JOIN meal_items i ON i.meal_id=m.id AND i.user_id=m.user_id
WHERE m.user_id=? AND `+where+` ORDER BY m.date, m.time='', m.time, m.id, i.id`, append([]any{s.userID}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []training.Meal
	for rows.Next() {
		var m training.Meal
		var it training.MealItem
		v := &it.Values
		if err = rows.Scan(&m.ID, &m.Date, &m.Time, &m.UTCOffset, &m.Type, &m.Note, &it.ID,
			&it.FoodID, &it.Name, &it.Amount, &it.Unit, &it.Quantity, &it.Basis, &v.Kcal, &v.Protein, &v.Carbs, &v.Fat, &v.Fiber, &it.CarbsIncludeFiber, &it.Approximate, &it.Source, &it.SourceVersion); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].ID != m.ID {
			out = append(out, m)
		}
		last := &out[len(out)-1]
		last.Items = append(last.Items, it)
	}
	return out, rows.Err()
}

func (s *userStore) DeleteMeal(ctx context.Context, id int64, check func(training.Meal) error) error {
	defer s.writing(ctx)()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	m, err := s.meal(ctx, tx, id)
	if err != nil {
		return err
	}
	if err = check(m); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM meal_items WHERE user_id=? AND meal_id=?`, s.userID, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM meals WHERE user_id=? AND id=?`, s.userID, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return training.ErrNotFound
	}
	return tx.Commit()
}

func (s *userStore) NutritionGoals(ctx context.Context) ([]training.NutritionGoals, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT date,kcal,protein_g,carbs_g,fat_g,fiber_g FROM nutrition_goals WHERE user_id=? ORDER BY date`, s.userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []training.NutritionGoals
	for rows.Next() {
		var g training.NutritionGoals
		if err = rows.Scan(&g.Date, &g.Kcal, &g.Protein, &g.Carbs, &g.Fat, &g.Fiber); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *userStore) PatchNutritionGoals(ctx context.Context, date string, changes map[string]*float64, check func(training.Nutrients) error) error {
	defer s.writing(ctx)()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// The new set starts as a copy of the one in force. The empty row comes
	// first, so the write lock is taken before anything is read.
	res, err := tx.ExecContext(ctx, `INSERT INTO nutrition_goals(user_id,date,updated_at) VALUES (?,?,CURRENT_TIMESTAMP) ON CONFLICT DO NOTHING`, s.userID, date)
	if err != nil {
		return err
	}
	added, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if added > 0 {
		if _, err = tx.ExecContext(ctx, `UPDATE nutrition_goals SET kcal=p.kcal,protein_g=p.protein_g,carbs_g=p.carbs_g,fat_g=p.fat_g,fiber_g=p.fiber_g
FROM (SELECT * FROM nutrition_goals WHERE user_id=? AND date<? ORDER BY date DESC LIMIT 1) AS p WHERE nutrition_goals.user_id=? AND nutrition_goals.date=?`, s.userID, date, s.userID, date); err != nil {
			return err
		}
	}
	var now training.Nutrients
	if err = tx.QueryRowContext(ctx, `SELECT kcal,protein_g,carbs_g,fat_g,fiber_g FROM nutrition_goals WHERE user_id=? AND date=?`, s.userID, date).
		Scan(&now.Kcal, &now.Protein, &now.Carbs, &now.Fat, &now.Fiber); err != nil {
		return err
	}
	if err = check(now); err != nil {
		return err
	}
	for _, name := range training.NutrientNames {
		if v, ok := changes[name]; ok {
			if _, err = tx.ExecContext(ctx, `UPDATE nutrition_goals SET `+name+`=?,updated_at=CURRENT_TIMESTAMP WHERE user_id=? AND date=?`, v, s.userID, date); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
