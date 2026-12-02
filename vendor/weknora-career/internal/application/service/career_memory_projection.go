package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// Frozen operator configuration. It contains no authentication secret and never
// accepts a browser-supplied address, recipient digest or worker observation.
type CareerProjectionConfig struct {
	Enabled                      bool
	Destination, RecipientDigest string
}
type CareerProjectionService struct {
	repo   interfaces.CareerMemoryProjectionRepository
	config CareerProjectionConfig
	worker *CareerProjectionWorker
}

func NewCareerProjectionService(r interfaces.CareerMemoryProjectionRepository, c CareerProjectionConfig, w *CareerProjectionWorker) *CareerProjectionService {
	return &CareerProjectionService{r, c, w}
}
func (s *CareerProjectionService) available() bool {
	return s != nil && s.config.Enabled && s.worker != nil && s.worker.Configured() && s.worker.Running()
}
func (s *CareerProjectionService) Capabilities(ctx context.Context) (*types.CareerProjectionCapabilities, error) {
	if _, e := types.CareerScopeFromContext(ctx); e != nil {
		return nil, e
	}
	v := &types.CareerProjectionCapabilities{Available: s.available(), Reason: "disabled", MaxUseHours: 720, RecallAvailable: s.available()}
	if v.Available {
		v.Reason = "ready"
		v.Destination = s.config.Destination
	}
	return v, nil
}
func (s *CareerProjectionService) Issue(ctx context.Context, in types.CareerProjectionIssue) (*types.CareerProjectionPreview, error) {
	if e := compositionIdentity(ctx, in.MemoryID); e != nil {
		return nil, e
	}
	if !s.available() {
		return nil, types.ErrCareerNativeIndexUnavailable
	}
	v, e := s.repo.Prepare(ctx, types.CareerProjectionPrepare{MemoryID: in.MemoryID, ExpectedRevision: in.ExpectedRevision, Purpose: in.Purpose, UseUntil: in.UseUntil, Destination: s.config.Destination, RecipientDigest: s.config.RecipientDigest})
	if e != nil {
		return nil, e
	}
	return &types.CareerProjectionPreview{ID: v.ID, MemoryID: v.MemoryID, MemoryRevision: v.MemoryRevision, Content: v.Content, Purpose: v.Purpose, Destination: v.Destination, UseUntil: v.UseUntil, ExpiresAt: v.ExpiresAt}, nil
}
func (s *CareerProjectionService) view(v *types.CareerMemoryProjection) *types.CareerProjectionView {
	return &types.CareerProjectionView{ID: v.ID, MemoryID: v.MemoryID, MemoryRevision: v.MemoryRevision, Purpose: v.Purpose, Destination: v.Destination, UseUntil: v.UseUntil, CreatedAt: v.CreatedAt, RetiredAt: v.RetiredAt, SendStarted: v.SendStartedAt != nil, Acknowledged: v.AcknowledgedAt != nil, Ready: v.RetiredAt == nil && v.ReadyAt != nil && s.available() && v.RecipientDigest == s.config.RecipientDigest, CleanupState: v.CleanupState, ErrorCode: v.ErrorCode}
}
func (s *CareerProjectionService) Confirm(ctx context.Context, id string, in types.CareerProjectionApprove) (*types.CareerProjectionView, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, e
	}
	key, e := memoryKey(in.IdempotencyKey)
	if e != nil {
		return nil, types.ErrCareerProjectionInvalid
	}
	if !in.ExplicitConfirm {
		return nil, types.ErrCareerProjectionInvalid
	}
	// Deployment pause rejects new confirmation calls; owner status/revoke APIs
	// remain available independently of outbound sending.
	if !s.available() {
		return nil, types.ErrCareerNativeIndexUnavailable
	}
	v, e := s.repo.Confirm(ctx, types.CareerProjectionConfirm{IntentID: id, RequestKey: key, ExplicitConfirm: true, RecipientDigest: s.config.RecipientDigest})
	if e != nil {
		return nil, e
	}
	return s.view(v), nil
}
func (s *CareerProjectionService) Get(ctx context.Context, id string) (*types.CareerProjectionView, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, e
	}
	v, e := s.repo.Get(ctx, id)
	if e != nil {
		return nil, e
	}
	return s.view(v), nil
}
func (s *CareerProjectionService) List(ctx context.Context, id string, limit, offset int) ([]types.CareerProjectionView, int64, error) {
	if e := compositionIdentity(ctx); e != nil {
		return nil, 0, e
	}
	rows, total, e := s.repo.List(ctx, id, limit, offset)
	if e != nil {
		return nil, 0, e
	}
	out := []types.CareerProjectionView{}
	for i := range rows {
		out = append(out, *s.view(&rows[i]))
	}
	return out, total, nil
}
func (s *CareerProjectionService) Revoke(ctx context.Context, id string) (*types.CareerProjectionView, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, e
	}
	v, e := s.repo.Revoke(ctx, id)
	if e != nil {
		return nil, e
	}
	return s.view(v), nil
}
