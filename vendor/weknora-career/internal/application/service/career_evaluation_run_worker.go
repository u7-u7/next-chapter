package service

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/Tencent/WeKnora/internal/infrastructure/careeropenviking"
	"github.com/Tencent/WeKnora/internal/types"
)

func evaluationDisclosureDigest(d types.CareerEvaluationRunDisclosure) string {
	v, _ := generationDigest(d)
	return v
}

func (s *CareerEvaluationRunService) enter() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return false
	}
	select {
	case s.slots <- struct{}{}:
		s.active.Add(1)
		return true
	default:
		return false
	}
}
func (s *CareerEvaluationRunService) leave() { <-s.slots; s.active.Done() }
func evaluationFinishContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
}

// Handle accepts only a canonical UUID in a fresh worker context. Every durable
// gate and every source owner is rehydrated by the repository, never from Redis.
func (s *CareerEvaluationRunService) Handle(ctx context.Context, id string) error {
	if !generationWorkerContext(ctx) || !validTaskUUID(id) {
		return types.ErrCareerForbidden
	}
	if !s.available() {
		return types.ErrCareerEvaluationRunUnavailable
	}
	if !s.enter() {
		return types.ErrCareerEvaluationRunUnavailable
	}
	defer s.leave()
	call, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.ctx, cancel)
	defer func() { stop(); cancel() }()
	lease, e := s.repo.Claim(call, id, s.projection.RecipientDigest)
	if e != nil || lease == nil {
		return evaluationRunError(e)
	}
	defer func() { finish, c := evaluationFinishContext(ctx); defer c(); _ = s.repo.Release(finish, *lease) }()
	if e = s.repo.Native(call, *lease, s.projection.RecipientDigest); e != nil {
		finish, c := evaluationFinishContext(ctx)
		defer c()
		if failure := s.repo.Fail(finish, *lease, "native_failed"); failure != nil {
			return evaluationRunError(failure)
		}
		return evaluationRunError(e)
	}
	for n := 0; n < 50; n++ {
		if !s.available() || call.Err() != nil {
			return evaluationRunError(call.Err())
		}
		d, e := s.repo.Consume(call, *lease, s.projection.RecipientDigest)
		if e != nil || d == nil {
			return evaluationRunError(e)
		}
		hits, elapsed, code := s.execute(call, *lease, d)
		if code == "" && (!s.available() || call.Err() != nil) {
			hits = nil
			code = "configuration_changed"
		}
		finish, c := evaluationFinishContext(ctx)
		e = s.repo.Complete(finish, *lease, d.CaseID, s.projection.RecipientDigest, hits, elapsed, code)
		c()
		if e != nil {
			return evaluationRunError(e)
		}
	}
	return nil
}
func (s *CareerEvaluationRunService) execute(ctx context.Context, lease types.CareerEvaluationRunLease, d *types.CareerEvaluationRunDispatch) ([]types.CareerEvaluationRankedHit, float64, string) {
	if d == nil || d.RunID != lease.ID {
		return nil, 0, "invalid_output"
	}
	var query *types.CareerEvaluationRunQuery
	for i := range d.Disclosure.Cases {
		if d.Disclosure.Cases[i].CaseID == d.CaseID {
			query = &d.Disclosure.Cases[i]
			break
		}
	}
	if query == nil {
		return nil, 0, "invalid_output"
	}
	refs := make([]careeropenviking.Ref, 0, len(d.Disclosure.Manifest))
	allowed := map[careeropenviking.Ref]string{}
	for _, m := range d.Disclosure.Manifest {
		ref := careeropenviking.Ref{MemoryID: m.MemoryID, Revision: m.Revision, Generation: m.ProjectionID}
		refs = append(refs, ref)
		allowed[ref] = m.EvidenceID
	}
	request, e := careeropenviking.DescribeSelected(d.Scope, refs, query.Query, d.Disclosure.K)
	if e != nil || careeropenviking.SelectedRequestDigest(*request) != d.RequestDigest || d.Disclosure.RecipientDigest != s.projection.RecipientDigest || d.Disclosure.Destination != s.projection.Destination {
		return nil, 0, "configuration_changed"
	}
	// The watcher first ticks after 250ms. This synchronous check is mandatory
	// before minting the one-use permit and entering any outbound transport.
	if !s.available() {
		return nil, 0, "configuration_changed"
	}
	if e = s.repo.Check(ctx, lease, d.CaseID, s.projection.RecipientDigest); e != nil {
		return nil, 0, "context_changed"
	}
	binding := careeropenviking.SelectedBinding{RunID: d.RunID, CaseID: d.SendID, RecipientDigest: s.projection.RecipientDigest, PayloadDigest: evaluationDisclosureDigest(d.Disclosure), ProtocolVersion: d.Disclosure.ProtocolVersion, DeadlineAt: d.DeadlineAt}
	permit := careeropenviking.TrustedSelectedPermit(d.Scope, *request, d.RequestDigest, binding, true)
	call, cancel := context.WithDeadline(ctx, d.DeadlineAt)
	defer cancel()
	done := make(chan struct{})
	go watchCareerSend(call, func(check context.Context) error {
		if !s.available() {
			return types.ErrCareerEvaluationRunUnavailable
		}
		return s.repo.Check(check, lease, d.CaseID, s.projection.RecipientDigest)
	}, cancel, done)
	start := time.Now()
	candidates, e := evaluationSelectedSend(call, s.remote, d.Scope, refs, query.Query, d.Disclosure.K, binding, permit)
	elapsed := float64(time.Since(start)) / float64(time.Millisecond)
	if e == nil && call.Err() != nil {
		e = call.Err()
	}
	cancel()
	<-done
	if e != nil {
		code := "provider_failed"
		if errors.Is(e, careeropenviking.ErrProtocol) {
			code = "invalid_output"
		}
		if errors.Is(e, context.Canceled) || errors.Is(e, context.DeadlineExceeded) {
			code = "cancelled"
		}
		return nil, elapsed, code
	}
	if len(candidates) > d.Disclosure.K {
		return nil, elapsed, "invalid_output"
	}
	out := []types.CareerEvaluationRankedHit{}
	seen := map[careeropenviking.Ref]bool{}
	for _, hit := range candidates {
		evidence, ok := allowed[hit.Ref]
		if !ok || seen[hit.Ref] || math.IsNaN(hit.Score) || math.IsInf(hit.Score, 0) {
			return nil, elapsed, "invalid_output"
		}
		seen[hit.Ref] = true
		out = append(out, types.CareerEvaluationRankedHit{EvidenceID: evidence, Score: hit.Score})
	}
	return out, elapsed, ""
}

// Keep panic and remote diagnostics outside persistent error surfaces. A panic
// after durable consumption remains an unknown send, never a retry permission.
func evaluationSelectedSend(ctx context.Context, remote CareerRecallRemote, scope types.CareerScope, refs []careeropenviking.Ref, query string, k int, binding careeropenviking.SelectedBinding, permit careeropenviking.SelectedPermit) (out []careeropenviking.Candidate, err error) {
	defer func() {
		if recover() != nil {
			out = nil
			err = careeropenviking.ErrUnavailable
		}
	}()
	return careeropenviking.SendSelected(ctx, remote, scope, refs, query, k, binding, permit)
}
