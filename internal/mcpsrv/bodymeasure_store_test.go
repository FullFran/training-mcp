package mcpsrv

import (
	"context"

	"github.com/fullfran/training-mcp/internal/training"
)

// The in-memory store keeps no body assessments.
func (testStore) LogBodyReadings(context.Context, training.BodyLogRecord) (training.BodyLogResult, error) {
	return training.BodyLogResult{}, training.ErrNotFound
}
func (testStore) CorrectBodyAssessment(context.Context, int64, training.BodyPatch) (training.BodyAssessment, error) {
	return training.BodyAssessment{}, training.ErrNotFound
}
func (testStore) BodyAssessment(context.Context, int64) (training.BodyAssessment, error) {
	return training.BodyAssessment{}, training.ErrNotFound
}
func (testStore) BodyAssessments(context.Context, string, string, int) ([]training.BodyAssessment, error) {
	return nil, nil
}
func (testStore) DeleteBodyAssessment(context.Context, int64) error { return training.ErrNotFound }
func (testStore) PutBodyEstimate(context.Context, training.BodyEstimate) (training.BodyEstimate, error) {
	return training.BodyEstimate{}, training.ErrNotFound
}
func (testStore) DeleteBodyEstimate(context.Context, int64, int64) error { return training.ErrNotFound }
