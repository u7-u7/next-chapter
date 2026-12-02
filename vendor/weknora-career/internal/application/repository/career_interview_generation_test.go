package repository

import (
	"context"
	"encoding/json"
	modelprotocol "github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	"gorm.io/gorm"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func igPG(t *testing.T, legacy ...bool) (*matchFixture, interfaces.CareerInterviewRepository, interfaces.CareerInterviewGenerationRepository, context.Context, *types.CareerInterviewView, types.CareerInterviewIntentIssue) {
	t.Helper()
	f, sessions, ctx, create := interviewPG(t, legacy...)
	if careerLegacyFixture(legacy) {
		up, e := os.ReadFile("../../../migrations/versioned/000148_career_interview_generation.up.sql")
		require.NoError(t, e)
		require.NoError(t, f.db.Exec(string(up)).Error)
	}
	careerSeedModelPreferenceFixture(t, f.db)
	session, e := sessions.Create(ctx, create)
	require.NoError(t, e)
	issue := types.CareerInterviewIntentIssue{SessionID: session.Session.ID, ExpectedRevision: 1, Operation: "question", ModelID: "synthetic-model", ModelDigest: structureDigest("synthetic-model-config"), ProtocolDigest: igProtocolDigest(t, "tech", "question"), Provider: "synthetic", ModelName: "synthetic-only", Destination: "https://synthetic.invalid/v1", Now: time.Now().UTC().Truncate(time.Microsecond)}
	return f, sessions, NewCareerInterviewGenerationRepository(f.db), ctx, session, issue
}
func igConfirm(i *types.CareerInterviewIntentView, in types.CareerInterviewIntentIssue) types.CareerInterviewIntentConfirm {
	return types.CareerInterviewIntentConfirm{IntentID: i.ID, RequestKey: structureDigest(uuid.NewString()), CurrentModelDigest: in.ModelDigest, CurrentProtocolDigest: in.ProtocolDigest, Approved: true, Now: in.Now}
}
func igStart(t *testing.T, r interfaces.CareerInterviewGenerationRepository, ctx context.Context, in types.CareerInterviewIntentIssue) (*types.CareerInterviewGenerationLease, types.CareerInterviewIntentConfirm) {
	t.Helper()
	i, e := r.IssueIntent(ctx, in)
	require.NoError(t, e)
	confirm := igConfirm(i, in)
	run, e := r.ConfirmIntent(ctx, confirm)
	require.NoError(t, e)
	lease, e := r.Claim(context.Background(), run.ID, in.Now.Add(time.Second))
	require.NoError(t, e)
	require.NotNil(t, lease)
	return lease, confirm
}
func igQuestion(t *testing.T, in types.CareerInterviewInput) []byte {
	t.Helper()
	source := in.Sources[0]
	runes := []rune(source.Text)
	q := types.CareerInterviewQuestionOutput{Text: "合成问题：请说明你的项目。", SourceReferences: []types.CareerInterviewSourceReference{{SourceID: source.ID, Start: 0, End: 1, Quote: string(runes[:1])}}, AnswerReferences: []types.CareerInterviewAnswerReference{}}
	if in.Operation == "followup" {
		m := in.Transcript[len(in.Transcript)-1]
		q.AnswerReferences = []types.CareerInterviewAnswerReference{{AnswerID: m.ID, Start: 0, End: 1, Quote: string([]rune(m.Text)[:1])}}
	}
	b, e := json.Marshal(q)
	require.NoError(t, e)
	return b
}
func igSuccess(t *testing.T, r interfaces.CareerInterviewGenerationRepository, l *types.CareerInterviewGenerationLease, now time.Time) {
	t.Helper()
	ok, e := r.ConsumeSend(context.Background(), l.Binding, now)
	require.NoError(t, e)
	require.True(t, ok)
	ok, e = r.Complete(context.Background(), types.CareerInterviewGenerationComplete{Binding: l.Binding, RawOutput: igQuestion(t, l.Input)}, now.Add(time.Second))
	require.NoError(t, e)
	require.True(t, ok)
}
func TestCareerInterviewGenerationPostgresQuestionAtomicAndHistoricalReplay(t *testing.T) {
	_, sessions, r, ctx, s, in := igPG(t)
	lease, confirm := igStart(t, r, ctx, in)
	ok, e := r.ConsumeSend(context.Background(), lease.Binding, in.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	ok, e = r.ConsumeSend(context.Background(), lease.Binding, in.Now.Add(3*time.Second))
	require.NoError(t, e)
	require.False(t, ok)
	ok, e = r.Complete(context.Background(), types.CareerInterviewGenerationComplete{Binding: lease.Binding, RawOutput: igQuestion(t, lease.Input)}, in.Now.Add(4*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	v, e := sessions.Get(ctx, s.Session.ID)
	require.NoError(t, e)
	require.EqualValues(t, 2, v.Session.Revision)
	require.Len(t, v.Messages, 1)
	answer := types.CareerInterviewAnswer{ExpectedRevision: 2, QuestionID: v.Messages[0].ID, QuestionSequence: 1, Text: "合成实际回答", RequestKey: structureDigest(uuid.NewString())}
	_, e = sessions.Answer(ctx, s.Session.ID, answer)
	require.NoError(t, e)
	confirm.CurrentModelDigest = ""
	confirm.CurrentProtocolDigest = ""
	confirm.Now = in.Now.Add(time.Hour)
	old, e := r.ConfirmIntent(ctx, confirm)
	require.NoError(t, e)
	require.Equal(t, lease.Run.ID, old.ID)
	require.Equal(t, "succeeded", old.Status)
	preview, e := r.GetIntent(ctx, confirm.IntentID)
	require.NoError(t, e)
	require.Empty(t, preview.ModelInput.Transcript)
	require.EqualValues(t, 1, preview.ModelInput.SessionRevision)
	output, e := r.Output(ctx, old.ID)
	require.NoError(t, e)
	require.Equal(t, v.Messages[0].ID, *output.MessageID)
	ok, e = r.Complete(context.Background(), types.CareerInterviewGenerationComplete{Binding: lease.Binding, RawOutput: igQuestion(t, lease.Input)}, in.Now.Add(5*time.Second))
	require.NoError(t, e)
	require.False(t, ok)
}
func TestCareerInterviewGenerationPostgresConsentEpochAndConcurrentConfirm(t *testing.T) {
	f, _, r, ctx, _, in := igPG(t)
	a, e := r.IssueIntent(ctx, in)
	require.NoError(t, e)
	b, e := r.IssueIntent(ctx, in)
	require.NoError(t, e)
	ca, cb := igConfirm(a, in), igConfirm(b, in)
	bad := ca
	bad.Approved = false
	_, e = r.ConfirmIntent(ctx, bad)
	require.ErrorIs(t, e, types.ErrCareerInterviewInvalid)
	bad = ca
	bad.CurrentProtocolDigest = structureDigest("new-wire")
	_, e = r.ConfirmIntent(ctx, bad)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	parallel := NewCareerInterviewGenerationRepository(structureParallel(t, f.structureFixture))
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, c := range []types.CareerInterviewIntentConfirm{ca, cb} {
		wg.Add(1)
		go func(c types.CareerInterviewIntentConfirm) {
			defer wg.Done()
			_, e := parallel.ConfirmIntent(ctx, c)
			errs <- e
		}(c)
	}
	wg.Wait()
	close(errs)
	n := 0
	for e := range errs {
		if e == nil {
			n++
		} else {
			require.ErrorIs(t, e, types.ErrCareerConflict)
		}
	}
	require.Equal(t, 1, n)
	var count int64
	require.NoError(t, f.db.Model(&types.CareerInterviewRunRecord{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
}
func TestCareerInterviewGenerationPostgresUnknownCrossOperationSticky(t *testing.T) {
	_, sessions, r, ctx, s, in := igPG(t)
	first, _ := igStart(t, r, ctx, in)
	igSuccess(t, r, first, in.Now.Add(2*time.Second))
	v, e := sessions.Get(ctx, s.Session.ID)
	require.NoError(t, e)
	_, e = sessions.Answer(ctx, s.Session.ID, types.CareerInterviewAnswer{ExpectedRevision: 2, QuestionID: v.Messages[0].ID, QuestionSequence: 1, Text: "合成回答", RequestKey: structureDigest(uuid.NewString())})
	require.NoError(t, e)
	in.ExpectedRevision = 3
	in.Operation = "followup"
	in.ProtocolDigest = igProtocolDigest(t, "tech", in.Operation)
	in.Now = in.Now.Add(5 * time.Second)
	lease, _ := igStart(t, r, ctx, in)
	ok, e := r.ConsumeSend(context.Background(), lease.Binding, in.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	ended, e := sessions.End(ctx, s.Session.ID, 3)
	require.NoError(t, e)
	ok, e = r.ContinueSend(context.Background(), lease.Binding, in.Now.Add(3*time.Second))
	require.NoError(t, e)
	require.False(t, ok)
	old, e := r.GetRun(ctx, lease.Run.ID)
	require.NoError(t, e)
	require.Equal(t, "unknown", old.Status)
	require.True(t, old.DeliveryMayHaveOccurred)
	in.ExpectedRevision = ended.Revision
	in.Operation = "review"
	in.ProtocolDigest = igProtocolDigest(t, "tech", in.Operation)
	in.Now = in.Now.Add(4 * time.Second)
	intent, e := r.IssueIntent(ctx, in)
	require.NoError(t, e)
	require.True(t, intent.DeliveryWarning)
	require.Equal(t, lease.Run.ID, *intent.PreviousRunID)
	require.Nil(t, intent.ParentRunID)
	reviewRun, e := r.ConfirmIntent(ctx, igConfirm(intent, in))
	require.NoError(t, e)
	require.Equal(t, 2, reviewRun.Attempt)
	queued, e := r.Reconcile(context.Background(), in.Now, 100)
	require.NoError(t, e)
	require.Len(t, queued, 1)
	require.Equal(t, reviewRun.ID, queued[0].ID)
}
func TestCareerInterviewGenerationPostgresTimeoutCancelAndStaleBinding(t *testing.T) {
	for _, mode := range []string{"unsent_timeout", "sent_timeout", "sent_cancel", "binding"} {
		t.Run(mode, func(t *testing.T) {
			_, _, r, ctx, _, in := igPG(t)
			l, _ := igStart(t, r, ctx, in)
			if mode != "unsent_timeout" {
				ok, e := r.ConsumeSend(context.Background(), l.Binding, in.Now.Add(2*time.Second))
				require.NoError(t, e)
				require.True(t, ok)
			}
			if mode == "sent_cancel" {
				v, e := r.CancelRun(ctx, l.Run.ID, in.Now.Add(3*time.Second))
				require.NoError(t, e)
				require.Equal(t, "cancelled", v.Status)
				require.True(t, v.DeliveryMayHaveOccurred)
			} else if mode == "binding" {
				b := l.Binding
				b.ProtocolDigest = structureDigest("changed")
				ok, e := r.ContinueSend(context.Background(), b, in.Now.Add(3*time.Second))
				require.NoError(t, e)
				require.False(t, ok)
				return
			} else {
				queue, e := r.Reconcile(context.Background(), in.Now.Add(time.Minute), 100)
				require.NoError(t, e)
				require.Empty(t, queue)
			}
			v, e := r.GetRun(ctx, l.Run.ID)
			require.NoError(t, e)
			if mode == "unsent_timeout" {
				require.Equal(t, "timed_out", v.Status)
				require.False(t, v.DeliveryMayHaveOccurred)
			} else if mode == "sent_timeout" {
				require.Equal(t, "unknown", v.Status)
			}
			in.Now = in.Now.Add(time.Minute)
			i, e := r.IssueIntent(ctx, in)
			require.NoError(t, e)
			require.Equal(t, mode != "unsent_timeout", i.DeliveryWarning)
		})
	}
}
func TestCareerInterviewGenerationPostgresSourceAndAccessCascade(t *testing.T) {
	for _, mode := range []string{"source", "session", "membership"} {
		t.Run(mode, func(t *testing.T) {
			f, sessions, r, ctx, s, in := igPG(t)
			l, confirm := igStart(t, r, ctx, in)
			ok, e := r.ConsumeSend(context.Background(), l.Binding, in.Now.Add(2*time.Second))
			require.NoError(t, e)
			require.True(t, ok)
			for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
				_, e = r.GetRun(other, l.Run.ID)
				require.ErrorIs(t, e, types.ErrCareerNotFound)
				_, e = r.ConfirmIntent(other, confirm)
				require.ErrorIs(t, e, types.ErrCareerNotFound)
			}
			switch mode {
			case "source":
				require.NoError(t, f.db.Delete(&types.CareerDocument{}, "id=?", s.Session.Basis.Resume.Source.DocumentID).Error)
			case "session":
				require.NoError(t, sessions.Delete(ctx, s.Session.ID, 1))
			case "membership":
				require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='inactive' WHERE user_id='alice' AND tenant_id=11").Error)
			}
			_, e = r.GetRun(ctx, l.Run.ID)
			require.Error(t, e)
			_, e = r.ConfirmIntent(ctx, confirm)
			require.Error(t, e)
			ok, e = r.ContinueSend(context.Background(), l.Binding, in.Now.Add(3*time.Second))
			require.NoError(t, e)
			require.False(t, ok)
			if mode != "membership" {
				var count int64
				for _, model := range []any{&types.CareerInterviewRunRecord{}, &types.CareerInterviewIntentRecord{}, &types.CareerInterviewGenerationSlot{}, &types.CareerInterviewGenerationOutput{}} {
					require.NoError(t, f.db.Model(model).Count(&count).Error)
					require.Zero(t, count)
				}
				var receipt types.CareerInterviewGenerationReceipt
				require.NoError(t, f.db.Take(&receipt, "request_key=?", confirm.RequestKey).Error)
				require.Nil(t, receipt.IntentID)
				require.Nil(t, receipt.RunID)
				require.Nil(t, receipt.SessionID)
			}
		})
	}
}
func TestCareerInterviewGenerationPostgresEndedReviewAndInvalidOutput(t *testing.T) {
	_, sessions, r, ctx, s, in := igPG(t)
	l, _ := igStart(t, r, ctx, in)
	igSuccess(t, r, l, in.Now.Add(2*time.Second))
	v, e := sessions.Get(ctx, s.Session.ID)
	require.NoError(t, e)
	_, e = sessions.Answer(ctx, s.Session.ID, types.CareerInterviewAnswer{ExpectedRevision: 2, QuestionID: v.Messages[0].ID, QuestionSequence: 1, Text: "合成答案", RequestKey: structureDigest(uuid.NewString())})
	require.NoError(t, e)
	in.Operation = "review"
	in.ProtocolDigest = igProtocolDigest(t, "tech", in.Operation)
	in.ExpectedRevision = 3
	_, e = r.IssueIntent(ctx, in)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	ended, e := sessions.End(ctx, s.Session.ID, 3)
	require.NoError(t, e)
	in.ExpectedRevision = ended.Revision
	in.Now = in.Now.Add(5 * time.Second)
	l, _ = igStart(t, r, ctx, in)
	review := types.CareerInterviewReviewOutput{RubricVersion: types.CareerInterviewRubricVersion, AssessmentKind: "model_subjective", Dimensions: []types.CareerInterviewDimension{}}
	for _, id := range []string{"relevance", "reasoning", "evidence_specificity", "communication"} {
		review.Dimensions = append(review.Dimensions, types.CareerInterviewDimension{ID: id, Status: "insufficient_evidence", Assessment: "合成测试不足以评分", Improvement: "请提供具体说明", Evidence: []types.CareerInterviewAnswerReference{}})
	}
	raw, e := json.Marshal(review)
	require.NoError(t, e)
	ok, e := r.ConsumeSend(context.Background(), l.Binding, in.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	ok, e = r.Complete(context.Background(), types.CareerInterviewGenerationComplete{Binding: l.Binding, RawOutput: raw}, in.Now.Add(3*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	output, e := r.Output(ctx, l.Run.ID)
	require.NoError(t, e)
	require.NotNil(t, output.Review)
	require.Nil(t, output.Question)
	require.Nil(t, output.MessageID)
	_, e = r.IssueIntent(ctx, in)
	require.ErrorIs(t, e, types.ErrCareerConflict)
}
func TestCareerInterviewGenerationPostgresInvalidOutputNoQuestionAppend(t *testing.T) {
	_, sessions, r, ctx, s, in := igPG(t)
	l, _ := igStart(t, r, ctx, in)
	ok, e := r.ConsumeSend(context.Background(), l.Binding, in.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	ok, e = r.Complete(context.Background(), types.CareerInterviewGenerationComplete{Binding: l.Binding, RawOutput: []byte(`{"text":"invented","source_references":[],"answer_references":[]}`)}, in.Now.Add(3*time.Second))
	require.NoError(t, e)
	require.False(t, ok)
	v, e := sessions.Get(ctx, s.Session.ID)
	require.NoError(t, e)
	require.Empty(t, v.Messages)
	require.EqualValues(t, 1, v.Session.Revision)
	run, e := r.GetRun(ctx, l.Run.ID)
	require.NoError(t, e)
	require.Equal(t, "failed", run.Status)
	require.Equal(t, "invalid_model_output", run.ErrorCode)
	require.True(t, run.DeliveryMayHaveOccurred)
	intent, e := r.IssueIntent(ctx, in)
	require.NoError(t, e)
	require.True(t, intent.DeliveryWarning)
}
func TestCareerInterviewGenerationPostgresExpiryAndNonemptyDown(t *testing.T) {
	f, _, r, ctx, _, in := igPG(t)
	intent, e := r.IssueIntent(ctx, in)
	require.NoError(t, e)
	c := igConfirm(intent, in)
	c.Now = in.Now.Add(6 * time.Minute)
	_, e = r.ConfirmIntent(ctx, c)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	down, e := os.ReadFile("../../../migrations/versioned/000148_career_interview_generation.down.sql")
	require.NoError(t, e)
	careerRepositoryMigration(t, f.db, "000169_career_memory_usage_policy.down.sql")
	careerRepositoryMigration(t, f.db, "000168_career_interview_recall_context.down.sql")
	careerRepositoryMigration(t, f.db, "000155_career_memory_context.down.sql")
	require.Error(t, f.db.Exec(string(down)).Error)
	careerRepositoryMigration(t, f.db, "000155_career_memory_context.up.sql")
	careerRepositoryMigration(t, f.db, "000168_career_interview_recall_context.up.sql")
	careerRepositoryMigration(t, f.db, "000169_career_memory_usage_policy.up.sql")
	in.Now = c.Now
	_, e = r.IssueIntent(ctx, in)
	require.NoError(t, e)
	var n int64
	require.NoError(t, f.db.Model(&types.CareerInterviewIntentRecord{}).Where("id=?", intent.ID).Count(&n).Error)
	require.Zero(t, n)
}

func TestCareerInterviewGenerationPostgresStickyWarningSurvivesLaterSuccess(t *testing.T) {
	_, sessions, r, ctx, s, in := igPG(t)
	first, _ := igStart(t, r, ctx, in)
	ok, e := r.ConsumeSend(context.Background(), first.Binding, in.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	_, e = r.Reconcile(context.Background(), in.Now.Add(time.Minute), 100)
	require.NoError(t, e)
	in.Now = in.Now.Add(time.Minute)
	retry, _ := igStart(t, r, ctx, in)
	require.Equal(t, 2, retry.Run.Attempt)
	require.True(t, retry.Run.DeliveryWarning)
	require.Equal(t, first.Run.ID, *retry.Run.ParentRunID)
	igSuccess(t, r, retry, in.Now.Add(2*time.Second))
	v, e := sessions.Get(ctx, s.Session.ID)
	require.NoError(t, e)
	_, e = sessions.Answer(ctx, s.Session.ID, types.CareerInterviewAnswer{ExpectedRevision: 2, QuestionID: v.Messages[0].ID, QuestionSequence: 1, Text: "合成回答", RequestKey: structureDigest(uuid.NewString())})
	require.NoError(t, e)
	in.ExpectedRevision = 3
	in.Operation = "followup"
	in.ProtocolDigest = igProtocolDigest(t, "tech", in.Operation)
	in.Now = in.Now.Add(5 * time.Second)
	i, e := r.IssueIntent(ctx, in)
	require.NoError(t, e)
	require.True(t, i.DeliveryWarning)
	require.Nil(t, i.ParentRunID)
	require.Equal(t, retry.Run.ID, *i.PreviousRunID)
	next, e := r.ConfirmIntent(ctx, igConfirm(i, in))
	require.NoError(t, e)
	require.Equal(t, 1, next.Attempt)
	require.True(t, next.DeliveryWarning)
}
func TestCareerInterviewGenerationPostgresPreSendFailureAndAttemptCap(t *testing.T) {
	_, _, r, ctx, _, in := igPG(t)
	for attempt := 1; attempt <= types.CareerInterviewGenerationMaxAttempts; attempt++ {
		l, _ := igStart(t, r, ctx, in)
		require.Equal(t, attempt, l.Run.Attempt)
		ok, e := r.Complete(context.Background(), types.CareerInterviewGenerationComplete{Binding: l.Binding, FailureCode: "model_unavailable"}, in.Now.Add(2*time.Second))
		require.NoError(t, e)
		require.False(t, ok)
		old, e := r.GetRun(ctx, l.Run.ID)
		require.NoError(t, e)
		require.Equal(t, "failed", old.Status)
		require.False(t, old.DeliveryMayHaveOccurred)
		in.Now = in.Now.Add(3 * time.Second)
	}
	_, e := r.IssueIntent(ctx, in)
	require.ErrorIs(t, e, types.ErrCareerInterviewLimit)
}
func TestCareerInterviewGenerationPostgresConcurrentConsumeAndSnapshotChange(t *testing.T) {
	f, _, r, ctx, _, in := igPG(t)
	l, _ := igStart(t, r, ctx, in)
	parallel := NewCareerInterviewGenerationRepository(structureParallel(t, f.structureFixture))
	var wg sync.WaitGroup
	oks := make(chan bool, 2)
	errs := make(chan error, 2)
	for n := 0; n < 2; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, e := parallel.ConsumeSend(context.Background(), l.Binding, in.Now.Add(2*time.Second))
			oks <- ok
			errs <- e
		}()
	}
	wg.Wait()
	close(oks)
	close(errs)
	count := 0
	for ok := range oks {
		if ok {
			count++
		}
	}
	for e := range errs {
		require.NoError(t, e)
	}
	require.Equal(t, 1, count)
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET updated_at=updated_at+INTERVAL '1 second' WHERE user_id='alice' AND tenant_id=11").Error)
	ok, e := r.ContinueSend(context.Background(), l.Binding, in.Now.Add(3*time.Second))
	require.NoError(t, e)
	require.False(t, ok)
	var persisted types.CareerInterviewRunRecord
	require.NoError(t, f.db.Take(&persisted, "id=?", l.Run.ID).Error)
	require.Equal(t, "unknown", persisted.Status)
	require.NotNil(t, persisted.SendConsumedAt)
	_, e = r.GetRun(ctx, l.Run.ID)
	require.Error(t, e)
}

func TestCareerInterviewGenerationPostgresProspectiveEscapedPayloadLimit(t *testing.T) {
	f, sessions, r, ctx, s, in := igPG(t)
	// Synthetic DB question fixtures only: no model and no arbitrary production append API.
	// Escaped '<' consumes six JSON bytes per rune; per-field validity does not bound the full transcript.
	for pair := 0; pair < 19; pair++ {
		var row types.CareerInterviewRecord
		require.NoError(t, f.db.Take(&row, "id=?", s.Session.ID).Error)
		q := types.CareerInterviewMessageRecord{ID: uuid.NewString(), TenantID: row.TenantID, SubjectID: row.SubjectID, SessionID: row.ID, Sequence: row.NextSequence, Role: "assistant", Kind: "question", Text: strings.Repeat("<", 2000), CreatedAt: in.Now}
		require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error {
			if e := tx.Create(&q).Error; e != nil {
				return e
			}
			return tx.Model(&types.CareerInterviewRecord{}).Where("id=?", row.ID).Updates(map[string]any{"status": "active", "revision": row.Revision + 1, "next_sequence": row.NextSequence + 1, "updated_at": in.Now}).Error
		}))
		answerText := strings.Repeat("<", 7300)
		if pair == 18 {
			prepared, e := sessions.PreparedSources(ctx, row.ID)
			require.NoError(t, e)
			// Choose a legal answer leaving ~6KB headroom, insufficient for the next
			// independently legal 2000-rune escaped question (~12KB).
			candidate := types.CareerInterviewMessage{ID: uuid.NewString(), Sequence: row.NextSequence + 1, Role: "user", Kind: "answer"}
			n := 0
			for lo, hi := 1, 8000; lo <= hi; {
				mid := (lo + hi) / 2
				candidate.Text = strings.Repeat("<", mid)
				messages := append(append([]types.CareerInterviewMessage{}, prepared.Transcript...), candidate)
				payload, e := json.Marshal(types.CareerInterviewInput{Operation: "followup", Mode: prepared.Session.Mode, SessionRevision: row.Revision + 2, ExpectedNextSequence: row.NextSequence + 2, Sources: prepared.Sources, Transcript: messages, RubricVersion: types.CareerInterviewRubricVersion})
				require.NoError(t, e)
				if len(payload) <= types.CareerInterviewMaxInputBytes-6000 {
					n = mid
					lo = mid + 1
				} else {
					hi = mid - 1
				}
			}
			require.Greater(t, n, 0)
			require.Less(t, n, 8000)
			answerText = strings.Repeat("<", n)
		}
		_, e := sessions.Answer(ctx, row.ID, types.CareerInterviewAnswer{ExpectedRevision: row.Revision + 1, QuestionID: q.ID, QuestionSequence: q.Sequence, Text: answerText, RequestKey: structureDigest(uuid.NewString())})
		require.NoError(t, e)
	}
	before, e := sessions.Get(ctx, s.Session.ID)
	require.NoError(t, e)
	require.Len(t, before.Messages, 38)
	in.ExpectedRevision = before.Session.Revision
	in.Operation = "question"
	in.ProtocolDigest = igProtocolDigest(t, "tech", in.Operation)
	l, _ := igStart(t, r, ctx, in)
	raw := igQuestion(t, l.Input)
	var question types.CareerInterviewQuestionOutput
	require.NoError(t, json.Unmarshal(raw, &question))
	question.Text = strings.Repeat("<", 2000)
	raw, e = json.Marshal(question)
	require.NoError(t, e)
	serialized, e := json.Marshal(l.Input)
	require.NoError(t, e)
	require.Greater(t, len(serialized), types.CareerInterviewMaxInputBytes-6100)
	ok, e := r.ConsumeSend(context.Background(), l.Binding, in.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	ok, e = r.Complete(context.Background(), types.CareerInterviewGenerationComplete{Binding: l.Binding, RawOutput: raw}, in.Now.Add(3*time.Second))
	require.NoError(t, e)
	require.False(t, ok)
	after, e := sessions.Get(ctx, s.Session.ID)
	require.NoError(t, e)
	require.Equal(t, before.Session.Revision, after.Session.Revision)
	require.Equal(t, before.Messages, after.Messages)
	run, e := r.GetRun(ctx, l.Run.ID)
	require.NoError(t, e)
	require.Equal(t, "failed", run.Status)
	require.Equal(t, "output_too_large", run.ErrorCode)
	require.True(t, run.DeliveryMayHaveOccurred)
	_, e = r.Output(ctx, l.Run.ID)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	intent, e := r.IssueIntent(ctx, in)
	require.NoError(t, e)
	require.True(t, intent.DeliveryWarning)
	// Cleanup/cancel remains accessible; no oversized unreadable session was committed.
	_, e = sessions.Cancel(ctx, s.Session.ID, before.Session.Revision)
	require.NoError(t, e)
}

func TestCareerInterviewGenerationPostgresConsumedKeyBeforeDigestValidation(t *testing.T) {
	_, _, r, ctx, _, in := igPG(t)
	intent, e := r.IssueIntent(ctx, in)
	require.NoError(t, e)
	confirm := igConfirm(intent, in)
	empty := confirm
	empty.CurrentModelDigest = ""
	empty.CurrentProtocolDigest = ""
	_, e = r.ConfirmIntent(ctx, empty)
	require.ErrorIs(t, e, types.ErrCareerInterviewInvalid)
	first, e := r.ConfirmIntent(ctx, confirm)
	require.NoError(t, e)
	// Same consumed key is historical recovery even with generation disabled.
	replay, e := r.ConfirmIntent(ctx, empty)
	require.NoError(t, e)
	require.Equal(t, first.ID, replay.ID)
	// Different key is a consent conflict, not a missing current-config request.
	empty.RequestKey = structureDigest(uuid.NewString())
	_, e = r.ConfirmIntent(ctx, empty)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	all, total, e := r.ListRuns(ctx, in.SessionID, 100, 0)
	require.NoError(t, e)
	require.EqualValues(t, 1, total)
	require.Len(t, all, 1)
}

func igProtocolDigest(t *testing.T, mode, op string) string {
	t.Helper()
	digest, e := modelprotocol.PromptDigest(mode, op)
	require.NoError(t, e)
	return digest
}
