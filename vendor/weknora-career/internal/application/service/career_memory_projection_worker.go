package service

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Tencent/WeKnora/internal/infrastructure/careeropenviking"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// CareerProjectionRemote does not decide permission. Only repository-issued
// immutable generations and the canonical snapshot may cross this boundary.
type CareerProjectionRemote interface {
	Write(context.Context, types.CareerScope, careeropenviking.Ref, *types.CareerMemorySnapshot) error
	Delete(context.Context, types.CareerScope, careeropenviking.Ref) error
	Observe(context.Context, types.CareerScope, careeropenviking.Ref, string) (*careeropenviking.Observation, error)
}

// CareerProjectionWorker owns no detached tasks: ResourceCleaner cancels Run
// and waits for it. Turning off new writes still permits retained cleanup work.
type CareerProjectionWorker struct {
	repo        interfaces.CareerMemoryProjectionRepository
	remote      CareerProjectionRemote
	recipient   string
	allowWrites bool
	running     atomic.Bool
}

func NewCareerProjectionWorker(repo interfaces.CareerMemoryProjectionRepository, remote CareerProjectionRemote, recipient string, allowWrites bool) *CareerProjectionWorker {
	return &CareerProjectionWorker{repo: repo, remote: remote, recipient: recipient, allowWrites: allowWrites}
}

func (w *CareerProjectionWorker) Configured() bool {
	if w == nil || w.repo == nil || w.remote == nil || len(w.recipient) != 64 || strings.ToLower(w.recipient) != w.recipient {
		return false
	}
	_, e := hex.DecodeString(w.recipient)
	return e == nil
}
func (w *CareerProjectionWorker) Running() bool { return w != nil && w.running.Load() }

// Raw SQL/driver and remote diagnostics never escape this maintenance port.
func projectionWorkerError(e error) error {
	if e == nil {
		return nil
	}
	if errors.Is(e, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(e, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return careeropenviking.ErrUnavailable
}

func (w *CareerProjectionWorker) RunOnce(ctx context.Context) error {
	if !generationWorkerContext(ctx) {
		return types.ErrCareerForbidden
	}
	if !w.Configured() {
		return careeropenviking.ErrUnavailable
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	lease, e := w.repo.Claim(ctx)
	if e != nil || lease == nil {
		return projectionWorkerError(e)
	}
	observation, acknowledged, e := w.process(ctx, *lease)
	// Even shutdown/lease loss must retain a known original write completion.
	// Complete itself fences publication and can only settle the original token.
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if completeError := w.repo.Complete(finish, *lease, observation, acknowledged); completeError != nil {
		return projectionWorkerError(completeError)
	}
	return projectionWorkerError(e)
}

func (w *CareerProjectionWorker) work(ctx context.Context, lease types.CareerProjectionLease) (*types.CareerMemoryProjection, error) {
	row, e := w.repo.Work(ctx, lease, w.recipient)
	if e != nil || row == nil {
		return nil, e
	}
	if row.ID != lease.ID || row.RecipientDigest != w.recipient || row.LeaseToken == nil || *row.LeaseToken != lease.Token || row.LeaseUntil == nil || !time.Now().Before(*row.LeaseUntil) {
		return nil, careeropenviking.ErrUnavailable
	}
	return row, nil
}

func (w *CareerProjectionWorker) process(ctx context.Context, lease types.CareerProjectionLease) (types.CareerProjectionObservation, bool, error) {
	row, e := w.work(ctx, lease)
	if e != nil || row == nil {
		return types.CareerProjectionObservation{}, false, e
	}
	// Leave time for durable completion, rather than observing after another
	// worker could have acquired this generation's lease.
	deadline := minTime(time.Now().Add(20*time.Second), row.LeaseUntil.Add(-time.Second))
	io, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	acknowledged, e := w.maybeWrite(io, lease, row)
	if e != nil {
		return types.CareerProjectionObservation{}, acknowledged, e
	}
	// A consent/source may have changed while an actual request was in flight.
	// Re-read before choosing reconciliation versus deletion; neither resends.
	row, e = w.work(io, lease)
	if e != nil || row == nil {
		return types.CareerProjectionObservation{}, acknowledged, e
	}
	if row.RetiredAt == nil && row.SendStartedAt == nil {
		return types.CareerProjectionObservation{}, acknowledged, nil
	}
	observation, e := w.reconcile(io, row)
	return observation, acknowledged, e
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func (w *CareerProjectionWorker) maybeWrite(ctx context.Context, lease types.CareerProjectionLease, row *types.CareerMemoryProjection) (bool, error) {
	if row.RetiredAt != nil || row.SendStartedAt != nil || !w.allowWrites {
		return false, nil
	}
	memory, e := w.repo.ConsumeWrite(ctx, lease, w.recipient)
	if e != nil || memory == nil {
		return false, e // A budget denial yields no body, not an empty write.
	}
	row, e = w.work(ctx, lease)
	if e != nil || row == nil || row.RetiredAt != nil {
		return false, e
	}
	return w.write(ctx, lease, row, memory)
}

func projectionTarget(row *types.CareerMemoryProjection) (types.CareerScope, careeropenviking.Ref) {
	return types.CareerScope{TenantID: row.TenantID, SubjectID: row.SubjectID}, careeropenviking.Ref{MemoryID: row.MemoryID, Revision: row.MemoryRevision, Generation: row.ID}
}

func (w *CareerProjectionWorker) write(ctx context.Context, lease types.CareerProjectionLease, row *types.CareerMemoryProjection, memory *types.CareerMemorySnapshot) (bool, error) {
	call, cancel := context.WithDeadline(ctx, row.UseUntil)
	defer cancel()
	if call.Err() != nil {
		return false, call.Err()
	}
	done := make(chan struct{})
	go watchCareerSend(call, func(check context.Context) error {
		current, e := w.work(check, lease)
		if e != nil || current == nil || current.RetiredAt != nil {
			return careeropenviking.ErrUnavailable
		}
		return nil
	}, cancel, done)
	scope, ref := projectionTarget(row)
	e := w.remote.Write(call, scope, ref, memory)
	cancel()
	<-done
	// Only a complete successful Write means this sender is known settled.
	// Observe matching cannot establish that an older request has finished.
	return e == nil, e
}

func (w *CareerProjectionWorker) reconcile(ctx context.Context, row *types.CareerMemoryProjection) (types.CareerProjectionObservation, error) {
	scope, ref := projectionTarget(row)
	if row.RetiredAt != nil {
		if e := w.remote.Delete(ctx, scope, ref); e != nil && !errors.Is(e, careeropenviking.ErrNotFound) {
			return types.CareerProjectionObservation{}, e
		}
	}
	v, e := w.remote.Observe(ctx, scope, ref, row.BodySHA256)
	if e != nil || v == nil {
		if e == nil {
			e = careeropenviking.ErrProtocol
		}
		return types.CareerProjectionObservation{}, e
	}
	return types.CareerProjectionObservation{
		Matching:  v.ContentState == "matching" && v.MetadataState == "present" && v.RetrievalState == "visible",
		AllAbsent: v.ContentState == "absent" && v.MetadataState == "absent" && v.RetrievalState == "absent",
	}, nil
}

func (w *CareerProjectionWorker) Run(ctx context.Context) error {
	if !generationWorkerContext(ctx) {
		return types.ErrCareerForbidden
	}
	if !w.Configured() {
		return careeropenviking.ErrUnavailable
	}
	if !w.running.CompareAndSwap(false, true) {
		return types.ErrCareerConflict
	}
	defer w.running.Store(false)
	for {
		e := w.RunOnce(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		wait := time.Second
		if e != nil {
			wait = 2 * time.Second
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
