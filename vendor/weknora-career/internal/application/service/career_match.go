package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/application/careermatchreview"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

type careerMatchService struct {
	repo interfaces.CareerMatchRepository
}

func NewCareerMatchService(repo interfaces.CareerMatchRepository) interfaces.CareerMatchService {
	return &careerMatchService{repo: repo}
}
func matchIdentity(ctx context.Context, ids ...string) error {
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
func matchPaging(limit, offset int) error {
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return types.ErrCareerMatchInvalid
	}
	return nil
}
func (s *careerMatchService) Create(ctx context.Context, in types.CareerMatchCreateWrite) (*types.CareerMatchReport, error) {
	if err := matchIdentity(ctx, in.ResumeStructureID, in.JobStructureID); err != nil {
		return nil, err
	}
	if in.ResumeRevision < 1 || in.JobRevision < 1 {
		return nil, types.ErrCareerMatchInvalid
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
		return nil, err
	}
	if basis.Resume.StructureID != in.ResumeStructureID || basis.Resume.Revision != in.ResumeRevision || basis.Job.StructureID != in.JobStructureID || basis.Job.Revision != in.JobRevision {
		return nil, types.ErrCareerConflict
	}
	content, err := careermatchreview.Build(src, nil, true)
	if err != nil {
		return nil, err
	}
	return s.repo.Create(ctx, types.CareerMatchCreate{Basis: basis, Content: content, IdempotencyKey: key})
}
func (s *careerMatchService) Get(ctx context.Context, id string, revision int) (*types.CareerMatchReport, error) {
	if err := matchIdentity(ctx, id); err != nil {
		return nil, err
	}
	if revision < 0 {
		return nil, types.ErrCareerMatchInvalid
	}
	return s.repo.Get(ctx, id, revision)
}
func (s *careerMatchService) List(ctx context.Context, limit, offset int) ([]*types.CareerMatchSummary, int64, error) {
	if err := matchIdentity(ctx); err != nil {
		return nil, 0, err
	}
	if err := matchPaging(limit, offset); err != nil {
		return nil, 0, err
	}
	return s.repo.List(ctx, limit, offset)
}
func (s *careerMatchService) Review(ctx context.Context, id string, in types.CareerMatchReviewWrite) (*types.CareerMatchReport, error) {
	if err := matchIdentity(ctx, id); err != nil {
		return nil, err
	}
	if in.ExpectedRevision < 1 || in.Assessments == nil {
		return nil, types.ErrCareerMatchInvalid
	}
	old, err := s.repo.Get(ctx, id, 0)
	if err != nil {
		return nil, err
	}
	if old == nil {
		return nil, types.ErrCareerNotFound
	}
	if old.Revision != in.ExpectedRevision {
		return nil, types.ErrCareerConflict
	}
	src, err := s.repo.Sources(ctx, old.Basis.Resume.StructureID, old.Basis.Resume.Revision, old.Basis.Job.StructureID, old.Basis.Job.Revision)
	if err != nil {
		return nil, err
	}
	pins, err := careermatchreview.Pins(src)
	if err != nil {
		return nil, err
	}
	if pins.Resume.StructureID != old.Basis.Resume.StructureID || pins.Resume.Revision != old.Basis.Resume.Revision || pins.Job.StructureID != old.Basis.Job.StructureID || pins.Job.Revision != old.Basis.Job.Revision || !structureSameBasis(pins.Resume.Source, old.Basis.Resume.Source) || !structureSameBasis(pins.Job.Source, old.Basis.Job.Source) {
		return nil, types.ErrCareerConflict
	}
	content, err := careermatchreview.Build(src, in.Assessments, false)
	if err != nil {
		return nil, err
	}
	// Storage revalidates the same immutable sources and current membership under
	// its owner lock, preventing a concurrent delete/revocation from resurrecting data.
	return s.repo.Review(ctx, id, in.ExpectedRevision, content)
}
func (s *careerMatchService) Revisions(ctx context.Context, id string, limit, offset int) ([]*types.CareerMatchRevisionSummary, int64, error) {
	if err := matchIdentity(ctx, id); err != nil {
		return nil, 0, err
	}
	if err := matchPaging(limit, offset); err != nil {
		return nil, 0, err
	}
	return s.repo.Revisions(ctx, id, limit, offset)
}
func (s *careerMatchService) Delete(ctx context.Context, id string, revision int) error {
	if err := matchIdentity(ctx, id); err != nil {
		return err
	}
	if revision < 1 {
		return types.ErrCareerMatchInvalid
	}
	return s.repo.Delete(ctx, id, revision)
}
