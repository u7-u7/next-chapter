package careerinterview

import (
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

func recallDomainFixture() types.CareerInterviewInput {
	in := sample("question", 0)
	in.MemoryContext = &types.CareerInterviewMemoryContext{ProtocolVersion: types.CareerMemoryContextProtocolVersion, Selected: []types.CareerInterviewSelectedMemory{{MemoryID: uuid.NewString(), Revision: 2, Kind: types.MemoryKindPreference, Content: "SYNTHETIC_PRIVATE 先核对边界。", SourceEvidence: []types.CareerMemorySourceEvidence{}, Recall: &types.CareerInterviewRecallContext{QueryID: uuid.NewString(), ProjectionID: uuid.NewString(), Purpose: "interview_practice", UseUntil: time.Unix(1, 0).UTC()}}}, Historical: []types.CareerInterviewHistoricalMemory{}}
	return in
}
func TestRecallContextGrantStructureDoesNotPerformClockAuthorization(t *testing.T) {
	in := recallDomainFixture()
	p, e := Prepare(in)
	if e != nil {
		t.Fatal("historical UTC grant metadata must remain structurally valid", e)
	}
	// Domain validation must not mutate the deadline or act as a live grant check.
	if !p.ModelInput().MemoryContext.Selected[0].Recall.UseUntil.Equal(time.Unix(1, 0).UTC()) {
		t.Fatal("grant metadata changed")
	}
	for _, change := range []func(*types.CareerInterviewRecallContext){func(v *types.CareerInterviewRecallContext) { v.QueryID = "not-a-query" }, func(v *types.CareerInterviewRecallContext) { v.ProjectionID = "00000000-0000-0000-0000-000000000000" }, func(v *types.CareerInterviewRecallContext) { v.Purpose = "learning_plan" }, func(v *types.CareerInterviewRecallContext) { v.UseUntil = time.Time{} }, func(v *types.CareerInterviewRecallContext) {
		v.UseUntil = v.UseUntil.In(time.FixedZone("offset", 3600))
	}} {
		input := recallDomainFixture()
		change(input.MemoryContext.Selected[0].Recall)
		if _, e := Prepare(input); e == nil {
			t.Fatal("invalid recall grant metadata accepted")
		}
	}
}
func TestRecallContextHistoricalGrantBoundAndImmutableProjection(t *testing.T) {
	makeHistory := func(in *types.CareerInterviewInput) {
		selected := in.MemoryContext.Selected[0]
		grant := *selected.Recall
		in.MemoryContext.Historical = []types.CareerInterviewHistoricalMemory{{MemoryID: selected.MemoryID, PinnedRevision: 2, CurrentRevision: 2, CurrentStatus: types.CareerMemoryConfirmed, SourceEvidence: []types.CareerMemorySourceEvidence{}, PublishedRunIDs: []string{uuid.NewString()}, MessageIDs: []string{}, RecallGrants: []types.CareerInterviewRecallContext{grant}}}
	}
	in := recallDomainFixture()
	makeHistory(&in)
	if _, e := Prepare(in); e != nil {
		t.Fatal("same historical and current grant should coexist", e)
	}
	another := in.MemoryContext.Historical[0].RecallGrants[0]
	another.QueryID = uuid.NewString()
	in.MemoryContext.Historical[0].RecallGrants = append(in.MemoryContext.Historical[0].RecallGrants, another)
	if _, e := Prepare(in); e != nil {
		t.Fatal("distinct query receipts for immutable projection should coexist", e)
	}
	in.MemoryContext.Historical[0].RecallGrants = append(in.MemoryContext.Historical[0].RecallGrants, another)
	if _, e := Prepare(in); e == nil {
		t.Fatal("duplicate historical recall tuple accepted")
	}
	in = recallDomainFixture()
	makeHistory(&in)
	in.MemoryContext.Historical[0].RecallGrants[0].UseUntil = in.MemoryContext.Historical[0].RecallGrants[0].UseUntil.Add(time.Second)
	if _, e := Prepare(in); e == nil {
		t.Fatal("same projection changed its immutable deadline")
	}
	in = recallDomainFixture()
	makeHistory(&in)
	grants := make([]types.CareerInterviewRecallContext, types.CareerMemoryContextMaxGraphEdges+1)
	for i := range grants {
		grants[i] = *in.MemoryContext.Selected[0].Recall
		grants[i].QueryID = uuid.NewString()
	}
	in.MemoryContext.Historical[0].RecallGrants = grants
	if _, e := Prepare(in); e == nil {
		t.Fatal("unbounded historical recall grants accepted")
	}
	in = recallDomainFixture()
	second := in.MemoryContext.Selected[0]
	second.MemoryID = uuid.NewString()
	in.MemoryContext.Selected = append(in.MemoryContext.Selected, second)
	if _, e := Prepare(in); e == nil {
		t.Fatal("one projection rebound to another selected memory")
	}
}
