package repository

import (
	"context"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"os"
	"sync"
	"testing"
	"time"
)

func interviewPG(t *testing.T, legacy ...bool) (*matchFixture, interfaces.CareerInterviewRepository, context.Context, types.CareerInterviewCreate) {
	t.Helper()
	f := matchPG(t, legacy...)
	if careerLegacyFixture(legacy) {
		up, e := os.ReadFile("../../../migrations/versioned/000146_career_interview_sessions.up.sql")
		require.NoError(t, e)
		require.NoError(t, f.db.Exec(string(up)).Error)
	}
	ctx := careerRepoContext(11, "alice")
	sources, _ := f.pair(t, ctx)
	return f, NewCareerInterviewRepository(f.db), ctx, types.CareerInterviewCreate{Mode: "tech", ResumeStructureID: sources.Resume.ID, ResumeRevision: sources.Resume.Revision, JobStructureID: sources.Job.ID, JobRevision: sources.Job.Revision, RequestKey: structureDigest(uuid.NewString())}
}

// Synthetic storage fixture only. There is deliberately no production question
// ingress; this fixture does NOT attest model generation, consent or fenced runs.
func syntheticInterviewQuestion(t *testing.T, db *gorm.DB, session string) types.CareerInterviewMessageRecord {
	t.Helper()
	var row types.CareerInterviewRecord
	require.NoError(t, db.Take(&row, "id=?", session).Error)
	message := types.CareerInterviewMessageRecord{ID: uuid.NewString(), TenantID: row.TenantID, SubjectID: row.SubjectID, SessionID: session, Sequence: row.NextSequence, Role: "assistant", Kind: "question", Text: "合成问题：请说明这个项目。", CreatedAt: time.Now().UTC().Truncate(time.Microsecond)}
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Create(&message).Error; e != nil {
			return e
		}
		return tx.Model(&types.CareerInterviewRecord{}).Where("id=? AND revision=?", session, row.Revision).Updates(map[string]any{"status": "active", "revision": row.Revision + 1, "next_sequence": row.NextSequence + 1, "updated_at": time.Now().UTC()}).Error
	}))
	return message
}
func interviewAnswer(q types.CareerInterviewMessageRecord, revision int64) types.CareerInterviewAnswer {
	return types.CareerInterviewAnswer{ExpectedRevision: revision, QuestionID: q.ID, QuestionSequence: q.Sequence, Text: "合成回答，只有我提供的经历。", RequestKey: structureDigest(uuid.NewString())}
}
func TestCareerInterviewStoragePostgresDraftSourcesAndReplay(t *testing.T) {
	f, r, ctx, in := interviewPG(t)
	view, e := r.Create(ctx, in)
	require.NoError(t, e)
	require.Equal(t, "draft", view.Session.Status)
	require.EqualValues(t, 1, view.Session.Revision)
	require.Empty(t, view.Messages)
	same, e := r.Create(ctx, in)
	require.NoError(t, e)
	require.Equal(t, view.Session.ID, same.Session.ID)
	altered := in
	altered.Mode = "hr"
	_, e = r.Create(ctx, altered)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	_, e = r.Answer(ctx, view.Session.ID, types.CareerInterviewAnswer{ExpectedRevision: 1, QuestionID: uuid.NewString(), QuestionSequence: 1, Text: "answer", RequestKey: structureDigest(uuid.NewString())})
	require.ErrorIs(t, e, types.ErrCareerConflict)
	prepared, e := r.PreparedSources(ctx, view.Session.ID)
	require.NoError(t, e)
	require.Len(t, prepared.Sources, 2)
	require.Equal(t, in.ResumeStructureID, prepared.Sources[0].ID)
	require.Equal(t, "resume", prepared.Sources[0].Kind)
	wire, e := json.Marshal(prepared)
	require.NoError(t, e)
	require.JSONEq(t, `{}`, string(wire))
	source, e := f.structures.Get(ctx, in.ResumeStructureID, in.ResumeRevision)
	require.NoError(t, e)
	claims := append([]types.CareerStructureClaim{}, source.Claims...)
	claims[0].Status = "rejected"
	_, e = f.structures.Review(ctx, source.ID, source.Revision, claims, source.Diagnostics)
	require.NoError(t, e)
	old, e := r.PreparedSources(ctx, view.Session.ID)
	require.NoError(t, e)
	require.Equal(t, prepared.Sources, old.Sources)
	require.Equal(t, prepared.Session.Basis, old.Session.Basis)
	_, total, e := r.List(ctx, "tech", "draft", 10, 0)
	require.NoError(t, e)
	require.EqualValues(t, 1, total)
}
func TestCareerInterviewStoragePostgresAnswerEndAndImmutability(t *testing.T) {
	f, r, ctx, in := interviewPG(t)
	v, e := r.Create(ctx, in)
	require.NoError(t, e)
	q := syntheticInterviewQuestion(t, f.db, v.Session.ID)
	_, e = r.End(ctx, v.Session.ID, 2)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	answer := interviewAnswer(q, 2)
	result, e := r.Answer(ctx, v.Session.ID, answer)
	require.NoError(t, e)
	require.EqualValues(t, 3, result.Session.Revision)
	require.Equal(t, 2, result.Message.Sequence)
	same, e := r.Answer(ctx, v.Session.ID, answer)
	require.NoError(t, e)
	require.Equal(t, result.Message.ID, same.Message.ID)
	changed := answer
	changed.Text = "different"
	_, e = r.Answer(ctx, v.Session.ID, changed)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.Error(t, f.db.Exec("UPDATE career_interview_messages SET text='replacement' WHERE id=?", result.Message.ID).Error)
	ended, e := r.End(ctx, v.Session.ID, 3)
	require.NoError(t, e)
	require.Equal(t, "ended", ended.Status)
	require.EqualValues(t, 4, ended.Revision)
	same, e = r.Answer(ctx, v.Session.ID, answer)
	require.NoError(t, e)
	require.Equal(t, "ended", same.Session.Status)
	require.Equal(t, result.Message.ID, same.Message.ID)
	_, e = r.Cancel(ctx, v.Session.ID, 4)
	require.ErrorIs(t, e, types.ErrCareerConflict)
}
func TestCareerInterviewStoragePostgresSkipCancelAndBound(t *testing.T) {
	f, r, ctx, in := interviewPG(t)
	v, e := r.Create(ctx, in)
	require.NoError(t, e)
	for pair := 0; pair < 20; pair++ {
		q := syntheticInterviewQuestion(t, f.db, v.Session.ID)
		answer := interviewAnswer(q, int64(2+pair*2))
		answer.Skipped = true
		answer.Text = ""
		a, e := r.Answer(ctx, v.Session.ID, answer)
		require.NoError(t, e)
		require.Equal(t, "skipped", a.Message.Kind)
		require.Empty(t, a.Message.Text)
	}
	got, e := r.Get(ctx, v.Session.ID)
	require.NoError(t, e)
	require.Len(t, got.Messages, 40)
	require.EqualValues(t, 41, got.Session.Revision)
	require.Error(t, f.db.Exec("UPDATE career_interview_sessions SET revision=42,next_sequence=42 WHERE id=?", v.Session.ID).Error)
	ended, e := r.End(ctx, v.Session.ID, 41)
	require.NoError(t, e)
	require.EqualValues(t, 42, ended.Revision)
	in.RequestKey = structureDigest(uuid.NewString())
	draft, e := r.Create(ctx, in)
	require.NoError(t, e)
	cancelled, e := r.Cancel(ctx, draft.Session.ID, 1)
	require.NoError(t, e)
	require.Equal(t, "cancelled", cancelled.Status)
	_, e = r.End(ctx, cancelled.ID, 2)
	require.ErrorIs(t, e, types.ErrCareerConflict)
}
func TestCareerInterviewStoragePostgresConcurrentAnswers(t *testing.T) {
	f, r, ctx, in := interviewPG(t)
	v, e := r.Create(ctx, in)
	require.NoError(t, e)
	q := syntheticInterviewQuestion(t, f.db, v.Session.ID)
	parallel := NewCareerInterviewRepository(structureParallel(t, f.structureFixture))
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, e := parallel.Answer(ctx, v.Session.ID, interviewAnswer(q, 2)); errs <- e }()
	}
	wg.Wait()
	close(errs)
	ok := 0
	for e := range errs {
		if e == nil {
			ok++
		} else {
			require.ErrorIs(t, e, types.ErrCareerConflict)
		}
	}
	require.Equal(t, 1, ok)
	got, e := r.Get(ctx, v.Session.ID)
	require.NoError(t, e)
	require.Len(t, got.Messages, 2)
}
func TestCareerInterviewStoragePostgresScopeRevocationAndCascade(t *testing.T) {
	for _, which := range []string{"resume", "job", "session", "revocation"} {
		t.Run(which, func(t *testing.T) {
			f, r, ctx, in := interviewPG(t)
			v, e := r.Create(ctx, in)
			require.NoError(t, e)
			q := syntheticInterviewQuestion(t, f.db, v.Session.ID)
			answer := interviewAnswer(q, 2)
			_, e = r.Answer(ctx, v.Session.ID, answer)
			require.NoError(t, e)
			for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
				_, e = r.Get(other, v.Session.ID)
				require.ErrorIs(t, e, types.ErrCareerNotFound)
				_, e = r.PreparedSources(other, v.Session.ID)
				require.ErrorIs(t, e, types.ErrCareerNotFound)
				_, e = r.Answer(other, v.Session.ID, answer)
				require.ErrorIs(t, e, types.ErrCareerNotFound)
				require.ErrorIs(t, r.Delete(other, v.Session.ID, 3), types.ErrCareerNotFound)
			}
			switch which {
			case "resume":
				require.NoError(t, f.db.Delete(&types.CareerDocument{}, "id=?", v.Session.Basis.Resume.Source.DocumentID).Error)
			case "job":
				require.NoError(t, f.db.Delete(&types.CareerDocument{}, "id=?", v.Session.Basis.Job.Source.DocumentID).Error)
			case "session":
				require.NoError(t, r.Delete(ctx, v.Session.ID, 3))
				var docs int64
				require.NoError(t, f.db.Model(&types.CareerDocument{}).Count(&docs).Error)
				require.EqualValues(t, 2, docs)
			case "revocation":
				require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='inactive' WHERE user_id='alice' AND tenant_id=11").Error)
			}
			out, e := r.Get(ctx, v.Session.ID)
			require.Error(t, e)
			require.Nil(t, out)
			_, e = r.Create(ctx, in)
			require.Error(t, e)
			_, e = r.Answer(ctx, v.Session.ID, answer)
			require.Error(t, e)
			if which != "revocation" {
				var n int64
				require.NoError(t, f.db.Model(&types.CareerInterviewMessageRecord{}).Count(&n).Error)
				require.Zero(t, n)
				var receipts []types.CareerInterviewReceipt
				require.NoError(t, f.db.Find(&receipts).Error)
				require.Len(t, receipts, 2)
				for _, v := range receipts {
					require.Empty(t, v.Fingerprint)
					require.Nil(t, v.SessionID)
					require.Nil(t, v.MessageID)
				}
			}
		})
	}
}
func TestCareerInterviewStoragePostgresInvalidAnswerAndRollback(t *testing.T) {
	f, r, ctx, in := interviewPG(t)
	v, e := r.Create(ctx, in)
	require.NoError(t, e)
	q := syntheticInterviewQuestion(t, f.db, v.Session.ID)
	a := interviewAnswer(q, 2)
	for _, bad := range []types.CareerInterviewAnswer{{ExpectedRevision: 2, QuestionID: q.ID, QuestionSequence: 1, Text: "", RequestKey: a.RequestKey}, {ExpectedRevision: 2, QuestionID: q.ID, QuestionSequence: 1, Text: "hidden\u202e", RequestKey: a.RequestKey}, {ExpectedRevision: 2, QuestionID: q.ID, QuestionSequence: 1, Text: "not empty", Skipped: true, RequestKey: a.RequestKey}} {
		_, e = r.Answer(ctx, v.Session.ID, bad)
		require.ErrorIs(t, e, types.ErrCareerInterviewInvalid)
	}
	require.NoError(t, f.db.Exec(`CREATE FUNCTION interview_receipt_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.operation='answer' THEN RAISE EXCEPTION 'synthetic failure'; END IF; RETURN NEW; END $$; CREATE TRIGGER interview_receipt_fail BEFORE INSERT ON career_interview_receipts FOR EACH ROW EXECUTE FUNCTION interview_receipt_fail();`).Error)
	_, e = r.Answer(ctx, v.Session.ID, a)
	require.Error(t, e)
	got, e := r.Get(ctx, v.Session.ID)
	require.NoError(t, e)
	require.Len(t, got.Messages, 1)
	require.EqualValues(t, 2, got.Session.Revision)
}
func TestCareerInterviewStoragePostgresMigrationGuards(t *testing.T) {
	f, r, ctx, in := interviewPG(t, true)
	down, e := os.ReadFile("../../../migrations/versioned/000146_career_interview_sessions.down.sql")
	require.NoError(t, e)
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	up, e := os.ReadFile("../../../migrations/versioned/000146_career_interview_sessions.up.sql")
	require.NoError(t, e)
	require.NoError(t, f.db.Exec(string(up)).Error)
	v, e := r.Create(ctx, in)
	require.NoError(t, e)
	require.Error(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	restoreCurrent1 := careerUpgradeTestSchema(t, f.db)
	require.NoError(t, r.Delete(ctx, v.Session.ID, 1))
	restoreCurrent1() // Return to the deliberate historical migration schema.
	require.Error(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
}
func TestCareerInterviewStoragePostgresQuotasAndPrivateCleanup(t *testing.T) {
	for _, which := range []string{"sessions", "receipts", "inconsistent_transcript"} {
		t.Run(which, func(t *testing.T) {
			f, r, ctx, in := interviewPG(t)
			v, e := r.Create(ctx, in)
			require.NoError(t, e)
			switch which {
			case "sessions":
				require.NoError(t, f.db.Exec(`INSERT INTO career_interview_sessions(id,tenant_id,subject_id,mode,revision,status,basis,resume_structure_id,resume_revision,job_structure_id,job_revision,next_sequence,created_at,updated_at) SELECT md5('interview'||g)::uuid,tenant_id,subject_id,mode,revision,status,basis,resume_structure_id,resume_revision,job_structure_id,job_revision,next_sequence,created_at,updated_at FROM career_interview_sessions CROSS JOIN generate_series(1,499) g WHERE id=?`, v.Session.ID).Error)
				second := in
				second.RequestKey = structureDigest(uuid.NewString())
				_, e = r.Create(ctx, second)
				require.ErrorIs(t, e, types.ErrCareerInterviewLimit)
				require.NoError(t, r.Delete(ctx, v.Session.ID, 1))
				_, e = r.Create(ctx, second)
				require.NoError(t, e)
			case "receipts":
				require.NoError(t, f.db.Exec(`INSERT INTO career_interview_receipts(tenant_id,subject_id,request_key,operation,fingerprint) SELECT 11,'web_user:alice',md5('interview-receipt'||g)||md5('interview-key'||g),'create','' FROM generate_series(1,9999) g`).Error)
				same, e := r.Create(ctx, in)
				require.NoError(t, e)
				require.Equal(t, v.Session.ID, same.Session.ID)
				in.RequestKey = structureDigest(uuid.NewString())
				_, e = r.Create(ctx, in)
				require.ErrorIs(t, e, types.ErrCareerInterviewLimit)
				cancelled, e := r.Cancel(ctx, v.Session.ID, 1)
				require.NoError(t, e)
				require.NoError(t, r.Delete(ctx, cancelled.ID, 2))
			case "inconsistent_transcript":
				// Corrupt synthetic DB fixture: sequence is syntactically valid but session
				// next_sequence/state disagree. Reads fail closed; owner deletion still works.
				require.NoError(t, f.db.Create(&types.CareerInterviewMessageRecord{ID: uuid.NewString(), TenantID: 11, SubjectID: "web_user:alice", SessionID: v.Session.ID, Sequence: 2, Role: "user", Kind: "answer", Text: "synthetic", CreatedAt: time.Now().UTC()}).Error)
				_, e = r.Get(ctx, v.Session.ID)
				require.ErrorIs(t, e, types.ErrCareerConflict)
				require.NoError(t, r.Delete(ctx, v.Session.ID, 1))
			}
		})
	}
}
