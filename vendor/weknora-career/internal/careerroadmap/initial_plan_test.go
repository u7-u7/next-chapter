package careerroadmap

import (
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func goalDraft(t *testing.T) *types.CareerRoadmapSnapshot {
	t.Helper()
	s := fixture(t)
	s.Tasks = []types.CareerRoadmapTask{}
	s.TaskProgress = []types.CareerRoadmapTaskProgress{}
	s.GenerationSeed = &types.CareerRoadmapGenerationSeed{SourceRefs: []types.CareerRoadmapSourceRef{{Kind: "match_requirement", ReportID: id(51), Revision: 2, RequirementID: id(52)}}, Resources: []types.CareerRoadmapResource{{Title: "用户选定未验证资源", URL: "https://example.invalid/selected"}}}
	require.NoError(t, ValidateSnapshot(s))
	return s
}
func TestRoadmapInitialGoalDraftRequiresExplicitBoundedSeed(t *testing.T) {
	draft := goalDraft(t)
	require.NoError(t, ValidateContent(draft.CareerRoadmapPlanContent))
	require.NoError(t, ValidateSnapshot(draft))
	require.Error(t, ValidateContent(types.CareerRoadmapPlanContent{ConfirmedGoal: draft.ConfirmedGoal, Timezone: draft.Timezone, WindowStart: draft.WindowStart, DailyCapacityMinutes: draft.DailyCapacityMinutes, Tasks: []types.CareerRoadmapTask{}}), "legacy nil seed never authorizes an empty plan")
	for _, change := range []func(*types.CareerRoadmapSnapshot){func(v *types.CareerRoadmapSnapshot) { v.GenerationSeed.SourceRefs = nil }, func(v *types.CareerRoadmapSnapshot) { v.GenerationSeed.Resources = nil }, func(v *types.CareerRoadmapSnapshot) { v.GenerationSeed.SourceRefs = []types.CareerRoadmapSourceRef{} }, func(v *types.CareerRoadmapSnapshot) {
		v.GenerationSeed.SourceRefs = append(v.GenerationSeed.SourceRefs, v.GenerationSeed.SourceRefs[0])
	}, func(v *types.CareerRoadmapSnapshot) { v.GenerationSeed.SourceRefs[0].Kind = "invented" }, func(v *types.CareerRoadmapSnapshot) {
		v.GenerationSeed.Resources = append(v.GenerationSeed.Resources, v.GenerationSeed.Resources[0])
	}, func(v *types.CareerRoadmapSnapshot) {
		v.GenerationSeed.Resources[0].URL = "https://example.invalid/?token=secret"
	}, func(v *types.CareerRoadmapSnapshot) { v.Tasks = nil }} {
		invalid := copySnapshot(t, draft)
		change(invalid)
		require.Error(t, ValidateContent(invalid.CareerRoadmapPlanContent))
	}
	noResources := copySnapshot(t, draft)
	noResources.GenerationSeed.Resources = []types.CareerRoadmapResource{}
	require.NoError(t, ValidateContent(noResources.CareerRoadmapPlanContent))
}
func TestRoadmapInitialDraftHasNoProgressAndCannotReschedule(t *testing.T) {
	draft := goalDraft(t)
	_, e := Preview(draft, previewInput(draft))
	require.Error(t, e)
	for _, change := range []func(*types.CareerRoadmapSnapshot){func(v *types.CareerRoadmapSnapshot) {
		v.Checkins = []types.CareerRoadmapCheckin{{ID: id(70), TaskID: id(71), Kind: "progress", Note: "self report", ReportedDate: v.WindowStart, CreatedAt: time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)}}
	}, func(v *types.CareerRoadmapSnapshot) {
		v.Revocations = []types.CareerRoadmapRevocation{{ID: id(72), CheckinID: id(70), Reason: "removed"}}
	}, func(v *types.CareerRoadmapSnapshot) {
		v.TaskProgress = []types.CareerRoadmapTaskProgress{{TaskID: id(71), Status: "planned"}}
	}} {
		invalid := copySnapshot(t, draft)
		change(invalid)
		require.Error(t, ValidateSnapshot(invalid))
		_, e := Progress(invalid)
		require.Error(t, e)
	}
	now := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	_, e = ApplyCheckin(draft, types.CareerRoadmapCheckin{ID: id(70), TaskID: id(71), Kind: "progress", ReportedDate: draft.WindowStart, CreatedAt: now}, now)
	require.Error(t, e)
}
func TestRoadmapSeedImmutableAndGeneratedPlanCannotReturnToDraft(t *testing.T) {
	draft := goalDraft(t)
	same := copySnapshot(t, draft)
	require.NoError(t, ValidateEdit(draft, same.CareerRoadmapPlanContent))
	for _, change := range []func(*types.CareerRoadmapSnapshot){func(v *types.CareerRoadmapSnapshot) { v.GenerationSeed = nil }, func(v *types.CareerRoadmapSnapshot) { v.GenerationSeed.SourceRefs[0].Revision++ }, func(v *types.CareerRoadmapSnapshot) { v.GenerationSeed.Resources[0].Title = "changed selected scope" }} {
		changed := copySnapshot(t, draft)
		change(changed)
		require.Error(t, ValidateEdit(draft, changed.CareerRoadmapPlanContent))
	}
	generated := copySnapshot(t, draft)
	task := fixture(t).Tasks[0]
	task.SourceRefs = append([]types.CareerRoadmapSourceRef{}, draft.GenerationSeed.SourceRefs...)
	generated.Tasks = []types.CareerRoadmapTask{task}
	var e error
	generated.TaskProgress, e = Progress(generated)
	require.NoError(t, e)
	require.NoError(t, ValidateEdit(draft, generated.CareerRoadmapPlanContent))
	require.NoError(t, ValidateSnapshot(generated))
	require.Error(t, ValidateEdit(generated, draft.CareerRoadmapPlanContent))
	old := fixture(t)
	added := copySnapshot(t, old)
	added.GenerationSeed = draft.GenerationSeed
	require.Error(t, ValidateEdit(old, added.CareerRoadmapPlanContent), "seed cannot be appended later to change old plan scope")
}
