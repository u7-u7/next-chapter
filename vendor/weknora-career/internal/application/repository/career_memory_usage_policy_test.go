package repository

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	interviewmodel "github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	domain "github.com/Tencent/WeKnora/internal/careermemory"
	interviewdomain "github.com/Tencent/WeKnora/internal/infrastructure/careerinterview"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func nativeUsagePG(t *testing.T, purposes []string, ttl time.Duration) *interviewRecallFixture {
	t.Helper()
	f, sessions, generation, ctx, session, issue := igPG(t)
	mem := NewCareerMemoryRepository(f.db)
	memory, e := mem.Create(ctx, memoryCreate())
	require.NoError(t, e)
	confirm := memoryConfirm(memory.Revision)
	if purposes != nil {
		var now time.Time
		require.NoError(t, f.db.Raw("SELECT clock_timestamp()").Scan(&now).Error)
		confirm.UsagePolicy = &types.CareerMemoryUsagePolicy{Purposes: purposes, UseUntil: now.UTC().Add(ttl)}
	}
	memory, e = mem.Confirm(ctx, memory.ID, confirm)
	require.NoError(t, e)
	issue.SelectedMemories = []types.CareerInterviewMemorySelection{{MemoryID: memory.ID, ExpectedRevision: memory.Revision}}
	return &interviewRecallFixture{f: f, sessions: sessions, generation: generation, memories: mem, projections: NewCareerMemoryProjectionRepository(f.db), recalls: NewCareerMemoryRecallRepository(f.db), ctx: ctx, session: session, memory: memory, issue: issue}
}
func TestCareerMemoryUsagePostgresStorageOnlyAndExplicitNativeUse(t *testing.T) {
	c := nativeUsagePG(t, nil, 0)
	_, e := c.generation.IssueIntent(c.ctx, c.issue)
	require.ErrorIs(t, e, types.ErrCareerMemoryContextChanged)
	_, e = c.projections.Prepare(c.ctx, projectionPrepare(t, c.f.db, c.memory))
	require.ErrorIs(t, e, types.ErrCareerMemoryContextChanged)
	read, e := c.memories.Get(c.ctx, c.memory.ID, 0)
	require.NoError(t, e)
	require.Nil(t, read.UsagePolicy)
	require.Equal(t, "confirmed", read.Status)
	pages, _, e := c.memories.List(c.ctx, 20, 0)
	require.NoError(t, e)
	require.Nil(t, pages[0].UsagePolicy)
	edited, e := c.memories.Edit(c.ctx, c.memory.ID, types.CareerMemoryEdit{CareerMemoryContent: c.memory.CareerMemoryContent, ExpectedRevision: c.memory.Revision, RequestKey: roadmapKey(), Now: time.Now()})
	require.NoError(t, e)
	require.Nil(t, edited.UsagePolicy)
	c.memory, e = c.memories.Confirm(c.ctx, c.memory.ID, memoryUsageConfirm(t, c.f.db, edited.Revision, "interview_practice"))
	require.NoError(t, e)
	c.issue.SelectedMemories[0].ExpectedRevision = c.memory.Revision
	intent, e := c.generation.IssueIntent(c.ctx, c.issue)
	require.NoError(t, e)
	require.Equal(t, c.memory.UsagePolicy, intent.ModelInput.MemoryContext.Selected[0].UsagePolicy)
	require.Nil(t, intent.ModelInput.MemoryContext.Selected[0].Recall)
	c.publish(t, intent)
	require.Zero(t, recallCount(t, c.f.db, "career_memory_projections", "memory_id=?", c.memory.ID), "native manual context needs no OpenViking/configuration")
	pages, _, e = c.memories.List(c.ctx, 20, 0)
	require.NoError(t, e)
	require.NotNil(t, pages[0].UsagePolicy)
}
func TestCareerMemoryUsagePostgresReceiptAndSQLBackstops(t *testing.T) {
	f, mem, ctx := memoryPG(t)
	m, e := mem.Create(ctx, memoryCreate())
	require.NoError(t, e)
	confirm := memoryUsageConfirm(t, f.db, m.Revision, "interview_practice")
	confirm.Now = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	out, e := mem.Confirm(ctx, m.ID, confirm)
	require.NoError(t, e)
	var now time.Time
	require.NoError(t, f.db.Raw("SELECT clock_timestamp()").Scan(&now).Error)
	require.WithinDuration(t, now, out.UpdatedAt, time.Second)
	replay, e := mem.Confirm(ctx, m.ID, confirm)
	require.NoError(t, e)
	require.Equal(t, out.UsagePolicy, replay.UsagePolicy)
	require.Equal(t, out.Revision, replay.Revision)
	changed := confirm
	policy := *confirm.UsagePolicy
	changed.UsagePolicy = &policy
	policy.UseUntil = policy.UseUntil.Add(time.Second)
	_, e = mem.Confirm(ctx, m.ID, changed)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	other := careerRepoContext(11, "bob")
	_, e = mem.Get(other, m.ID, 0)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	for _, kind := range []string{"invalid_purpose", "null", "past", "too_far", "pending"} {
		t.Run(kind, func(t *testing.T) {
			fresh, e := mem.Create(ctx, memoryCreate())
			require.NoError(t, e)
			copy := out.CareerMemorySnapshot
			copy.ID = fresh.ID
			raw, e := json.Marshal(copy)
			require.NoError(t, e)
			var body map[string]any
			require.NoError(t, json.Unmarshal(raw, &body))
			switch kind {
			case "invalid_purpose":
				body["usage_policy"] = map[string]any{"purposes": []string{"all"}, "use_until": now.Add(time.Hour)}
			case "null":
				body["usage_policy"] = nil
			case "past":
				body["usage_policy"] = map[string]any{"purposes": []string{"interview_practice"}, "use_until": now.Add(-time.Hour)}
			case "too_far":
				body["usage_policy"] = map[string]any{"purposes": []string{"interview_practice"}, "use_until": now.Add(721 * time.Hour)}
			case "pending":
				body["status"] = "pending"
			}
			raw, e = json.Marshal(body)
			require.NoError(t, e)
			require.Error(t, f.db.Exec("INSERT INTO career_memory_snapshots(memory_id,revision,tenant_id,subject_id,operation,content,byte_size,created_at) VALUES(?,2,11,'web_user:alice','confirm',?::jsonb,?,clock_timestamp())", fresh.ID, string(raw), len(raw)).Error)
		})
	}
	down, e := os.ReadFile("../../../migrations/versioned/000169_career_memory_usage_policy.down.sql")
	require.NoError(t, e)
	require.Error(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
}
func TestCareerMemoryUsagePostgresPurposeAndProjectionBounds(t *testing.T) {
	c := nativeUsagePG(t, []string{"learning_plan"}, 2*time.Hour)
	_, e := c.generation.IssueIntent(c.ctx, c.issue)
	require.ErrorIs(t, e, types.ErrCareerMemoryContextChanged)
	input := projectionPrepare(t, c.f.db, c.memory)
	_, e = c.projections.Prepare(c.ctx, input)
	require.ErrorIs(t, e, types.ErrCareerMemoryContextChanged)
	input.Purpose = "learning_plan"
	input.UseUntil = c.memory.UsagePolicy.UseUntil.Add(time.Second)
	_, e = c.projections.Prepare(c.ctx, input)
	require.ErrorIs(t, e, types.ErrCareerProjectionInvalid)
	input.UseUntil = c.memory.UsagePolicy.UseUntil
	preview, e := c.projections.Prepare(c.ctx, input)
	require.NoError(t, e)
	projection, e := c.projections.Confirm(c.ctx, types.CareerProjectionConfirm{IntentID: preview.ID, RecipientDigest: projectionTestRecipient, RequestKey: roadmapKey(), ExplicitConfirm: true})
	require.NoError(t, e)
	bad := projectionIntent{ID: uuid.NewString(), TenantID: projection.TenantID, SubjectID: projection.SubjectID, MemoryID: projection.MemoryID, MemoryRevision: projection.MemoryRevision, Purpose: "interview_practice", UseUntil: projection.UseUntil, Destination: projection.Destination, RecipientDigest: projection.RecipientDigest, BodySHA256: projection.BodySHA256, MembershipID: projection.MembershipID, MembershipUpdatedAt: projection.MembershipUpdatedAt, UserUpdatedAt: projection.UserUpdatedAt, CreatedAt: projection.CreatedAt, ExpiresAt: projection.CreatedAt.Add(5 * time.Minute)}
	require.Error(t, c.f.db.Create(&bad).Error, "raw grant preview cannot widen the native purpose")
}
func TestCareerMemoryUsagePostgresManualDeadlineAndReadonlyExpiry(t *testing.T) {
	c := nativeUsagePG(t, []string{"interview_practice"}, 2*time.Second)
	intent, e := c.generation.IssueIntent(c.ctx, c.issue)
	require.NoError(t, e)
	require.True(t, intent.ExpiresAt.Equal(c.memory.UsagePolicy.UseUntil))
	run := c.confirm(t, intent)
	require.True(t, run.DeadlineAt.Equal(c.memory.UsagePolicy.UseUntil))
	lease, e := c.generation.Claim(context.Background(), run.ID, time.Now())
	require.NoError(t, e)
	require.NotNil(t, lease)
	require.Error(t, c.f.db.Model(&types.CareerInterviewRunRecord{}).Where("id=?", run.ID).Update("deadline_at", c.memory.UsagePolicy.UseUntil.Add(time.Minute)).Error)
	ok, e := c.generation.ConsumeSend(context.Background(), lease.Binding, time.Now())
	require.NoError(t, e)
	require.True(t, ok)
	require.Eventually(t, func() bool {
		var now time.Time
		return c.f.db.Raw("SELECT clock_timestamp()").Scan(&now).Error == nil && !now.Before(c.memory.UsagePolicy.UseUntil)
	}, 5*time.Second, 20*time.Millisecond)
	ok, e = c.generation.ContinueSend(context.Background(), lease.Binding, time.Now())
	require.NoError(t, e)
	require.False(t, ok)
	read, e := c.memories.Get(c.ctx, c.memory.ID, 0)
	require.NoError(t, e)
	require.Equal(t, "confirmed", read.Status)
	require.Equal(t, c.memory.Content, read.Content)
	replay := memoryConfirm(1)
	replay.RequestKey = uuid.NewString()
	_, e = c.memories.Confirm(c.ctx, c.memory.ID, replay)
	require.Error(t, e, "expiry cannot silently renew a confirmed revision")
	require.Zero(t, recallCount(t, c.f.db, "career_interview_generation_outputs", "run_id=?", run.ID))
}
func TestCareerMemoryUsagePostgresNoHistoricalRevivalAfterEdit(t *testing.T) {
	c := nativeUsagePG(t, []string{"interview_practice"}, 24*time.Hour)
	intent, e := c.generation.IssueIntent(c.ctx, c.issue)
	require.NoError(t, e)
	lease := c.publish(t, intent)
	c.answer(t)
	edited, e := c.memories.Edit(c.ctx, c.memory.ID, types.CareerMemoryEdit{CareerMemoryContent: c.memory.CareerMemoryContent, ExpectedRevision: c.memory.Revision, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.NoError(t, e)
	require.Nil(t, edited.UsagePolicy)
	c.issue.SelectedMemories = nil
	_, e = c.generation.IssueIntent(c.ctx, c.issue)
	require.ErrorIs(t, e, types.ErrCareerMemoryContextChanged)
	renewed, e := c.memories.Confirm(c.ctx, c.memory.ID, memoryUsageConfirm(t, c.f.db, edited.Revision, "interview_practice"))
	require.NoError(t, e)
	_, e = c.generation.IssueIntent(c.ctx, c.issue)
	require.ErrorIs(t, e, types.ErrCareerMemoryContextChanged)
	_, e = c.generation.Output(c.ctx, lease.Run.ID)
	require.NoError(t, e)
	basis := c.session.Session.Basis
	newSession, e := c.sessions.Create(c.ctx, types.CareerInterviewCreate{Mode: "tech", ResumeStructureID: basis.Resume.StructureID, ResumeRevision: basis.Resume.Revision, JobStructureID: basis.Job.StructureID, JobRevision: basis.Job.Revision, RequestKey: roadmapKey()})
	require.NoError(t, e)
	c.issue.SessionID = newSession.Session.ID
	c.issue.ExpectedRevision = 1
	c.issue.SelectedMemories = []types.CareerInterviewMemorySelection{{MemoryID: renewed.ID, ExpectedRevision: renewed.Revision}}
	_, e = c.generation.IssueIntent(c.ctx, c.issue)
	require.NoError(t, e, "renewal is an explicit new revision used in a fresh transcript")
}
func TestCareerMemoryUsagePostgresProjectionExpiryPurgesRecallNotMemory(t *testing.T) {
	c := nativeUsagePG(t, []string{"interview_practice"}, 2*time.Second)
	input := projectionPrepare(t, c.f.db, c.memory)
	input.UseUntil = c.memory.UsagePolicy.UseUntil
	preview, e := c.projections.Prepare(c.ctx, input)
	require.NoError(t, e)
	projection, e := c.projections.Confirm(c.ctx, types.CareerProjectionConfirm{IntentID: preview.ID, RecipientDigest: projectionTestRecipient, RequestKey: roadmapKey(), ExplicitConfirm: true})
	require.NoError(t, e)
	lease, e := c.projections.Claim(context.Background())
	require.NoError(t, e)
	_, e = c.projections.ConsumeWrite(context.Background(), *lease, projectionTestRecipient)
	require.NoError(t, e)
	require.NoError(t, c.projections.Complete(context.Background(), *lease, types.CareerProjectionObservation{Matching: true}, true))
	query, e := c.recalls.Issue(c.ctx, recallPrepare(projection))
	require.NoError(t, e)
	_, e = c.recalls.Consume(c.ctx, query.ID, projectionTestRecipient, roadmapKey())
	require.NoError(t, e)
	require.NoError(t, c.recalls.Complete(c.ctx, query.ID, projectionTestRecipient, []types.CareerRecallCandidate{{ProjectionID: projection.ID, Score: 1}}))
	require.Eventually(t, func() bool {
		var now time.Time
		return c.f.db.Raw("SELECT clock_timestamp()").Scan(&now).Error == nil && !now.Before(c.memory.UsagePolicy.UseUntil)
	}, 5*time.Second, 20*time.Millisecond)
	lease, e = c.projections.Claim(context.Background())
	require.NoError(t, e)
	work, e := c.projections.Work(context.Background(), *lease, projectionTestRecipient)
	require.NoError(t, e)
	require.NotNil(t, work.RetiredAt)
	require.Zero(t, recallCount(t, c.f.db, "career_memory_recalls", "id=?", query.ID))
	read, e := c.memories.Get(c.ctx, c.memory.ID, 0)
	require.NoError(t, e)
	require.Equal(t, "confirmed", read.Status)
}
func TestCareerMemoryUsagePostgresMigrationRetiresLegacyWithoutBackfill(t *testing.T) {
	c := nativeUsagePG(t, nil, 0)
	down, e := os.ReadFile("../../../migrations/versioned/000169_career_memory_usage_policy.down.sql")
	require.NoError(t, e)
	require.NoError(t, c.f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	var before string
	require.NoError(t, c.f.db.Raw("SELECT content::text FROM career_memory_snapshots WHERE memory_id=? AND revision=?", c.memory.ID, c.memory.Revision).Scan(&before).Error)
	var projection *types.CareerMemoryProjection
	// Explicit old-schema fixture only: no remote call or manufactured success.
	require.NoError(t, (&careerMatchRepository{c.f.db}).transaction(c.ctx, func(tx *gorm.DB, s types.CareerScope) error {
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		member, e := careerActiveMembership(tx, s, true)
		if e != nil {
			return e
		}
		intent := projectionIntent{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, MemoryID: c.memory.ID, MemoryRevision: c.memory.Revision, BodySHA256: structureDigest(c.memory.Content), Purpose: "interview_practice", UseUntil: now.Add(time.Hour), RecipientDigest: projectionTestRecipient, Destination: "http://127.0.0.1:18105", MembershipID: member.MembershipID, MembershipUpdatedAt: member.MembershipUpdatedAt, UserUpdatedAt: member.UserUpdatedAt, CreatedAt: now, ExpiresAt: now.Add(5 * time.Minute)}
		if e = tx.Create(&intent).Error; e != nil {
			return e
		}
		key := roadmapKey()
		projection = &types.CareerMemoryProjection{ID: uuid.NewString(), IntentID: intent.ID, TenantID: s.TenantID, SubjectID: s.SubjectID, MemoryID: intent.MemoryID, MemoryRevision: intent.MemoryRevision, BodySHA256: intent.BodySHA256, Purpose: intent.Purpose, UseUntil: intent.UseUntil, RecipientDigest: intent.RecipientDigest, Destination: intent.Destination, ModelID: "openviking:" + intent.RecipientDigest, MembershipID: intent.MembershipID, MembershipUpdatedAt: intent.MembershipUpdatedAt, UserUpdatedAt: intent.UserUpdatedAt, CreatedAt: now, RequestKey: key, CleanupState: "none", NextCheckAt: now}
		if e = tx.Create(projection).Error; e != nil {
			return e
		}
		return tx.Model(&intent).Updates(map[string]any{"consumed_at": now, "request_key": key, "projection_id": projection.ID}).Error
	}))
	careerRepositoryMigration(t, c.f.db, "000169_career_memory_usage_policy.up.sql")
	require.NotNil(t, projectionRow(t, c.f.db, projection.ID).RetiredAt)
	var after string
	require.NoError(t, c.f.db.Raw("SELECT content::text FROM career_memory_snapshots WHERE memory_id=? AND revision=?", c.memory.ID, c.memory.Revision).Scan(&after).Error)
	require.Equal(t, before, after)
	read, e := c.memories.Get(c.ctx, c.memory.ID, 0)
	require.NoError(t, e)
	require.Nil(t, read.UsagePolicy)
	require.Error(t, c.f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }), "retained legacy cleanup responsibility blocks destructive rollback")
}

func TestCareerMemoryUsagePostgresLegacyReceiptFingerprintAndReplay(t *testing.T) {
	f, mem, ctx := memoryPG(t)
	m, e := mem.Create(ctx, memoryCreate())
	require.NoError(t, e)
	key := roadmapKey()
	// Exact pre169 trusted-command field names/order; authorization timestamps
	// were excluded from receipt fingerprints before usage_policy existed.
	oldCommand := struct {
		ExpectedRevision int64
		ExplicitConfirm  bool
		RequestKey       string
		Now              time.Time
	}{ExpectedRevision: 1, ExplicitConfirm: true, RequestKey: key}
	oldFingerprint, e := memoryFingerprint("confirm", m.ID, oldCommand)
	require.NoError(t, e)
	currentCommand := types.CareerMemoryConfirm{ExpectedRevision: 1, ExplicitConfirm: true, RequestKey: key}
	currentFingerprint, e := memoryFingerprint("confirm", m.ID, currentCommand)
	require.NoError(t, e)
	require.Equal(t, oldFingerprint, currentFingerprint)
	// Seed the old immutable snapshot/receipt, not a newly computed fingerprint.
	require.NoError(t, (&careerMemoryRepository{f.db}).owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := memoryFind(tx, s, m.ID)
		if e != nil {
			return e
		}
		current, e := memoryRead(tx, s, row, 0)
		if e != nil {
			return e
		}
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		next, e := domain.Confirm(&current.CareerMemorySnapshot, 1, true, now)
		if e != nil {
			return e
		}
		_, e = memoryPersist(tx, s, row, next, "confirm", key, oldFingerprint, false)
		return e
	}))
	replay, e := mem.Confirm(ctx, m.ID, currentCommand)
	require.NoError(t, e)
	require.EqualValues(t, 2, replay.Revision)
	require.Nil(t, replay.UsagePolicy)
	changed := memoryUsageConfirm(t, f.db, 1, "interview_practice")
	changed.RequestKey = key
	_, e = mem.Confirm(ctx, m.ID, changed)
	require.ErrorIs(t, e, types.ErrCareerConflict)
}
func TestCareerMemoryUsagePostgresLegacyPublishedNilPolicyBlocksNewCalls(t *testing.T) {
	c := nativeUsagePG(t, nil, 0)
	careerRepositoryMigration(t, c.f.db, "000169_career_memory_usage_policy.down.sql")
	legacy := &contextFixture{f: c.f, ctx: c.ctx, session: c.session, memory: c.memory}
	var intent types.CareerInterviewIntentRecord
	// Explicit old-schema ledger fixture only. It proves upgrade authorization,
	// not an actual historic provider call or subjective model quality.
	require.NoError(t, legacy.owned(func(tx *gorm.DB, s types.CareerScope) error {
		_, prepared, e := igInput(tx, s, c.session.Session.ID, 1, 1, "question", true)
		if e != nil {
			return e
		}
		input := prepared.ModelInput()
		input.MemoryContext = &types.CareerInterviewMemoryContext{ProtocolVersion: types.CareerMemoryContextProtocolVersion, Selected: []types.CareerInterviewSelectedMemory{{MemoryID: c.memory.ID, Revision: c.memory.Revision, Kind: c.memory.Kind, Content: c.memory.Content, SourceEvidence: []types.CareerMemorySourceEvidence{}}}, Historical: []types.CareerInterviewHistoricalMemory{}}
		prepared, e = interviewdomain.Prepare(input)
		if e != nil {
			return e
		}
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		disclosure, e := interviewmodel.BuildDisclosure(prepared, now)
		if e != nil {
			return e
		}
		protocol, e := interviewmodel.ProtocolDigest(input)
		if e != nil {
			return e
		}
		member, e := careerActiveMembership(tx, s, true)
		if e != nil {
			return e
		}
		intent = types.CareerInterviewIntentRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, SessionID: c.session.Session.ID, SessionRevision: 1, ExpectedNextSequence: 1, Operation: "question", ModelID: c.issue.ModelID, ModelDigest: c.issue.ModelDigest, ProtocolDigest: protocol, PayloadDigest: igHash(input), Provider: c.issue.Provider, ModelName: c.issue.ModelName, Destination: c.issue.Destination, Attempt: 1, MembershipID: member.MembershipID, MembershipUpdatedAt: member.MembershipUpdatedAt, UserUpdatedAt: member.UserUpdatedAt, CreatedAt: now, ExpiresAt: now.Add(5 * time.Minute)}
		if e = tx.Create(&intent).Error; e != nil {
			return e
		}
		if e = tx.Model(&intent).Update("context_protocol", types.CareerMemoryContextProtocolVersion).Error; e != nil {
			return e
		}
		data, e := json.Marshal(disclosure)
		if e != nil {
			return e
		}
		if e = tx.Create(&careerContextDisclosure{IntentID: intent.ID, SessionID: intent.SessionID, TenantID: s.TenantID, SubjectID: s.SubjectID, Content: *disclosure, ByteSize: int64(len(data)), CreatedAt: now}).Error; e != nil {
			return e
		}
		return tx.Exec("INSERT INTO career_interview_intent_memory_links(intent_id,session_id,tenant_id,subject_id,memory_id,memory_revision,selected) VALUES(?,?,?,?,?,?,true)", intent.ID, intent.SessionID, s.TenantID, s.SubjectID, c.memory.ID, c.memory.Revision).Error
	}))
	run := legacy.run(t, intent, true)
	q := syntheticInterviewQuestion(t, c.f.db, c.session.Session.ID)
	require.NoError(t, legacy.owned(func(tx *gorm.DB, s types.CareerScope) error {
		if e := contextSyntheticOutput(tx, run, q.ID, q.Text); e != nil {
			return e
		}
		if e := tx.Exec("INSERT INTO career_interview_session_memory_links(session_id,tenant_id,subject_id,memory_id,memory_revision,run_id,message_id,created_at) VALUES(?,?,?,?,?,?,?,clock_timestamp())", run.SessionID, s.TenantID, s.SubjectID, c.memory.ID, c.memory.Revision, run.ID, q.ID).Error; e != nil {
			return e
		}
		return igFinish(tx, &run, "succeeded", "", time.Now().UTC())
	}))
	careerRepositoryMigration(t, c.f.db, "000169_career_memory_usage_policy.up.sql")
	c.answer(t)
	c.issue.SelectedMemories = nil
	_, e := c.generation.IssueIntent(c.ctx, c.issue)
	require.ErrorIs(t, e, types.ErrCareerMemoryContextChanged)
	output, e := c.generation.Output(c.ctx, run.ID)
	require.NoError(t, e)
	require.NotNil(t, output.Question)
}

func TestCareerMemoryUsagePostgresDatabaseRunDeadlineDefeatsLaggingHost(t *testing.T) {
	for _, stage := range []string{"continue", "publish"} {
		t.Run(stage, func(t *testing.T) {
			c := nativeUsagePG(t, []string{"interview_practice"}, 24*time.Hour)
			intent, e := c.generation.IssueIntent(c.ctx, c.issue)
			require.NoError(t, e)
			run := c.confirm(t, intent)
			lease, e := c.generation.Claim(context.Background(), run.ID, time.Now())
			require.NoError(t, e)
			require.NotNil(t, lease)
			// Isolated scheduling fault injection: shorten the server lease and bind its
			// actual value, then pass an intentionally lagging host clock to the worker.
			var deadline time.Time
			require.NoError(t, c.f.db.Raw("SELECT clock_timestamp()+interval '200 milliseconds'").Scan(&deadline).Error)
			require.NoError(t, c.f.db.Model(&types.CareerInterviewRunRecord{}).Where("id=?", run.ID).Update("deadline_at", deadline).Error)
			lease.Binding.DeadlineAt = deadline
			ok, e := c.generation.ConsumeSend(context.Background(), lease.Binding, roadmapNow())
			require.NoError(t, e)
			require.True(t, ok)
			require.Eventually(t, func() bool {
				var now time.Time
				return c.f.db.Raw("SELECT clock_timestamp()").Scan(&now).Error == nil && !now.Before(deadline)
			}, 2*time.Second, 10*time.Millisecond)
			if stage == "continue" {
				ok, e = c.generation.ContinueSend(context.Background(), lease.Binding, roadmapNow())
			} else {
				ok, e = c.generation.Complete(context.Background(), types.CareerInterviewGenerationComplete{Binding: lease.Binding, RawOutput: igQuestion(t, lease.Input)}, roadmapNow())
			}
			require.NoError(t, e)
			require.False(t, ok)
			stored, e := c.generation.GetRun(c.ctx, run.ID)
			require.NoError(t, e)
			require.Equal(t, "unknown", stored.Status)
			require.Zero(t, recallCount(t, c.f.db, "career_interview_generation_outputs", "run_id=?", run.ID))
		})
	}
}
