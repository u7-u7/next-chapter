package careerinterview

import (
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

func interviewPolicyFixture() types.CareerInterviewInput {
	in := recallDomainFixture()
	in.MemoryContext.Selected[0].Recall = nil
	in.MemoryContext.Selected[0].UsagePolicy = &types.CareerMemoryUsagePolicy{Purposes: []string{"interview_practice"}, UseUntil: time.Unix(1, 0).UTC()}
	return in
}
func TestInterviewUsagePolicyValidatesStructureWithoutWallClock(t *testing.T) {
	in := interviewPolicyFixture()
	if _, e := Prepare(in); e != nil {
		t.Fatal("past readonly policy metadata is structurally valid", e)
	}
	for _, change := range []func(*types.CareerMemoryUsagePolicy){func(v *types.CareerMemoryUsagePolicy) { v.Purposes = nil }, func(v *types.CareerMemoryUsagePolicy) { v.Purposes = []string{"learning_plan"} }, func(v *types.CareerMemoryUsagePolicy) {
		v.Purposes = []string{"interview_practice", "interview_practice"}
	}, func(v *types.CareerMemoryUsagePolicy) { v.UseUntil = time.Time{} }, func(v *types.CareerMemoryUsagePolicy) { v.UseUntil = v.UseUntil.In(time.FixedZone("+08", 8*3600)) }} {
		in := interviewPolicyFixture()
		change(in.MemoryContext.Selected[0].UsagePolicy)
		if _, e := Prepare(in); e == nil {
			t.Fatal("invalid interview policy accepted")
		}
	}
	in = interviewPolicyFixture()
	m := in.MemoryContext.Selected[0]
	in.MemoryContext.Selected = nil
	in.MemoryContext.Historical = []types.CareerInterviewHistoricalMemory{{MemoryID: m.MemoryID, PinnedRevision: 2, CurrentRevision: 2, CurrentStatus: types.CareerMemoryConfirmed, SourceEvidence: []types.CareerMemorySourceEvidence{}, PublishedRunIDs: []string{uuid.NewString()}, MessageIDs: []string{}, UsagePolicy: m.UsagePolicy}}
	if _, e := Prepare(in); e != nil {
		t.Fatal("historical-only native policy accepted", e)
	}
	in.MemoryContext.Historical[0].UsagePolicy.Purposes = []string{"career_coaching"}
	if _, e := Prepare(in); e == nil {
		t.Fatal("historical policy not permitted for interview")
	}
}
