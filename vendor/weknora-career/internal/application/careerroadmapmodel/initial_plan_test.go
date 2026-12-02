package careerroadmapmodel

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	domain "github.com/Tencent/WeKnora/internal/careerroadmap"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"strings"
)

func initialFixture(t *testing.T) types.CareerRoadmapGenerationInput {
	t.Helper()
	in := fixture(t)
	in.Snapshot.Tasks = []types.CareerRoadmapTask{}
	in.Snapshot.TaskProgress = []types.CareerRoadmapTaskProgress{}
	refs := []types.CareerRoadmapSourceRef{{Kind: "match_requirement", ReportID: uuid.NewString(), Revision: 1, RequirementID: uuid.NewString()}, {Kind: "interview_review_dimension", RunID: uuid.NewString(), DimensionID: "reasoning"}}
	in.Snapshot.GenerationSeed = &types.CareerRoadmapGenerationSeed{SourceRefs: refs, Resources: []types.CareerRoadmapResource{{Title: "selected unverified resource", URL: "https://example.invalid/practice"}}}
	in.Evidence = []types.CareerRoadmapGenerationEvidence{{Ref: refs[0], Text: "SYNTHETIC reviewed requirement gap, not proof of incapacity."}, {Ref: refs[1], Text: "SYNTHETIC subjective interview feedback, not skill verification."}}
	require.NoError(t, domain.ValidateSnapshot(&in.Snapshot))
	return in
}
func initialProposal(t *testing.T, in types.CareerRoadmapGenerationInput) types.CareerRoadmapPlanContent {
	t.Helper()
	out := in.Snapshot.CareerRoadmapPlanContent
	out.Tasks = []types.CareerRoadmapTask{}
	start, e := time.Parse("2006-01-02", out.WindowStart)
	require.NoError(t, e)
	for i, day := range []int{0, 6, 12, 18, 24, 29} {
		task := types.CareerRoadmapTask{ID: uuid.NewString(), Title: fmt.Sprintf("Phase %d practice and review", i+1), Description: "User reviews this proposal; other days permit rest and consolidation.", SkillKeys: []string{"Go"}, EstimateMinutes: 30, ScheduledDate: start.AddDate(0, 0, day).Format("2006-01-02"), DependencyIDs: []string{}, Resources: append([]types.CareerRoadmapResource{}, out.GenerationSeed.Resources...), SourceRefs: append([]types.CareerRoadmapSourceRef{}, out.GenerationSeed.SourceRefs...)}
		if i > 0 {
			task.DependencyIDs = []string{out.Tasks[i-1].ID}
		}
		out.Tasks = append(out.Tasks, task)
	}
	return out
}
func TestInitialRoadmapUsesSelectedEvidenceAndDistinctProtocol(t *testing.T) {
	in := initialFixture(t)
	messages, e := Messages(in)
	require.NoError(t, e)
	require.Contains(t, messages[0].Content, "initial 30-day learning plan")
	require.Contains(t, messages[0].Content, "generation_seed")
	require.Contains(t, messages[0].Content, "at least one task citing each")
	require.Contains(t, messages[1].Content, in.Evidence[0].Text)
	_, e = Messages(types.CareerRoadmapGenerationInput{Snapshot: in.Snapshot, Evidence: in.Evidence[:1]})
	require.ErrorIs(t, e, InvalidInput)
	duplicate := in
	duplicate.Evidence = append(append([]types.CareerRoadmapGenerationEvidence{}, in.Evidence...), in.Evidence[0])
	_, e = Messages(duplicate)
	require.ErrorIs(t, e, InvalidInput)
	extra := in
	extra.Evidence = append(append([]types.CareerRoadmapGenerationEvidence{}, in.Evidence...), types.CareerRoadmapGenerationEvidence{Ref: types.CareerRoadmapSourceRef{Kind: "interview_review_dimension", RunID: uuid.NewString(), DimensionID: "communication"}, Text: "unselected"})
	_, e = Messages(extra)
	require.ErrorIs(t, e, InvalidInput)
	initialDigest, e := ProtocolDigest(in)
	require.NoError(t, e)
	legacy := fixture(t)
	legacyDigest, e := ProtocolDigest(legacy)
	require.NoError(t, e)
	require.NotEqual(t, legacyDigest, initialDigest)
	proposal := initialProposal(t, in)
	_, e = ValidateOutput(in, encoded(t, proposal))
	require.NoError(t, e)
	generated := in
	generated.Snapshot.CareerRoadmapPlanContent = proposal
	generated.Snapshot.TaskProgress, e = domain.Progress(&generated.Snapshot)
	require.NoError(t, e)
	seededDigest, e := ProtocolDigest(generated)
	require.NoError(t, e)
	require.NotEqual(t, initialDigest, seededDigest)
	adjusted, e := Messages(generated)
	require.NoError(t, e)
	require.NotContains(t, adjusted[0].Content, "initial 30-day learning plan")
	require.Contains(t, adjusted[0].Content, "Copy generation_seed exactly")
}
func TestInitialRoadmapOutputRejectsEmptyOrWidenedScope(t *testing.T) {
	in := initialFixture(t)
	for _, name := range []string{"empty", "changed_seed", "changed_goal", "missing_seed_ref", "invented_ref", "resource", "outside_window", "cycle", "capacity", "null_seed_array"} {
		t.Run(name, func(t *testing.T) {
			out := initialProposal(t, in)
			// Own the seed so a rejected response cannot mutate the frozen input fixture.
			seed := *out.GenerationSeed
			seed.SourceRefs = append([]types.CareerRoadmapSourceRef{}, seed.SourceRefs...)
			seed.Resources = append([]types.CareerRoadmapResource{}, seed.Resources...)
			out.GenerationSeed = &seed
			switch name {
			case "empty":
				out.Tasks = []types.CareerRoadmapTask{}
			case "changed_seed":
				out.GenerationSeed.SourceRefs[0].Revision++
			case "changed_goal":
				out.ConfirmedGoal.Title += " changed"
			case "missing_seed_ref":
				for i := range out.Tasks {
					out.Tasks[i].SourceRefs = out.Tasks[i].SourceRefs[:1]
				}
			case "invented_ref":
				out.Tasks[0].SourceRefs[0].ReportID = uuid.NewString()
			case "resource":
				out.Tasks[0].Resources[0].URL = "https://example.invalid/unselected"
			case "outside_window":
				out.Tasks[0].ScheduledDate = "2026-10-31"
			case "cycle":
				out.Tasks[0].DependencyIDs = []string{out.Tasks[len(out.Tasks)-1].ID}
			case "capacity":
				out.Tasks[0].EstimateMinutes = 61
			case "null_seed_array":
				out.GenerationSeed.Resources = nil
			}
			_, e := ValidateOutput(in, encoded(t, out))
			require.ErrorIs(t, e, InvalidOutput)
		})
	}
}
func TestInitialRoadmapNativeGeneratorIsSingleSendAndReturnsRealProposalShape(t *testing.T) {
	ctx, _, models, transport, _, old := nativeFixture(t)
	in := initialFixture(t)
	proposal := initialProposal(t, in)
	payload, e := PayloadDigest(in)
	require.NoError(t, e)
	protocol, e := ProtocolDigest(in)
	require.NoError(t, e)
	binding := old.binding
	binding.RoadmapID = in.Snapshot.ID
	binding.BaseRevision = in.Snapshot.Revision
	binding.PayloadDigest = payload
	binding.ProtocolDigest = protocol
	permit := TrustedPermit(old.scope, old.modelID, in, binding, func(context.Context) (bool, error) { return true, nil })
	require.True(t, permit.valid)
	transport.fn = func(call context.Context, messages []chat.Message, opts *chat.ChatOptions) (*types.ChatResponse, error) {
		expected, e := Messages(in)
		require.NoError(t, e)
		require.Equal(t, expected[0].Content, messages[0].Content)
		require.Equal(t, expected[1].Content, messages[1].Content)
		require.Nil(t, opts.Format)
		return &types.ChatResponse{FinishReason: "stop", Content: string(encoded(t, proposal))}, nil
	}
	generator := New(models, Config{Enabled: true, AllowedModelIDs: []string{"configured"}})
	generator.factory = func(*careermodelsnapshot.Snapshot, types.CareerScope, string) (chat.Chat, error) {
		return transport, nil
	}
	result, e := generator.Generate(ctx, "configured", in, permit)
	require.NoError(t, e)
	require.Equal(t, &proposal, result.Proposal)
	require.EqualValues(t, 1, transport.calls.Load())
	_, e = generator.Generate(ctx, "configured", in, permit)
	require.ErrorIs(t, e, Forbidden)
	require.EqualValues(t, 1, transport.calls.Load())
}

func TestRoadmapNilSeedLegacyProtocolGolden(t *testing.T) {
	in := fixture(t)
	in.Snapshot.ID = "00000000-0000-4000-8000-000000000100"
	in.Snapshot.Tasks[0].ID = "00000000-0000-4000-8000-000000000101"
	in.Snapshot.TaskProgress[0].TaskID = in.Snapshot.Tasks[0].ID
	raw, e := payload(in)
	require.NoError(t, e)
	require.NotContains(t, string(raw), "generation_seed")
	messages, e := Messages(in)
	require.NoError(t, e)
	require.Equal(t, instruction, messages[0].Content)
	require.Equal(t, userPrefix+string(raw), messages[1].Content)
	pd, e := PayloadDigest(in)
	require.NoError(t, e)
	protocol, e := ProtocolDigest(in)
	require.NoError(t, e)
	require.Equal(t, "4b878d263e43e21278b23d2a714b98194e2129a766ddaaa789ee39b4ea511ef4", pd)
	require.Equal(t, "9e19b35908283d9b4d8de6c579743c5b9ec626ed1c0cfcfa7bd86b5ec36489f4", protocol)
}

func TestRoadmapNilAdjustmentPreservesAllExistingProtocolBytes(t *testing.T) {
	initial := initialFixture(t)
	seeded := initial
	seeded.Snapshot.CareerRoadmapPlanContent = initialProposal(t, initial)
	var e error
	seeded.Snapshot.TaskProgress, e = domain.Progress(&seeded.Snapshot)
	require.NoError(t, e)
	seededSystem := strings.Replace(instruction, "daily_capacity_minutes, tasks.", "daily_capacity_minutes, tasks, generation_seed.", 1) + "\n" + seedInstruction
	for _, tc := range []struct {
		name, version, system string
		in                    types.CareerRoadmapGenerationInput
	}{{"legacy", protocolVersion, instruction, fixture(t)}, {"initial", initialProtocolVersion, seededSystem + initialInstruction, initial}, {"seeded", seededProtocolVersion, seededSystem, seeded}} {
		t.Run(tc.name, func(t *testing.T) {
			// Freeze the input schema from before task selection was introduced.
			oldRaw := encoded(t, struct {
				Snapshot types.CareerRoadmapSnapshot             `json:"snapshot"`
				Evidence []types.CareerRoadmapGenerationEvidence `json:"evidence"`
			}{tc.in.Snapshot, tc.in.Evidence})
			raw, e := payload(tc.in)
			require.NoError(t, e)
			require.Equal(t, oldRaw, raw)
			oldMessages := []types.CareerRoadmapGenerationMessage{{Role: "system", Content: tc.system}, {Role: "user", Content: userPrefix + string(oldRaw)}}
			messages, e := Messages(tc.in)
			require.NoError(t, e)
			require.Equal(t, oldMessages, messages)
			protocol, e := ProtocolDigest(tc.in)
			require.NoError(t, e)
			require.Equal(t, digest(encoded(t, struct {
				Version  string
				Messages []types.CareerRoadmapGenerationMessage
			}{tc.version, oldMessages})), protocol)
		})
	}
}

func TestSeededRoadmapStillProtectsProgressAndRevokedTasks(t *testing.T) {
	in := initialFixture(t)
	in.Snapshot.CareerRoadmapPlanContent = initialProposal(t, in)
	var e error
	in.Snapshot.TaskProgress, e = domain.Progress(&in.Snapshot)
	require.NoError(t, e)
	now := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	marked, e := domain.ApplyCheckin(&in.Snapshot, types.CareerRoadmapCheckin{ID: uuid.NewString(), TaskID: in.Snapshot.Tasks[0].ID, Kind: "progress", Note: "self report", ReportedDate: in.Snapshot.WindowStart, CreatedAt: now}, now)
	require.NoError(t, e)
	for _, revoked := range []bool{false, true} {
		current := marked
		if revoked {
			current, e = domain.ApplyRevocation(marked, types.CareerRoadmapRevocation{ID: uuid.NewString(), CheckinID: marked.Checkins[0].ID, Reason: "corrected", CreatedAt: now}, now)
			require.NoError(t, e)
		}
		in.Snapshot = *current
		out := in.Snapshot.CareerRoadmapPlanContent
		out.Tasks = append([]types.CareerRoadmapTask{}, out.Tasks...)
		out.Tasks[0].Description += " altered"
		_, e = ValidateOutput(in, encoded(t, out))
		require.ErrorIs(t, e, InvalidOutput)
	}
}

func TestSeededRoadmapAdjustmentRetainsSeedAndWholePlan(t *testing.T) {
	in := initialFixture(t)
	in.Snapshot.CareerRoadmapPlanContent = initialProposal(t, in)
	var e error
	in.Snapshot.TaskProgress, e = domain.Progress(&in.Snapshot)
	require.NoError(t, e)
	in.AdjustmentTaskIDs = []string{in.Snapshot.Tasks[0].ID}
	messages, e := Messages(in)
	require.NoError(t, e)
	require.Contains(t, messages[0].Content, "Copy generation_seed exactly")
	require.Contains(t, messages[0].Content, "adjustment_task_ids")
	require.NotContains(t, messages[0].Content, "initial 30-day learning plan")
	require.Contains(t, messages[1].Content, in.Snapshot.Tasks[len(in.Snapshot.Tasks)-1].ID)
	for _, name := range []string{"valid", "seed", "unselected"} {
		t.Run(name, func(t *testing.T) {
			var out types.CareerRoadmapPlanContent
			require.NoError(t, json.Unmarshal(encoded(t, in.Snapshot.CareerRoadmapPlanContent), &out))
			out.Tasks[0].Description += " revised selected exercise"
			if name == "seed" {
				out.GenerationSeed.Resources = []types.CareerRoadmapResource{}
			} else if name == "unselected" {
				out.Tasks[1].Description += " unauthorized change"
			}
			_, e := ValidateOutput(in, encoded(t, out))
			if name == "valid" {
				require.NoError(t, e)
			} else {
				require.ErrorIs(t, e, InvalidOutput)
			}
		})
	}
}
