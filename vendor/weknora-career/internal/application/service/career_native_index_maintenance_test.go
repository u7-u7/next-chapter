package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

type nativeMaintenanceFixture struct {
	claims, rebuilds int
	first            error
}

func (f *nativeMaintenanceFixture) ClaimCleanup(context.Context) (*types.CareerNativeIndexCleanupLease, error) {
	f.claims++
	e := f.first
	f.first = nil
	return nil, e
}
func (f *nativeMaintenanceFixture) CompleteCleanup(context.Context, types.CareerNativeIndexCleanupLease) (bool, error) {
	return false, errors.New("unexpected cleanup")
}
func (f *nativeMaintenanceFixture) RebuildNext(context.Context) (bool, error) {
	f.rebuilds++
	return false, nil
}

func TestCareerNativeIndexMaintenanceWorkerRetriesAndRejectsCaller(t *testing.T) {
	f := &nativeMaintenanceFixture{first: types.ErrCareerNativeIndexUnavailable}
	w := NewCareerNativeIndexMaintenance(f, time.Second)
	require.ErrorIs(t, w.RunOnce(context.Background()), types.ErrCareerNativeIndexUnavailable)
	require.Equal(t, 1, f.rebuilds, "one unavailable queue must not starve the other")
	ctx := types.WithPrincipal(context.Background(), types.Principal{Type: types.PrincipalWebUser, ID: "synthetic"})
	require.ErrorIs(t, w.RunOnce(ctx), types.ErrCareerForbidden)
	require.Equal(t, 1, f.claims)
	f.first = context.DeadlineExceeded
	bounded, cancel := context.WithTimeout(context.Background(), 2200*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, w.Run(bounded), context.DeadlineExceeded)
	require.GreaterOrEqual(t, f.claims, 3, "an inner operation timeout must not stop the background loop")
	require.Equal(t, f.claims, f.rebuilds)
}
