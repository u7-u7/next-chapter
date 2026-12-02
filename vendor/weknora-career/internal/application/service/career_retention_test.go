package service

import (
	"context"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type retentionRepoSpy struct {
	interfaces.CareerRetentionRepository
	getCalls, disableCalls, confirmCalls, purgeCalls, sweepCalls int
	confirmed                                                    types.CareerRetentionConfirm
	cancel                                                       context.CancelFunc
	panicAt                                                      string
}

func (r *retentionRepoSpy) Get(context.Context) (*types.CareerRetentionPage, error) {
	r.getCalls++
	return &types.CareerRetentionPage{}, nil
}
func (r *retentionRepoSpy) SetDisabled(context.Context, types.CareerRetentionSettingsWrite) (*types.CareerRetentionPage, error) {
	r.disableCalls++
	return &types.CareerRetentionPage{}, nil
}
func (r *retentionRepoSpy) Confirm(_ context.Context, _ string, in types.CareerRetentionConfirm) (*types.CareerRetentionConfirmation, error) {
	r.confirmCalls++
	r.confirmed = in
	return &types.CareerRetentionConfirmation{AppliedRevision: 1}, nil
}
func (r *retentionRepoSpy) PurgeExpiredPreviews(context.Context) error {
	r.purgeCalls++
	if r.panicAt == "purge" {
		panic("SYNTHETIC_PRIVATE_RETENTION_DRIVER_VALUE")
	}
	if r.cancel != nil {
		r.cancel()
	}
	return nil
}
func (r *retentionRepoSpy) Sweep(context.Context) (bool, error) {
	r.sweepCalls++
	if r.panicAt == "sweep" {
		panic("SYNTHETIC_PRIVATE_RETENTION_DRIVER_VALUE")
	}
	return true, nil
}
func retentionServiceContext() context.Context {
	return types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
}

func TestCareerRetentionServiceDefaultOffStillAllowsWithdrawalAndReceiptRecovery(t *testing.T) {
	repo := &retentionRepoSpy{}
	s := NewCareerRetentionService(repo, nil)
	ctx := retentionServiceContext()
	page, err := s.Get(ctx)
	require.NoError(t, err)
	require.False(t, page.MaintenanceAvailable)
	_, err = s.SetDisabled(ctx, types.CareerRetentionSettingsWrite{CareerRetentionFields: types.CareerRetentionFields{ResumeDays: 30}})
	require.NoError(t, err)
	_, err = s.Confirm(ctx, uuid.NewString(), types.CareerRetentionConfirmWrite{ExpectedDigest: strings.Repeat("a", 64), ExplicitAutomaticCascadeConsent: true, IdempotencyKey: uuid.NewString()})
	require.NoError(t, err)
	require.Equal(t, 1, repo.disableCalls)
	require.False(t, repo.confirmed.ActivationAllowed)
	require.True(t, repo.confirmed.ExplicitAutomaticCascadeConsent)
	require.Len(t, repo.confirmed.RequestKey, 64)
}
func TestCareerRetentionServiceRejectsMachineScopeAndImplicitOrMalformedConsent(t *testing.T) {
	repo := &retentionRepoSpy{}
	s := NewCareerRetentionService(repo, &config.CareerRetentionConfig{Enabled: true})
	ctx := retentionServiceContext()
	_, err := s.Get(types.WithTenantAPIKeyScope(ctx, types.TenantAPIKeyScope{FullAccess: true}))
	require.ErrorIs(t, err, types.ErrCareerForbidden)
	require.Zero(t, repo.getCalls)
	valid := types.CareerRetentionConfirmWrite{ExpectedDigest: strings.Repeat("a", 64), ExplicitAutomaticCascadeConsent: true, IdempotencyKey: uuid.NewString()}
	for _, change := range []func(*types.CareerRetentionConfirmWrite){func(v *types.CareerRetentionConfirmWrite) { v.ExplicitAutomaticCascadeConsent = false }, func(v *types.CareerRetentionConfirmWrite) { v.ExpectedDigest = strings.Repeat("A", 64) }, func(v *types.CareerRetentionConfirmWrite) { v.IdempotencyKey = "not-a-canonical-key" }} {
		bad := valid
		change(&bad)
		_, err = s.Confirm(ctx, uuid.NewString(), bad)
		require.ErrorIs(t, err, types.ErrCareerRetentionInvalid)
	}
	require.Zero(t, repo.confirmCalls)
	_, err = s.SetDisabled(ctx, types.CareerRetentionSettingsWrite{CareerRetentionFields: types.CareerRetentionFields{ResumeDays: -1}})
	require.ErrorIs(t, err, types.ErrCareerRetentionInvalid)
}
func TestCareerRetentionMaintenanceDefaultOffPurgesOnlyAndContainsPrivatePanics(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	repo := &retentionRepoSpy{cancel: cancel}
	w := NewCareerRetentionMaintenance(repo, nil)
	require.ErrorIs(t, w.Run(ctx), context.Canceled)
	require.Equal(t, 1, repo.purgeCalls)
	require.Zero(t, repo.sweepCalls)
	require.ErrorIs(t, w.Run(retentionServiceContext()), types.ErrCareerForbidden)
	for _, where := range []string{"purge", "sweep"} {
		repo := &retentionRepoSpy{panicAt: where}
		w := NewCareerRetentionMaintenance(repo, &config.CareerRetentionConfig{Enabled: true})
		worked, err := w.pass(context.Background())
		require.False(t, worked)
		require.ErrorIs(t, err, types.ErrCareerRetentionUnavailable)
		require.False(t, strings.Contains(err.Error(), "PRIVATE"))
	}
}
