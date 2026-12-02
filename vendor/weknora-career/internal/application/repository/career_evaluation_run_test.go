package repository

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/infrastructure/careeranswer"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type evaluationRunFixture struct {
	f          *matchFixture
	r          *careerEvaluationRunRepository
	memories   interfaces.CareerMemoryRepository
	ctx        context.Context
	memory     *types.CareerMemoryView
	dataset    *types.CareerEvaluationDatasetView
	projection *types.CareerMemoryProjection
	issue      types.CareerEvaluationRunIssue
}

func evaluationRunPG(t *testing.T) *evaluationRunFixture {
	t.Helper()
	f, memories, p, ctx, m := projectionFixture(t)
	projection := recallReady(t, f.db, p, ctx, m)
	content := evaluationMemoryContent(m)
	content.Cases[0].Question = "SYNTHETIC literal query one"
	content.Cases = append(content.Cases, types.CareerEvaluationCase{ID: uuid.NewString(), Question: "SYNTHETIC literal query two", AnnotationState: "unlabeled", RelevantEvidenceIDs: []string{}})
	ds, e := NewCareerEvaluationRepository(f.db).Create(ctx, evaluationCreate(content))
	require.NoError(t, e)
	r := NewCareerEvaluationRunRepository(f.db).(*careerEvaluationRunRepository)
	// This double verifies durable state/authorization only. It is never evidence
	// of pg_search execution; the separately tagged Native test owns that proof.
	r.available = func(*gorm.DB) (bool, error) { return true, nil }
	r.native = func(_ *gorm.DB, _ types.CareerScope, _ string, _ int64, _ string, _ int) (*types.CareerEvaluationNativeBatch, error) {
		out := &types.CareerEvaluationNativeBatch{EngineVersion: types.CareerEvaluationNativeEngine, Algorithm: types.CareerEvaluationNativeAlgorithm, IndexBuildMS: 2, Cases: []types.CareerEvaluationNativeCase{}}
		for _, c := range ds.Cases {
			out.Cases = append(out.Cases, types.CareerEvaluationNativeCase{CaseID: c.ID, Hits: []types.CareerEvaluationRankedHit{{EvidenceID: ds.Evidence[0].ID, Score: 1.5}}, QueryElapsedMS: 1})
		}
		return out, nil
	}
	return &evaluationRunFixture{f: f, r: r, memories: memories, ctx: ctx, memory: m, dataset: ds, projection: projection, issue: types.CareerEvaluationRunIssue{DatasetID: ds.ID, CareerEvaluationRunIssueWrite: types.CareerEvaluationRunIssueWrite{DatasetRevision: ds.Revision, Purpose: projection.Purpose, K: 1, ProjectionIDs: []string{projection.ID}}, RecipientDigest: projection.RecipientDigest, Destination: projection.Destination}}
}
func (c *evaluationRunFixture) start(t *testing.T) (*types.CareerEvaluationRun, types.CareerEvaluationRunConfirm, *types.CareerEvaluationRunLease) {
	t.Helper()
	v, e := c.r.Issue(c.ctx, c.issue)
	require.NoError(t, e)
	confirm := types.CareerEvaluationRunConfirm{ID: v.ID, RequestKey: roadmapKey(), RecipientDigest: c.projection.RecipientDigest}
	v, fresh, e := c.r.Confirm(c.ctx, confirm)
	require.NoError(t, e)
	require.True(t, fresh)
	lease, e := c.r.Claim(context.Background(), v.ID, c.projection.RecipientDigest)
	require.NoError(t, e)
	require.NotNil(t, lease)
	require.NoError(t, c.r.Native(context.Background(), *lease, c.projection.RecipientDigest))
	return v, confirm, lease
}
func TestCareerEvaluationRunPostgresConsentWholeManifestAndHistoricalRevision(t *testing.T) {
	c := evaluationRunPG(t)
	content := types.CareerEvaluationDatasetContent{Title: "SYNTHETIC later catalog revision", Evidence: []types.CareerEvaluationEvidenceInput{c.dataset.Evidence[0].CareerEvaluationEvidenceInput}, Cases: c.dataset.Cases}
	_, e := NewCareerEvaluationRepository(c.f.db).Edit(c.ctx, c.dataset.ID, types.CareerEvaluationDatasetEdit{Content: content, ExpectedRevision: 1, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.NoError(t, e)
	v, e := c.r.Issue(c.ctx, c.issue)
	require.NoError(t, e)
	require.EqualValues(t, 1, v.DatasetRevision)
	require.Equal(t, c.memory.ID, v.Disclosure.Manifest[0].MemoryID)
	require.Len(t, v.Disclosure.Cases, 2)
	require.Equal(t, c.dataset.Cases[0].Question, v.Disclosure.Cases[0].Request.Body.Query)
	require.Equal(t, "server_execution_record", v.NativeReport.Provenance)
	require.Zero(t, v.NativeReport.Metrics.ObservedCases)
	require.Nil(t, v.NativeReport.Metrics.Macro.MRRAtK)
	require.Zero(t, recallCount(t, c.f.db, "career_model_request_reservations", "operation='evaluation_recall'"))
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = c.r.Get(other, v.ID)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, e = c.r.Issue(other, c.issue)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	confirm := types.CareerEvaluationRunConfirm{ID: v.ID, RequestKey: roadmapKey(), RecipientDigest: c.projection.RecipientDigest}
	_, fresh, e := c.r.Confirm(c.ctx, confirm)
	require.NoError(t, e)
	require.True(t, fresh)
	_, fresh, e = c.r.Confirm(c.ctx, confirm)
	require.NoError(t, e)
	require.False(t, fresh)
	confirm.RequestKey = roadmapKey()
	_, _, e = c.r.Confirm(c.ctx, confirm)
	require.ErrorIs(t, e, types.ErrCareerConflict)
}
func TestCareerEvaluationRunPostgresOneSendUnknownAndDeterministicReports(t *testing.T) {
	c := evaluationRunPG(t)
	v, _, lease := c.start(t)
	d, e := c.r.Consume(context.Background(), *lease, c.projection.RecipientDigest)
	require.NoError(t, e)
	require.NotNil(t, d)
	require.NoError(t, c.r.Check(context.Background(), *lease, d.CaseID, c.projection.RecipientDigest))
	require.NoError(t, c.r.Complete(context.Background(), *lease, d.CaseID, c.projection.RecipientDigest, nil, 4, "provider_failed"))
	d2, e := c.r.Consume(context.Background(), *lease, c.projection.RecipientDigest)
	require.NoError(t, e)
	require.NotNil(t, d2)
	require.NotEqual(t, d.CaseID, d2.CaseID)
	hits := []types.CareerEvaluationRankedHit{{EvidenceID: c.dataset.Evidence[0].ID, Score: 2}}
	require.NoError(t, c.r.Complete(context.Background(), *lease, d2.CaseID, c.projection.RecipientDigest, hits, 3, ""))
	none, e := c.r.Consume(context.Background(), *lease, c.projection.RecipientDigest)
	require.NoError(t, e)
	require.Nil(t, none)
	out, e := c.r.Get(c.ctx, v.ID)
	require.NoError(t, e)
	require.Equal(t, "partial", out.Status)
	require.Equal(t, "unknown", out.Cases[0].Status)
	require.Empty(t, out.Cases[0].Hits)
	require.Equal(t, 2, out.NativeReport.Metrics.ObservedCases)
	require.Equal(t, 1, out.OpenVikingReport.Metrics.ObservedCases)
	require.Equal(t, 1, out.OpenVikingReport.Metrics.NotObservedCases)
	require.Nil(t, out.OpenVikingReport.Metrics.Macro.MRRAtK, "the only observed OV case is unlabeled")
	require.Equal(t, "measured_separately", out.OpenVikingReport.Metrics.Latency.Provenance)
	require.Zero(t, out.OpenVikingReport.Metrics.Latency.Count)
	require.EqualValues(t, 2, recallCount(t, c.f.db, "career_model_request_reservations", "operation='evaluation_recall'"))
	q, e := c.r.AnswerInputs(c.ctx, out.ID, d.CaseID)
	require.NoError(t, e)
	require.Equal(t, out.PayloadDigest, q.RunDigest)
	require.Equal(t, "prepared", q.Native.Status)
	require.Equal(t, "not_observed", q.OpenViking.Status)
	require.Equal(t, "unknown", q.OpenViking.RetrievalState)
	require.Empty(t, q.OpenViking.Messages)
	require.Len(t, q.Native.Messages, 2)
	require.Equal(t, c.dataset.Evidence[0].ID, q.Native.Candidates[0].EvidenceID)
	require.Contains(t, q.Native.Messages[1].Content, c.memory.Content)
	require.NotContains(t, q.Native.Messages[1].Content, c.memory.ID)
	_, e = c.r.AnswerInputs(careerRepoContext(11, "bob"), out.ID, d.CaseID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	both, e := c.r.AnswerInputs(c.ctx, out.ID, d2.CaseID)
	require.NoError(t, e)
	require.Equal(t, both.Native.Messages, both.OpenViking.Messages, "arm and retrieval score never enter the model message")
	obs := NewCareerEvaluationRepository(c.f.db)
	ref := types.CareerEvaluationRetrievalRef{RunID: out.ID, Arm: "openviking"}
	content := types.CareerEvaluationObservationContent{DatasetRevision: out.DatasetRevision, K: 1, Cases: []types.CareerEvaluationCaseObservation{
		{CaseID: d.CaseID, State: "not_observed", Reason: "output_unavailable", RetrievedEvidenceIDs: []string{}, Citations: []types.CareerEvaluationCitation{}},
		{CaseID: d2.CaseID, State: "observed", RetrievedEvidenceIDs: []string{hits[0].EvidenceID}, Answer: "SYNTHETIC",
			Citations: []types.CareerEvaluationCitation{{AnswerStart: 0, AnswerEnd: 9, EvidenceID: hits[0].EvidenceID, Support: "unsupported"}}},
	}}
	in := types.CareerEvaluationObservationCreate{Content: content, RetrievalRef: &ref, RequestKey: roadmapKey(), Now: roadmapNow()}
	saved, e := obs.ImportObservation(c.ctx, c.dataset.ID, in)
	require.NoError(t, e)
	require.Equal(t, &types.CareerEvaluationRetrievalBinding{CareerEvaluationRetrievalRef: ref, PayloadDigest: out.PayloadDigest}, saved.Retrieval)
	require.Equal(t, "user_reported_unverified", saved.ProviderVerification)
	replayed, e := obs.ImportObservation(c.ctx, c.dataset.ID, in)
	require.NoError(t, e)
	require.Equal(t, saved, replayed)
	_, e = obs.GetObservation(careerRepoContext(11, "bob"), c.dataset.ID, saved.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	bad := in
	bad.RequestKey = roadmapKey()
	bad.Content.Cases = append([]types.CareerEvaluationCaseObservation(nil), in.Content.Cases...)
	bad.Content.Cases[0].State, bad.Content.Cases[0].Reason = "observed", ""
	_, e = obs.ImportObservation(c.ctx, c.dataset.ID, bad)
	require.ErrorIs(t, e, types.ErrCareerEvaluationInvalid, "an unknown retrieval cannot be imported as a successful empty rank")
	nativeCases := make([]types.CareerEvaluationCaseObservation, 0, len(out.Native.Cases))
	for _, rank := range out.Native.Cases {
		nativeCases = append(nativeCases, types.CareerEvaluationCaseObservation{
			CaseID: rank.CaseID, State: "observed", RetrievedEvidenceIDs: []string{rank.Hits[0].EvidenceID}, Citations: []types.CareerEvaluationCitation{},
		})
	}
	native, e := obs.ImportObservation(c.ctx, c.dataset.ID, types.CareerEvaluationObservationCreate{
		Content:      types.CareerEvaluationObservationContent{DatasetRevision: out.DatasetRevision, K: 1, Cases: nativeCases},
		RetrievalRef: &types.CareerEvaluationRetrievalRef{RunID: out.ID, Arm: "native"}, RequestKey: roadmapKey(), Now: roadmapNow(),
	})
	require.NoError(t, e)
	bundle, e := obs.GetPairedReplay(c.ctx, c.dataset.ID, native.ID, saved.ID)
	require.NoError(t, e)
	require.Equal(t, native, bundle.Native)
	require.Equal(t, saved, bundle.OpenViking)
	require.Equal(t, out, bundle.Run)
	require.Equal(t, c.dataset, bundle.Dataset)
	_, e = obs.GetPairedReplay(c.ctx, c.dataset.ID, saved.ID, native.ID)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = obs.GetPairedReplay(other, c.dataset.ID, native.ID, saved.ID)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	require.NoError(t, obs.DeleteObservation(c.ctx, c.dataset.ID, saved.ID, types.CareerEvaluationObservationDelete{RequestKey: roadmapKey()}))
	_, e = obs.GetPairedReplay(c.ctx, c.dataset.ID, native.ID, saved.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = obs.GetObservation(c.ctx, c.dataset.ID, native.ID)
	require.NoError(t, e)
	require.EqualValues(t, 2, recallCount(t, c.f.db, "career_model_request_reservations", "operation='evaluation_recall'"))
	lease2, e := c.r.Claim(context.Background(), v.ID, c.projection.RecipientDigest)
	require.NoError(t, e)
	require.Nil(t, lease2)
}
func TestCareerEvaluationRunPostgresCancelRejectsLatePublishAndKeepsBudget(t *testing.T) {
	c := evaluationRunPG(t)
	v, _, lease := c.start(t)
	d, e := c.r.Consume(context.Background(), *lease, c.projection.RecipientDigest)
	require.NoError(t, e)
	_, e = c.r.Cancel(c.ctx, v.ID)
	require.NoError(t, e)
	require.NoError(t, c.r.Complete(context.Background(), *lease, d.CaseID, c.projection.RecipientDigest, []types.CareerEvaluationRankedHit{{EvidenceID: c.dataset.Evidence[0].ID, Score: 1}}, 1, ""))
	out, e := c.r.Get(c.ctx, v.ID)
	require.NoError(t, e)
	require.Equal(t, "cancelled", out.Status)
	require.Equal(t, "unknown", out.Cases[0].Status)
	require.Equal(t, "skipped", out.Cases[1].Status)
	require.Empty(t, out.Cases[0].Hits)
	require.EqualValues(t, 1, recallCount(t, c.f.db, "career_model_request_reservations", "operation='evaluation_recall'"))
	require.Error(t, c.f.db.Model(&types.CareerEvaluationRunCaseRecord{}).Where("run_id=? AND status='unknown'", v.ID).Updates(map[string]any{"status": "sending"}).Error)
}
func TestCareerEvaluationRunPostgresMemoryEditWinsRealConsumeLock(t *testing.T) {
	c := evaluationRunPG(t)
	v, _, lease := c.start(t)
	db := structureParallel(t, c.f.structureFixture)
	winner := db.Begin()
	require.NoError(t, winner.Error)
	defer winner.Rollback()
	_, e := NewCareerMemoryRepository(winner).Edit(c.ctx, c.memory.ID, types.CareerMemoryEdit{CareerMemoryContent: types.CareerMemoryContent{Kind: c.memory.Kind, Content: "SYNTHETIC edited pending"}, ExpectedRevision: c.memory.Revision, RequestKey: roadmapKey()})
	require.NoError(t, e)
	e = interviewCommitWhileWaiting(t, db, winner, c.ctx, func(context.Context) error {
		pending, e := c.r.Consume(context.Background(), *lease, c.projection.RecipientDigest)
		if e == nil {
			require.Nil(t, pending)
		}
		return e
	})
	require.NoError(t, e)
	out, e := c.r.Get(c.ctx, v.ID)
	require.NoError(t, e)
	require.Equal(t, "failed", out.Status)
	require.Zero(t, recallCount(t, c.f.db, "career_model_request_reservations", "operation='evaluation_recall'"))
}
func TestCareerEvaluationRunPostgresDeletionPreviewAndCascadeReceipts(t *testing.T) {
	c := evaluationRunPG(t)
	impact := NewCareerDeletionImpactRepository(c.f.db)
	target := types.CareerDeletionTarget{Kind: "memory", ID: c.memory.ID, ExpectedRevision: c.memory.Revision, Operation: "delete"}
	before, e := impact.Preview(c.ctx, types.CareerDeletionPreviewCreate{Target: target})
	require.NoError(t, e)
	v, confirm, lease := c.start(t)
	_, e = impact.Apply(c.ctx, types.CareerDeletionApply{PreviewID: before.ID, ExpectedDigest: before.Digest, RequestKey: roadmapKey(), ExplicitCascadeConsent: true})
	require.ErrorIs(t, e, types.ErrCareerDeletionPreviewStale)
	queued, e := impact.Preview(c.ctx, types.CareerDeletionPreviewCreate{Target: target})
	require.NoError(t, e)
	require.Equal(t, 1, queued.Counts.PendingRuns)
	d, e := c.r.Consume(context.Background(), *lease, c.projection.RecipientDigest)
	require.NoError(t, e)
	require.NotNil(t, d)
	_, e = impact.Apply(c.ctx, types.CareerDeletionApply{PreviewID: queued.ID, ExpectedDigest: queued.Digest, RequestKey: roadmapKey(), ExplicitCascadeConsent: true})
	require.ErrorIs(t, e, types.ErrCareerDeletionPreviewStale)
	current, e := impact.Preview(c.ctx, types.CareerDeletionPreviewCreate{Target: target})
	require.NoError(t, e)
	require.Equal(t, 1, current.Counts.PendingRuns)
	_, e = impact.Apply(c.ctx, types.CareerDeletionApply{PreviewID: current.ID, ExpectedDigest: current.Digest, RequestKey: roadmapKey(), ExplicitCascadeConsent: true})
	require.NoError(t, e)
	require.Zero(t, recallCount(t, c.f.db, "career_evaluation_runs", "id=?", v.ID))
	require.Zero(t, recallCount(t, c.f.db, "career_evaluation_run_cases", "run_id=?", v.ID))
	_, _, e = c.r.Confirm(c.ctx, confirm)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	require.EqualValues(t, 1, recallCount(t, c.f.db, "career_model_request_reservations", "operation='evaluation_recall'"))
}
func TestCareerEvaluationRunPostgresSQLSendBackstopAndRollbackFacts(t *testing.T) {
	c := evaluationRunPG(t)
	v, _, _ := c.start(t)
	require.Error(t, c.f.db.Exec("UPDATE career_evaluation_run_cases SET status='sending',send_consumed_at=clock_timestamp(),deadline_at=clock_timestamp()+interval '5 seconds',lease_token=(SELECT lease_token FROM career_evaluation_runs WHERE id=run_id) WHERE run_id=? AND position=0", v.ID).Error, "SQL cannot create a send without its one-use budget")
	down, e := os.ReadFile("../../../migrations/versioned/000172_career_evaluation_runs.down.sql")
	require.NoError(t, e)
	tx := c.f.db.Begin()
	require.Error(t, tx.Exec(string(down)).Error)
	require.NoError(t, tx.Rollback().Error)
	require.Error(t, c.f.db.Where("run_id=?", v.ID).Delete(&types.CareerEvaluationRunCaseRecord{}).Error, "cannot erase one row from the approved roster")
}
func TestCareerEvaluationRunPostgresCorruptPrivateJSONStillDeletesAndStalesPreview(t *testing.T) {
	c := evaluationRunPG(t)
	v, confirm, lease := c.start(t)
	d, e := c.r.Consume(context.Background(), *lease, c.projection.RecipientDigest)
	require.NoError(t, e)
	require.NotNil(t, d)
	require.NoError(t, c.r.Complete(context.Background(), *lease, d.CaseID, c.projection.RecipientDigest, []types.CareerEvaluationRankedHit{{EvidenceID: c.dataset.Evidence[0].ID, Score: 1.5}}, 1, ""))
	impact := NewCareerDeletionImpactRepository(c.f.db)
	target := types.CareerDeletionTarget{Kind: "memory", ID: c.memory.ID, ExpectedRevision: c.memory.Revision, Operation: "delete"}
	initial, e := impact.Preview(c.ctx, types.CareerDeletionPreviewCreate{Target: target})
	require.NoError(t, e)
	corrupt := func(disclosure bool) {
		// Isolated synthetic fault injection leaves every SQL shape/FK constraint
		// enabled. Restore immutable guards before committing the corrupt JSON.
		tx := c.f.db.Begin()
		require.NoError(t, tx.Error)
		defer tx.Rollback()
		require.NoError(t, tx.Exec("ALTER TABLE career_evaluation_runs DISABLE TRIGGER career_evaluation_run_guard").Error)
		if disclosure {
			require.NoError(t, tx.Exec(`UPDATE career_evaluation_runs SET disclosure=jsonb_set(disclosure,'{cases,0,query}','{"SYNTHETIC_PRIVATE_CORRUPT":"future query shape"}'::jsonb) WHERE id=?`, v.ID).Error)
		} else {
			require.NoError(t, tx.Exec(`UPDATE career_evaluation_runs SET native='{"engine_version":123,"SYNTHETIC_PRIVATE_CORRUPT":"native"}'::jsonb WHERE id=?`, v.ID).Error)
			require.NoError(t, tx.Exec("ALTER TABLE career_evaluation_run_cases DISABLE TRIGGER career_evaluation_run_case_guard").Error)
			require.NoError(t, tx.Exec(`UPDATE career_evaluation_run_cases SET hits='[{"evidence_id":"SYNTHETIC_PRIVATE_CORRUPT","score":"invalid float"}]'::jsonb WHERE run_id=? AND status='succeeded'`, v.ID).Error)
			require.NoError(t, tx.Exec("ALTER TABLE career_evaluation_run_cases ENABLE TRIGGER career_evaluation_run_case_guard").Error)
		}
		require.NoError(t, tx.Exec("ALTER TABLE career_evaluation_runs ENABLE TRIGGER career_evaluation_run_guard").Error)
		require.NoError(t, tx.Commit().Error)
	}
	corrupt(false)
	_, e = c.r.Get(c.ctx, v.ID)
	require.Error(t, e, "the ordinary typed reader cannot decode this synthetic corrupt payload")
	_, e = impact.Apply(c.ctx, types.CareerDeletionApply{PreviewID: initial.ID, ExpectedDigest: initial.Digest, RequestKey: roadmapKey(), ExplicitCascadeConsent: true})
	require.ErrorIs(t, e, types.ErrCareerDeletionPreviewStale, "native/hits raw hashes bind the original approval")
	afterResults, e := impact.Preview(c.ctx, types.CareerDeletionPreviewCreate{Target: target})
	require.NoError(t, e, "privacy preview does not depend on readable native/hits JSON")
	corrupt(true)
	_, e = impact.Apply(c.ctx, types.CareerDeletionApply{PreviewID: afterResults.ID, ExpectedDigest: afterResults.Digest, RequestKey: roadmapKey(), ExplicitCascadeConsent: true})
	require.ErrorIs(t, e, types.ErrCareerDeletionPreviewStale, "the full raw disclosure is bound too")
	current, e := impact.Preview(c.ctx, types.CareerDeletionPreviewCreate{Target: target})
	require.NoError(t, e)
	raw, e := json.Marshal(current)
	require.NoError(t, e)
	require.NotContains(t, string(raw), "SYNTHETIC_PRIVATE_CORRUPT")
	_, e = impact.Apply(c.ctx, types.CareerDeletionApply{PreviewID: current.ID, ExpectedDigest: current.Digest, RequestKey: roadmapKey(), ExplicitCascadeConsent: true})
	require.NoError(t, e, "all private descendants remain erasable after their DTO becomes unreadable")
	evaluationAbsentTest(t, c.f.db, c.dataset.ID)
	require.Zero(t, recallCount(t, c.f.db, "career_memories", "id=?", c.memory.ID))
	require.Zero(t, recallCount(t, c.f.db, "career_evaluation_runs", "id=?", v.ID))
	require.Zero(t, recallCount(t, c.f.db, "career_evaluation_run_cases", "run_id=?", v.ID))
	require.Zero(t, recallCount(t, c.f.db, "career_evaluation_run_receipts", "run_id=?", v.ID))
	_, _, e = c.r.Confirm(c.ctx, confirm)
	require.ErrorIs(t, e, types.ErrCareerNotFound, "retained confirmation key cannot recreate a deleted run")
	require.EqualValues(t, 1, recallCount(t, c.f.db, "career_model_request_reservations", "operation='evaluation_recall'"))
}
func TestCareerEvaluationRunPostgresFullAllowedCapacityRemainsDeletable(t *testing.T) {
	c := evaluationRunPG(t)
	content := types.CareerEvaluationDatasetContent{Title: "SYNTHETIC full legal deletion capacity", Evidence: []types.CareerEvaluationEvidenceInput{c.dataset.Evidence[0].CareerEvaluationEvidenceInput}, Cases: []types.CareerEvaluationCase{}}
	for i := 0; i < types.CareerEvaluationMaxCases; i++ {
		content.Cases = append(content.Cases, types.CareerEvaluationCase{ID: uuid.NewString(), Question: "SYNTHETIC capacity query", AnnotationState: "unlabeled", RelevantEvidenceIDs: []string{}})
	}
	var e error
	c.dataset, e = NewCareerEvaluationRepository(c.f.db).Edit(c.ctx, c.dataset.ID, types.CareerEvaluationDatasetEdit{Content: content, ExpectedRevision: c.dataset.Revision, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.NoError(t, e)
	c.issue.DatasetRevision = c.dataset.Revision
	nativeCalls := 0
	c.r.native = func(*gorm.DB, types.CareerScope, string, int64, string, int) (*types.CareerEvaluationNativeBatch, error) {
		nativeCalls++
		return nil, types.ErrCareerEvaluationRunUnavailable
	}
	// Use the real bounded Issue path in one fixture, with no confirmation,
	// retrieval or budget consumption. Each persisted roster obeys every guard.
	ids := make([]string, 0, 100)
	for i := 0; i < 100; i++ {
		run, e := c.r.Issue(c.ctx, c.issue)
		require.NoError(t, e)
		require.Equal(t, "awaiting_consent", run.Status)
		ids = append(ids, run.ID)
	}
	_, e = c.r.Issue(c.ctx, c.issue)
	require.ErrorIs(t, e, types.ErrCareerEvaluationLimit, "the fixture reaches the actual allowed owner cap")
	require.EqualValues(t, 5000, recallCount(t, c.f.db, "career_evaluation_run_cases", "run_id IN ?", ids))
	require.Zero(t, nativeCalls)
	require.Zero(t, recallCount(t, c.f.db, "career_model_request_reservations", "operation='evaluation_recall'"))
	projectionBudget := recallCount(t, c.f.db, "career_model_request_reservations", "operation='openviking_projection'")
	impact := NewCareerDeletionImpactRepository(c.f.db)
	target := types.CareerDeletionTarget{Kind: "memory", ID: c.memory.ID, ExpectedRevision: c.memory.Revision, Operation: "delete"}
	before, e := impact.Preview(c.ctx, types.CareerDeletionPreviewCreate{Target: target})
	require.NoError(t, e, "100 legal batches of 50 cases must not exhaust deletion item capacity")
	require.LessOrEqual(t, len(before.Items), types.CareerDeletionMaxImpactItems)
	batches := 0
	for _, item := range before.Items {
		require.NotEqual(t, "evaluation_run_case", item.Kind, "individual rows remain covered by the batch digest/absence proof")
		if item.Kind == "evaluation_run" {
			batches++
		}
	}
	require.Equal(t, 100, batches)
	require.Equal(t, 100, before.Counts.PendingIntents)
	_, e = c.r.Cancel(c.ctx, ids[0])
	require.NoError(t, e)
	_, e = impact.Apply(c.ctx, types.CareerDeletionApply{PreviewID: before.ID, ExpectedDigest: before.Digest, RequestKey: roadmapKey(), ExplicitCascadeConsent: true})
	require.ErrorIs(t, e, types.ErrCareerDeletionPreviewStale, "the aggregate binds all per-case transitions too")
	current, e := impact.Preview(c.ctx, types.CareerDeletionPreviewCreate{Target: target})
	require.NoError(t, e)
	require.NotEqual(t, before.Digest, current.Digest)
	require.Equal(t, 99, current.Counts.PendingIntents)
	_, e = impact.Apply(c.ctx, types.CareerDeletionApply{PreviewID: current.ID, ExpectedDigest: current.Digest, RequestKey: roadmapKey(), ExplicitCascadeConsent: true})
	require.NoError(t, e)
	evaluationAbsentTest(t, c.f.db, c.dataset.ID)
	require.Zero(t, recallCount(t, c.f.db, "career_memories", "id=?", c.memory.ID))
	require.Zero(t, recallCount(t, c.f.db, "career_evaluation_runs", "id IN ?", ids))
	require.Zero(t, recallCount(t, c.f.db, "career_evaluation_run_cases", "run_id IN ?", ids))
	require.Zero(t, recallCount(t, c.f.db, "career_evaluation_run_receipts", "run_id IN ?", ids))
	require.Zero(t, nativeCalls)
	require.Zero(t, recallCount(t, c.f.db, "career_model_request_reservations", "operation='evaluation_recall'"))
	require.Equal(t, projectionBudget, recallCount(t, c.f.db, "career_model_request_reservations", "operation='openviking_projection'"), "independent possible-delivery facts are retained")
}
func TestCareerEvaluationRunValidationAndNoFalseExecutionProvenance(t *testing.T) {
	now := time.Now().UTC()
	memoryID, evidenceID, caseID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	body := "SYNTHETIC confirmed memory"
	snapshot := &types.CareerEvaluationDatasetSnapshot{ID: uuid.NewString(), Revision: 1, Title: "SYNTHETIC", Evidence: []types.CareerEvaluationEvidence{{CareerEvaluationEvidenceInput: types.CareerEvaluationEvidenceInput{ID: evidenceID, SourceKind: "memory", MemoryRef: &types.CareerEvaluationMemoryRef{MemoryID: memoryID, Revision: 2}}, MemoryBasis: &types.CareerEvaluationMemoryBasis{MemoryID: memoryID, Revision: 2, ContentSHA256: structureDigest(body)}, Quote: body, QuoteSHA256: structureDigest(body), Locators: []types.SourceLocator{}}}, Cases: []types.CareerEvaluationCase{{ID: caseID, Question: "SYNTHETIC query", AnnotationState: "unlabeled", RelevantEvidenceIDs: []string{}}}, CreatedAt: now, UpdatedAt: now}
	d := types.CareerEvaluationRunDisclosure{ProtocolVersion: types.CareerEvaluationRunProtocolV1, DatasetRevision: 1, K: 1, Manifest: []types.CareerEvaluationRunManifest{{EvidenceID: evidenceID}}, Cases: []types.CareerEvaluationRunQuery{{CaseID: caseID}}}
	row := &types.CareerEvaluationRunRecord{DatasetRevision: 1, Disclosure: d, NativeStatus: "pending"}
	cases := []types.CareerEvaluationRunCaseRecord{{CaseID: caseID, Status: "pending"}}
	report, e := erReport(snapshot, row, cases, false)
	require.NoError(t, e)
	require.Equal(t, "server_execution_record", report.Provenance)
	require.Zero(t, report.Metrics.ObservedCases)
	require.Nil(t, report.Metrics.Macro.MRRAtK)
	require.Equal(t, "career-evaluation-live/v1", types.CareerEvaluationRunProtocol)
	snapshot.Cases[0].AnnotationState = "human_confirmed"
	snapshot.Cases[0].RelevantEvidenceIDs = []string{evidenceID}
	cases[0].Status = "succeeded"
	cases[0].Hits = []types.CareerEvaluationRankedHit{{EvidenceID: evidenceID, Score: 1.5}}
	report, e = erReport(snapshot, row, cases, false)
	require.NoError(t, e)
	require.Equal(t, "career-catalog-eval-v1", report.Metrics.AlgorithmVersion)
	require.Equal(t, 1, report.Metrics.ObservedCases)
	require.Equal(t, 1.0, *report.Metrics.Macro.PrecisionAtK)
	require.Equal(t, 1.0, *report.Metrics.Macro.RecallAtK)
	require.Equal(t, 1.0, *report.Metrics.Macro.MRRAtK)
	for _, protocol := range []string{"", "career-evaluation-live/v2", "unknown"} {
		row.Disclosure.ProtocolVersion = protocol
		unsupported, e := erReport(snapshot, row, nil, false)
		require.ErrorIs(t, e, types.ErrCareerConflict)
		require.Nil(t, unsupported, "unsupported protocol cannot fall back to the default formula")
	}
	for _, hits := range [][]types.CareerEvaluationRankedHit{nil, {{EvidenceID: uuid.NewString(), Score: 1}}, {{EvidenceID: evidenceID, Score: math.NaN()}}, {{EvidenceID: evidenceID, Score: math.Inf(1)}}, {{EvidenceID: evidenceID, Score: 1}, {EvidenceID: evidenceID, Score: 2}}} {
		require.False(t, erValidHits(hits, d))
	}
	require.True(t, erValidHits([]types.CareerEvaluationRankedHit{}, d))
	require.False(t, erFiniteMS(math.NaN()))
	require.False(t, erFiniteMS(-1))
	require.False(t, erSafeCode("SYNTHETIC_PRIVATE "+strings.Repeat("x", 5)))
}

func TestCareerEvaluationAnswerPairPostgresSeparateApprovalAndCascade(t *testing.T) {
	c := evaluationRunPG(t)
	const migration = "000176_career_evaluation_answers"
	generationMigration(t, c.f.db, migration, "up")
	generationMigration(t, c.f.db, migration, "down")
	generationMigration(t, c.f.db, migration, "up")
	generationMigration(t, c.f.db, "000178_career_answer_token_usage", "up")
	const pricingMigration = "000179_career_answer_cost_estimate"
	generationMigration(t, c.f.db, pricingMigration, "up")
	generationMigration(t, c.f.db, pricingMigration, "down")
	generationMigration(t, c.f.db, pricingMigration, "up")
	initial, _, lease := c.start(t)
	for range 2 {
		d, e := c.r.Consume(context.Background(), *lease, c.projection.RecipientDigest)
		require.NoError(t, e)
		require.NotNil(t, d)
		require.NoError(t, c.r.Complete(context.Background(), *lease, d.CaseID, c.projection.RecipientDigest,
			[]types.CareerEvaluationRankedHit{{EvidenceID: c.dataset.Evidence[0].ID, Score: 1}}, 3, ""))
	}
	final, e := c.r.Get(c.ctx, initial.ID)
	require.NoError(t, e)
	require.Equal(t, "succeeded", final.Status)
	repo := NewCareerAnswerRepository(c.f.db)
	in := types.CareerEvaluationAnswerPairPrepare{RunID: initial.ID, CaseID: c.dataset.Cases[0].ID, RequestKey: roadmapKey(),
		ModelID: "synthetic", ModelDigest: strings.Repeat("a", 64), Provider: "openai", ModelName: "gpt-4o", Destination: "https://synthetic.invalid",
		RateQuote: &types.CareerAnswerUnitRate{Currency: "USD", PromptMicrosPerMillion: 2_500_000, CompletionMicrosPerMillion: 10_000_000}}
	p, e := repo.IssueEvaluationPair(c.ctx, in)
	require.NoError(t, e)
	require.Equal(t, "awaiting_consent", p.Native.Status)
	require.Equal(t, "awaiting_consent", p.OpenViking.Status)
	require.Equal(t, p.Native.ModelID, p.OpenViking.ModelID)
	require.Equal(t, p.Native.Messages, p.OpenViking.Messages)
	require.Equal(t, in.RateQuote, p.Native.RateQuote)
	require.Equal(t, in.RateQuote, p.OpenViking.RateQuote)
	require.Error(t, c.f.db.Exec("UPDATE career_answer_rate_quotes SET currency='CNY' WHERE answer_id=?", p.Native.ID).Error)
	changed := in
	changed.RateQuote = &types.CareerAnswerUnitRate{Currency: "CNY"}
	replay, e := repo.IssueEvaluationPair(c.ctx, changed)
	require.NoError(t, e)
	require.Equal(t, p, replay)
	_, e = repo.LatestEvaluationPair(careerRepoContext(11, "bob"), in.RunID, in.CaseID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	require.Zero(t, recallCount(t, c.f.db, "career_model_request_reservations", "operation='answer'"))
	key := roadmapKey()
	d, e := repo.Consume(c.ctx, p.Native.ID, in.ModelDigest, key)
	require.NoError(t, e)
	require.Equal(t, "sending", d.View.Status)
	require.False(t, d.Replayed)
	v, e := repo.View(c.ctx, p.OpenViking.ID)
	require.NoError(t, e)
	require.Equal(t, "awaiting_consent", v.Status)
	second, e := repo.Consume(c.ctx, p.Native.ID, in.ModelDigest, key)
	require.NoError(t, e)
	require.True(t, second.Replayed)
	require.NoError(t, repo.Continue(c.ctx, d.Binding))
	quote := []rune(c.memory.Content)
	answer := careeranswer.Answer{Status: "answered", Claims: []careeranswer.Claim{{Text: "SYNTHETIC 🙂 claim", Citations: []careeranswer.Citation{
		{CandidateID: "c1", Start: 0, End: 2, Quote: string(quote[:2])},
		{CandidateID: "c1", Start: 1, End: 3, Quote: string(quote[1:3])},
	}}}}
	raw, e := json.Marshal(answer)
	require.NoError(t, e)
	usage := &types.CareerAnswerTokenCounts{PromptTokens: 240, CompletionTokens: 40, TotalTokens: 280}
	require.NoError(t, repo.Complete(c.ctx, d.Binding, raw, usage))
	_, e = repo.Consume(c.ctx, p.OpenViking.ID, strings.Repeat("b", 64), roadmapKey())
	require.ErrorIs(t, e, types.ErrCareerConflict)
	other, e := repo.Consume(c.ctx, p.OpenViking.ID, in.ModelDigest, roadmapKey())
	require.NoError(t, e)
	require.Equal(t, "sending", other.View.Status)
	require.NoError(t, repo.Fail(c.ctx, p.OpenViking.ID, "provider_failed"))
	history, e := repo.LatestEvaluationPair(c.ctx, in.RunID, in.CaseID)
	require.NoError(t, e)
	require.Equal(t, "succeeded", history.Native.Status)
	require.Equal(t, usage, history.Native.TokenUsage)
	require.Equal(t, in.RateQuote.Estimate(usage), history.Native.EstimatedCost)
	require.Equal(t, "1000000000", history.Native.EstimatedCost.AmountPicos)
	require.Equal(t, "unknown", history.OpenViking.Status)
	require.EqualValues(t, 2, recallCount(t, c.f.db, "career_model_request_reservations", "operation='answer'"))
	rows := make([]types.CareerEvaluationCaseObservation, 0, len(final.Native.Cases))
	for _, x := range final.Native.Cases {
		rows = append(rows, types.CareerEvaluationCaseObservation{CaseID: x.CaseID, State: "observed",
			RetrievedEvidenceIDs: []string{x.Hits[0].EvidenceID}, Citations: []types.CareerEvaluationCitation{}})
	}
	rows[0].GeneratedReview = &types.CareerEvaluationGeneratedReview{AnswerID: p.Native.ID, Support: []string{"supported", "unsupported"}}
	review := types.CareerEvaluationObservationCreate{Content: types.CareerEvaluationObservationContent{DatasetRevision: 1, K: 1, Cases: rows},
		RetrievalRef: &types.CareerEvaluationRetrievalRef{RunID: initial.ID, Arm: "native"}, RequestKey: roadmapKey(), Now: roadmapNow()}
	observations := NewCareerEvaluationRepository(c.f.db)
	imported, e := observations.ImportObservation(c.ctx, c.dataset.ID, review)
	require.NoError(t, e)
	first := imported.Cases[0]
	require.Equal(t, answer.Claims[0].Text, first.Answer)
	require.Equal(t, p.Native.ID, first.GeneratedAnswer.AnswerID)
	require.Equal(t, p.ID, first.GeneratedAnswer.PairID)
	require.Equal(t, usage, first.GeneratedAnswer.TokenUsage)
	require.Equal(t, history.Native.EstimatedCost, first.GeneratedAnswer.EstimatedCost)
	require.Nil(t, first.GeneratedReview)
	require.Len(t, first.Citations, 2, "distinct spans from one memory still get separate judgments")
	require.Equal(t, 17, first.Citations[0].AnswerEnd)
	require.Equal(t, string(quote[1:3]), first.Citations[1].Source.Quote)
	require.Equal(t, 1, imported.Report.PooledCitations.Unsupported)
	same, e := observations.ImportObservation(c.ctx, c.dataset.ID, review)
	require.NoError(t, e)
	require.Equal(t, imported, same)
	_, e = observations.GetObservation(careerRepoContext(11, "bob"), c.dataset.ID, imported.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	review.RequestKey = roadmapKey()
	review.Content.Cases[0].Answer = "attempted replacement"
	_, e = observations.ImportObservation(c.ctx, c.dataset.ID, review)
	require.ErrorIs(t, e, types.ErrCareerEvaluationInvalid)
	review.RequestKey = roadmapKey()
	review.Content.Cases[0].Answer = ""
	review.Content.Cases[0].GeneratedReview.AnswerID = p.OpenViking.ID
	_, e = observations.ImportObservation(c.ctx, c.dataset.ID, review)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	regular, e := repo.Recent(c.ctx)
	require.NoError(t, e)
	require.Empty(t, regular)
	require.NoError(t, NewCareerEvaluationRepository(c.f.db).Delete(c.ctx, c.dataset.ID, types.CareerEvaluationDatasetDelete{ExpectedRevision: 1, RequestKey: roadmapKey()}))
	_, e = observations.GetObservation(c.ctx, c.dataset.ID, imported.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = repo.View(c.ctx, p.Native.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = repo.IssueEvaluationPair(c.ctx, in)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	require.EqualValues(t, 2, recallCount(t, c.f.db, "career_model_request_reservations", "operation='answer'"))
	var rates int64
	require.NoError(t, c.f.db.Table("career_answer_rate_quotes").Count(&rates).Error)
	require.Zero(t, rates)
	require.NoError(t, c.f.db.Table("career_answer_token_usage").Where("run_id=? AND currency='USD' AND prompt_micros_per_million=2500000", p.Native.ID).Count(&rates).Error)
	require.EqualValues(t, 1, rates)
	require.Error(t, nativeIndexMigrationFile(t, c.f.structureFixture, pricingMigration, "down"))
	down, e := os.ReadFile("../../../migrations/versioned/000176_career_evaluation_answers.down.sql")
	require.NoError(t, e)
	require.Error(t, c.f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
}
