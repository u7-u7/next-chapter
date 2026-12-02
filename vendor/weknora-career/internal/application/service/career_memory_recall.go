package service

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/Tencent/WeKnora/internal/infrastructure/careeropenviking"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// This port returns identifiers/scores only. No remote snippet can become local
// memory or model context; Result rehydrates every hit from canonical storage.
type CareerRecallRemote interface {
	FindSelected(context.Context, types.CareerScope, []careeropenviking.Ref, string, int) ([]careeropenviking.Candidate, error)
}
type CareerMemoryRecallService struct {
	repo   interfaces.CareerMemoryRecallRepository
	remote CareerRecallRemote
	config CareerProjectionConfig
	worker *CareerProjectionWorker
}

func NewCareerMemoryRecallService(r interfaces.CareerMemoryRecallRepository, remote CareerRecallRemote, c CareerProjectionConfig, w *CareerProjectionWorker) *CareerMemoryRecallService {
	return &CareerMemoryRecallService{r, remote, c, w}
}
func (s *CareerMemoryRecallService) available() bool {
	return s != nil && s.remote != nil && s.config.Enabled && s.worker != nil && s.worker.Configured() && s.worker.Running()
}
func (s *CareerMemoryRecallService) Capabilities(ctx context.Context) (*types.CareerProjectionCapabilities, error) {
	if _, e := types.CareerScopeFromContext(ctx); e != nil {
		return nil, e
	}
	v := &types.CareerProjectionCapabilities{Available: s.available(), RecallAvailable: s.available(), Reason: "disabled", MaxUseHours: 720}
	if v.Available {
		v.Reason = "ready"
		v.Destination = s.config.Destination
	}
	return v, nil
}
func (s *CareerMemoryRecallService) Issue(ctx context.Context, in types.CareerRecallIssue) (*types.CareerRecallView, error) {
	if e := compositionIdentity(ctx); e != nil {
		return nil, e
	}
	if !s.available() {
		return nil, types.ErrCareerNativeIndexUnavailable
	}
	return s.repo.Issue(ctx, types.CareerRecallPrepare{CareerRecallIssue: in, RecipientDigest: s.config.RecipientDigest, Destination: s.config.Destination})
}
func (s *CareerMemoryRecallService) Recent(ctx context.Context) ([]types.CareerRecallView, error) {
	if e := compositionIdentity(ctx); e != nil {
		return nil, e
	}
	return s.repo.Recent(ctx)
}
func (s *CareerMemoryRecallService) Result(ctx context.Context, id string) (*types.CareerRecallResult, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, e
	}
	if !s.available() {
		v, e := s.repo.View(ctx, id)
		if e != nil {
			return nil, e
		}
		return &types.CareerRecallResult{Query: *v, Reason: "disabled", Hits: []types.CareerRecallHit{}}, nil
	}
	return s.repo.Result(ctx, id, s.config.RecipientDigest)
}
func (s *CareerMemoryRecallService) Delete(ctx context.Context, id string) error {
	if e := compositionIdentity(ctx, id); e != nil {
		return e
	}
	return s.repo.Delete(ctx, id)
}
func (s *CareerMemoryRecallService) failed(ctx context.Context, id, code string) (*types.CareerRecallResult, error) {
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if e := s.repo.Fail(finish, id, code); e != nil {
		return nil, e
	}
	return s.Result(finish, id)
}
func (s *CareerMemoryRecallService) Send(ctx context.Context, id string, approved bool, key string) (*types.CareerRecallResult, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, e
	}
	if !approved {
		return nil, types.ErrCareerRecallInvalid
	}
	key, e := memoryKey(key)
	if e != nil {
		return nil, types.ErrCareerRecallInvalid
	}
	v, e := s.repo.View(ctx, id)
	if e != nil {
		return nil, e
	}
	// An already possible transmission is a receipt read, including after a
	// disconnect. A new key cannot turn the same query into a second request.
	if v.Status != "awaiting_consent" {
		return s.Result(ctx, id)
	}
	if !s.available() {
		return nil, types.ErrCareerNativeIndexUnavailable
	}
	scope, e := types.CareerScopeFromContext(ctx)
	if e != nil {
		return nil, e
	}
	dispatch, e := s.repo.Consume(ctx, id, s.config.RecipientDigest, key)
	if e != nil {
		return nil, e
	}
	if dispatch.Replayed {
		return s.Result(ctx, id)
	}
	candidates, e := s.query(ctx, scope, id, dispatch)
	if e != nil {
		code := "provider_failed"
		if errors.Is(e, context.Canceled) || errors.Is(e, context.DeadlineExceeded) {
			code = "cancelled"
		}
		if errors.Is(e, careeropenviking.ErrProtocol) {
			code = "invalid_output"
		}
		return s.failed(ctx, id, code)
	}
	if e = s.repo.Complete(ctx, id, s.config.RecipientDigest, candidates); e != nil {
		return s.failed(ctx, id, "configuration_changed")
	}
	return s.Result(ctx, id)
}
func (s *CareerMemoryRecallService) query(ctx context.Context, scope types.CareerScope, id string, d *types.CareerRecallDispatch) ([]types.CareerRecallCandidate, error) {
	refs := make([]careeropenviking.Ref, 0, len(d.Refs))
	allowed := map[careeropenviking.Ref]string{}
	for _, r := range d.Refs {
		ref := careeropenviking.Ref{MemoryID: r.MemoryID, Revision: r.MemoryRevision, Generation: r.ProjectionID}
		refs = append(refs, ref)
		allowed[ref] = r.ProjectionID
	}
	call, cancel := context.WithDeadline(ctx, d.DeadlineAt)
	defer cancel()
	done := make(chan struct{})
	go watchCareerSend(call, func(check context.Context) error { return s.repo.Check(check, id, s.config.RecipientDigest) }, cancel, done)
	hits, e := s.remote.FindSelected(call, scope, refs, d.Text, d.View.TopK)
	cancel()
	<-done
	if e != nil {
		return nil, e
	}
	if len(hits) > d.View.TopK {
		return nil, careeropenviking.ErrProtocol
	}
	out := []types.CareerRecallCandidate{}
	seen := map[careeropenviking.Ref]bool{}
	for _, hit := range hits {
		projection, ok := allowed[hit.Ref]
		if !ok || seen[hit.Ref] || math.IsNaN(hit.Score) || math.IsInf(hit.Score, 0) {
			return nil, careeropenviking.ErrProtocol
		}
		seen[hit.Ref] = true
		out = append(out, types.CareerRecallCandidate{ProjectionID: projection, Score: hit.Score})
	}
	return out, nil
}
