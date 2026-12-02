package service

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

type CareerEvaluationRunConfig struct{ Enabled bool }

func validTaskUUID(id string) bool {
	v, e := uuid.Parse(id)
	return e == nil && v != uuid.Nil && v.String() == id
}

type CareerEvaluationRunService struct {
	repo       interfaces.CareerEvaluationRunRepository
	remote     CareerRecallRemote
	config     CareerEvaluationRunConfig
	projection CareerProjectionConfig
	worker     *CareerProjectionWorker
	enqueue    func(context.Context, string) error
	ctx        context.Context
	cancel     context.CancelFunc
	running    atomic.Bool
	mu         sync.Mutex
	closing    bool
	active     sync.WaitGroup
	slots      chan struct{}
}

func NewCareerEvaluationRunService(repo interfaces.CareerEvaluationRunRepository, remote CareerRecallRemote, cfg CareerEvaluationRunConfig, projection CareerProjectionConfig, worker *CareerProjectionWorker, enqueue func(context.Context, string) error) *CareerEvaluationRunService {
	ctx, cancel := context.WithCancel(context.Background())
	return &CareerEvaluationRunService{repo: repo, remote: remote, config: cfg, projection: projection, worker: worker, enqueue: enqueue, ctx: ctx, cancel: cancel, slots: make(chan struct{}, 2)}
}
func (s *CareerEvaluationRunService) Configured() bool {
	return s != nil && s.repo != nil && s.config.Enabled && s.remote != nil && s.projection.Enabled && s.worker != nil && s.worker.Configured() && s.enqueue != nil
}
func (s *CareerEvaluationRunService) available() bool {
	return s.Configured() && s.worker.Running() && s.ctx.Err() == nil
}
func evaluationRunError(e error) error {
	if e == nil {
		return nil
	}
	for _, known := range []error{types.ErrCareerForbidden, types.ErrCareerNotFound, types.ErrCareerConflict, types.ErrCareerEvaluationInvalid, types.ErrCareerEvaluationLimit, types.ErrCareerEvaluationRunUnavailable, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(e, known) {
			return known
		}
	}
	return types.ErrCareerEvaluationRunUnavailable
}
func (s *CareerEvaluationRunService) authorize(ctx context.Context, ids ...string) error {
	if e := compositionIdentity(ctx, ids...); e != nil {
		return e
	}
	if s == nil || s.repo == nil {
		return types.ErrCareerEvaluationRunUnavailable
	}
	return evaluationRunError(s.repo.Authorize(ctx))
}
func (s *CareerEvaluationRunService) Capabilities(ctx context.Context) (*types.CareerEvaluationRunCapabilities, error) {
	if e := s.authorize(ctx); e != nil {
		return nil, e
	}
	out := &types.CareerEvaluationRunCapabilities{Reason: "disabled", NativeAlgorithm: types.CareerEvaluationNativeAlgorithm, NativeEngineVersion: types.CareerEvaluationNativeEngine}
	if !s.available() {
		return out, nil
	}
	available, e := s.repo.Available(ctx)
	if e != nil {
		return nil, evaluationRunError(e)
	}
	if !available {
		out.Reason = "native_unavailable"
		return out, nil
	}
	out.Available, out.Reason, out.Destination = true, "ready", s.projection.Destination
	return out, nil
}
func (s *CareerEvaluationRunService) Issue(ctx context.Context, id string, in types.CareerEvaluationRunIssueWrite) (*types.CareerEvaluationRun, error) {
	if e := s.authorize(ctx, id); e != nil {
		return nil, e
	}
	if !s.available() {
		return nil, types.ErrCareerEvaluationRunUnavailable
	}
	row, e := s.repo.Issue(ctx, types.CareerEvaluationRunIssue{DatasetID: id, CareerEvaluationRunIssueWrite: in, RecipientDigest: s.projection.RecipientDigest, Destination: s.projection.Destination})
	return row, evaluationRunError(e)
}
func (s *CareerEvaluationRunService) Get(ctx context.Context, id string) (*types.CareerEvaluationRun, error) {
	if e := s.authorize(ctx, id); e != nil {
		return nil, e
	}
	v, e := s.repo.Get(ctx, id)
	return v, evaluationRunError(e)
}
func (s *CareerEvaluationRunService) List(ctx context.Context, id string, limit, offset int) ([]types.CareerEvaluationRun, int64, error) {
	if e := s.authorize(ctx, id); e != nil {
		return nil, 0, e
	}
	v, n, e := s.repo.List(ctx, id, limit, offset)
	return v, n, evaluationRunError(e)
}
func (s *CareerEvaluationRunService) Confirm(ctx context.Context, id string, in types.CareerEvaluationRunConfirmWrite) (*types.CareerEvaluationRun, error) {
	if e := s.authorize(ctx, id); e != nil {
		return nil, e
	}
	if !in.ApproveConfirmed {
		return nil, types.ErrCareerEvaluationInvalid
	}
	key, e := memoryKey(in.IdempotencyKey)
	if e != nil {
		return nil, types.ErrCareerEvaluationInvalid
	}
	prior, e := s.repo.Get(ctx, id)
	if e != nil {
		return nil, evaluationRunError(e)
	}
	if prior.ConfirmedAt == nil && !s.available() {
		return nil, types.ErrCareerEvaluationRunUnavailable
	}
	recipient := s.projection.RecipientDigest
	if prior.ConfirmedAt != nil {
		recipient = prior.Disclosure.RecipientDigest
	}
	row, fresh, e := s.repo.Confirm(ctx, types.CareerEvaluationRunConfirm{ID: id, RequestKey: key, RecipientDigest: recipient})
	if e != nil {
		return nil, evaluationRunError(e)
	}
	if fresh {
		// Queue loss leaves a durable queued run for Reconcile. Never roll back
		// consent or perform IO inline merely because Redis acknowledgement failed.
		if e = s.enqueue(ctx, row.ID); e != nil {
			return row, types.ErrCareerEvaluationRunUnavailable
		}
	}
	return row, nil
}
func (s *CareerEvaluationRunService) Cancel(ctx context.Context, id string) (*types.CareerEvaluationRun, error) {
	if e := s.authorize(ctx, id); e != nil {
		return nil, e
	}
	v, e := s.repo.Cancel(ctx, id)
	return v, evaluationRunError(e)
}
func (s *CareerEvaluationRunService) Reconcile(ctx context.Context) error {
	if !generationWorkerContext(ctx) {
		return types.ErrCareerForbidden
	}
	if !s.available() {
		return types.ErrCareerEvaluationRunUnavailable
	}
	ids, e := s.repo.Pending(ctx)
	if e != nil {
		return evaluationRunError(e)
	}
	for _, id := range ids {
		if !validTaskUUID(id) {
			return types.ErrCareerEvaluationRunUnavailable
		}
		if e = s.enqueue(ctx, id); e != nil {
			return types.ErrCareerEvaluationRunUnavailable
		}
	}
	return nil
}
func (s *CareerEvaluationRunService) Run(ctx context.Context) error {
	if !generationWorkerContext(ctx) {
		return types.ErrCareerForbidden
	}
	if !s.Configured() {
		return types.ErrCareerEvaluationRunUnavailable
	}
	if !s.running.CompareAndSwap(false, true) {
		return types.ErrCareerConflict
	}
	defer s.running.Store(false)
	for {
		_ = s.Reconcile(ctx)
		timer := time.NewTimer(10 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-s.ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}
func (s *CareerEvaluationRunService) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.closing = true
	s.cancel()
	s.mu.Unlock()
	done := make(chan struct{})
	go func() { s.active.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *CareerEvaluationRunService) AnswerInputs(ctx context.Context, id, caseID string) (*types.CareerEvaluationAnswerInputs, error) {
	if e := s.authorize(ctx, id, caseID); e != nil {
		return nil, e
	}
	v, e := s.repo.AnswerInputs(ctx, id, caseID)
	return v, evaluationRunError(e)
}
