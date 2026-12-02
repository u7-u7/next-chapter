package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"reflect"

	"github.com/Tencent/WeKnora/internal/infrastructure/careerdocx"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type careerSourceTextExportService struct {
	repo   interfaces.CareerSourceTextRepository
	render func(string) ([]byte, error)
}

func NewCareerSourceTextExportService(repo interfaces.CareerSourceTextRepository) interfaces.CareerSourceTextExportService {
	return &careerSourceTextExportService{repo: repo, render: careerdocx.RenderSourceText}
}
func sourceTextSnapshotValid(ctx context.Context, id string, s *types.CareerSourceTextSnapshot) error {
	scope, err := types.CareerScopeFromContext(ctx)
	if err != nil {
		return err
	}
	if s == nil || s.RunID != id || s.TenantID != scope.TenantID || s.SubjectID != scope.SubjectID {
		return types.ErrCareerNotFound
	}
	if err = compositionIdentity(ctx, s.DocumentID, s.VersionID); err != nil {
		return types.ErrCareerConflict
	}
	hash := sha256.Sum256([]byte(s.Text))
	sourceHash, e := hex.DecodeString(s.SourceSHA256)
	if (s.DocumentKind != types.CareerResume && s.DocumentKind != types.CareerJob) || s.ParserVersion == "" || e != nil || len(sourceHash) != 32 || s.TextSHA256 != hex.EncodeToString(hash[:]) || s.MembershipID == 0 {
		return types.ErrCareerConflict
	}
	return nil
}
func (s *careerSourceTextExportService) DOCX(ctx context.Context, id string) ([]byte, error) {
	if err := compositionIdentity(ctx, id); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	before, err := s.repo.Snapshot(ctx, id)
	if err != nil {
		return nil, err
	}
	if err = sourceTextSnapshotValid(ctx, id, before); err != nil {
		return nil, err
	}
	// Capture a value so an implementation cannot mutate our prior snapshot.
	frozen := *before
	payload, err := s.render(frozen.Text)
	if err != nil {
		return nil, err
	}
	if len(payload) == 0 || len(payload) > careerdocx.MaxOutputBytes {
		return nil, careerdocx.ErrSourceTextLimit
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	after, err := s.repo.Snapshot(ctx, id)
	if err != nil {
		return nil, err
	}
	if err = sourceTextSnapshotValid(ctx, id, after); err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(frozen, *after) {
		return nil, types.ErrCareerConflict
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	return payload, nil
}
