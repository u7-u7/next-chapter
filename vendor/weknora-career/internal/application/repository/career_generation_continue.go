package repository

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"time"
)

// ContinueSend never grants a new delivery. It checks a consumed lease while the
// HTTP request is in flight, so cancel/delete/revocation can abort local work.
// Aborting a local request cannot revoke data already received by a provider.
func (r *careerGenerationRepository) ContinueSend(ctx context.Context, id, token string, at time.Time) (ok bool, err error) {
	now := extractionNow(at)
	err = r.worker(ctx, id, func(tx *gorm.DB, run *types.CareerGenerationRun) error {
		if e := generationExpire(tx, run, now); e != nil {
			return e
		}
		if run.Status != types.CareerGenerationRunning || token == "" || run.LeaseToken != token || run.SendConsumedAt == nil {
			return nil
		}
		_, _, _, code, e := generationLive(tx, run)
		if e != nil {
			return e
		}
		if code != "" {
			return generationTerminal(tx, run, types.CareerGenerationUnknown, "delivery_unknown", now)
		}
		ok = true
		return nil
	})
	return
}
