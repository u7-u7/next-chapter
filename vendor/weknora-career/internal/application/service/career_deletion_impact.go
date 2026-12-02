package service

import (
	"context"
	"encoding/hex"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"strings"
	"time"
)

type careerDeletionImpactService struct {
	repo interfaces.CareerDeletionImpactRepository
	now  func() time.Time
}

func NewCareerDeletionImpactService(r interfaces.CareerDeletionImpactRepository) interfaces.CareerDeletionImpactService {
	return &careerDeletionImpactService{r, func() time.Time { return time.Now().UTC() }}
}
func deletionTargetValid(ctx context.Context, target types.CareerDeletionTarget) error {
	if e := compositionIdentity(ctx, target.ID); e != nil {
		return e
	}
	if target.ExpectedRevision < 1 || (target.Operation != "delete" && !(target.Kind == "memory" && target.Operation == "reject")) {
		return types.ErrCareerInterviewInvalid
	}
	switch target.Kind {
	case "resume", "job", "match", "roadmap", "memory", "interview":
	default:
		return types.ErrCareerInterviewInvalid
	}
	return nil
}
func (s *careerDeletionImpactService) Preview(ctx context.Context, in types.CareerDeletionPreviewWrite) (*types.CareerDeletionImpactPreview, error) {
	if e := deletionTargetValid(ctx, in.Target); e != nil {
		return nil, e
	}
	return s.repo.Preview(ctx, types.CareerDeletionPreviewCreate{Target: in.Target, Now: s.now()})
}
func (s *careerDeletionImpactService) GetPreview(ctx context.Context, id string) (*types.CareerDeletionImpactPreview, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, e
	}
	return s.repo.GetPreview(ctx, id)
}
func (s *careerDeletionImpactService) Apply(ctx context.Context, id string, in types.CareerDeletionApplyWrite) (*types.CareerDeletionResult, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, e
	}
	digest, e := hex.DecodeString(in.ExpectedDigest)
	if e != nil || len(digest) != 32 || strings.ToLower(in.ExpectedDigest) != in.ExpectedDigest || !in.ExplicitCascadeConsent {
		return nil, types.ErrCareerInterviewInvalid
	}
	key, e := interviewPublicKey(in.IdempotencyKey)
	if e != nil {
		return nil, e
	}
	// Do not GetPreview first: repository restores a successful original key even
	// when the preview expired/was purged, before considering a new mutation.
	return s.repo.Apply(ctx, types.CareerDeletionApply{PreviewID: id, ExpectedDigest: in.ExpectedDigest, RequestKey: key, ExplicitCascadeConsent: true, Now: s.now()})
}
