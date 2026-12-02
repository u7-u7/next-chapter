package careerroadmap

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func id(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }
func fixture(t *testing.T) *types.CareerRoadmapSnapshot {
	t.Helper()
	s := &types.CareerRoadmapSnapshot{ID: id(1000), Revision: 1, Origin: types.CareerRoadmapOrigin, WindowDays: 30, ResourceVerification: "unverified", OriginalWindowStart: "2026-03-01", CareerRoadmapPlanContent: types.CareerRoadmapPlanContent{ConfirmedGoal: types.CareerRoadmapGoal{Title: "用户确认的学习计划", TargetRole: "开发", Skills: []string{"Go"}, UserConfirmed: true}, Timezone: "America/New_York", WindowStart: "2026-03-01", DailyCapacityMinutes: 60, Tasks: []types.CareerRoadmapTask{{ID: id(1), Title: "自定任务😀", Description: "原文 <不改写>", SkillKeys: []string{"Go"}, EstimateMinutes: 30, ScheduledDate: "2026-03-01", DependencyIDs: []string{}, Resources: []types.CareerRoadmapResource{}, SourceRefs: []types.CareerRoadmapSourceRef{}}, {ID: id(2), Title: "依赖任务", SkillKeys: []string{}, EstimateMinutes: 30, ScheduledDate: "2026-03-01", DependencyIDs: []string{id(1)}, Resources: []types.CareerRoadmapResource{}, SourceRefs: []types.CareerRoadmapSourceRef{}}}}, Checkins: []types.CareerRoadmapCheckin{}, Revocations: []types.CareerRoadmapRevocation{}}
	var e error
	s.TaskProgress, e = Progress(s)
	require.NoError(t, e)
	require.NoError(t, ValidateSnapshot(s))
	return s
}
func copySnapshot(t *testing.T, s *types.CareerRoadmapSnapshot) *types.CareerRoadmapSnapshot {
	t.Helper()
	out, e := clone(s)
	require.NoError(t, e)
	return out
}
func complete(t *testing.T, s *types.CareerRoadmapSnapshot, task string, eventID int) *types.CareerRoadmapSnapshot {
	t.Helper()
	now := time.Date(2026, 3, 10, 12, 0, eventID%60, 0, time.UTC)
	out, e := ApplyCheckin(s, types.CareerRoadmapCheckin{ID: id(eventID), TaskID: task, Kind: "complete", ReportedDate: "2026-03-01", CreatedAt: now}, now)
	require.NoError(t, e)
	return out
}
func previewInput(s *types.CareerRoadmapSnapshot) types.CareerRoadmapPreviewWrite {
	return types.CareerRoadmapPreviewWrite{ExpectedRevision: s.Revision, WindowStart: s.WindowStart, DailyCapacityMinutes: s.DailyCapacityMinutes}
}
func TestRoadmapDatesDSTAndWindow(t *testing.T) {
	s := fixture(t)
	require.NoError(t, ValidateContent(s.CareerRoadmapPlanContent))
	dates, _, e := window("2026-03-01", "America/New_York")
	require.NoError(t, e)
	require.Len(t, dates, 30)
	require.Equal(t, "2026-03-30", dates[29])
	fall, _, e := window("2026-10-20", "America/New_York")
	require.NoError(t, e)
	require.Equal(t, "2026-11-18", fall[29])
	for _, v := range []string{"2026-02-30", "2026-3-01", "0000-01-01", "9999-12-20"} {
		_, _, e := window(v, "UTC")
		require.Error(t, e, v)
	}
	_, _, e = window("2011-12-01", "Pacific/Apia")
	require.Error(t, e, "window includes skipped civil date")
	for _, zone := range []string{"Local", "+08:00", "Unknown/Place"} {
		_, _, e = window("2026-03-01", zone)
		require.Error(t, e)
	}
	s.Tasks[1].ScheduledDate = "2026-03-30"
	require.NoError(t, ValidateContent(s.CareerRoadmapPlanContent))
	s.Tasks[1].ScheduledDate = "2026-03-31"
	require.Error(t, ValidateContent(s.CareerRoadmapPlanContent))
}
func TestRoadmapDAGAndShapeRejectWholePlan(t *testing.T) {
	mutations := []func(*types.CareerRoadmapSnapshot){func(s *types.CareerRoadmapSnapshot) { s.Tasks[0].DependencyIDs = []string{id(2)} }, func(s *types.CareerRoadmapSnapshot) { s.Tasks[1].DependencyIDs = []string{id(7)} }, func(s *types.CareerRoadmapSnapshot) { s.Tasks[1].DependencyIDs = []string{id(1), id(1)} }, func(s *types.CareerRoadmapSnapshot) { s.Tasks[1].DependencyIDs = []string{id(2)} }, func(s *types.CareerRoadmapSnapshot) { s.Tasks[1].ID = s.Tasks[0].ID }, func(s *types.CareerRoadmapSnapshot) {
		s.Tasks[0].ID = strings.ToUpper("abcdefab-0000-4000-8000-000000000001")
	}, func(s *types.CareerRoadmapSnapshot) { s.Tasks[0].SkillKeys = []string{"invented"} }, func(s *types.CareerRoadmapSnapshot) { s.Tasks[0].Title = "\u202eprivate" }, func(s *types.CareerRoadmapSnapshot) { s.Tasks[0].Title = string([]byte{0xff}) }, func(s *types.CareerRoadmapSnapshot) { s.Tasks[0].ScheduledDate = "2026-03-02" }, func(s *types.CareerRoadmapSnapshot) { s.DailyCapacityMinutes = 59 }}
	for i, mutate := range mutations {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			s := fixture(t)
			mutate(s)
			require.Error(t, ValidateContent(s.CareerRoadmapPlanContent))
		})
	}
}
func TestRoadmapResourcesSyntaxOnlyNoCredentials(t *testing.T) {
	s := fixture(t)
	s.Tasks[0].Resources = []types.CareerRoadmapResource{{Title: "自填未验证资料", URL: "https://example.invalid/manual"}}
	require.NoError(t, ValidateContent(s.CareerRoadmapPlanContent))
	for _, u := range []string{"http://example.test", "javascript:alert(1)", "https://user:pass@example.test/", "https://example.test/?access_token=secret", "https://example.test/a\n", "https:///nohost", "https://example.test/\u202e"} {
		s.Tasks[0].Resources[0].URL = u
		require.Error(t, ValidateContent(s.CareerRoadmapPlanContent), u)
	}
}
func TestRoadmapSizeEscapingAndTaskCount(t *testing.T) {
	s := fixture(t)
	s.Tasks = nil
	for n := 1; n <= 100; n++ {
		s.Tasks = append(s.Tasks, types.CareerRoadmapTask{ID: id(n), Title: "任务", EstimateMinutes: 1, ScheduledDate: "2026-03-01"})
	}
	s.DailyCapacityMinutes = 100
	require.NoError(t, ValidateContent(s.CareerRoadmapPlanContent))
	s.Tasks = append(s.Tasks, types.CareerRoadmapTask{ID: id(101), Title: "任务", EstimateMinutes: 1, ScheduledDate: "2026-03-01"})
	require.ErrorIs(t, ValidateContent(s.CareerRoadmapPlanContent), types.ErrCareerRoadmapLimit)
	s.Tasks = s.Tasks[:100]
	for i := range s.Tasks {
		s.Tasks[i].Description = strings.Repeat("<", 500)
	}
	raw, e := json.Marshal(s.CareerRoadmapPlanContent)
	require.NoError(t, e)
	require.Greater(t, len(raw), types.CareerRoadmapMaxRequestBytes)
	require.ErrorIs(t, ValidateContent(s.CareerRoadmapPlanContent), types.ErrCareerRoadmapLimit)
}
func TestRoadmapPreviewDeterministicKahnAndDigest(t *testing.T) {
	s := fixture(t)
	s.Tasks[0].EstimateMinutes = 60
	s.Tasks[1].ScheduledDate = "2026-03-02"
	s.Tasks[1].EstimateMinutes = 60
	p, e := Preview(s, previewInput(s))
	require.NoError(t, e)
	require.Equal(t, []types.CareerRoadmapAssignment{{TaskID: id(1), ScheduledDate: "2026-03-01"}, {TaskID: id(2), ScheduledDate: "2026-03-02"}}, p.Assignments)
	same, e := Preview(s, previewInput(s))
	require.NoError(t, e)
	require.Equal(t, p, same)
	reversed := copySnapshot(t, s)
	reversed.Tasks[0], reversed.Tasks[1] = reversed.Tasks[1], reversed.Tasks[0]
	reversed.TaskProgress, e = Progress(reversed)
	require.NoError(t, e)
	reordered, e := Preview(reversed, previewInput(reversed))
	require.NoError(t, e)
	require.Equal(t, p.Assignments, reordered.Assignments)
	require.NotEqual(t, p.Digest, reordered.Digest, "entire exact snapshot binds digest")
	changed := copySnapshot(t, s)
	changed.Tasks[0].Description += " new confirmed text"
	p2, e := Preview(changed, previewInput(changed))
	require.NoError(t, e)
	require.NotEqual(t, p.Digest, p2.Digest)
	stale := previewInput(s)
	stale.ExpectedRevision++
	_, e = Preview(s, stale)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	before := copySnapshot(t, s)
	applied, e := ApplyPreview(s, p)
	require.NoError(t, e)
	require.Equal(t, before, s)
	applied.Tasks[0].Description = "mutated copy"
	require.Equal(t, before, s)
	p.Assignments[0].ScheduledDate = "2026-03-03"
	_, e = ApplyPreview(s, p)
	require.ErrorIs(t, e, types.ErrCareerConflict)
}
func TestRoadmapPreviewReportsAllUnscheduledDescendants(t *testing.T) {
	s := fixture(t)
	s.Tasks[0].EstimateMinutes = 60
	s.Tasks[1].ScheduledDate = "2026-03-02"
	s.Tasks[1].EstimateMinutes = 60
	in := previewInput(s)
	in.DailyCapacityMinutes = 30
	p, e := Preview(s, in)
	require.Nil(t, p)
	var detail *types.CareerRoadmapValidationError
	require.ErrorAs(t, e, &detail)
	require.Equal(t, "unscheduled_tasks", detail.Reason)
	require.Equal(t, []string{id(1), id(2)}, detail.TaskIDs)
}
func TestRoadmapPreviewCountsCompletedCapacityAndKeepsHistory(t *testing.T) {
	s := complete(t, fixture(t), id(1), 101)
	original := copySnapshot(t, s)
	in := previewInput(s)
	in.DailyCapacityMinutes = 30
	p, e := Preview(s, in)
	require.NoError(t, e)
	require.Equal(t, []types.CareerRoadmapAssignment{{TaskID: id(2), ScheduledDate: "2026-03-02"}}, p.Assignments)
	in.WindowStart = "2026-04-01"
	p, e = Preview(s, in)
	require.NoError(t, e)
	require.Equal(t, "2026-04-01", p.Assignments[0].ScheduledDate)
	out, e := ApplyPreview(s, p)
	require.NoError(t, e)
	require.Equal(t, "2026-03-01", out.Tasks[0].ScheduledDate)
	require.Equal(t, original.Checkins, out.Checkins)
	require.Equal(t, original.TaskProgress, out.TaskProgress)
	require.Equal(t, original, s)
}
func TestRoadmapCompletedAnyFieldImmutable(t *testing.T) {
	s := complete(t, fixture(t), id(1), 101)
	for _, mutate := range []func(*types.CareerRoadmapSnapshot){func(s *types.CareerRoadmapSnapshot) { s.Tasks = s.Tasks[1:]; s.Tasks[0].DependencyIDs = nil }, func(s *types.CareerRoadmapSnapshot) { s.Tasks[0].Description += "x" }, func(s *types.CareerRoadmapSnapshot) { s.Tasks[0].ScheduledDate = "2026-03-02" }, func(s *types.CareerRoadmapSnapshot) {
		s.Tasks[0].Resources = []types.CareerRoadmapResource{{Title: "资源", URL: "https://example.test"}}
	}, func(s *types.CareerRoadmapSnapshot) { s.Tasks[0].SkillKeys = nil }} {
		next := copySnapshot(t, s)
		mutate(next)
		require.ErrorIs(t, ValidateEdit(s, next.CareerRoadmapPlanContent), types.ErrCareerConflict)
	}
	next := copySnapshot(t, s)
	next.Tasks[1].Description = "用户修改未完成项"
	require.NoError(t, ValidateEdit(s, next.CareerRoadmapPlanContent))
	next.Timezone = "UTC"
	require.Error(t, ValidateEdit(s, next.CareerRoadmapPlanContent))
}
func TestRoadmapCheckinDependenciesFutureAndProjection(t *testing.T) {
	s := fixture(t)
	now := time.Date(2026, 3, 10, 2, 0, 0, 0, time.UTC) // NY is still March 9.
	event := types.CareerRoadmapCheckin{ID: id(101), TaskID: id(2), Kind: "complete", ReportedDate: "2026-03-09", CreatedAt: now}
	_, e := ApplyCheckin(s, event, now)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	event.Kind = "progress"
	out, e := ApplyCheckin(s, event, now)
	require.NoError(t, e)
	require.Equal(t, "planned", out.TaskProgress[1].Status)
	event.ID = id(102)
	event.ReportedDate = "2026-03-10"
	_, e = ApplyCheckin(s, event, now)
	require.Error(t, e)
	event.ReportedDate = "2026-02-28"
	_, e = ApplyCheckin(s, event, now)
	require.Error(t, e)
	first := complete(t, s, id(1), 103)
	second := complete(t, first, id(2), 104)
	require.Equal(t, "completed", second.TaskProgress[1].Status)
	require.Empty(t, s.Checkins)
	corrupt := copySnapshot(t, second)
	corrupt.TaskProgress[0].Status = "planned"
	require.Error(t, ValidateSnapshot(corrupt))
}
func TestRoadmapRevocationPreservesEventsAndProtectsDownstream(t *testing.T) {
	s := complete(t, complete(t, fixture(t), id(1), 101), id(2), 102)
	now := time.Date(2026, 3, 11, 12, 0, 0, 0, time.UTC)
	event := types.CareerRoadmapRevocation{ID: id(201), CheckinID: id(101), Reason: "误操作更正", CreatedAt: now}
	_, e := ApplyRevocation(s, event, now)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	event.CheckinID = id(102)
	out, e := ApplyRevocation(s, event, now)
	require.NoError(t, e)
	require.Len(t, out.Checkins, 2)
	require.Equal(t, "planned", out.TaskProgress[1].Status)
	require.Equal(t, "completed", s.TaskProgress[1].Status)
	event.ID = id(202)
	event.CheckinID = id(101)
	out2, e := ApplyRevocation(out, event, now)
	require.NoError(t, e)
	require.Len(t, out2.Checkins, 2)
	require.Len(t, out2.Revocations, 2)
	require.Equal(t, "planned", out2.TaskProgress[0].Status)
	_, e = ApplyRevocation(out2, event, now)
	require.ErrorIs(t, e, types.ErrCareerConflict)
}
func TestRoadmapRevokeOutsideNewWindowFailsWithoutLosingHistory(t *testing.T) {
	s := complete(t, fixture(t), id(1), 101)
	in := previewInput(s)
	in.WindowStart = "2026-04-01"
	p, e := Preview(s, in)
	require.NoError(t, e)
	moved, e := ApplyPreview(s, p)
	require.NoError(t, e)
	now := time.Date(2026, 4, 2, 12, 0, 0, 0, time.UTC)
	_, e = ApplyRevocation(moved, types.CareerRoadmapRevocation{ID: id(201), CheckinID: id(101), Reason: "更正", CreatedAt: now}, now)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.True(t, reflect.DeepEqual(s.Checkins, moved.Checkins))
}
func TestRoadmapSourceRefsAreOnlyReferencesNotInferredGaps(t *testing.T) {
	s := fixture(t)
	s.Tasks[0].SourceRefs = []types.CareerRoadmapSourceRef{{Kind: "match_requirement", ReportID: id(301), Revision: 1, RequirementID: id(302)}}
	require.NoError(t, ValidateContent(s.CareerRoadmapPlanContent))
	s.Tasks[0].SourceRefs[0].DimensionID = "reasoning"
	require.Error(t, ValidateContent(s.CareerRoadmapPlanContent))
	s.Tasks[0].SourceRefs = []types.CareerRoadmapSourceRef{{Kind: "interview_review_dimension", RunID: id(303), DimensionID: "reasoning"}}
	require.NoError(t, ValidateContent(s.CareerRoadmapPlanContent))
	require.Equal(t, "自定任务😀", s.Tasks[0].Title)
}

func TestRoadmapRevocationSharedDAGLinearWalk(t *testing.T) {
	s := fixture(t)
	s.Tasks = nil
	s.Checkins = nil
	s.DailyCapacityMinutes = 100
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	for n := 1; n <= 100; n++ {
		task := types.CareerRoadmapTask{ID: id(n), Title: "合成共享子图", EstimateMinutes: 1, ScheduledDate: "2026-03-01"}
		// Task1 is independent; every later node belongs to a shared Fibonacci DAG.
		if n >= 4 {
			task.DependencyIDs = []string{id(n - 1), id(n - 2)}
		}
		s.Tasks = append(s.Tasks, task)
		s.Checkins = append(s.Checkins, types.CareerRoadmapCheckin{ID: id(1000 + n), TaskID: task.ID, Kind: "complete", ReportedDate: "2026-03-01", CreatedAt: now})
	}
	var e error
	s.TaskProgress, e = Progress(s)
	require.NoError(t, e)
	require.NoError(t, ValidateSnapshot(s))
	out, e := ApplyRevocation(s, types.CareerRoadmapRevocation{ID: id(2001), CheckinID: id(1001), Reason: "撤销独立任务", CreatedAt: now}, now)
	require.NoError(t, e)
	require.Equal(t, "planned", out.TaskProgress[0].Status)
	require.Equal(t, "completed", out.TaskProgress[99].Status)
}
