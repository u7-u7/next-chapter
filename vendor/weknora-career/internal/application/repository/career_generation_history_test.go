package repository

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestCareerGenerationPostgresHistoryNeverMutatesExpiredLease(t *testing.T) {
	for _, consumed := range []bool{false, true} {
		name := "lost_pre_send"
		if consumed {
			name = "consumed_uncertain"
		}
		t.Run(name, func(t *testing.T) {
			f := generationPG(t)
			ctx, c := f.generationCommand(t)
			c.Now = time.Now().UTC().Add(-time.Minute).Truncate(time.Microsecond)
			run, e := f.generations.Create(ctx, c)
			require.NoError(t, e)
			lease, e := f.generations.Claim(context.Background(), run.ID, c.Now.Add(time.Second))
			require.NoError(t, e)
			require.NotNil(t, lease)
			if consumed {
				ok, e := f.generations.ConsumeSend(context.Background(), run.ID, lease.Token, c.ModelDigest, c.PayloadDigest, c.Now.Add(2*time.Second))
				require.NoError(t, e)
				require.True(t, ok)
			}
			var before types.CareerGenerationRun
			require.NoError(t, f.db.Take(&before, "id=?", run.ID).Error)
			require.Equal(t, "running", before.Status)
			require.True(t, before.DeadlineAt.Before(time.Now()))
			rows, total, e := f.generations.List(ctx, c.CompositionID, 20, 0)
			require.NoError(t, e)
			require.EqualValues(t, 1, total)
			require.Len(t, rows, 1)
			require.Equal(t, "running", rows[0].Status)
			require.True(t, before.DeadlineAt.Equal(rows[0].DeadlineAt), "public UTC normalization must preserve the exact deadline instant")
			var after types.CareerGenerationRun
			require.NoError(t, f.db.Take(&after, "id=?", run.ID).Error)
			require.Equal(t, before, after, "history must preserve status, lease, deadline, dispatch counters and all persisted fields")
			// Explicit maintenance still handles expiry; the read-only change does not
			// remove the worker's recovery/unknown classification responsibility.
			_, e = f.generations.Reconcile(context.Background(), time.Now().UTC(), 20)
			require.NoError(t, e)
			require.NoError(t, f.db.Take(&after, "id=?", run.ID).Error)
			if consumed {
				require.Equal(t, "unknown", after.Status)
			} else {
				require.Equal(t, "queued", after.Status)
			}
		})
	}
}
