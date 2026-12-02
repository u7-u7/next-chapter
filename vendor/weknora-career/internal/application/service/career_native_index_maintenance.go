package service

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// Server worker managed by ResourceCleaner. Run is blocking and owns no
// detached goroutines; privacy maintenance is independent of the search flag.
type CareerNativeIndexMaintenance struct {
	repo     interfaces.CareerNativeIndexMaintenanceRepository
	interval time.Duration
	running  atomic.Bool
}

func (w *CareerNativeIndexMaintenance) Configured() bool { return w != nil && w.repo != nil }
func (w *CareerNativeIndexMaintenance) Running() bool    { return w != nil && w.running.Load() }

func NewCareerNativeIndexMaintenance(repo interfaces.CareerNativeIndexMaintenanceRepository, interval time.Duration) *CareerNativeIndexMaintenance {
	if interval < time.Second {
		interval = time.Second
	}
	return &CareerNativeIndexMaintenance{repo: repo, interval: interval}
}

// RunOnce attempts both queues even when one fails. It never logs source data,
// task IDs, SQL or driver errors; receipts remain the authoritative completion.
func (w *CareerNativeIndexMaintenance) RunOnce(ctx context.Context) error {
	if !generationWorkerContext(ctx) {
		return types.ErrCareerForbidden
	}
	if w == nil || w.repo == nil {
		return types.ErrCareerNativeIndexUnavailable
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var first error
	lease, e := w.repo.ClaimCleanup(ctx)
	if e != nil {
		first = e
	} else if lease != nil {
		_, first = w.repo.CompleteCleanup(ctx, *lease)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	_, e = w.repo.RebuildNext(ctx)
	if first != nil {
		return first
	}
	return e
}

func (w *CareerNativeIndexMaintenance) Run(ctx context.Context) error {
	if !generationWorkerContext(ctx) {
		return types.ErrCareerForbidden
	}
	if w == nil || w.repo == nil {
		return types.ErrCareerNativeIndexUnavailable
	}
	if !w.running.CompareAndSwap(false, true) {
		return types.ErrCareerConflict
	}
	defer w.running.Store(false)
	for {
		// Errors leave persistent pending/leased work for retry. A task failure
		// must not stop all future privacy cleanup or be misreported as success.
		err := w.RunOnce(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		wait := max(w.interval, time.Second)
		if err != nil {
			wait = max(wait, 2*time.Second)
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
