package service

import (
	"context"
	"errors"
	"github.com/google/uuid"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerstructure"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type careerStructureService struct {
	repo interfaces.CareerStructureRepository
}

func NewCareerStructureService(repo interfaces.CareerStructureRepository) interfaces.CareerStructureService {
	return &careerStructureService{repo: repo}
}

func structureEngineError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, careerstructure.ErrLimit):
		return types.ErrCareerStructureLimit
	case errors.Is(err, careerstructure.ErrInvalidInput):
		return types.ErrCareerStructureInvalid
	default:
		return apperrors.NewServiceUnavailableError("Structured review source is unavailable")
	}
}
func structureIdentity(ctx context.Context, values ...string) error {
	if _, err := types.CareerScopeFromContext(ctx); err != nil {
		return err
	}
	for _, value := range values {
		if _, err := careerDocumentID(value); err != nil {
			return err
		}
	}
	return nil
}
func structurePaging(limit, offset int) error {
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return types.ErrCareerStructureInvalid
	}
	return nil
}
func (s *careerStructureService) Generate(ctx context.Context, kind, documentID, versionID string, input types.CareerStructureCreateWrite) (*types.CareerStructure, error) {
	if err := structureIdentity(ctx, documentID, versionID); err != nil {
		return nil, err
	}
	if kind != types.CareerResume && kind != types.CareerJob {
		return nil, types.ErrCareerNotFound
	}
	key, err := careerRequestKey(input.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	if kind == types.CareerResume && input.ExtractionRunID == nil {
		return nil, types.ErrCareerStructureInvalid
	}
	if input.ExtractionRunID != nil {
		id, e := uuid.Parse(*input.ExtractionRunID)
		if e != nil || id == uuid.Nil || id.String() != *input.ExtractionRunID {
			return nil, types.ErrCareerStructureInvalid
		}
	}
	// Only the owned immutable version in Basis may decide whether a job is
	// manual (run forbidden) or file-backed (matching successful run required).
	source, err := s.repo.Basis(ctx, kind, documentID, versionID, input.ExtractionRunID)
	if err != nil {
		return nil, err
	}
	result, err := careerstructure.Generate(source.Basis, source.Text, source.Blocks)
	if err != nil {
		return nil, structureEngineError(err)
	}
	// The repository revalidates this server-derived immutable basis under the
	// same owner lock as source deletion. Generation never grants authority.
	return s.repo.Create(ctx, types.CareerStructureCreate{Basis: source.Basis, Claims: result.Claims, Diagnostics: result.Diagnostics, IdempotencyKey: key})
}
func (s *careerStructureService) Get(ctx context.Context, id string, revision int) (*types.CareerStructure, error) {
	if err := structureIdentity(ctx, id); err != nil {
		return nil, err
	}
	if revision < 0 {
		return nil, types.ErrCareerStructureInvalid
	}
	return s.repo.Get(ctx, id, revision)
}
func (s *careerStructureService) List(ctx context.Context, kind, documentID, versionID string, limit, offset int) ([]*types.CareerStructureSummary, int64, error) {
	if err := structureIdentity(ctx, documentID, versionID); err != nil {
		return nil, 0, err
	}
	if err := structurePaging(limit, offset); err != nil {
		return nil, 0, err
	}
	if kind != types.CareerResume && kind != types.CareerJob {
		return nil, 0, types.ErrCareerNotFound
	}
	return s.repo.List(ctx, kind, documentID, versionID, limit, offset)
}
func (s *careerStructureService) Review(ctx context.Context, id string, input types.CareerStructureReviewWrite) (*types.CareerStructure, error) {
	if err := structureIdentity(ctx, id); err != nil {
		return nil, err
	}
	if input.ExpectedRevision < 1 || input.Claims == nil {
		return nil, types.ErrCareerStructureInvalid
	}
	previous, err := s.repo.Get(ctx, id, 0)
	if err != nil {
		return nil, err
	}
	if previous.Revision != input.ExpectedRevision {
		return nil, types.ErrCareerConflict
	}
	source, err := s.repo.Basis(ctx, previous.Basis.DocumentKind, previous.Basis.DocumentID, previous.Basis.VersionID, previous.Basis.ExtractionRunID)
	if err != nil {
		return nil, err
	}
	if !structureSameBasis(source.Basis, previous.Basis) {
		return nil, types.ErrCareerConflict
	}
	result, err := careerstructure.Review(previous.Claims, input.Claims, source.Basis, source.Text, source.Blocks)
	if err != nil {
		return nil, structureEngineError(err)
	}
	// A concurrent save fails CAS; no stale Save/upsert can recreate a deleted set.
	return s.repo.Review(ctx, id, input.ExpectedRevision, result.Claims, result.Diagnostics)
}
func structureSameBasis(a, b types.CareerStructureBasis) bool {
	pointerEqual := func(x, y *string) bool { return (x == nil && y == nil) || (x != nil && y != nil && *x == *y) }
	return a.DocumentID == b.DocumentID && a.VersionID == b.VersionID && a.DocumentKind == b.DocumentKind && a.SourceSHA256 == b.SourceSHA256 && a.TextSHA256 == b.TextSHA256 && a.SourceProvenance == b.SourceProvenance && a.SchemaVersion == b.SchemaVersion && a.RulesetVersion == b.RulesetVersion && pointerEqual(a.ExtractionRunID, b.ExtractionRunID) && pointerEqual(a.ParserVersion, b.ParserVersion)
}
func (s *careerStructureService) Revisions(ctx context.Context, id string, limit, offset int) ([]*types.CareerStructureRevisionSummary, int64, error) {
	if err := structureIdentity(ctx, id); err != nil {
		return nil, 0, err
	}
	if err := structurePaging(limit, offset); err != nil {
		return nil, 0, err
	}
	return s.repo.Revisions(ctx, id, limit, offset)
}
