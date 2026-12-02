package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"sync/atomic"
	"time"
)

// Local privacy maintenance deliberately survives operator disablement/removal
// of the remote integration. It never holds a remote client or sends data.
type CareerRecallMaintenance struct {
	repo    interfaces.CareerMemoryRecallRepository
	running atomic.Bool
}

func NewCareerRecallMaintenance(repo interfaces.CareerMemoryRecallRepository) *CareerRecallMaintenance {
	return &CareerRecallMaintenance{repo: repo}
}
func (w *CareerRecallMaintenance) Configured() bool { return w != nil && w.repo != nil }
func (w *CareerRecallMaintenance) Run(ctx context.Context) error {
	if !generationWorkerContext(ctx) {
		return types.ErrCareerForbidden
	}
	if !w.Configured() {
		return types.ErrCareerNativeIndexUnavailable
	}
	if !w.running.CompareAndSwap(false, true) {
		return types.ErrCareerConflict
	}
	defer w.running.Store(false)
	for {
		// Driver errors leave rows for another bounded pass; log/response surfaces
		// must not echo query text or SQL. Read authorization already rejects TTL.
		wait := 10 * time.Second
		if e := w.repo.PurgeExpired(ctx); e != nil {
			wait = 20 * time.Second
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
