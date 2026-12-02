package repository

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func memoryPG(t *testing.T, legacy ...bool) (*matchFixture, interfaces.CareerMemoryRepository, context.Context) {
	t.Helper()
	f, _, ctx := roadmapPG(t, legacy...)
	if careerLegacyFixture(legacy) {
		b, e := os.ReadFile("../../../migrations/versioned/000152_career_memories.up.sql")
		require.NoError(t, e)
		require.NoError(t, f.db.Exec(string(b)).Error)
	}
	return f, NewCareerMemoryRepository(f.db), ctx
}
func memoryCreate() types.CareerMemoryCreate {
	return types.CareerMemoryCreate{CareerMemoryContent: types.CareerMemoryContent{Kind: "preference", Content: "希望在杭州从事 Go 开发，保留用户原文。"}, SourceRefs: []types.CareerMemorySourceRef{}, RequestKey: roadmapKey(), Now: roadmapNow()}
}
func memoryConfirm(rev int64) types.CareerMemoryConfirm {
	return types.CareerMemoryConfirm{ExpectedRevision: rev, ExplicitConfirm: true, RequestKey: roadmapKey(), Now: roadmapNow()}
}
func memoryUsageConfirm(t *testing.T, db *gorm.DB, rev int64, purposes ...string) types.CareerMemoryConfirm {
	t.Helper()
	if len(purposes) == 0 {
		purposes = []string{"interview_practice", "learning_plan", "career_coaching"}
	}
	var until time.Time
	require.NoError(t, db.Raw("SELECT clock_timestamp()+interval '24 hours'").Scan(&until).Error)
	return types.CareerMemoryConfirm{ExpectedRevision: rev, ExplicitConfirm: true, RequestKey: roadmapKey(), UsagePolicy: &types.CareerMemoryUsagePolicy{Purposes: purposes, UseUntil: until.UTC()}}
}
func memoryAssertAbsent(t *testing.T, db *gorm.DB, id string) {
	t.Helper()
	for _, entry := range []struct {
		model any
		col   string
	}{{&types.CareerMemoryRecord{}, "id"}, {&types.CareerMemorySnapshotRecord{}, "memory_id"}, {&types.CareerMemorySourceLink{}, "memory_id"}} {
		var n int64
		require.NoError(t, db.Model(entry.model).Where(entry.col+"=?", id).Count(&n).Error)
		require.Zero(t, n)
	}
}
func TestCareerMemoryPostgresLifecycleRecoveryAndErasure(t *testing.T) {
	f, r, ctx := memoryPG(t)
	create := memoryCreate()
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	require.Equal(t, "pending", v.Status)
	require.Equal(t, "not_connected", v.ContextUse)
	require.Nil(t, v.ConfirmedRevision)
	confirm := memoryConfirm(1)
	approved, e := r.Confirm(ctx, v.ID, confirm)
	require.NoError(t, e)
	require.EqualValues(t, 2, approved.Revision)
	require.EqualValues(t, 2, *approved.ConfirmedRevision)
	again, e := r.Confirm(ctx, v.ID, confirm)
	require.NoError(t, e)
	require.Equal(t, approved.CareerMemorySnapshot, again.CareerMemorySnapshot)
	_, e = r.Confirm(ctx, v.ID, memoryConfirm(2))
	require.ErrorIs(t, e, types.ErrCareerConflict)
	edit := types.CareerMemoryEdit{CareerMemoryContent: types.CareerMemoryContent{Kind: "profile", Content: "用户明确改为上海求职"}, ExpectedRevision: 2, RequestKey: roadmapKey(), Now: roadmapNow()}
	pending, e := r.Edit(ctx, v.ID, edit)
	require.NoError(t, e)
	require.EqualValues(t, 3, pending.Revision)
	require.Equal(t, "pending", pending.Status)
	require.Nil(t, pending.ConfirmedRevision)
	old, e := r.Get(ctx, v.ID, 2)
	require.NoError(t, e)
	require.Equal(t, "confirmed", old.Status)
	require.Equal(t, "not_connected", old.ContextUse)
	replay, e := r.Create(ctx, create)
	require.NoError(t, e)
	require.EqualValues(t, 1, replay.Revision)
	revs, n, e := r.Revisions(ctx, v.ID, 100, 0)
	require.NoError(t, e)
	require.EqualValues(t, 3, n)
	require.Len(t, revs, 3)
	require.Equal(t, "confirmed", revs[1].Status)
	del := types.CareerMemoryDelete{ExpectedRevision: 3, RequestKey: roadmapKey()}
	result, e := r.Reject(ctx, v.ID, del)
	require.NoError(t, e)
	require.Equal(t, "db_absence_verified", result.DatabaseState)
	require.Equal(t, "not_indexed", result.IndexState)
	require.Equal(t, "not_recalled", result.ExternalPublication)
	require.Equal(t, "not_verified", result.CacheState)
	memoryAssertAbsent(t, f.db, v.ID)
	againDelete, e := r.Reject(ctx, v.ID, del)
	require.NoError(t, e)
	require.Equal(t, result, againDelete)
	_, e = r.Create(ctx, create)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = r.Confirm(ctx, v.ID, confirm)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = r.Reject(ctx, uuid.NewString(), del)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	var receipts []types.CareerMemoryReceipt
	require.NoError(t, f.db.Find(&receipts).Error)
	for _, rec := range receipts {
		require.Nil(t, rec.MemoryID)
		require.Nil(t, rec.Revision)
		if !rec.Deleted {
			require.Empty(t, rec.Fingerprint)
		}
	}
}
func TestCareerMemoryPostgresScopeConsentAndPrivateHistory(t *testing.T) {
	f, r, ctx := memoryPG(t)
	v, e := r.Create(ctx, memoryCreate())
	require.NoError(t, e)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = r.Get(other, v.ID, 0)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, e = r.Confirm(other, v.ID, memoryConfirm(1))
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		items, n, e := r.List(other, 100, 0)
		require.NoError(t, e)
		require.Zero(t, n)
		require.Empty(t, items)
	}
	api := types.WithTenantAPIKeyScope(context.Background(), types.TenantAPIKeyScope{FullAccess: true})
	_, e = r.Get(api, v.ID, 0)
	require.Error(t, e)
	bad := memoryConfirm(1)
	bad.ExplicitConfirm = false
	_, e = r.Confirm(ctx, v.ID, bad)
	require.Error(t, e)
	current, e := r.Get(ctx, v.ID, 0)
	require.NoError(t, e)
	require.EqualValues(t, 1, current.Revision)
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='inactive' WHERE tenant_id=11 AND user_id='alice'").Error)
	_, e = r.Get(ctx, v.ID, 0)
	require.Error(t, e)
}
func TestCareerMemoryPostgresMatchDeletionAndManualIndependence(t *testing.T) {
	for _, sourceDelete := range []bool{false, true} {
		t.Run(map[bool]string{false: "report", true: "original"}[sourceDelete], func(t *testing.T) {
			f, r, ctx := memoryPG(t)
			_, cmd := f.pair(t, ctx)
			report, e := f.matches.Create(ctx, cmd)
			require.NoError(t, e)
			create := memoryCreate()
			create.SourceRefs = []types.CareerMemorySourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: int64(report.Revision), RequirementID: report.Assessments[0].RequirementID}}
			linked, e := r.Create(ctx, create)
			require.NoError(t, e)
			require.Equal(t, "requirement_evidence", linked.SourceEvidence[0].Classification)
			_, e = r.Confirm(ctx, linked.ID, memoryConfirm(1))
			require.NoError(t, e)
			manual, e := r.Create(ctx, memoryCreate())
			require.NoError(t, e)
			if sourceDelete {
				require.NoError(t, f.source.Delete(ctx, "resume", report.Basis.Resume.Source.DocumentID, 1))
			} else {
				require.NoError(t, f.matches.Delete(ctx, report.ID, 1))
			}
			memoryAssertAbsent(t, f.db, linked.ID)
			_, e = r.Create(ctx, create)
			require.ErrorIs(t, e, types.ErrCareerNotFound)
			_, e = r.Get(ctx, manual.ID, 0)
			require.NoError(t, e)
		})
	}
}
func TestCareerMemoryPostgresRoadmapHistoryRevocationAndCascade(t *testing.T) {
	f, r, ctx := memoryPG(t)
	roadmaps := NewCareerRoadmapRepository(f.db)
	plan, e := roadmaps.Create(ctx, roadmapCreate(roadmapContent()))
	require.NoError(t, e)
	done, e := roadmaps.Checkin(ctx, plan.ID, roadmapComplete(plan, plan.Tasks[0].ID))
	require.NoError(t, e)
	create := memoryCreate()
	create.SourceRefs = []types.CareerMemorySourceRef{{Kind: "roadmap_checkin", RoadmapID: plan.ID, Revision: done.Revision, CheckinID: done.Checkins[0].ID}}
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	require.Equal(t, "self_reported", v.SourceEvidence[0].Classification)
	require.False(t, v.SourceState.Changed)
	changed, e := roadmaps.Revoke(ctx, plan.ID, done.Checkins[0].ID, types.CareerRoadmapCheckinRevoke{ExpectedRevision: done.Revision, Reason: "用户更正自报", RequestKey: roadmapKey(), Now: roadmapNow()})
	require.NoError(t, e)
	old, e := r.Get(ctx, v.ID, 1)
	require.NoError(t, e)
	require.True(t, old.SourceState.CheckinRevoked)
	require.True(t, old.SourceState.RoadmapChanged)
	require.Equal(t, v.Content, old.Content)
	confirmed, e := r.Confirm(ctx, v.ID, memoryConfirm(1))
	require.NoError(t, e)
	require.True(t, confirmed.SourceState.Changed)
	require.Equal(t, "not_connected", confirmed.ContextUse)
	require.NoError(t, roadmaps.Delete(ctx, plan.ID, types.CareerRoadmapDelete{ExpectedRevision: changed.Revision, RequestKey: roadmapKey()}))
	memoryAssertAbsent(t, f.db, v.ID)
	_, e = r.Create(ctx, create)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}
func TestCareerMemoryPostgresConfirmCASRealLockWait(t *testing.T) {
	f, r, ctx := memoryPG(t)
	v, e := r.Create(ctx, memoryCreate())
	require.NoError(t, e)
	db := structureParallel(t, f.structureFixture)
	winner := db.Begin()
	require.NoError(t, winner.Error)
	defer winner.Rollback()
	_, e = NewCareerMemoryRepository(winner).Confirm(ctx, v.ID, memoryConfirm(1))
	require.NoError(t, e)
	e = interviewCommitWhileWaiting(t, db, winner, ctx, func(wait context.Context) error {
		_, e := NewCareerMemoryRepository(db).Confirm(wait, v.ID, memoryConfirm(1))
		return e
	})
	require.ErrorIs(t, e, types.ErrCareerConflict)
	got, e := r.Get(ctx, v.ID, 0)
	require.NoError(t, e)
	require.EqualValues(t, 2, got.Revision)
}
func TestCareerMemoryPostgresDeleteWinsPendingConfirm(t *testing.T) {
	f, r, ctx := memoryPG(t)
	v, e := r.Create(ctx, memoryCreate())
	require.NoError(t, e)
	db := structureParallel(t, f.structureFixture)
	winner := db.Begin()
	require.NoError(t, winner.Error)
	defer winner.Rollback()
	_, e = NewCareerMemoryRepository(winner).Delete(ctx, v.ID, types.CareerMemoryDelete{ExpectedRevision: 1, RequestKey: roadmapKey()})
	require.NoError(t, e)
	e = interviewCommitWhileWaiting(t, db, winner, ctx, func(wait context.Context) error {
		_, e := NewCareerMemoryRepository(db).Confirm(wait, v.ID, memoryConfirm(1))
		return e
	})
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	memoryAssertAbsent(t, f.db, v.ID)
}
func TestCareerMemoryPostgresCapacityReplayAndPrivateDelete(t *testing.T) {
	_, r, ctx := memoryPG(t)
	create := memoryCreate()
	first, e := r.Create(ctx, create)
	require.NoError(t, e)
	for i := 1; i < types.CareerMemoryMaxRecords; i++ {
		_, e = r.Create(ctx, memoryCreate())
		require.NoError(t, e)
	}
	_, e = r.Create(ctx, memoryCreate())
	require.ErrorIs(t, e, types.ErrCareerMemoryLimit)
	again, e := r.Create(ctx, create)
	require.NoError(t, e)
	require.Equal(t, first.ID, again.ID)
	_, e = r.Delete(ctx, first.ID, types.CareerMemoryDelete{ExpectedRevision: 1, RequestKey: roadmapKey()})
	require.NoError(t, e)
	_, e = r.Create(ctx, memoryCreate())
	require.NoError(t, e)
}
func TestCareerMemoryPostgresImmutableAndSafeMigration(t *testing.T) {
	f, r, ctx := memoryPG(t, true)
	down, e := os.ReadFile("../../../migrations/versioned/000152_career_memories.down.sql")
	require.NoError(t, e)
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	up, e := os.ReadFile("../../../migrations/versioned/000152_career_memories.up.sql")
	require.NoError(t, e)
	require.NoError(t, f.db.Exec(string(up)).Error)
	restoreCurrent := careerUpgradeTestSchema(t, f.db)
	v, e := r.Create(ctx, memoryCreate())
	require.NoError(t, e)
	require.Error(t, f.db.Exec("UPDATE career_memory_snapshots SET operation='edit' WHERE memory_id=?", v.ID).Error)
	require.Error(t, f.db.Exec("UPDATE career_memories SET subject_id='web_user:bob' WHERE id=?", v.ID).Error)
	restoreCurrent() // Check152 own history guard, not155 FK dependency.
	require.Error(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	restoreCurrent = careerUpgradeTestSchema(t, f.db)
	_, e = r.Delete(ctx, v.ID, types.CareerMemoryDelete{ExpectedRevision: 1, RequestKey: roadmapKey()})
	require.NoError(t, e)
	restoreCurrent() // Preserve deleted-memory receipt rollback proof on152.
	require.Error(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
}

func TestCareerMemoryPostgresReviewSourceCascade(t *testing.T) {
	f, r, ctx := memoryPG(t)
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
	create := memoryCreate()
	create.SourceRefs = []types.CareerMemorySourceRef{{Kind: "interview_review_dimension", RunID: lease.Run.ID, DimensionID: "reasoning"}}
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	require.Equal(t, "subjective_feedback", v.SourceEvidence[0].Classification)
	require.NoError(t, sessions.Delete(ctx, session.Session.ID, ended.Revision))
	memoryAssertAbsent(t, f.db, v.ID)
	_, e = r.Get(ctx, v.ID, 0)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = r.Create(ctx, create)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}

func TestCareerMemoryPostgresSourceToRoadmapToMemoryCascade(t *testing.T) {
	f, r, ctx := memoryPG(t)
	_, cmd := f.pair(t, ctx)
	report, e := f.matches.Create(ctx, cmd)
	require.NoError(t, e)
	content := roadmapContent()
	content.Tasks[0].SourceRefs = []types.CareerRoadmapSourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: report.Revision, RequirementID: report.Assessments[0].RequirementID}}
	roadmaps := NewCareerRoadmapRepository(f.db)
	plan, e := roadmaps.Create(ctx, roadmapCreate(content))
	require.NoError(t, e)
	done, e := roadmaps.Checkin(ctx, plan.ID, roadmapComplete(plan, plan.Tasks[0].ID))
	require.NoError(t, e)
	create := memoryCreate()
	create.SourceRefs = []types.CareerMemorySourceRef{{Kind: "roadmap_checkin", RoadmapID: plan.ID, Revision: done.Revision, CheckinID: done.Checkins[0].ID}, {Kind: "match_requirement", ReportID: report.ID, Revision: int64(report.Revision), RequirementID: report.Assessments[0].RequirementID}}
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	_, e = r.Confirm(ctx, v.ID, memoryConfirm(1))
	require.NoError(t, e)
	require.NoError(t, f.source.Delete(ctx, "resume", report.Basis.Resume.Source.DocumentID, 1))
	memoryAssertAbsent(t, f.db, v.ID)
	_, e = roadmaps.Get(ctx, plan.ID, 0)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = r.Create(ctx, create)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}
func TestCareerMemoryPostgresReceiptQuotaNeverBlocksErasure(t *testing.T) {
	f, r, ctx := memoryPG(t)
	create := memoryCreate()
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	// Opaque capacity fixture only: these rows do not claim 9999 user operations.
	require.NoError(t, f.db.Exec(`INSERT INTO career_memory_receipts(tenant_id,subject_id,request_key,operation,fingerprint,deleted)
 SELECT 11,'web_user:alice',md5('synthetic-memory-quota-'||g::text)||md5('synthetic-memory-quota-2-'||g::text),'create','',false FROM generate_series(1,9999)g`).Error)
	_, e = r.Edit(ctx, v.ID, types.CareerMemoryEdit{CareerMemoryContent: v.CareerMemoryContent, ExpectedRevision: 1, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.ErrorIs(t, e, types.ErrCareerMemoryLimit)
	again, e := r.Create(ctx, create)
	require.NoError(t, e)
	require.Equal(t, v.ID, again.ID)
	del := types.CareerMemoryDelete{ExpectedRevision: 1, RequestKey: roadmapKey()}
	_, e = r.Delete(ctx, v.ID, del)
	require.NoError(t, e)
	memoryAssertAbsent(t, f.db, v.ID)
	_, e = r.Delete(ctx, v.ID, del)
	require.NoError(t, e)
}

func TestCareerMemoryPostgresSourceDeletionWinsConfirmLock(t *testing.T) {
	f, r, ctx := memoryPG(t)
	_, cmd := f.pair(t, ctx)
	report, e := f.matches.Create(ctx, cmd)
	require.NoError(t, e)
	create := memoryCreate()
	create.SourceRefs = []types.CareerMemorySourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: 1, RequirementID: report.Assessments[0].RequirementID}}
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	db := structureParallel(t, f.structureFixture)
	winner := db.Begin()
	require.NoError(t, winner.Error)
	defer winner.Rollback()
	require.NoError(t, NewCareerMatchRepository(winner).Delete(ctx, report.ID, 1))
	e = interviewCommitWhileWaiting(t, db, winner, ctx, func(wait context.Context) error {
		_, e := NewCareerMemoryRepository(db).Confirm(wait, v.ID, memoryConfirm(1))
		return e
	})
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	memoryAssertAbsent(t, f.db, v.ID)
	_, e = r.Create(ctx, create)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}
func TestCareerMemoryPostgresChangedSourceIsLiveNotSnapshot(t *testing.T) {
	f, r, ctx := memoryPG(t)
	sources, cmd := f.pair(t, ctx)
	report, e := f.matches.Create(ctx, cmd)
	require.NoError(t, e)
	create := memoryCreate()
	create.SourceRefs = []types.CareerMemorySourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: 1, RequirementID: report.Assessments[0].RequirementID}}
	v, e := r.Create(ctx, create)
	require.NoError(t, e)
	require.False(t, v.SourceState.Changed)
	_, e = f.matches.Review(ctx, report.ID, 1, matchSupported(t, sources))
	require.NoError(t, e)
	old, e := r.Get(ctx, v.ID, 1)
	require.NoError(t, e)
	require.True(t, old.SourceState.MatchChanged)
	require.Equal(t, v.CareerMemorySnapshot, old.CareerMemorySnapshot)
	recovered, e := r.Create(ctx, create)
	require.NoError(t, e)
	require.True(t, recovered.SourceState.Changed)
	require.EqualValues(t, 1, recovered.Revision)
	var persisted types.CareerMemorySnapshotRecord
	require.NoError(t, f.db.Take(&persisted, "memory_id=? AND revision=1", v.ID).Error)
	raw, e := json.Marshal(persisted.Content)
	require.NoError(t, e)
	require.NotContains(t, string(raw), "source_state")
}
