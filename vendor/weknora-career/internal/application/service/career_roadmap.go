package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"time"
)

type careerRoadmapService struct {
	repo interfaces.CareerRoadmapRepository
	now  func() time.Time
}

func NewCareerRoadmapService(repo interfaces.CareerRoadmapRepository) interfaces.CareerRoadmapService {
	return &careerRoadmapService{repo: repo, now: func() time.Time { return time.Now().UTC() }}
}
func roadmapKey(key string) (string, error) {
	v, e := interviewPublicKey(key)
	if e != nil {
		return "", types.ErrCareerRoadmapInvalid
	}
	return v, nil
}
func roadmapPage(limit, offset int) error {
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return types.ErrCareerRoadmapInvalid
	}
	return nil
}
func roadmapCAS(ctx context.Context, id string, revision int64) error {
	if e := compositionIdentity(ctx, id); e != nil {
		return e
	}
	if revision < 1 {
		return types.ErrCareerRoadmapInvalid
	}
	return nil
}
func (s *careerRoadmapService) Create(ctx context.Context, in types.CareerRoadmapCreateWrite) (*types.CareerRoadmapView, error) {
	if e := compositionIdentity(ctx); e != nil {
		return nil, e
	}
	if !in.ExplicitConfirm || !in.ConfirmedGoal.UserConfirmed {
		return nil, types.ErrCareerRoadmapInvalid
	}
	key, e := roadmapKey(in.IdempotencyKey)
	if e != nil {
		return nil, e
	}
	return s.repo.Create(ctx, types.CareerRoadmapCreate{Content: in.CareerRoadmapPlanContent, RequestKey: key, Now: s.now()})
}
func (s *careerRoadmapService) Get(ctx context.Context, id string, revision int64) (*types.CareerRoadmapView, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, e
	}
	if revision < 0 || revision > types.CareerRoadmapMaxRevisions {
		return nil, types.ErrCareerRoadmapInvalid
	}
	return s.repo.Get(ctx, id, revision)
}
func (s *careerRoadmapService) List(ctx context.Context, limit, offset int) ([]types.CareerRoadmapSummary, int64, error) {
	if e := compositionIdentity(ctx); e != nil {
		return nil, 0, e
	}
	if e := roadmapPage(limit, offset); e != nil {
		return nil, 0, e
	}
	return s.repo.List(ctx, limit, offset)
}
func (s *careerRoadmapService) Revisions(ctx context.Context, id string, limit, offset int) ([]types.CareerRoadmapRevisionSummary, int64, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, 0, e
	}
	if e := roadmapPage(limit, offset); e != nil {
		return nil, 0, e
	}
	return s.repo.Revisions(ctx, id, limit, offset)
}
func (s *careerRoadmapService) Edit(ctx context.Context, id string, in types.CareerRoadmapEditWrite) (*types.CareerRoadmapView, error) {
	if e := roadmapCAS(ctx, id, in.ExpectedRevision); e != nil {
		return nil, e
	}
	if !in.ExplicitConfirm || !in.ConfirmedGoal.UserConfirmed {
		return nil, types.ErrCareerRoadmapInvalid
	}
	key, e := roadmapKey(in.IdempotencyKey)
	if e != nil {
		return nil, e
	}
	return s.repo.Edit(ctx, id, types.CareerRoadmapEdit{Content: in.CareerRoadmapPlanContent, ExpectedRevision: in.ExpectedRevision, RequestKey: key, Now: s.now()})
}
func (s *careerRoadmapService) Preview(ctx context.Context, id string, in types.CareerRoadmapPreviewWrite) (*types.CareerRoadmapPreview, error) {
	if e := roadmapCAS(ctx, id, in.ExpectedRevision); e != nil {
		return nil, e
	}
	return s.repo.Preview(ctx, id, in)
}
func (s *careerRoadmapService) Reschedule(ctx context.Context, id string, in types.CareerRoadmapRescheduleWrite) (*types.CareerRoadmapView, error) {
	if e := roadmapCAS(ctx, id, in.ExpectedRevision); e != nil {
		return nil, e
	}
	if !in.ExplicitConfirm {
		return nil, types.ErrCareerRoadmapInvalid
	}
	key, e := roadmapKey(in.IdempotencyKey)
	if e != nil {
		return nil, e
	}
	return s.repo.Reschedule(ctx, id, types.CareerRoadmapReschedule{PreviewInput: in.CareerRoadmapPreviewWrite, AlgorithmVersion: in.AlgorithmVersion, Assignments: in.Assignments, Digest: in.Digest, RequestKey: key, Now: s.now()})
}
func (s *careerRoadmapService) Checkin(ctx context.Context, id string, in types.CareerRoadmapCheckinWrite) (*types.CareerRoadmapView, error) {
	if e := roadmapCAS(ctx, id, in.ExpectedRevision); e != nil {
		return nil, e
	}
	if e := compositionIdentity(ctx, in.TaskID); e != nil {
		return nil, types.ErrCareerRoadmapInvalid
	}
	if in.Kind != "progress" && in.Kind != "complete" {
		return nil, types.ErrCareerRoadmapInvalid
	}
	key, e := roadmapKey(in.IdempotencyKey)
	if e != nil {
		return nil, e
	}
	return s.repo.Checkin(ctx, id, types.CareerRoadmapCheckinCreate{ExpectedRevision: in.ExpectedRevision, TaskID: in.TaskID, Kind: in.Kind, Note: in.Note, ReportedDate: in.ReportedDate, RequestKey: key, Now: s.now()})
}
func (s *careerRoadmapService) Revoke(ctx context.Context, id, eventID string, in types.CareerRoadmapRevokeWrite) (*types.CareerRoadmapView, error) {
	if e := roadmapCAS(ctx, id, in.ExpectedRevision); e != nil {
		return nil, e
	}
	if e := compositionIdentity(ctx, eventID); e != nil {
		return nil, e
	}
	key, e := roadmapKey(in.IdempotencyKey)
	if e != nil {
		return nil, e
	}
	return s.repo.Revoke(ctx, id, eventID, types.CareerRoadmapCheckinRevoke{ExpectedRevision: in.ExpectedRevision, Reason: in.Reason, RequestKey: key, Now: s.now()})
}
func (s *careerRoadmapService) Delete(ctx context.Context, id string, in types.CareerRoadmapDeleteWrite) error {
	if e := roadmapCAS(ctx, id, in.ExpectedRevision); e != nil {
		return e
	}
	key, e := roadmapKey(in.IdempotencyKey)
	if e != nil {
		return e
	}
	return s.repo.Delete(ctx, id, types.CareerRoadmapDelete{ExpectedRevision: in.ExpectedRevision, RequestKey: key, Now: s.now()})
}
