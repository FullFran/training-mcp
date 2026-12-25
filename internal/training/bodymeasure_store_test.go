package training

import "context"

// The in-memory store keeps no body assessments.
func (*memoryStore) LogBodyReadings(context.Context, BodyLogRecord) (BodyLogResult, error) {
	return BodyLogResult{}, ErrNotFound
}
func (*memoryStore) CorrectBodyAssessment(context.Context, int64, BodyPatch) (BodyAssessment, error) {
	return BodyAssessment{}, ErrNotFound
}
func (*memoryStore) BodyAssessment(context.Context, int64) (BodyAssessment, error) {
	return BodyAssessment{}, ErrNotFound
}
func (*memoryStore) BodyAssessments(context.Context, string, string, int) ([]BodyAssessment, error) {
	return nil, nil
}
func (*memoryStore) DeleteBodyAssessment(context.Context, int64) error { return ErrNotFound }
func (*memoryStore) PutBodyEstimate(context.Context, BodyEstimate) (BodyEstimate, error) {
	return BodyEstimate{}, ErrNotFound
}
func (*memoryStore) DeleteBodyEstimate(context.Context, int64, int64) error { return ErrNotFound }
