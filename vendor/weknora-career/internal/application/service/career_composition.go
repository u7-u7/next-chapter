package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/application/careermatchreview"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

type careerCompositionService struct {
	repo interfaces.CareerCompositionRepository
}

func NewCareerCompositionService(repo interfaces.CareerCompositionRepository) interfaces.CareerCompositionService {
	return &careerCompositionService{repo: repo}
}
func compositionIdentity(ctx context.Context, ids ...string) error {
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return err
	}
	for _, v := range ids {
		id, err := uuid.Parse(v)
		if err != nil || id == uuid.Nil || id.String() != v {
			return types.ErrCareerNotFound
		}
	}
	return nil
}
func compositionPaging(limit, offset int) error {
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return types.ErrCareerCompositionInvalid
	}
	return nil
}
func (s *careerCompositionService) Create(ctx context.Context, in types.CareerCompositionCreateWrite) (*types.CareerComposition, error) {
	if err := compositionIdentity(ctx, in.ResumeStructureID, in.JobStructureID); err != nil {
		return nil, err
	}
	if in.ResumeRevision < 1 || in.JobRevision < 1 {
		return nil, types.ErrCareerCompositionInvalid
	}
	key, err := careerRequestKey(in.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	src, err := s.repo.Sources(ctx, in.ResumeStructureID, in.ResumeRevision, in.JobStructureID, in.JobRevision)
	if err != nil {
		return nil, err
	}
	basis, err := careermatchreview.Pins(src)
	if err != nil {
		return nil, types.ErrCareerCompositionInvalid
	}
	if basis.Resume.StructureID != in.ResumeStructureID || basis.Resume.Revision != in.ResumeRevision || basis.Job.StructureID != in.JobStructureID || basis.Job.Revision != in.JobRevision {
		return nil, types.ErrCareerConflict
	}
	return s.repo.Create(ctx, types.CareerCompositionCreate{Basis: basis, IdempotencyKey: key})
}
func (s *careerCompositionService) Get(ctx context.Context, id string, revision int) (*types.CareerComposition, error) {
	if err := compositionIdentity(ctx, id); err != nil {
		return nil, err
	}
	if revision < 0 {
		return nil, types.ErrCareerCompositionInvalid
	}
	return s.repo.Get(ctx, id, revision)
}
func (s *careerCompositionService) List(ctx context.Context, limit, offset int) ([]*types.CareerCompositionSummary, int64, error) {
	if err := compositionIdentity(ctx); err != nil {
		return nil, 0, err
	}
	if err := compositionPaging(limit, offset); err != nil {
		return nil, 0, err
	}
	return s.repo.List(ctx, limit, offset)
}
func (s *careerCompositionService) Revisions(ctx context.Context, id string, limit, offset int) ([]*types.CareerCompositionRevisionSummary, int64, error) {
	if err := compositionIdentity(ctx, id); err != nil {
		return nil, 0, err
	}
	if err := compositionPaging(limit, offset); err != nil {
		return nil, 0, err
	}
	return s.repo.Revisions(ctx, id, limit, offset)
}
func (s *careerCompositionService) Delete(ctx context.Context, id string, revision int) error {
	if err := compositionIdentity(ctx, id); err != nil {
		return err
	}
	if revision < 1 {
		return types.ErrCareerCompositionInvalid
	}
	return s.repo.Delete(ctx, id, revision)
}

// Review saves only an authenticated human layout decision. Source pins and
// current membership are revalidated atomically by the repository; no provider
// call or generation permission is implied by confirmed or movable flags.
func (s *careerCompositionService) Review(ctx context.Context, id string, in types.CareerCompositionReviewWrite) (*types.CareerComposition, error) {
	if err := compositionIdentity(ctx, id); err != nil {
		return nil, err
	}
	if in.ExpectedRevision < 1 || in.ExpectedRevision > types.CareerCompositionMaxRevisions || len(in.Blocks) == 0 || len(in.Blocks) > types.CareerStructureMaxClaims {
		return nil, types.ErrCareerCompositionInvalid
	}
	return s.repo.Review(ctx, id, in.ExpectedRevision, in.Blocks)
}
