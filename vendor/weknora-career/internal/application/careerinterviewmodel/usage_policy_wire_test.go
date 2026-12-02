package careerinterviewmodel

import (
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/infrastructure/careerinterview"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func usageInputFixture() types.CareerInterviewInput {
	in := memoryInputFixture()
	in.MemoryContext.Selected[0].UsagePolicy = &types.CareerMemoryUsagePolicy{Purposes: []string{"interview_practice", "learning_plan"}, UseUntil: time.Unix(1800000000, 0).UTC()}
	return in
}
func recallUsageInputFixture() types.CareerInterviewInput {
	in := recallInputFixture()
	in.MemoryContext.Selected[0].UsagePolicy = usageInputFixture().MemoryContext.Selected[0].UsagePolicy
	return in
}
func TestUsagePolicyWireVariantsKeepLegacyAndBindExactPolicy(t *testing.T) {
	manual, e := ProtocolDigest(memoryInputFixture())
	require.NoError(t, e)
	require.Equal(t, "8c8f44051f283b401e9df4de90402b0d14a61a7d66a5c96926a5299e3f054674", manual)
	recalled, e := ProtocolDigest(recallInputFixture())
	require.NoError(t, e)
	policy, e := ProtocolDigest(usageInputFixture())
	require.NoError(t, e)
	require.NotEqual(t, manual, policy)
	require.NotEqual(t, recalled, policy)
	combined, e := ProtocolDigest(recallUsageInputFixture())
	require.NoError(t, e)
	require.NotEqual(t, manual, combined)
	require.NotEqual(t, recalled, combined)
	require.NotEqual(t, policy, combined)
	in := usageInputFixture()
	p, e := careerinterview.Prepare(in)
	require.NoError(t, e)
	d, e := BuildDisclosure(p, time.Unix(1, 0).UTC())
	require.NoError(t, e)
	require.Contains(t, d.Messages[0].Content, "usage_policy purposes and use_until")
	require.Contains(t, d.Messages[0].Content, "does not authorize model transmission or external projection")
	require.Contains(t, d.Messages[1].Content, `"usage_policy":{"purposes":["interview_practice","learning_plan"],"use_until":`)
	original, e := PayloadDigest(p)
	require.NoError(t, e)
	in.MemoryContext.Selected[0].UsagePolicy.UseUntil = in.MemoryContext.Selected[0].UsagePolicy.UseUntil.Add(time.Second)
	changed, e := careerinterview.Prepare(in)
	require.NoError(t, e)
	changedHash, e := PayloadDigest(changed)
	require.NoError(t, e)
	require.NotEqual(t, original, changedHash)
	in = usageInputFixture()
	m := in.MemoryContext.Selected[0]
	in.MemoryContext.Selected = nil
	in.MemoryContext.Historical = []types.CareerInterviewHistoricalMemory{{MemoryID: m.MemoryID, PinnedRevision: 2, CurrentRevision: 2, CurrentStatus: types.CareerMemoryConfirmed, SourceEvidence: []types.CareerMemorySourceEvidence{}, PublishedRunIDs: []string{uuid.NewString()}, MessageIDs: []string{}, UsagePolicy: m.UsagePolicy}}
	historical, e := ProtocolDigest(in)
	require.NoError(t, e)
	require.Equal(t, policy, historical)
	in.MemoryContext.Historical[0].UsagePolicy.Purposes = []string{"career_coaching"}
	_, e = ProtocolDigest(in)
	require.ErrorIs(t, e, InvalidInput)
}
