package sqlitestore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/fullfran/training-mcp/internal/training"
)

// LogBodyReadings adds readings to the assessment a record names, to its
// date's only one, or to a new one, all or nothing.
func (s *userStore) LogBodyReadings(ctx context.Context, in training.BodyLogRecord) (training.BodyLogResult, error) {
	defer s.writing(ctx)()
	var none, out training.BodyLogResult
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return none, err
	}
	defer tx.Rollback()
	stored, replayed, err := s.claimKey(ctx, tx, in.Key, in.Fingerprint)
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

	id := in.AssessmentID
	if id == 0 && !in.NewAssessment {
		ids, err := s.assessmentIDs(ctx, tx, in.Date)
		if err != nil {
			return none, err
		}
		if len(ids) > 1 {
			return none, fmt.Errorf("%w: %s has several assessments (%s); give assessment_id, or new_assessment for another one",
				training.ErrValidation, in.Date, strings.Trim(strings.Join(strings.Fields(fmt.Sprint(ids)), ", "), "[]"))
		}
		if len(ids) == 1 {
			id = ids[0]
		}
	}
	if id == 0 {
		res, err := tx.ExecContext(ctx, `INSERT INTO body_assessments(user_id,date,created_at,updated_at) VALUES (?,?,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, s.userID, in.Date)
		if err != nil {
			return none, err
		}
		if id, err = res.LastInsertId(); err != nil {
			return none, err
		}
		out.Created = true
	}
	current, err := s.bodyAssessment(ctx, tx, id)
	if err != nil {
		return none, err
	}
	if in.Date != "" && in.Date != current.Date {
		return none, fmt.Errorf("%w: assessment %d is of %s, not %s", training.ErrValidation, id, current.Date, in.Date)
	}
	merged, err := in.Context.AddTo(current.BodyContext)
	if err != nil {
		return none, err
	}
	if err = s.putBodyContext(ctx, tx, id, current.Date, merged); err != nil {
		return none, err
	}
	for _, site := range in.Sites {
		for _, have := range current.Sites {
			if have.Key() == site.Key() && len(have.Values)+len(site.Values) > training.MaxBodyReadings {
				return none, fmt.Errorf("%w: %s holds at most %d readings", training.ErrValidation, site.Key(), training.MaxBodyReadings)
			}
		}
		if err = s.addBodyReadings(ctx, tx, id, site); err != nil {
			return none, err
		}
	}
	if s.failpoint != nil {
		if err = s.failpoint("body-readings-inserted"); err != nil {
			return none, err
		}
	}
	if out.Assessment, err = s.bodyAssessment(ctx, tx, id); err != nil {
		return none, err
	}
	if err = s.finishKey(ctx, tx, in.Key, out); err != nil {
		return none, err
	}
	if err = tx.Commit(); err != nil {
		return none, err
	}
	return out, nil
}

// CorrectBodyAssessment replaces the readings of the sites a patch names and
// the fields it sets, all or nothing.
func (s *userStore) CorrectBodyAssessment(ctx context.Context, id int64, p training.BodyPatch) (training.BodyAssessment, error) {
	defer s.writing(ctx)()
	var none training.BodyAssessment
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return none, err
	}
	defer tx.Rollback()
	// A write first, so the lock is taken before anything is read.
	res, err := tx.ExecContext(ctx, `UPDATE body_assessments SET updated_at=CURRENT_TIMESTAMP WHERE id=? AND user_id=?`, id, s.userID)
	if err != nil {
		return none, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return none, err
	} else if n == 0 {
		return none, training.ErrNotFound
	}
	current, err := s.bodyAssessment(ctx, tx, id)
	if err != nil {
		return none, err
	}
	date, c := current.Date, current.BodyContext
	for _, f := range []struct {
		from *string
		to   *string
	}{{p.Date, &date}, {p.Time, &c.Time}, {p.Device, &c.Device}, {p.Protocol, &c.Protocol}, {p.MeasuredBy, &c.MeasuredBy}, {p.Note, &c.Note}} {
		if f.from != nil {
			*f.to = *f.from
		}
	}
	if p.Fasted != nil {
		c.Fasted = p.Fasted
	}
	if err = s.putBodyContext(ctx, tx, id, date, c); err != nil {
		return none, err
	}
	for _, site := range p.Sites {
		// The person may not say the side; adding a second, unsided site would
		// leave the wrong value in place.
		if site.Side == "" && !hasSite(current.Sites, site.Key()) {
			for _, side := range []string{training.SideLeft, training.SideRight} {
				sided := training.NewBodySite(site.Kind, site.Site, side, nil).Key()
				if hasSite(current.Sites, sided) {
					return none, fmt.Errorf("%w: the assessment has %s; say which side", training.ErrValidation, sided)
				}
			}
		}
		if len(site.Values) == 0 && !hasSite(current.Sites, site.Key()) {
			return none, training.ErrNotFound
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM body_readings WHERE user_id=? AND assessment_id=? AND kind=? AND site=? AND side=?`, s.userID, id, site.Kind, site.Site, site.Side); err != nil {
			return none, err
		}
		if err = s.addBodyReadings(ctx, tx, id, site); err != nil {
			return none, err
		}
	}
	out, err := s.bodyAssessment(ctx, tx, id)
	if err != nil {
		return none, err
	}
	return out, tx.Commit()
}

func hasSite(sites []training.BodySite, key string) bool {
	return slices.ContainsFunc(sites, func(b training.BodySite) bool { return b.Key() == key })
}

func (s *userStore) BodyAssessment(ctx context.Context, id int64) (training.BodyAssessment, error) {
	return s.bodyAssessment(ctx, s.db, id)
}

func (s *userStore) BodyAssessments(ctx context.Context, from, to string) ([]training.BodyAssessment, error) {
	return s.bodyAssessments(ctx, s.db, `date BETWEEN ? AND ? ORDER BY date, id`, from, to)
}

// DeleteBodyAssessment removes an assessment with its readings and estimates.
func (s *userStore) DeleteBodyAssessment(ctx context.Context, id int64) error {
	defer s.writing(ctx)()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range []string{"body_readings", "body_estimates"} {
		if _, err = tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE user_id=? AND assessment_id=?`, s.userID, id); err != nil {
			return err
		}
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM body_assessments WHERE user_id=? AND id=?`, s.userID, id)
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

func (s *userStore) PutBodyEstimate(ctx context.Context, e training.BodyEstimate) (training.BodyEstimate, error) {
	defer s.writing(ctx)()
	inputs, err := json.Marshal(e.Inputs)
	if err != nil {
		return training.BodyEstimate{}, err
	}
	// Selecting the parent by user keeps an estimate off another user's
	// assessment; WHERE also separates the upsert from the SELECT's grammar.
	err = s.db.QueryRowContext(ctx, `
INSERT INTO body_estimates(user_id,assessment_id,metric,value,method,formula_version,provenance,inputs,created_at,updated_at)
SELECT user_id,id,?,?,?,?,?,?,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP FROM body_assessments WHERE id=? AND user_id=?
ON CONFLICT(assessment_id,metric,method,formula_version) DO UPDATE SET value=excluded.value, provenance=excluded.provenance, inputs=excluded.inputs, updated_at=CURRENT_TIMESTAMP
RETURNING id`, e.Metric, e.Value, e.Method, e.FormulaVersion, e.Provenance, string(inputs), e.AssessmentID, s.userID).Scan(&e.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return training.BodyEstimate{}, training.ErrNotFound
	}
	return e, err
}

func (s *userStore) DeleteBodyEstimate(ctx context.Context, assessmentID, estimateID int64) error {
	defer s.writing(ctx)()
	res, err := s.db.ExecContext(ctx, `DELETE FROM body_estimates WHERE user_id=? AND assessment_id=? AND id=?`, s.userID, assessmentID, estimateID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return training.ErrNotFound
	}
	return nil
}

func (s *userStore) assessmentIDs(ctx context.Context, q queryer, date string) ([]int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT id FROM body_assessments WHERE user_id=? AND date=? ORDER BY id`, s.userID, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *userStore) putBodyContext(ctx context.Context, tx *sql.Tx, id int64, date string, c training.BodyContext) error {
	orNull := func(v string) any {
		if v == "" {
			return nil
		}
		return v
	}
	var fasted any
	if c.Fasted != nil {
		fasted = *c.Fasted
	}
	_, err := tx.ExecContext(ctx, `UPDATE body_assessments SET date=?,time=?,fasted=?,device=?,protocol=?,measured_by=?,note=?,updated_at=CURRENT_TIMESTAMP WHERE id=? AND user_id=?`,
		date, orNull(c.Time), fasted, orNull(c.Device), orNull(c.Protocol), orNull(c.MeasuredBy), orNull(c.Note), id, s.userID)
	return err
}

func (s *userStore) addBodyReadings(ctx context.Context, tx *sql.Tx, id int64, site training.BodySite) error {
	for _, v := range site.Values {
		if _, err := tx.ExecContext(ctx, `INSERT INTO body_readings(user_id,assessment_id,kind,site,side,value) VALUES (?,?,?,?,?,?)`,
			s.userID, id, site.Kind, site.Site, site.Side, v); err != nil {
			return err
		}
	}
	return nil
}

func (s *userStore) bodyAssessment(ctx context.Context, q queryer, id int64) (training.BodyAssessment, error) {
	list, err := s.bodyAssessments(ctx, q, `id=?`, id)
	if err != nil {
		return training.BodyAssessment{}, err
	}
	if len(list) == 0 {
		return training.BodyAssessment{}, training.ErrNotFound
	}
	return list[0], nil
}

// bodyAssessments reads the user's assessments a condition selects, in its
// order, with their readings and estimates.
func (s *userStore) bodyAssessments(ctx context.Context, q queryer, where string, args ...any) ([]training.BodyAssessment, error) {
	rows, err := q.QueryContext(ctx, `SELECT id,date,time,fasted,device,protocol,measured_by,note FROM body_assessments WHERE user_id=? AND `+where, append([]any{s.userID}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []training.BodyAssessment
	for rows.Next() {
		a := training.BodyAssessment{Sites: []training.BodySite{}}
		var at, device, protocol, by, note sql.NullString
		var fasted sql.NullBool
		if err := rows.Scan(&a.ID, &a.Date, &at, &fasted, &device, &protocol, &by, &note); err != nil {
			return nil, err
		}
		a.BodyContext = training.BodyContext{Time: at.String, Device: device.String, Protocol: protocol.String, MeasuredBy: by.String, Note: note.String}
		if fasted.Valid {
			a.Fasted = &fasted.Bool
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for i := range out {
		if err := s.readBodyValues(ctx, q, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *userStore) readBodyValues(ctx context.Context, q queryer, a *training.BodyAssessment) error {
	rows, err := q.QueryContext(ctx, `SELECT kind,site,side,value FROM body_readings WHERE user_id=? AND assessment_id=? ORDER BY id`, s.userID, a.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, site, side string
		var value float64
		if err := rows.Scan(&kind, &site, &side, &value); err != nil {
			return err
		}
		i := slices.IndexFunc(a.Sites, func(b training.BodySite) bool { return b.Kind == kind && b.Site == site && b.Side == side })
		if i < 0 {
			i = len(a.Sites)
			a.Sites = append(a.Sites, training.BodySite{})
		}
		a.Sites[i] = training.NewBodySite(kind, site, side, append(a.Sites[i].Values, value))
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()

	estimates, err := q.QueryContext(ctx, `SELECT id,metric,value,method,formula_version,provenance,inputs FROM body_estimates WHERE user_id=? AND assessment_id=? ORDER BY id`, s.userID, a.ID)
	if err != nil {
		return err
	}
	defer estimates.Close()
	for estimates.Next() {
		e := training.BodyEstimate{AssessmentID: a.ID}
		var inputs string
		if err := estimates.Scan(&e.ID, &e.Metric, &e.Value, &e.Method, &e.FormulaVersion, &e.Provenance, &inputs); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(inputs), &e.Inputs); err != nil {
			return err
		}
		e.Unit = training.BodyMetricUnit(e.Metric)
		a.Estimates = append(a.Estimates, e)
	}
	return estimates.Err()
}
