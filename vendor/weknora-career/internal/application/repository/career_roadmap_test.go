package repository

import (
	"context"
	"encoding/json"
	domain "github.com/Tencent/WeKnora/internal/careerroadmap"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func roadmapPG(t *testing.T, legacy ...bool) (*matchFixture, interfaces.CareerRoadmapRepository, context.Context) {
	t.Helper()
	f := matchPG(t, legacy...)
	if careerLegacyFixture(legacy) {
		for _, name := range []string{"000146_career_interview_sessions.up.sql", "000148_career_interview_generation.up.sql", "000151_career_roadmaps.up.sql"} {
			b, e := os.ReadFile("../../../migrations/versioned/" + name)
			require.NoError(t, e)
			require.NoError(t, f.db.Exec(string(b)).Error)
		}
	}
	careerSeedModelPreferenceFixture(t, f.db)
	return f, NewCareerRoadmapRepository(f.db), careerRepoContext(11, "alice")
}
func roadmapNow() time.Time { return time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC) }
func roadmapKey() string    { return structureDigest(uuid.NewString()) }
func roadmapContent() types.CareerRoadmapPlanContent {
	a, b := uuid.NewString(), uuid.NewString()
	return types.CareerRoadmapPlanContent{ConfirmedGoal: types.CareerRoadmapGoal{Title: "用户确认的合成学习目标", TargetRole: "开发", Skills: []string{"go"}, UserConfirmed: true}, Timezone: "UTC", WindowStart: "2026-10-01", DailyCapacityMinutes: 60, Tasks: []types.CareerRoadmapTask{
		{ID: a, Title: "阅读并练习", Description: "自报任务不是掌握技能", SkillKeys: []string{"go"}, EstimateMinutes: 30, ScheduledDate: "2026-10-01", DependencyIDs: []string{}, Resources: []types.CareerRoadmapResource{}, SourceRefs: []types.CareerRoadmapSourceRef{}},
		{ID: b, Title: "复盘", Description: "合成计划", SkillKeys: []string{}, EstimateMinutes: 30, ScheduledDate: "2026-10-01", DependencyIDs: []string{a}, Resources: []types.CareerRoadmapResource{}, SourceRefs: []types.CareerRoadmapSourceRef{}},
	}}
}
func roadmapCreate(content types.CareerRoadmapPlanContent) types.CareerRoadmapCreate {
	return types.CareerRoadmapCreate{Content: content, RequestKey: roadmapKey(), Now: roadmapNow()}
}
func roadmapComplete(v *types.CareerRoadmapView, task string) types.CareerRoadmapCheckinCreate {
	return types.CareerRoadmapCheckinCreate{ExpectedRevision: v.Revision, TaskID: task, Kind: "complete", Note: "用户自报完成", ReportedDate: "2026-10-01", RequestKey: roadmapKey(), Now: roadmapNow()}
}
func TestCareerRoadmapPostgresManualHistoryReplayAndDelete(t *testing.T) {
	f, r, ctx := roadmapPG(t)
	create := roadmapCreate(roadmapContent())
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	require.EqualValues(t, 1, v.Revision)
	require.Equal(t, "manual_confirmed", v.Origin)
	check := roadmapComplete(v, v.Tasks[0].ID)
	done, e := r.Checkin(ctx, v.ID, check)
	require.NoError(t, e)
	require.EqualValues(t, 2, done.Revision)
	require.Len(t, done.Checkins, 1)
	replay, e := r.Create(ctx, create)
	require.NoError(t, e)
	require.EqualValues(t, 1, replay.Revision)
	require.Empty(t, replay.Checkins)
	replay, e = r.Checkin(ctx, v.ID, check)
	require.NoError(t, e)
	require.EqualValues(t, 2, replay.Revision)
	require.Equal(t, done.Checkins[0].ID, replay.Checkins[0].ID)
	check.Note = "different"
	_, e = r.Checkin(ctx, v.ID, check)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	revisions, total, e := r.Revisions(ctx, v.ID, 1, 0)
	require.NoError(t, e)
	require.EqualValues(t, 2, total)
	require.Len(t, revisions, 1)
	del := types.CareerRoadmapDelete{ExpectedRevision: 2, RequestKey: roadmapKey()}
	require.NoError(t, r.Delete(ctx, v.ID, del))
	require.NoError(t, r.Delete(ctx, v.ID, del))
	_, e = r.Create(ctx, create)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	for _, model := range []any{&types.CareerRoadmapRecord{}, &types.CareerRoadmapSnapshotRecord{}, &types.CareerRoadmapEventRecord{}} {
		var count int64
		require.NoError(t, f.db.Model(model).Count(&count).Error)
		require.Zero(t, count)
	}
	require.ErrorIs(t, r.Delete(ctx, uuid.NewString(), del), types.ErrCareerConflict)
}
func TestCareerRoadmapPostgresDependenciesRevokeAndPreviewBinding(t *testing.T) {
	_, r, ctx := roadmapPG(t)
	v, e := r.Create(ctx, roadmapCreate(roadmapContent()))
	require.NoError(t, e)
	_, e = r.Checkin(ctx, v.ID, roadmapComplete(v, v.Tasks[1].ID))
	require.Error(t, e)
	done, e := r.Checkin(ctx, v.ID, roadmapComplete(v, v.Tasks[0].ID))
	require.NoError(t, e)
	second, e := r.Checkin(ctx, v.ID, roadmapComplete(done, done.Tasks[1].ID))
	require.NoError(t, e)
	revoke := types.CareerRoadmapCheckinRevoke{ExpectedRevision: second.Revision, Reason: "用户明确撤销", RequestKey: roadmapKey(), Now: roadmapNow()}
	_, e = r.Revoke(ctx, v.ID, done.Checkins[0].ID, revoke)
	require.Error(t, e)
	undone, e := r.Revoke(ctx, v.ID, second.Checkins[1].ID, revoke)
	require.NoError(t, e)
	require.Len(t, undone.Revocations, 1)
	require.Len(t, undone.Checkins, 2)
	input := types.CareerRoadmapPreviewWrite{ExpectedRevision: undone.Revision, WindowStart: "2026-10-31", DailyCapacityMinutes: 60}
	preview, e := r.Preview(ctx, v.ID, input)
	require.NoError(t, e)
	require.Len(t, preview.Assignments, 1)
	apply := types.CareerRoadmapReschedule{PreviewInput: input, AlgorithmVersion: preview.AlgorithmVersion, Assignments: preview.Assignments, Digest: preview.Digest, RequestKey: roadmapKey(), Now: roadmapNow()}
	bad := apply
	bad.Digest = roadmapKey()
	_, e = r.Reschedule(ctx, v.ID, bad)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	next, e := r.Reschedule(ctx, v.ID, apply)
	require.NoError(t, e)
	require.Equal(t, "2026-10-01", next.Tasks[0].ScheduledDate)
	require.Equal(t, "2026-10-31", next.Tasks[1].ScheduledDate)
	require.Equal(t, undone.Checkins, next.Checkins)
	replay, e := r.Reschedule(ctx, v.ID, apply)
	require.NoError(t, e)
	require.Equal(t, next.Revision, replay.Revision)
}
func TestCareerRoadmapPostgresLinkedHistoryUnionAndSourceCascade(t *testing.T) {
	for _, deletion := range []string{"report", "source"} {
		t.Run(deletion, func(t *testing.T) {
			f, r, ctx := roadmapPG(t)
			_, matchCreate := f.pair(t, ctx)
			report, e := f.matches.Create(ctx, matchCreate)
			require.NoError(t, e)
			content := roadmapContent()
			content.Tasks[0].SourceRefs = []types.CareerRoadmapSourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: report.Revision, RequirementID: report.Assessments[0].RequirementID}}
			content.Tasks[1].DependencyIDs = []string{}
			create := roadmapCreate(content)
			v, e := r.Create(ctx, create)
			require.NoError(t, e)
			// Removing unfinished current task must not detach its historical private source.
			edited := content
			edited.Tasks = append([]types.CareerRoadmapTask{}, content.Tasks[1:]...)
			next, e := r.Edit(ctx, v.ID, types.CareerRoadmapEdit{Content: edited, ExpectedRevision: 1, RequestKey: roadmapKey(), Now: roadmapNow()})
			require.NoError(t, e)
			require.Len(t, next.Tasks, 1)
			old, e := r.Get(ctx, v.ID, 1)
			require.NoError(t, e)
			require.Len(t, old.Tasks, 2)
			if deletion == "report" {
				require.NoError(t, f.matches.Delete(ctx, report.ID, 1))
			} else {
				require.NoError(t, f.source.Delete(ctx, "resume", report.Basis.Resume.Source.DocumentID, 1))
			}
			_, e = r.Get(ctx, v.ID, 1)
			require.ErrorIs(t, e, types.ErrCareerNotFound)
			_, e = r.Create(ctx, create)
			require.ErrorIs(t, e, types.ErrCareerNotFound)
			for _, model := range []any{&types.CareerRoadmapRecord{}, &types.CareerRoadmapSnapshotRecord{}, &types.CareerRoadmapSourceLink{}, &types.CareerRoadmapEventRecord{}} {
				var n int64
				require.NoError(t, f.db.Model(model).Count(&n).Error)
				require.Zero(t, n)
			}
		})
	}
}
func TestCareerRoadmapPostgresScopeFixedBasisAndRetiredTaskIDs(t *testing.T) {
	f, r, ctx := roadmapPG(t)
	content := roadmapContent()
	content.Tasks[1].DependencyIDs = []string{}
	v, e := r.Create(ctx, roadmapCreate(content))
	require.NoError(t, e)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = r.Get(other, v.ID, 0)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, e = r.Checkin(other, v.ID, roadmapComplete(v, v.Tasks[0].ID))
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	_, matchCreate := f.pair(t, ctx)
	report, e := f.matches.Create(ctx, matchCreate)
	require.NoError(t, e)
	linked := content
	linked.Tasks = append([]types.CareerRoadmapTask{}, content.Tasks...)
	linked.Tasks[0].SourceRefs = []types.CareerRoadmapSourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: 1, RequirementID: report.Assessments[0].RequirementID}}
	_, e = r.Edit(ctx, v.ID, types.CareerRoadmapEdit{Content: linked, ExpectedRevision: 1, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.ErrorIs(t, e, types.ErrCareerConflict)
	reduced := content
	reduced.Tasks = append([]types.CareerRoadmapTask{}, content.Tasks[1:]...)
	next, e := r.Edit(ctx, v.ID, types.CareerRoadmapEdit{Content: reduced, ExpectedRevision: 1, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.NoError(t, e)
	_, e = r.Edit(ctx, v.ID, types.CareerRoadmapEdit{Content: content, ExpectedRevision: next.Revision, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='inactive' WHERE tenant_id=11 AND user_id='alice'").Error)
	_, e = r.Get(ctx, v.ID, 0)
	require.Error(t, e)
}
func TestCareerRoadmapPostgresCompletionCASUsesRealLockWait(t *testing.T) {
	f, r, ctx := roadmapPG(t)
	v, e := r.Create(ctx, roadmapCreate(roadmapContent()))
	require.NoError(t, e)
	db := structureParallel(t, f.structureFixture)
	winner := db.Begin()
	require.NoError(t, winner.Error)
	defer winner.Rollback()
	check := roadmapComplete(v, v.Tasks[0].ID)
	saved, e := NewCareerRoadmapRepository(winner).Checkin(ctx, v.ID, check)
	require.NoError(t, e)
	losing := check
	losing.RequestKey = roadmapKey()
	e = interviewCommitWhileWaiting(t, db, winner, ctx, func(wait context.Context) error {
		_, e := NewCareerRoadmapRepository(db).Checkin(wait, v.ID, losing)
		return e
	})
	require.ErrorIs(t, e, types.ErrCareerConflict)
	got, e := r.Get(ctx, v.ID, 0)
	require.NoError(t, e)
	require.Len(t, got.Checkins, 1)
	require.Equal(t, saved.Checkins[0].ID, got.Checkins[0].ID)
}
func TestCareerRoadmapPostgresDeletionWinsMutationLock(t *testing.T) {
	f, r, ctx := roadmapPG(t)
	v, e := r.Create(ctx, roadmapCreate(roadmapContent()))
	require.NoError(t, e)
	db := structureParallel(t, f.structureFixture)
	winner := db.Begin()
	require.NoError(t, winner.Error)
	defer winner.Rollback()
	require.NoError(t, NewCareerRoadmapRepository(winner).Delete(ctx, v.ID, types.CareerRoadmapDelete{ExpectedRevision: 1, RequestKey: roadmapKey()}))
	e = interviewCommitWhileWaiting(t, db, winner, ctx, func(wait context.Context) error {
		_, e := NewCareerRoadmapRepository(db).Checkin(wait, v.ID, roadmapComplete(v, v.Tasks[0].ID))
		return e
	})
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}
func TestCareerRoadmapPostgresReviewSourceCascade(t *testing.T) {
	f, r, ctx := roadmapPG(t)
	sources, _ := f.pair(t, ctx)
	sessions := NewCareerInterviewRepository(f.db)
	session, e := sessions.Create(ctx, types.CareerInterviewCreate{Mode: "tech", ResumeStructureID: sources.Resume.ID, ResumeRevision: sources.Resume.Revision, JobStructureID: sources.Job.ID, JobRevision: sources.Job.Revision, RequestKey: roadmapKey()})
	require.NoError(t, e)
	q := syntheticInterviewQuestion(t, f.db, session.Session.ID)
	_, e = sessions.Answer(ctx, session.Session.ID, interviewAnswer(q, 2))
	require.NoError(t, e)
	ended, e := sessions.End(ctx, session.Session.ID, 3)
	require.NoError(t, e)
	generation := NewCareerInterviewGenerationRepository(f.db)
	issue := types.CareerInterviewIntentIssue{SessionID: session.Session.ID, ExpectedRevision: ended.Revision, Operation: "review", ModelID: "synthetic-model", ModelDigest: roadmapKey(), ProtocolDigest: igProtocolDigest(t, "tech", "review"), Provider: "synthetic", ModelName: "synthetic", Destination: "https://synthetic.invalid/v1", Now: roadmapNow()}
	lease, _ := igStart(t, generation, ctx, issue)
	review := types.CareerInterviewReviewOutput{RubricVersion: types.CareerInterviewRubricVersion, AssessmentKind: "model_subjective", Dimensions: []types.CareerInterviewDimension{}}
	for _, id := range []string{"relevance", "reasoning", "evidence_specificity", "communication"} {
		review.Dimensions = append(review.Dimensions, types.CareerInterviewDimension{ID: id, Status: "insufficient_evidence", Assessment: "合成不足以评分", Improvement: "用户明确选择练习", Evidence: []types.CareerInterviewAnswerReference{}})
	}
	raw, e := json.Marshal(review)
	require.NoError(t, e)
	ok, e := generation.ConsumeSend(context.Background(), lease.Binding, issue.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	ok, e = generation.Complete(context.Background(), types.CareerInterviewGenerationComplete{Binding: lease.Binding, RawOutput: raw}, issue.Now.Add(3*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	content := roadmapContent()
	content.Tasks[0].SourceRefs = []types.CareerRoadmapSourceRef{{Kind: "interview_review_dimension", RunID: lease.Run.ID, DimensionID: "reasoning"}}
	create := roadmapCreate(content)
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	// The same existing reviewed-output source can seed a real task-less target.
	seeded := content
	seeded.Tasks = []types.CareerRoadmapTask{}
	seeded.GenerationSeed = &types.CareerRoadmapGenerationSeed{SourceRefs: append([]types.CareerRoadmapSourceRef{}, content.Tasks[0].SourceRefs...), Resources: []types.CareerRoadmapResource{}}
	seedCommand := roadmapCreate(seeded)
	goal, e := r.Create(ctx, seedCommand)
	require.NoError(t, e)
	initial, e := NewCareerRoadmapGenerationRepository(f.db).IssueIntent(ctx, rgIssue(goal))
	require.NoError(t, e)
	require.Len(t, initial.Input.Evidence, 1)
	require.Contains(t, initial.Input.Evidence[0].Text, "untrusted_model_subjective_interview_feedback_not_verified_skill")
	require.NoError(t, sessions.Delete(ctx, session.Session.ID, ended.Revision))
	_, e = r.Get(ctx, v.ID, 0)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = r.Create(ctx, create)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = r.Get(ctx, goal.ID, 0)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = r.Create(ctx, seedCommand)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}
func TestCareerRoadmapPostgresImmutableHistoryAndDown(t *testing.T) {
	f, r, ctx := roadmapPG(t, true)
	restoreLegacy := careerUpgradeTestSchema(t, f.db)
	v, e := r.Create(ctx, roadmapCreate(roadmapContent()))
	require.NoError(t, e)
	require.Error(t, f.db.Exec("UPDATE career_roadmap_snapshots SET operation='edit' WHERE roadmap_id=?", v.ID).Error)
	require.Error(t, f.db.Exec("UPDATE career_roadmaps SET subject_id='web_user:bob' WHERE id=?", v.ID).Error)
	restoreLegacy() // Original151 nonempty guard, not a155 dependency failure.
	down, e := os.ReadFile("../../../migrations/versioned/000151_career_roadmaps.down.sql")
	require.NoError(t, e)
	require.Error(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	var count int64
	require.NoError(t, f.db.Model(&types.CareerRoadmapSnapshotRecord{}).Where("roadmap_id=?", v.ID).Count(&count).Error)
	require.EqualValues(t, 1, count)
}

func TestCareerRoadmapPostgresPlanCapacityPreservesReplayAndDelete(t *testing.T) {
	_, r, ctx := roadmapPG(t)
	firstCommand := roadmapCreate(roadmapContent())
	first, e := r.Create(ctx, firstCommand)
	require.NoError(t, e)
	for n := 1; n < types.CareerRoadmapMaxPlans; n++ {
		_, e = r.Create(ctx, roadmapCreate(roadmapContent()))
		require.NoError(t, e)
	}
	_, e = r.Create(ctx, roadmapCreate(roadmapContent()))
	require.ErrorIs(t, e, types.ErrCareerRoadmapLimit)
	replay, e := r.Create(ctx, firstCommand)
	require.NoError(t, e)
	require.Equal(t, first.ID, replay.ID)
	require.NoError(t, r.Delete(ctx, first.ID, types.CareerRoadmapDelete{ExpectedRevision: 1, RequestKey: roadmapKey()}))
	_, e = r.Create(ctx, roadmapCreate(roadmapContent()))
	require.NoError(t, e)
}
func TestCareerRoadmapPostgresReceiptCapAllowsRecoveryAndPrivacyDeletion(t *testing.T) {
	f, r, ctx := roadmapPG(t)
	command := roadmapCreate(roadmapContent())
	v, e := r.Create(ctx, command)
	require.NoError(t, e)
	// Synthetic opaque tombstones isolate receipt-budget behavior without copying
	// private snapshots or inventing successful user operations. No production path.
	require.NoError(t, f.db.Exec(`INSERT INTO career_roadmap_receipts(tenant_id,subject_id,request_key,operation,fingerprint,deleted)
 SELECT 11,'web_user:alice',repeat(md5('synthetic-roadmap-quota-'||n::text),2),'create','',false FROM generate_series(1,9999) n`).Error)
	replay, e := r.Create(ctx, command)
	require.NoError(t, e)
	require.Equal(t, v.ID, replay.ID)
	_, e = r.Checkin(ctx, v.ID, roadmapComplete(v, v.Tasks[0].ID))
	require.ErrorIs(t, e, types.ErrCareerRoadmapLimit)
	del := types.CareerRoadmapDelete{ExpectedRevision: 1, RequestKey: roadmapKey()}
	require.NoError(t, r.Delete(ctx, v.ID, del))
	require.NoError(t, r.Delete(ctx, v.ID, del))
	_, e = r.Create(ctx, command)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}
func TestCareerRoadmapPostgresEmptyDownUp(t *testing.T) {
	f, r, ctx := roadmapPG(t, true)
	down, e := os.ReadFile("../../../migrations/versioned/000151_career_roadmaps.down.sql")
	require.NoError(t, e)
	up, e := os.ReadFile("../../../migrations/versioned/000151_career_roadmaps.up.sql")
	require.NoError(t, e)
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(up)).Error }))
	careerUpgradeTestSchema(t, f.db) // New repository requires current graph schema.
	_, e = r.Create(ctx, roadmapCreate(roadmapContent()))
	require.NoError(t, e)
}

func TestCareerRoadmapPostgresMatchRevisionChangedIsLiveNotHistory(t *testing.T) {
	f, r, ctx := roadmapPG(t)
	sources, matchCreate := f.pair(t, ctx)
	report, e := f.matches.Create(ctx, matchCreate)
	require.NoError(t, e)
	content := roadmapContent()
	content.Tasks[0].SourceRefs = []types.CareerRoadmapSourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: 1, RequirementID: report.Assessments[0].RequirementID}}
	create := roadmapCreate(content)
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	require.False(t, v.SourceState.Changed)
	_, e = f.matches.Review(ctx, report.ID, 1, matchSupported(t, sources))
	require.NoError(t, e)
	historical, e := r.Get(ctx, v.ID, 1)
	require.NoError(t, e)
	require.True(t, historical.SourceState.MatchChanged)
	require.True(t, historical.SourceState.Changed)
	require.Equal(t, v.CareerRoadmapSnapshot, historical.CareerRoadmapSnapshot)
	recovered, e := r.Create(ctx, create)
	require.NoError(t, e)
	require.True(t, recovered.SourceState.MatchChanged)
	require.EqualValues(t, 1, recovered.Revision)
	var persisted types.CareerRoadmapSnapshotRecord
	require.NoError(t, f.db.Take(&persisted, "roadmap_id=? AND revision=1", v.ID).Error)
	raw, e := json.Marshal(persisted.Content)
	require.NoError(t, e)
	require.NotContains(t, string(raw), "source_state")
}

func TestCareerRoadmapPostgresExactSnapshotByteBudgetRecoveryAndDelete(t *testing.T) {
	f, r, ctx := roadmapPG(t)
	create := roadmapCreate(roadmapContent())
	first, e := r.Create(ctx, create)
	require.NoError(t, e)
	// This is a capacity fixture, NOT a claim that200 user operations succeeded.
	// Every retained snapshot is a complete domain-valid synthetic aggregate. Its
	// actual canonical JSON bytes are charged, never a forged byte_size or reduced cap.
	template := first.CareerRoadmapSnapshot
	for i := 0; i < types.CareerRoadmapMaxCheckins; i++ {
		template.Checkins = append(template.Checkins, types.CareerRoadmapCheckin{ID: uuid.NewString(), TaskID: template.Tasks[0].ID, Kind: "progress", Note: strings.Repeat("合", 1000), ReportedDate: "2026-10-01", CreatedAt: roadmapNow()})
	}
	template.TaskProgress, e = domain.Progress(&template)
	require.NoError(t, e)
	require.NoError(t, domain.ValidateSnapshot(&template))
	var used int64
	require.NoError(t, f.db.Model(&types.CareerRoadmapSnapshotRecord{}).Select("COALESCE(SUM(byte_size),0)").Scan(&used).Error)
	last := int64(1)
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error {
		for next := int64(2); next <= types.CareerRoadmapMaxRevisions; next++ {
			template.Revision = next
			raw, e := json.Marshal(template)
			if e != nil {
				return e
			}
			size := int64(len(raw))
			if used+size > types.CareerRoadmapMaxOwnerBytes {
				break
			}
			if e = domain.ValidateSnapshot(&template); e != nil {
				return e
			}
			snapshot := types.CareerRoadmapSnapshotRecord{RoadmapID: first.ID, Revision: next, TenantID: 11, SubjectID: "web_user:alice", Operation: "edit", Content: template, ByteSize: size, CreatedAt: roadmapNow()}
			if e = tx.Create(&snapshot).Error; e != nil {
				return e
			}
			if e = tx.Model(&types.CareerRoadmapRecord{}).Where("id=? AND current_revision=?", first.ID, next-1).Updates(map[string]any{"current_revision": next, "updated_at": roadmapNow()}).Error; e != nil {
				return e
			}
			used += size
			last = next
		}
		return nil
	}))
	require.Greater(t, last, int64(100))
	require.Less(t, last, int64(types.CareerRoadmapMaxRevisions))
	var databaseBytes int64
	require.NoError(t, f.db.Model(&types.CareerRoadmapSnapshotRecord{}).Select("SUM(byte_size)").Scan(&databaseBytes).Error)
	require.Equal(t, used, databaseBytes)
	// Stream the rows rather than loading~100MiB in one retained Go slice.
	rows, e := f.db.Model(&types.CareerRoadmapSnapshotRecord{}).Order("revision").Rows()
	require.NoError(t, e)
	var actual int64
	for rows.Next() {
		var saved types.CareerRoadmapSnapshotRecord
		require.NoError(t, f.db.ScanRows(rows, &saved))
		raw, e := json.Marshal(saved.Content)
		require.NoError(t, e)
		require.EqualValues(t, len(raw), saved.ByteSize)
		actual += int64(len(raw))
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	require.Equal(t, databaseBytes, actual)
	current, e := r.Get(ctx, first.ID, 0)
	require.NoError(t, e)
	require.Equal(t, last, current.Revision)
	nextBytes, e := json.Marshal(current.CareerRoadmapSnapshot)
	require.NoError(t, e)
	require.Greater(t, actual+int64(len(nextBytes)), int64(types.CareerRoadmapMaxOwnerBytes))
	_, e = r.Edit(ctx, first.ID, types.CareerRoadmapEdit{Content: current.CareerRoadmapPlanContent, ExpectedRevision: last, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.ErrorIs(t, e, types.ErrCareerRoadmapLimit)
	replay, e := r.Create(ctx, create)
	require.NoError(t, e)
	require.EqualValues(t, 1, replay.Revision)
	require.Empty(t, replay.Checkins)
	require.NoError(t, r.Delete(ctx, first.ID, types.CareerRoadmapDelete{ExpectedRevision: last, RequestKey: roadmapKey()}))
	var remaining int64
	require.NoError(t, f.db.Model(&types.CareerRoadmapSnapshotRecord{}).Select("COALESCE(SUM(byte_size),0)").Scan(&remaining).Error)
	require.Zero(t, remaining)
	// Logical row deletion only; no assertion about WAL, backups or filesystem erasure.
}
