package repository

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// These deliberately synthetic ledger fixtures test155 storage/FKs/erasure.
// They are NOT evidence of an actual provider, consent HTTP or worker transport.
// The independent router/native controlled-transport suite owns that assertion.
type contextFixture struct {
	f       *matchFixture
	ctx     context.Context
	session *types.CareerInterviewView
	memory  *types.CareerMemoryView
}

func contextPG(t *testing.T) *contextFixture {
	f, mem, ctx := memoryPG(t)
	sources, _ := f.pair(t, ctx)
	session, e := NewCareerInterviewRepository(f.db).Create(ctx, types.CareerInterviewCreate{Mode: "tech", ResumeStructureID: sources.Resume.ID, ResumeRevision: sources.Resume.Revision, JobStructureID: sources.Job.ID, JobRevision: sources.Job.Revision, RequestKey: roadmapKey()})
	require.NoError(t, e)
	m, e := mem.Create(ctx, memoryCreate())
	require.NoError(t, e)
	m, e = mem.Confirm(ctx, m.ID, memoryUsageConfirm(t, f.db, 1))
	require.NoError(t, e)
	return &contextFixture{f, ctx, session, m}
}
func (c *contextFixture) owned(f func(*gorm.DB, types.CareerScope) error) error {
	return (&careerMatchRepository{db: c.f.db}).transaction(c.ctx, f)
}
func (c *contextFixture) intent(t *testing.T) (types.CareerInterviewIntentRecord, types.CareerInterviewDisclosureSnapshot) {
	return c.intentFor(t, []types.CareerInterviewMemorySelection{{MemoryID: c.memory.ID, ExpectedRevision: c.memory.Revision}})
}
func (c *contextFixture) intentFor(t *testing.T, selections []types.CareerInterviewMemorySelection) (types.CareerInterviewIntentRecord, types.CareerInterviewDisclosureSnapshot) {
	t.Helper()
	var intent types.CareerInterviewIntentRecord
	var disclosure types.CareerInterviewDisclosureSnapshot
	require.NoError(t, c.owned(func(tx *gorm.DB, s types.CareerScope) error {
		mc, e := careerInterviewMemoryContext(tx, s, c.session.Session.ID, selections)
		if e != nil {
			return e
		}
		input := types.CareerInterviewInput{Operation: "question", Mode: "tech", SessionRevision: 1, ExpectedNextSequence: 1, MemoryContext: mc}
		payload, _ := json.Marshal(input)
		member, e := careerActiveMembership(tx, s, true)
		if e != nil {
			return e
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		intent = types.CareerInterviewIntentRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, SessionID: c.session.Session.ID, SessionRevision: 1, ExpectedNextSequence: 1, Operation: "question", ModelID: "synthetic-model", ModelDigest: roadmapKey(), ProtocolDigest: roadmapKey(), PayloadDigest: structureDigest(string(payload)), Provider: "synthetic", ModelName: "synthetic", Destination: "https://synthetic.invalid/v1", Epoch: 0, Attempt: 1, MembershipID: member.MembershipID, MembershipUpdatedAt: member.MembershipUpdatedAt, UserUpdatedAt: member.UserUpdatedAt, CreatedAt: now, ExpiresAt: now.Add(5 * time.Minute)}
		if e = tx.Create(&intent).Error; e != nil {
			return e
		}
		disclosure = types.CareerInterviewDisclosureSnapshot{ProtocolVersion: types.CareerMemoryContextProtocolVersion, ModelInput: input, Messages: []types.CareerInterviewWireMessage{{Role: "system", Content: "合成受控格式，非真实模型"}, {Role: "user", Content: string(payload)}}, CreatedAt: now}
		return careerStoreInterviewDisclosure(tx, s, intent.ID, intent.SessionID, disclosure)
	}))
	return intent, disclosure
}
func (c *contextFixture) run(t *testing.T, i types.CareerInterviewIntentRecord, sent bool) types.CareerInterviewRunRecord {
	t.Helper()
	var run types.CareerInterviewRunRecord
	require.NoError(t, c.owned(func(tx *gorm.DB, s types.CareerScope) error {
		now := time.Now().UTC().Truncate(time.Microsecond)
		run = types.CareerInterviewRunRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, IntentID: i.ID, SessionID: i.SessionID, SessionRevision: i.SessionRevision, ExpectedNextSequence: i.ExpectedNextSequence, Operation: i.Operation, Status: "queued", ModelID: i.ModelID, ModelDigest: i.ModelDigest, ProtocolDigest: i.ProtocolDigest, PayloadDigest: i.PayloadDigest, Epoch: 1, Attempt: 1, MembershipID: i.MembershipID, MembershipUpdatedAt: i.MembershipUpdatedAt, UserUpdatedAt: i.UserUpdatedAt, CreatedAt: now, DeadlineAt: now.Add(time.Minute)}
		if sent {
			disclosure, e := careerLoadInterviewDisclosure(tx, s, i.ID)
			if e != nil {
				return e
			}
			memory := disclosure.ModelInput.MemoryContext
			uses := memory != nil && (len(memory.Selected) > 0 || len(memory.Historical) > 0)
			code, e := careerAdmitModelRequest(tx, s, "interview", run.ID, run.ModelID, uses)
			if e != nil {
				return e
			}
			if code != "" {
				return types.ErrCareerConflict
			}
			run.Status = "running"
			run.SendConsumedAt = &now
			run.LeaseToken = uuid.NewString()
		}
		if e := tx.Create(&run).Error; e != nil {
			return e
		}
		key := roadmapKey()
		if e := documentScope(tx, s).Model(&types.CareerInterviewIntentRecord{}).Where("id=?", i.ID).Updates(map[string]any{"consumed_at": now, "request_key": key, "run_id": run.ID}).Error; e != nil {
			return e
		}
		if e := tx.Create(&types.CareerInterviewGenerationReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: key, IntentID: &i.ID, RunID: &run.ID, SessionID: &i.SessionID}).Error; e != nil {
			return e
		}
		if e := tx.Create(&types.CareerInterviewGenerationSlot{TenantID: s.TenantID, SubjectID: s.SubjectID, SessionID: i.SessionID, Epoch: 1, HeadRunID: &run.ID}).Error; e != nil {
			return e
		}
		return careerAttachInterviewRunContext(tx, s, i.ID, run.ID)
	}))
	return run
}
func (c *contextFixture) published(t *testing.T) types.CareerInterviewRunRecord {
	i, _ := c.intent(t)
	r := c.run(t, i, true)
	q := syntheticInterviewQuestion(t, c.f.db, c.session.Session.ID)
	require.NoError(t, c.owned(func(tx *gorm.DB, s types.CareerScope) error {
		if e := contextSyntheticOutput(tx, r, q.ID, q.Text); e != nil {
			return e
		}
		return careerPublishInterviewMemoryLineage(tx, s, r.ID, r.SessionID, &q.ID)
	}))
	return r
}
func contextCount(t *testing.T, db *gorm.DB, table, where string, args ...any) int64 {
	t.Helper()
	var n int64
	require.NoError(t, db.Table(table).Where(where, args...).Count(&n).Error)
	return n
}
func TestCareerMemoryContextPostgresFrozenDisclosureAndEligibility(t *testing.T) {
	c := contextPG(t)
	i, frozen := c.intent(t)
	require.NoError(t, c.owned(func(tx *gorm.DB, s types.CareerScope) error {
		d, e := careerLoadInterviewDisclosure(tx, s, i.ID)
		require.NoError(t, e)
		require.Equal(t, frozen, *d)
		return nil
	}))
	mem := NewCareerMemoryRepository(c.f.db)
	v, e := mem.Get(c.ctx, c.memory.ID, 0)
	require.NoError(t, e)
	require.Equal(t, "explicit_interview_context", v.ContextUse)
	require.Equal(t, "never_published", v.ExternalPublication)
	_, e = mem.Edit(c.ctx, c.memory.ID, types.CareerMemoryEdit{CareerMemoryContent: types.CareerMemoryContent{Kind: "preference", Content: "新的手写目标"}, ExpectedRevision: 2, RequestKey: roadmapKey(), Now: roadmapNow().Add(time.Minute)})
	require.NoError(t, e)
	require.ErrorIs(t, c.owned(func(tx *gorm.DB, s types.CareerScope) error {
		_, e := careerInterviewMemoryContext(tx, s, i.SessionID, contextSelections(frozen.ModelInput.MemoryContext))
		return e
	}), types.ErrCareerMemoryContextChanged)
	// Historical read is still exact old disclosure, not silently today's text.
	require.NoError(t, c.owned(func(tx *gorm.DB, s types.CareerScope) error {
		d, e := careerLoadInterviewDisclosure(tx, s, i.ID)
		require.NoError(t, e)
		require.Equal(t, frozen, *d)
		return nil
	}))
	require.Error(t, c.f.db.Exec("UPDATE career_interview_intent_disclosures SET content='{}' WHERE intent_id=?", i.ID).Error)
	bob := careerRepoContext(11, "bob")
	require.ErrorIs(t, (&careerMatchRepository{db: c.f.db}).transaction(bob, func(tx *gorm.DB, s types.CareerScope) error {
		_, e := careerLoadInterviewDisclosure(tx, s, i.ID)
		return e
	}), types.ErrCareerNotFound)
}
func TestCareerMemoryContextPostgresPendingScrubPreservesSingleSendBones(t *testing.T) {
	for _, sent := range []bool{false, true} {
		t.Run(map[bool]string{false: "unsent", true: "sent_unknown"}[sent], func(t *testing.T) {
			c := contextPG(t)
			i, _ := c.intent(t)
			r := c.run(t, i, sent)
			oldMessages := contextCount(t, c.f.db, "career_interview_messages", "session_id=?", i.SessionID)
			result, e := NewCareerMemoryRepository(c.f.db).Delete(c.ctx, c.memory.ID, types.CareerMemoryDelete{ExpectedRevision: 2, RequestKey: roadmapKey()})
			require.NoError(t, e)
			require.Equal(t, "not_recalled", result.ExternalPublication)
			var got types.CareerInterviewRunRecord
			require.NoError(t, c.f.db.Take(&got, "id=?", r.ID).Error)
			require.NotNil(t, got.ContextErasedAt)
			require.Empty(t, got.ModelID)
			require.Empty(t, got.LeaseToken)
			require.Equal(t, types.CareerMemoryContextErasedDigest, got.PayloadDigest)
			require.Equal(t, r.Epoch, got.Epoch)
			require.Equal(t, r.Attempt, got.Attempt)
			if sent {
				require.Equal(t, "unknown", got.Status)
				require.NotNil(t, got.SendConsumedAt)
				require.True(t, r.SendConsumedAt.Equal(*got.SendConsumedAt), "same persisted send instant, independent of session timezone")
			} else {
				require.Equal(t, "cancelled", got.Status)
			}
			var slot types.CareerInterviewGenerationSlot
			require.NoError(t, c.f.db.Take(&slot, "session_id=?", r.SessionID).Error)
			require.Equal(t, r.ID, *slot.HeadRunID)
			require.EqualValues(t, 1, slot.Epoch)
			require.Equal(t, sent, slot.UnresolvedDelivery)
			require.Equal(t, oldMessages, contextCount(t, c.f.db, "career_interview_messages", "session_id=?", r.SessionID))
			require.EqualValues(t, 1, contextCount(t, c.f.db, "career_interview_sessions", "id=?", r.SessionID))
			for _, table := range []string{"career_interview_intent_disclosures", "career_interview_intent_memory_links", "career_interview_run_memory_links"} {
				require.Zero(t, contextCount(t, c.f.db, table, "session_id=?", r.SessionID))
			}
			require.ErrorIs(t, c.owned(func(tx *gorm.DB, s types.CareerScope) error {
				_, e := careerLoadInterviewDisclosure(tx, s, i.ID)
				return e
			}), types.ErrCareerContextDeleted)
			for _, change := range []string{"context_erased_at=NULL", "model_id='restored'", "status='queued',finished_at=NULL", "lease_token='new'", "context_protocol=''"} {
				require.Error(t, c.f.db.Exec("UPDATE career_interview_generation_runs SET "+change+" WHERE id=?", r.ID).Error)
			}
			down, e := os.ReadFile("../../../migrations/versioned/000155_career_memory_context.down.sql")
			require.NoError(t, e)
			require.Error(t, c.f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
		})
	}
}
func TestCareerMemoryContextPostgresPublishedCascadeConsentAndOpaqueReplay(t *testing.T) {
	c := contextPG(t)
	run := c.published(t)
	mem := NewCareerMemoryRepository(c.f.db)
	_, e := mem.Delete(c.ctx, c.memory.ID, types.CareerMemoryDelete{ExpectedRevision: 2, RequestKey: roadmapKey()})
	require.ErrorIs(t, e, types.ErrCareerCascadeConsentRequired)
	require.EqualValues(t, 1, contextCount(t, c.f.db, "career_memories", "id=?", c.memory.ID))
	require.EqualValues(t, 1, contextCount(t, c.f.db, "career_interview_messages", "session_id=?", run.SessionID))
	repo := NewCareerDeletionImpactRepository(c.f.db)
	p, e := repo.Preview(c.ctx, types.CareerDeletionPreviewCreate{Target: types.CareerDeletionTarget{Kind: "memory", ID: c.memory.ID, ExpectedRevision: 2, Operation: "delete"}})
	require.NoError(t, e)
	require.Equal(t, 1, p.Counts.PublishedSessions)
	require.Equal(t, 1, p.Counts.Messages)
	require.Equal(t, 1, p.Counts.Memories)
	apply := types.CareerDeletionApply{PreviewID: p.ID, ExpectedDigest: p.Digest, ExplicitCascadeConsent: true, RequestKey: roadmapKey()}
	result, e := repo.Apply(c.ctx, apply)
	require.NoError(t, e)
	require.Equal(t, "db_absence_verified", result.DatabaseState)
	require.Equal(t, "not_recalled", result.ExternalDeliveryState)
	for _, table := range []string{"career_interview_messages", "career_interview_generation_outputs", "career_interview_generation_runs", "career_interview_generation_intents", "career_interview_intent_disclosures", "career_interview_session_memory_links"} {
		require.Zero(t, contextCount(t, c.f.db, table, "session_id=?", run.SessionID))
	}
	memoryAssertAbsent(t, c.f.db, c.memory.ID)
	require.NoError(t, c.f.db.Where("id=?", p.ID).Delete(&careerDeletionPreviewRecord{}).Error)
	apply.Now = time.Now().Add(time.Hour)
	_, e = repo.Apply(c.ctx, apply)
	require.NoError(t, e)
	apply.ExpectedDigest = roadmapKey()
	_, e = repo.Apply(c.ctx, apply)
	require.ErrorIs(t, e, types.ErrCareerConflict)
}
func TestCareerMemoryContextPostgresPreviewPinsStateAndMembership(t *testing.T) {
	c := contextPG(t)
	i, _ := c.intent(t)
	repo := NewCareerDeletionImpactRepository(c.f.db)
	p, e := repo.Preview(c.ctx, types.CareerDeletionPreviewCreate{Target: types.CareerDeletionTarget{Kind: "memory", ID: c.memory.ID, ExpectedRevision: 2, Operation: "delete"}})
	require.NoError(t, e)
	c.run(t, i, true) // No output, but delivery risk is a real changed impact.
	_, e = repo.Apply(c.ctx, types.CareerDeletionApply{PreviewID: p.ID, ExpectedDigest: p.Digest, ExplicitCascadeConsent: true, RequestKey: roadmapKey()})
	require.ErrorIs(t, e, types.ErrCareerDeletionPreviewStale)
	require.EqualValues(t, 1, contextCount(t, c.f.db, "career_memories", "id=?", c.memory.ID))
	_, e = repo.GetPreview(careerRepoContext(11, "bob"), p.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	require.NoError(t, c.f.db.Exec("UPDATE tenant_members SET status='inactive' WHERE user_id='alice' AND tenant_id=11").Error)
	_, e = repo.GetPreview(c.ctx, p.ID)
	require.Error(t, e)
}
func TestCareerMemoryContextPostgresProtocolMissingBodyAndRollback(t *testing.T) {
	c := contextPG(t)
	i, _ := c.intent(t)
	require.NoError(t, c.f.db.Where("intent_id=?", i.ID).Delete(&careerContextDisclosure{}).Error)
	require.ErrorIs(t, c.owned(func(tx *gorm.DB, s types.CareerScope) error {
		_, e := careerLoadInterviewDisclosure(tx, s, i.ID)
		return e
	}), types.ErrCareerContextDeleted)
	// Even after all pins/body are administratively erased, V1 marker blocks old binary.
	require.NoError(t, c.f.db.Exec("DELETE FROM career_interview_intent_memory_links WHERE intent_id=?", i.ID).Error)
	down, e := os.ReadFile("../../../migrations/versioned/000155_career_memory_context.down.sql")
	require.NoError(t, e)
	require.Error(t, c.f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	require.Error(t, c.f.db.Model(&types.CareerInterviewIntentRecord{}).Where("id=?", i.ID).Update("model_digest", types.CareerMemoryContextErasedDigest).Error)
}

func TestCareerMemoryContextPostgresSourceCascadeGateAndDeclaredLeaves(t *testing.T) {
	c := contextPG(t)
	sources, cmd := c.f.pair(t, c.ctx)
	report, e := c.f.matches.Create(c.ctx, cmd)
	require.NoError(t, e)
	in := memoryCreate()
	in.SourceRefs = []types.CareerMemorySourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: int64(report.Revision), RequirementID: report.Assessments[0].RequirementID}}
	mem := NewCareerMemoryRepository(c.f.db)
	m, e := mem.Create(c.ctx, in)
	require.NoError(t, e)
	m, e = mem.Confirm(c.ctx, m.ID, memoryUsageConfirm(t, c.f.db, 1))
	require.NoError(t, e)
	c.memory = m
	run := c.published(t)
	require.ErrorIs(t, c.f.matches.Delete(c.ctx, report.ID, report.Revision), types.ErrCareerCascadeConsentRequired)
	var doc types.CareerDocument
	require.NoError(t, c.f.db.Take(&doc, "id=?", sources.Resume.Basis.DocumentID).Error)
	require.ErrorIs(t, c.f.source.Delete(c.ctx, doc.Kind, doc.ID, doc.Revision), types.ErrCareerCascadeConsentRequired)
	repo := NewCareerDeletionImpactRepository(c.f.db)
	p, e := repo.Preview(c.ctx, types.CareerDeletionPreviewCreate{Target: types.CareerDeletionTarget{Kind: doc.Kind, ID: doc.ID, ExpectedRevision: doc.Revision, Operation: "delete"}})
	require.NoError(t, e)
	require.Equal(t, 1, p.Counts.PublishedSessions)
	_, e = repo.Apply(c.ctx, types.CareerDeletionApply{PreviewID: p.ID, ExpectedDigest: p.Digest, ExplicitCascadeConsent: true, RequestKey: roadmapKey()})
	require.NoError(t, e)
	require.Zero(t, contextCount(t, c.f.db, "career_interview_sessions", "id=?", run.SessionID))
	memoryAssertAbsent(t, c.f.db, m.ID)
}
func TestCareerMemoryContextPostgresReceiptQuotaReplayAndPreviewExpiry(t *testing.T) {
	c := contextPG(t)
	repo := NewCareerDeletionImpactRepository(c.f.db)
	target := types.CareerDeletionTarget{Kind: "memory", ID: c.memory.ID, ExpectedRevision: 2, Operation: "delete"}
	now := time.Now().UTC()
	var first *types.CareerDeletionImpactPreview
	for n := 0; n < types.CareerDeletionMaxActivePreviews; n++ {
		p, e := repo.Preview(c.ctx, types.CareerDeletionPreviewCreate{Target: target, Now: now})
		require.NoError(t, e)
		if n == 0 {
			first = p
		}
	}
	_, e := repo.Preview(c.ctx, types.CareerDeletionPreviewCreate{Target: target, Now: now})
	require.ErrorIs(t, e, types.ErrCareerMemoryContextLimit)
	apply := types.CareerDeletionApply{PreviewID: first.ID, ExpectedDigest: first.Digest, ExplicitCascadeConsent: true, RequestKey: roadmapKey(), Now: now.Add(6 * time.Minute)}
	_, e = repo.Apply(c.ctx, apply)
	require.ErrorIs(t, e, types.ErrCareerDeletionPreviewStale)
	fresh, e := repo.Preview(c.ctx, types.CareerDeletionPreviewCreate{Target: target, Now: now.Add(6 * time.Minute)})
	require.NoError(t, e)
	_, e = repo.GetPreview(c.ctx, first.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	// Explicit quota fixture of opaque keys, not10000 invented user deletions.
	require.NoError(t, c.f.db.Exec("INSERT INTO career_deletion_receipts(tenant_id,subject_id,request_key,fingerprint) SELECT 11,'web_user:alice',lpad(to_hex(n),64,'0'),repeat('a',64) FROM generate_series(1,10000)n").Error)
	apply = types.CareerDeletionApply{PreviewID: fresh.ID, ExpectedDigest: fresh.Digest, ExplicitCascadeConsent: true, RequestKey: roadmapKey(), Now: now.Add(6 * time.Minute)}
	_, e = repo.Apply(c.ctx, apply)
	require.ErrorIs(t, e, types.ErrCareerMemoryContextLimit)
	require.EqualValues(t, 1, contextCount(t, c.f.db, "career_memories", "id=?", c.memory.ID))
	require.NoError(t, c.f.db.Exec("DELETE FROM career_deletion_receipts WHERE request_key=lpad('1',64,'0')").Error)
	_, e = repo.Apply(c.ctx, apply)
	require.NoError(t, e)
	apply.Now = now.Add(time.Hour)
	_, e = repo.Apply(c.ctx, apply)
	require.NoError(t, e)
}
func TestCareerMemoryContextPostgresDeleteWinsLatePublicationLock(t *testing.T) {
	c := contextPG(t)
	i, _ := c.intent(t)
	r := c.run(t, i, true)
	parallel := structureParallel(t, c.f.structureFixture)
	winner := parallel.Begin()
	require.NoError(t, winner.Error)
	defer winner.Rollback()
	_, e := NewCareerMemoryRepository(winner).Delete(c.ctx, c.memory.ID, types.CareerMemoryDelete{ExpectedRevision: 2, RequestKey: roadmapKey()})
	require.NoError(t, e)
	e = interviewCommitWhileWaiting(t, parallel, winner, c.ctx, func(ctx context.Context) error {
		return (&careerMatchRepository{db: parallel}).transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
			return careerPublishInterviewMemoryLineage(tx, s, r.ID, r.SessionID, nil)
		})
	})
	require.ErrorIs(t, e, types.ErrCareerContextDeleted)
	require.Zero(t, contextCount(t, c.f.db, "career_interview_session_memory_links", "session_id=?", r.SessionID))
	require.Zero(t, contextCount(t, c.f.db, "career_interview_messages", "session_id=?", r.SessionID))
}

func TestCareerMemoryContextPostgresRootDeletionRechecksMembershipAfterOwnerWait(t *testing.T) {
	c := contextPG(t)
	doc := c.f.resume(t, c.ctx)
	parallel := structureParallel(t, c.f.structureFixture)
	winner := parallel.Begin()
	require.NoError(t, winner.Error)
	defer winner.Rollback()
	scope, e := types.CareerScopeFromContext(c.ctx)
	require.NoError(t, e)
	require.NoError(t, lockCareerSourceOwner(winner, scope))
	require.NoError(t, winner.Exec("UPDATE tenant_members SET status='inactive',updated_at=updated_at+interval '1 second' WHERE user_id='alice' AND tenant_id=11").Error)
	e = interviewCommitWhileWaiting(t, parallel, winner, c.ctx, func(ctx context.Context) error {
		return NewCareerDocumentRepository(parallel).Delete(ctx, doc.Document.Kind, doc.Document.ID, doc.Document.Revision)
	})
	require.Error(t, e)
	require.EqualValues(t, 1, contextCount(t, c.f.db, "career_documents", "id=?", doc.Document.ID))
}

// Raw schema fixture only; not a domain/model success assertion.
func contextSyntheticOutput(tx *gorm.DB, r types.CareerInterviewRunRecord, messageID, text string) error {
	q := &types.CareerInterviewQuestionOutput{Text: text, SourceReferences: []types.CareerInterviewSourceReference{}, AnswerReferences: []types.CareerInterviewAnswerReference{}}
	return tx.Create(&types.CareerInterviewGenerationOutput{RunID: r.ID, TenantID: r.TenantID, SubjectID: r.SubjectID, SessionID: r.SessionID, SessionRevision: r.SessionRevision, MessageID: &messageID, Question: q, CreatedAt: time.Now().UTC()}).Error
}

func TestCareerMemoryContextPostgresNoOutputCannotBecomePublishedDependency(t *testing.T) {
	c := contextPG(t)
	i, _ := c.intent(t)
	r := c.run(t, i, true)
	candidate := uuid.NewString()
	e := c.owned(func(tx *gorm.DB, s types.CareerScope) error {
		return careerPublishInterviewMemoryLineage(tx, s, r.ID, r.SessionID, &candidate)
	})
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	require.Zero(t, contextCount(t, c.f.db, "career_interview_session_memory_links", "session_id=?", r.SessionID))
	require.Zero(t, contextCount(t, c.f.db, "career_interview_generation_outputs", "session_id=?", r.SessionID))
	p, e := NewCareerDeletionImpactRepository(c.f.db).Preview(c.ctx, types.CareerDeletionPreviewCreate{Target: types.CareerDeletionTarget{Kind: "memory", ID: c.memory.ID, ExpectedRevision: 2, Operation: "delete"}})
	require.NoError(t, e)
	require.Zero(t, p.Counts.PublishedSessions)
	require.Equal(t, 1, p.Counts.PendingRuns)
}
