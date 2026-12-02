package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"time"
)

type careerEvaluationService struct {
	repo interfaces.CareerEvaluationRepository
	now  func() time.Time
}

func NewCareerEvaluationService(r interfaces.CareerEvaluationRepository) interfaces.CareerEvaluationService {
	return &careerEvaluationService{repo: r, now: func() time.Time { return time.Now().UTC() }}
}
func evaluationKey(key string) (string, error) {
	v, e := interviewPublicKey(key)
	if e != nil {
		return "", types.ErrCareerEvaluationInvalid
	}
	return v, nil
}
func evaluationPage(limit, offset int) error {
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return types.ErrCareerEvaluationInvalid
	}
	return nil
}
func evaluationCAS(ctx context.Context, id string, revision int64) error {
	if e := compositionIdentity(ctx, id); e != nil {
		return e
	}
	if revision < 1 || revision > types.CareerEvaluationMaxRevisions {
		return types.ErrCareerEvaluationInvalid
	}
	return nil
}
func (s *careerEvaluationService) Create(ctx context.Context, in types.CareerEvaluationDatasetCreateWrite) (*types.CareerEvaluationDatasetView, error) {
	if e := compositionIdentity(ctx); e != nil {
		return nil, e
	}
	if !in.ExplicitConfirm {
		return nil, types.ErrCareerEvaluationInvalid
	}
	key, e := evaluationKey(in.IdempotencyKey)
	if e != nil {
		return nil, e
	}
	return s.repo.Create(ctx, types.CareerEvaluationDatasetCreate{Content: in.CareerEvaluationDatasetContent, RequestKey: key, Now: s.now()})
}
func (s *careerEvaluationService) Get(ctx context.Context, id string, revision int64) (*types.CareerEvaluationDatasetView, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, e
	}
	if revision < 0 || revision > types.CareerEvaluationMaxRevisions {
		return nil, types.ErrCareerEvaluationInvalid
	}
	return s.repo.Get(ctx, id, revision)
}
func (s *careerEvaluationService) List(ctx context.Context, l, o int) ([]types.CareerEvaluationDatasetSummary, int64, error) {
	if e := compositionIdentity(ctx); e != nil {
		return nil, 0, e
	}
	if e := evaluationPage(l, o); e != nil {
		return nil, 0, e
	}
	return s.repo.List(ctx, l, o)
}
func (s *careerEvaluationService) Revisions(ctx context.Context, id string, l, o int) ([]types.CareerEvaluationRevisionSummary, int64, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, 0, e
	}
	if e := evaluationPage(l, o); e != nil {
		return nil, 0, e
	}
	return s.repo.Revisions(ctx, id, l, o)
}
func (s *careerEvaluationService) Edit(ctx context.Context, id string, in types.CareerEvaluationDatasetEditWrite) (*types.CareerEvaluationDatasetView, error) {
	if e := evaluationCAS(ctx, id, in.ExpectedRevision); e != nil {
		return nil, e
	}
	if !in.ExplicitConfirm {
		return nil, types.ErrCareerEvaluationInvalid
	}
	key, e := evaluationKey(in.IdempotencyKey)
	if e != nil {
		return nil, e
	}
	return s.repo.Edit(ctx, id, types.CareerEvaluationDatasetEdit{Content: in.CareerEvaluationDatasetContent, ExpectedRevision: in.ExpectedRevision, RequestKey: key, Now: s.now()})
}
func (s *careerEvaluationService) Delete(ctx context.Context, id string, in types.CareerEvaluationDatasetDeleteWrite) error {
	if e := evaluationCAS(ctx, id, in.ExpectedRevision); e != nil {
		return e
	}
	key, e := evaluationKey(in.IdempotencyKey)
	if e != nil {
		return e
	}
	return s.repo.Delete(ctx, id, types.CareerEvaluationDatasetDelete{ExpectedRevision: in.ExpectedRevision, RequestKey: key})
}
func (s *careerEvaluationService) ImportObservation(ctx context.Context, id string, in types.CareerEvaluationObservationWrite) (*types.CareerEvaluationObservationView, error) {
	if e := evaluationCAS(ctx, id, in.DatasetRevision); e != nil {
		return nil, e
	}
	if !in.ExplicitConfirm {
		return nil, types.ErrCareerEvaluationInvalid
	}
	key, e := evaluationKey(in.IdempotencyKey)
	if e != nil {
		return nil, e
	}
	return s.repo.ImportObservation(ctx, id, types.CareerEvaluationObservationCreate{Content: in.CareerEvaluationObservationContent, RequestKey: key, Now: s.now(), RetrievalRef: in.RetrievalRef})
}
func (s *careerEvaluationService) GetObservation(ctx context.Context, id, observation string) (*types.CareerEvaluationObservationView, error) {
	if e := compositionIdentity(ctx, id, observation); e != nil {
		return nil, e
	}
	return s.repo.GetObservation(ctx, id, observation)
}
func (s *careerEvaluationService) GetPairedReplay(ctx context.Context, id, native, openViking string) (*types.CareerEvaluationPairedReplayView, error) {
	if e := compositionIdentity(ctx, id, native, openViking); e != nil {
		return nil, e
	}
	return s.repo.GetPairedReplay(ctx, id, native, openViking)
}
func (s *careerEvaluationService) ListObservations(ctx context.Context, id string, l, o int) ([]types.CareerEvaluationObservationSummary, int64, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, 0, e
	}
	if e := evaluationPage(l, o); e != nil {
		return nil, 0, e
	}
	return s.repo.ListObservations(ctx, id, l, o)
}
func (s *careerEvaluationService) DeleteObservation(ctx context.Context, id, observation string, in types.CareerEvaluationObservationDeleteWrite) error {
	if e := compositionIdentity(ctx, id, observation); e != nil {
		return e
	}
	key, e := evaluationKey(in.IdempotencyKey)
	if e != nil {
		return e
	}
	return s.repo.DeleteObservation(ctx, id, observation, types.CareerEvaluationObservationDelete{RequestKey: key})
}
