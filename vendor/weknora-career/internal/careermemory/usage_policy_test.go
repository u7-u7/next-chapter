package careermemory

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestMemoryUsagePolicyNilConfirmationIsStorageOnly(t *testing.T) {
	input := fixture()
	now := input.UpdatedAt.Add(time.Minute)
	confirmed, e := Confirm(input, input.Revision, true, now)
	require.NoError(t, e)
	require.Nil(t, confirmed.UsagePolicy)
	require.NoError(t, ValidateSnapshot(confirmed))
	require.ErrorIs(t, CanUse(confirmed, "interview_practice", now), types.ErrCareerMemoryContextChanged)
	raw, e := json.Marshal(confirmed)
	require.NoError(t, e)
	require.NotContains(t, string(raw), "usage_policy")
}
func TestMemoryUsagePolicyShapeAndConfirmationBounds(t *testing.T) {
	input := fixture()
	now := input.UpdatedAt.Add(time.Minute)
	good := func() *types.CareerMemoryUsagePolicy {
		return &types.CareerMemoryUsagePolicy{Purposes: []string{"interview_practice", "learning_plan", "career_coaching"}, UseUntil: now.Add(time.Hour)}
	}
	require.ErrorIs(t, ValidateUsagePolicy(nil), types.ErrCareerMemoryInvalid)
	for _, change := range []func(*types.CareerMemoryUsagePolicy){func(v *types.CareerMemoryUsagePolicy) { v.Purposes = nil }, func(v *types.CareerMemoryUsagePolicy) { v.Purposes = []string{} }, func(v *types.CareerMemoryUsagePolicy) {
		v.Purposes = []string{"interview_practice", "interview_practice"}
	}, func(v *types.CareerMemoryUsagePolicy) { v.Purposes = []string{"all"} }, func(v *types.CareerMemoryUsagePolicy) { v.Purposes = append(v.Purposes, "interview_practice") }, func(v *types.CareerMemoryUsagePolicy) { v.UseUntil = time.Time{} }, func(v *types.CareerMemoryUsagePolicy) { v.UseUntil = v.UseUntil.In(time.FixedZone("+08", 8*3600)) }} {
		policy := good()
		change(policy)
		require.ErrorIs(t, ValidateUsagePolicy(policy), types.ErrCareerMemoryInvalid)
		_, e := ConfirmWithPolicy(input, input.Revision, true, policy, now)
		require.ErrorIs(t, e, types.ErrCareerMemoryInvalid)
	}
	for _, deadline := range []time.Time{now.Add(-time.Second), now, now.Add(720*time.Hour + time.Microsecond)} {
		policy := good()
		policy.UseUntil = deadline
		require.NoError(t, ValidateUsagePolicy(policy))
		_, e := ConfirmWithPolicy(input, input.Revision, true, policy, now)
		require.ErrorIs(t, e, types.ErrCareerMemoryInvalid)
	}
	policy := good()
	policy.UseUntil = now.Add(720 * time.Hour)
	confirmed, e := ConfirmWithPolicy(input, input.Revision, true, policy, now)
	require.NoError(t, e)
	require.Equal(t, policy, confirmed.UsagePolicy)
	_, e = ConfirmWithPolicy(input, input.Revision, false, policy, now)
	require.ErrorIs(t, e, types.ErrCareerMemoryInvalid)
}
func TestMemoryUsagePolicyCopiesClearsOnEditAndAllowsExpiredReadonly(t *testing.T) {
	input := fixture()
	now := input.UpdatedAt.Add(time.Minute)
	policy := &types.CareerMemoryUsagePolicy{Purposes: []string{"career_coaching", "interview_practice"}, UseUntil: now.Add(time.Hour)}
	confirmed, e := ConfirmWithPolicy(input, input.Revision, true, policy, now)
	require.NoError(t, e)
	require.Equal(t, []string{"career_coaching", "interview_practice"}, confirmed.UsagePolicy.Purposes, "do not silently reorder explicit policy")
	policy.Purposes[0] = "learning_plan"
	policy.UseUntil = policy.UseUntil.Add(time.Hour)
	require.Equal(t, "career_coaching", confirmed.UsagePolicy.Purposes[0])
	require.Equal(t, now.Add(time.Hour), confirmed.UsagePolicy.UseUntil)
	require.Nil(t, input.UsagePolicy)
	require.NoError(t, CanUse(confirmed, "interview_practice", now))
	require.NoError(t, CanUse(confirmed, "career_coaching", now))
	require.ErrorIs(t, CanUse(confirmed, "learning_plan", now), types.ErrCareerMemoryContextChanged)
	require.ErrorIs(t, CanUse(confirmed, "unknown", now), types.ErrCareerMemoryContextChanged)
	require.ErrorIs(t, CanUse(confirmed, "interview_practice", confirmed.UsagePolicy.UseUntil), types.ErrCareerMemoryContextChanged)
	require.NoError(t, ValidateSnapshot(confirmed), "readonly validation must not depend on current wall clock")
	edited, e := Edit(confirmed, confirmed.CareerMemoryContent, confirmed.Revision, now.Add(time.Minute))
	require.NoError(t, e)
	require.Nil(t, edited.UsagePolicy)
	require.Nil(t, edited.ConfirmedRevision)
	require.Equal(t, types.CareerMemoryPending, edited.Status)
	require.NotNil(t, confirmed.UsagePolicy)
	require.ErrorIs(t, CanUse(edited, "interview_practice", now.Add(time.Minute)), types.ErrCareerMemoryContextChanged)
	again, e := Confirm(edited, edited.Revision, true, now.Add(2*time.Minute))
	require.NoError(t, e)
	require.Nil(t, again.UsagePolicy, "old native policy is never inherited by confirmation")
}
func TestMemoryUsagePolicySnapshotRejectsForgedStateOrWindow(t *testing.T) {
	input := fixture()
	now := input.UpdatedAt.Add(time.Minute)
	policy := &types.CareerMemoryUsagePolicy{Purposes: []string{"interview_practice"}, UseUntil: now.Add(time.Hour)}
	input.UsagePolicy = policy
	require.ErrorIs(t, ValidateSnapshot(input), types.ErrCareerMemoryInvalid)
	input.UsagePolicy = nil
	confirmed, e := ConfirmWithPolicy(input, input.Revision, true, policy, now)
	require.NoError(t, e)
	confirmed.UsagePolicy.UseUntil = confirmed.UpdatedAt
	require.ErrorIs(t, ValidateSnapshot(confirmed), types.ErrCareerMemoryInvalid)
	confirmed.UsagePolicy.UseUntil = confirmed.UpdatedAt.Add(720*time.Hour + time.Microsecond)
	require.ErrorIs(t, ValidateSnapshot(confirmed), types.ErrCareerMemoryInvalid)
}
