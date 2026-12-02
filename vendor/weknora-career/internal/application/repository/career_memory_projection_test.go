package repository

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const projectionTestRecipient = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func projectionFixture(t *testing.T) (*matchFixture, interfaces.CareerMemoryRepository, interfaces.CareerMemoryProjectionRepository, context.Context, *types.CareerMemoryView) {
	t.Helper()
	f, memories, ctx := memoryPG(t)
	v, e := memories.Create(ctx, memoryCreate())
	require.NoError(t, e)
	v, e = memories.Confirm(ctx, v.ID, memoryUsageConfirm(t, f.db, v.Revision))
	require.NoError(t, e)
	projectionAllow(t, f.db, ctx)
	return f, memories, NewCareerMemoryProjectionRepository(f.db), ctx, v
}
func projectionAllow(t *testing.T, db *gorm.DB, ctx context.Context) {
	t.Helper()
	prefs := NewCareerPreferencesRepository(db)
	v, e := prefs.Get(ctx)
	require.NoError(t, e)
	if v.Preferences.Revision == 0 {
		_, e = prefs.Put(ctx, types.CareerPreferenceWrite{CareerPreferenceFields: types.CareerPreferenceFields{AllowModelTransmission: true, DailyModelCallLimit: 20}})
		require.NoError(t, e)
	}
}
func projectionPrepare(t *testing.T, db *gorm.DB, memory *types.CareerMemoryView) types.CareerProjectionPrepare {
	t.Helper()
	var until time.Time
	require.NoError(t, db.Raw("SELECT clock_timestamp()+interval '1 hour'").Scan(&until).Error)
	return types.CareerProjectionPrepare{MemoryID: memory.ID, ExpectedRevision: memory.Revision, Purpose: "interview_practice", UseUntil: until, RecipientDigest: projectionTestRecipient, Destination: "http://127.0.0.1:18105"}
}
func projectionGrant(t *testing.T, db *gorm.DB, r interfaces.CareerMemoryProjectionRepository, ctx context.Context, memory *types.CareerMemoryView) (*types.CareerMemoryProjection, types.CareerProjectionConfirm) {
	t.Helper()
	projectionAllow(t, db, ctx)
	intent, e := r.Prepare(ctx, projectionPrepare(t, db, memory))
	require.NoError(t, e)
	require.Equal(t, memory.Content, intent.Content)
	confirm := types.CareerProjectionConfirm{IntentID: intent.ID, RequestKey: roadmapKey(), RecipientDigest: projectionTestRecipient, ExplicitConfirm: true}
	row, e := r.Confirm(ctx, confirm)
	require.NoError(t, e)
	return row, confirm
}
func projectionDue(t *testing.T, db *gorm.DB, id string) {
	t.Helper()
	// Scheduler fault injection in an isolated schema, not a real remote or timing acceptance claim.
	require.NoError(t, db.Model(&types.CareerMemoryProjection{}).Where("id=?", id).Update("next_check_at", gorm.Expr("clock_timestamp()")).Error)
}
func projectionRow(t *testing.T, db *gorm.DB, id string) types.CareerMemoryProjection {
	t.Helper()
	var out types.CareerMemoryProjection
	require.NoError(t, db.Take(&out, "id=?", id).Error)
	return out
}

func TestCareerProjectionPostgresSeparateConsentAndOneSend(t *testing.T) {
	f, _, r, ctx, memory := projectionFixture(t)
	input := projectionPrepare(t, f.db, memory)
	for _, change := range []func(*types.CareerProjectionPrepare){func(v *types.CareerProjectionPrepare) { v.Purpose = "all" }, func(v *types.CareerProjectionPrepare) { v.Destination = "http://example.invalid" }, func(v *types.CareerProjectionPrepare) { v.RecipientDigest = "untrusted" }} {
		bad := input
		change(&bad)
		_, e := r.Prepare(ctx, bad)
		require.ErrorIs(t, e, types.ErrCareerProjectionInvalid)
	}
	intent, e := r.Prepare(ctx, input)
	require.NoError(t, e)
	confirm := types.CareerProjectionConfirm{IntentID: intent.ID, RequestKey: roadmapKey(), RecipientDigest: projectionTestRecipient}
	_, e = r.Confirm(ctx, confirm)
	require.ErrorIs(t, e, types.ErrCareerProjectionInvalid)
	confirm.ExplicitConfirm = true
	row, e := r.Confirm(ctx, confirm)
	require.NoError(t, e)
	again, e := r.Confirm(ctx, confirm)
	require.NoError(t, e)
	require.Equal(t, row.ID, again.ID)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = r.Confirm(other, confirm)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, e = r.Revoke(other, row.ID)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	_, e = r.Claim(ctx)
	require.ErrorIs(t, e, types.ErrCareerForbidden)
	lease, e := r.Claim(context.Background())
	require.NoError(t, e)
	require.NotNil(t, lease)
	work, e := r.Work(context.Background(), *lease, projectionTestRecipient)
	require.NoError(t, e)
	require.Equal(t, row.ID, work.ID)
	require.Error(t, f.db.Model(&types.CareerMemoryProjection{}).Where("id=?", row.ID).Updates(map[string]any{"send_started_at": gorm.Expr("clock_timestamp()"), "send_token": lease.Token}).Error, "database backstop also rejects a send without the current reservation")
	content, e := r.ConsumeWrite(context.Background(), *lease, projectionTestRecipient)
	require.NoError(t, e)
	require.Equal(t, memory.Content, content.Content)
	content, e = r.ConsumeWrite(context.Background(), *lease, projectionTestRecipient)
	require.NoError(t, e)
	require.Nil(t, content)
	require.NoError(t, r.Complete(context.Background(), *lease, types.CareerProjectionObservation{Matching: true}, true))
	resolved, e := r.Resolve(ctx, row.ID, "interview_practice", projectionTestRecipient)
	require.NoError(t, e)
	require.Equal(t, memory.Content, resolved.Content)
	_, e = r.Resolve(ctx, row.ID, "learning_plan", projectionTestRecipient)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	b, e := json.Marshal(work)
	require.NoError(t, e)
	require.JSONEq(t, `{}`, string(b), "storage/worker identities are not an HTTP DTO")
	b, e = json.Marshal(lease)
	require.NoError(t, e)
	require.JSONEq(t, `{}`, string(b))
	nextIntent, e := r.Prepare(ctx, input)
	require.NoError(t, e)
	nextConfirm := types.CareerProjectionConfirm{IntentID: nextIntent.ID, RequestKey: roadmapKey(), RecipientDigest: projectionTestRecipient, ExplicitConfirm: true}
	_, e = r.Confirm(ctx, nextConfirm)
	require.ErrorIs(t, e, types.ErrCareerConflict, "one live generation per memory and purpose")
	_, e = r.Resolve(ctx, row.ID, row.Purpose, strings.Repeat("b", 64))
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	require.NotNil(t, projectionRow(t, f.db, row.ID).RetiredAt)
	nextGeneration, e := r.Confirm(ctx, nextConfirm)
	require.NoError(t, e)
	require.NotEqual(t, row.ID, nextGeneration.ID)
}

func TestCareerProjectionPostgresRetirementAndLateAcknowledgement(t *testing.T) {
	f, _, r, ctx, memory := projectionFixture(t)
	row, confirm := projectionGrant(t, f.db, r, ctx, memory)
	lease, e := r.Claim(context.Background())
	require.NoError(t, e)
	_, e = r.ConsumeWrite(context.Background(), *lease, projectionTestRecipient)
	require.NoError(t, e)
	_, e = r.Revoke(ctx, row.ID)
	require.NoError(t, e)
	require.NoError(t, r.Complete(context.Background(), *lease, types.CareerProjectionObservation{AllAbsent: true}, false))
	state := projectionRow(t, f.db, row.ID)
	require.Equal(t, "observed_absent", state.CleanupState, "unknown remote write still needs repeated cleanup")
	require.NotNil(t, state.RetiredAt)
	_, e = r.Resolve(ctx, row.ID, row.Purpose, projectionTestRecipient)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	projectionDue(t, f.db, row.ID)
	observing, e := r.Claim(context.Background())
	require.NoError(t, e)
	require.NotNil(t, observing)
	// The old sender can settle its original write fact, never publish or unretire it.
	require.NoError(t, r.Complete(context.Background(), *lease, types.CareerProjectionObservation{Matching: true}, true))
	state = projectionRow(t, f.db, row.ID)
	require.NotNil(t, state.AcknowledgedAt)
	require.Nil(t, state.ReadyAt)
	require.Equal(t, "pending", state.CleanupState)
	require.NoError(t, r.Complete(context.Background(), *observing, types.CareerProjectionObservation{AllAbsent: true}, false))
	require.Equal(t, "observed_absent", projectionRow(t, f.db, row.ID).CleanupState, "this observation began before the late write was known settled")
	projectionDue(t, f.db, row.ID)
	cleanup, e := r.Claim(context.Background())
	require.NoError(t, e)
	require.NotNil(t, cleanup)
	content, e := r.ConsumeWrite(context.Background(), *cleanup, projectionTestRecipient)
	require.NoError(t, e)
	require.Nil(t, content)
	require.NoError(t, r.Complete(context.Background(), *cleanup, types.CareerProjectionObservation{AllAbsent: true}, false))
	require.Equal(t, "verified", projectionRow(t, f.db, row.ID).CleanupState)
	again, e := r.Confirm(ctx, confirm)
	require.NoError(t, e)
	require.NotNil(t, again.RetiredAt)
	require.NoError(t, r.Complete(context.Background(), *lease, types.CareerProjectionObservation{Matching: true}, true))
	require.NotNil(t, projectionRow(t, f.db, row.ID).RetiredAt)
}

func TestCareerProjectionPostgresCanonicalAndIdentityDeletionKeepOutbox(t *testing.T) {
	for _, operation := range []string{"edit", "delete", "member", "user", "tenant", "privacy_off"} {
		t.Run(operation, func(t *testing.T) {
			f, memories, r, ctx, memory := projectionFixture(t)
			row, _ := projectionGrant(t, f.db, r, ctx, memory)
			var expired projectionIntent
			require.NoError(t, f.db.Take(&expired, "id=?", row.IntentID).Error)
			// An abandoned preview fixture predating this test; no send/confirmation fact.
			expired.ID, expired.ConsumedAt, expired.RequestKey, expired.ProjectionID = uuid.NewString(), nil, nil, nil
			expired.CreatedAt, expired.ExpiresAt = row.CreatedAt.Add(-10*time.Minute), row.CreatedAt.Add(-5*time.Minute)
			require.NoError(t, f.db.Create(&expired).Error)
			switch operation {
			case "edit":
				edited, e := memories.Edit(ctx, memory.ID, types.CareerMemoryEdit{CareerMemoryContent: memory.CareerMemoryContent, ExpectedRevision: memory.Revision, RequestKey: roadmapKey(), Now: memory.UpdatedAt.Add(time.Second)})
				require.NoError(t, e)
				_, e = r.Prepare(ctx, projectionPrepare(t, f.db, edited))
				require.ErrorIs(t, e, types.ErrCareerConflict, "pending edited content cannot authorize a new projection")
			case "delete":
				_, e := memories.Delete(ctx, memory.ID, types.CareerMemoryDelete{ExpectedRevision: memory.Revision, RequestKey: roadmapKey()})
				require.NoError(t, e)
			case "member":
				require.NoError(t, f.db.Exec("DELETE FROM tenant_members WHERE tenant_id=11 AND user_id='alice'").Error)
			case "user":
				require.NoError(t, f.db.Exec("DELETE FROM users WHERE id='alice'").Error)
			case "tenant":
				require.NoError(t, f.db.Exec("DELETE FROM tenants WHERE id=11").Error)
			case "privacy_off":
				_, e := NewCareerPreferencesRepository(f.db).Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: 1, CareerPreferenceFields: types.CareerPreferenceFields{AllowModelTransmission: false, DailyModelCallLimit: 20}})
				require.NoError(t, e)
			}
			retired := projectionRow(t, f.db, row.ID)
			require.NotNil(t, retired.RetiredAt)
			require.Equal(t, "pending", retired.CleanupState)
			lease, e := r.Claim(context.Background())
			require.NoError(t, e)
			var previews int64
			require.NoError(t, f.db.Model(&projectionIntent{}).Where("id=?", expired.ID).Count(&previews).Error)
			require.Zero(t, previews, "expired unused previews are purged even after identity deletion")
			require.NoError(t, f.db.Model(&projectionIntent{}).Where("id=?", row.IntentID).Count(&previews).Error)
			require.EqualValues(t, 1, previews, "consumed consent remains available to cleanup")
			work, e := r.Work(context.Background(), *lease, projectionTestRecipient)
			require.NoError(t, e)
			require.NotNil(t, work.RetiredAt, "cleanup does not need a now-deleted identity to read content")
			require.NoError(t, r.Complete(context.Background(), *lease, types.CareerProjectionObservation{AllAbsent: true}, false))
			require.Equal(t, "verified", projectionRow(t, f.db, row.ID).CleanupState)
		})
	}
}

func TestCareerProjectionPostgresLinkedSourceChangesAndDeletion(t *testing.T) {
	for _, erase := range []bool{false, true} {
		t.Run(map[bool]string{false: "revision", true: "original_delete"}[erase], func(t *testing.T) {
			f, memories, ctx := memoryPG(t)
			_, command := f.pair(t, ctx)
			report, e := f.matches.Create(ctx, command)
			require.NoError(t, e)
			create := memoryCreate()
			create.SourceRefs = []types.CareerMemorySourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: int64(report.Revision), RequirementID: report.Assessments[0].RequirementID}}
			memory, e := memories.Create(ctx, create)
			require.NoError(t, e)
			memory, e = memories.Confirm(ctx, memory.ID, memoryUsageConfirm(t, f.db, memory.Revision))
			require.NoError(t, e)
			r := NewCareerMemoryProjectionRepository(f.db)
			row, _ := projectionGrant(t, f.db, r, ctx, memory)
			lease, e := r.Claim(context.Background())
			require.NoError(t, e)
			body, e := r.ConsumeWrite(context.Background(), *lease, projectionTestRecipient)
			require.NoError(t, e)
			require.Equal(t, memory.Content, body.Content, "linked source authorization also works in a trusted worker context")
			require.NoError(t, r.Complete(context.Background(), *lease, types.CareerProjectionObservation{Matching: true}, true))
			if erase {
				require.NoError(t, f.source.Delete(ctx, "resume", report.Basis.Resume.Source.DocumentID, 1))
			} else {
				_, e = f.matches.Review(ctx, report.ID, report.Revision, report.CareerMatchContent)
				require.NoError(t, e)
			}
			_, e = r.Resolve(ctx, row.ID, row.Purpose, projectionTestRecipient)
			require.ErrorIs(t, e, types.ErrCareerNotFound)
			require.NotNil(t, projectionRow(t, f.db, row.ID).RetiredAt)
		})
	}
}

func TestCareerProjectionPostgresGuardsExpiryAndRollback(t *testing.T) {
	f, memories, ctx := memoryPG(t)
	careerRepositoryMigration(t, f.db, "000169_career_memory_usage_policy.down.sql")
	down, e := os.ReadFile("../../../migrations/versioned/000166_career_memory_projections.down.sql")
	require.NoError(t, e)
	careerRepositoryMigration(t, f.db, "000168_career_interview_recall_context.down.sql")
	careerRepositoryMigration(t, f.db, "000167_career_memory_recall.down.sql")
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	careerRepositoryMigration(t, f.db, "000166_career_memory_projections.up.sql")
	careerRepositoryMigration(t, f.db, "000167_career_memory_recall.up.sql")
	careerRepositoryMigration(t, f.db, "000168_career_interview_recall_context.up.sql")
	careerRepositoryMigration(t, f.db, "000169_career_memory_usage_policy.up.sql")
	memory, e := memories.Create(ctx, memoryCreate())
	require.NoError(t, e)
	memory, e = memories.Confirm(ctx, memory.ID, memoryUsageConfirm(t, f.db, memory.Revision))
	require.NoError(t, e)
	projectionAllow(t, f.db, ctx)
	r := NewCareerMemoryProjectionRepository(f.db)
	input := projectionPrepare(t, f.db, memory)
	require.NoError(t, f.db.Raw("SELECT clock_timestamp()+interval '1 second'").Scan(&input.UseUntil).Error)
	intent, e := r.Prepare(ctx, input)
	require.NoError(t, e)
	row, e := r.Confirm(ctx, types.CareerProjectionConfirm{IntentID: intent.ID, ExplicitConfirm: true, RequestKey: roadmapKey(), RecipientDigest: projectionTestRecipient})
	require.NoError(t, e)
	require.Error(t, f.db.Model(&types.CareerMemoryProjection{}).Where("id=?", row.ID).Update("body_sha256", strings.Repeat("b", 64)).Error)
	require.Error(t, f.db.Delete(&types.CareerMemoryProjection{}, "id=?", row.ID).Error)
	require.Error(t, f.db.Model(&projectionIntent{}).Where("id=?", intent.ID).Update("request_key", roadmapKey()).Error)
	otherInput := projectionPrepare(t, f.db, memory)
	otherInput.Purpose = "learning_plan"
	otherIntent, e := r.Prepare(ctx, otherInput)
	require.NoError(t, e)
	bad := *row
	bad.ID, bad.IntentID, bad.RequestKey, bad.Purpose, bad.UseUntil = uuid.NewString(), otherIntent.ID, roadmapKey(), otherInput.Purpose, otherInput.UseUntil
	require.ErrorContains(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Create(&bad).Error }), "projection requires exact consumed consent")
	require.Error(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	require.Eventually(t, func() bool {
		var now time.Time
		return f.db.Raw("SELECT clock_timestamp()").Scan(&now).Error == nil && !now.Before(input.UseUntil)
	}, 4*time.Second, 30*time.Millisecond)
	lease, e := r.Claim(context.Background())
	require.NoError(t, e)
	work, e := r.Work(context.Background(), *lease, projectionTestRecipient)
	require.NoError(t, e)
	require.NotNil(t, work.RetiredAt)
	require.False(t, f.db.Migrator().HasColumn(&types.CareerMemoryProjection{}, "content"))
	require.False(t, f.db.Migrator().HasColumn(&projectionIntent{}, "content"))
}

func TestCareerProjectionPostgresBudgetAndPrivacy(t *testing.T) {
	f, _, r, ctx, memory := projectionFixture(t)
	prefs := NewCareerPreferencesRepository(f.db)
	_, e := prefs.Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: 1, CareerPreferenceFields: types.CareerPreferenceFields{AllowModelTransmission: true, DailyModelCallLimit: 0}})
	require.NoError(t, e)
	row, _ := projectionGrant(t, f.db, r, ctx, memory)
	lease, e := r.Claim(context.Background())
	require.NoError(t, e)
	body, e := r.ConsumeWrite(context.Background(), *lease, projectionTestRecipient)
	require.NoError(t, e)
	require.Nil(t, body)
	state := projectionRow(t, f.db, row.ID)
	require.Nil(t, state.SendStartedAt)
	require.Equal(t, "capacity_limit", state.ErrorCode)
	usage, e := prefs.Get(ctx)
	require.NoError(t, e)
	require.Zero(t, usage.Usage.ReservedRequests)
	_, e = prefs.Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: 2, CareerPreferenceFields: types.CareerPreferenceFields{AllowModelTransmission: true, DailyModelCallLimit: 1}})
	require.NoError(t, e)
	projectionDue(t, f.db, row.ID)
	lease, e = r.Claim(context.Background())
	require.NoError(t, e)
	body, e = r.ConsumeWrite(context.Background(), *lease, projectionTestRecipient)
	require.NoError(t, e)
	require.NotNil(t, body)
	require.NoError(t, r.Complete(context.Background(), *lease, types.CareerProjectionObservation{Matching: true}, true))
	usage, e = prefs.Get(ctx)
	require.NoError(t, e)
	require.Equal(t, 1, usage.Usage.ReservedRequests)
	_, e = prefs.Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: 3, CareerPreferenceFields: types.CareerPreferenceFields{AllowModelTransmission: false, DailyModelCallLimit: 1}})
	require.NoError(t, e)
	require.NotNil(t, projectionRow(t, f.db, row.ID).RetiredAt)
	_, e = r.Resolve(ctx, row.ID, row.Purpose, projectionTestRecipient)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	lease, e = r.Claim(context.Background())
	require.NoError(t, e)
	require.NoError(t, r.Complete(context.Background(), *lease, types.CareerProjectionObservation{AllAbsent: true}, false))
	require.Equal(t, "verified", projectionRow(t, f.db, row.ID).CleanupState)
	usage, e = prefs.Get(ctx)
	require.NoError(t, e)
	require.Equal(t, 1, usage.Usage.ReservedRequests, "cleanup/withdrawal does not refund possible remote delivery")
	intent, e := r.Prepare(ctx, projectionPrepare(t, f.db, memory))
	require.NoError(t, e)
	_, e = r.Confirm(ctx, types.CareerProjectionConfirm{IntentID: intent.ID, ExplicitConfirm: true, RequestKey: roadmapKey(), RecipientDigest: projectionTestRecipient})
	require.ErrorIs(t, e, types.ErrCareerConflict, "independent consent does not override global sending privacy")
}

func TestCareerProjectionPostgresConcurrentConfirmationAndLeaseFence(t *testing.T) {
	f, _, r, ctx, memory := projectionFixture(t)
	second, e := gorm.Open(postgres.Open(f.dsn+" search_path="+f.schema), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, e)
	pool, e := second.DB()
	require.NoError(t, e)
	t.Cleanup(func() { _ = pool.Close() })
	other := NewCareerMemoryProjectionRepository(second)
	intent, e := r.Prepare(ctx, projectionPrepare(t, f.db, memory))
	require.NoError(t, e)
	confirm := types.CareerProjectionConfirm{IntentID: intent.ID, ExplicitConfirm: true, RequestKey: roadmapKey(), RecipientDigest: projectionTestRecipient}
	type answer struct {
		row *types.CareerMemoryProjection
		err error
	}
	results := make(chan answer, 2)
	for _, repo := range []interfaces.CareerMemoryProjectionRepository{r, other} {
		go func(repo interfaces.CareerMemoryProjectionRepository) {
			row, e := repo.Confirm(ctx, confirm)
			results <- answer{row, e}
		}(repo)
	}
	a, b := <-results, <-results
	require.NoError(t, a.err)
	require.NoError(t, b.err)
	require.Equal(t, a.row.ID, b.row.ID)
	type claim struct {
		lease *types.CareerProjectionLease
		err   error
	}
	claims := make(chan claim, 2)
	for _, repo := range []interfaces.CareerMemoryProjectionRepository{r, other} {
		go func(repo interfaces.CareerMemoryProjectionRepository) {
			lease, e := repo.Claim(context.Background())
			claims <- claim{lease, e}
		}(repo)
	}
	ca, cb := <-claims, <-claims
	require.NoError(t, ca.err)
	require.NoError(t, cb.err)
	lease := ca.lease
	if lease == nil {
		lease = cb.lease
		require.Nil(t, ca.lease)
	} else {
		require.Nil(t, cb.lease)
	}
	require.NotNil(t, lease)
	type consumed struct {
		body *types.CareerMemorySnapshot
		err  error
	}
	bodies := make(chan consumed, 2)
	for _, repo := range []interfaces.CareerMemoryProjectionRepository{r, other} {
		go func(repo interfaces.CareerMemoryProjectionRepository) {
			body, e := repo.ConsumeWrite(context.Background(), *lease, projectionTestRecipient)
			bodies <- consumed{body, e}
		}(repo)
	}
	ba, bb := <-bodies, <-bodies
	require.NoError(t, ba.err)
	require.NoError(t, bb.err)
	require.NotEqual(t, ba.body == nil, bb.body == nil, "only one concurrent sender receives the authorized body")
	// Inject an expired lease; this is a storage-fence test, not a process-crash acceptance claim.
	require.NoError(t, f.db.Model(&types.CareerMemoryProjection{}).Where("id=?", a.row.ID).Updates(map[string]any{"lease_until": gorm.Expr("statement_timestamp()-interval '1 second'")}).Error)
	newLease, e := other.Claim(context.Background())
	require.NoError(t, e)
	require.NotNil(t, newLease)
	require.NotEqual(t, lease.Token, newLease.Token)
	require.NoError(t, r.Complete(context.Background(), *lease, types.CareerProjectionObservation{Matching: true}, true))
	require.Nil(t, projectionRow(t, f.db, a.row.ID).ReadyAt, "late completion under an old lease cannot publish")
	_, e = r.Resolve(ctx, a.row.ID, "interview_practice", projectionTestRecipient)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	body, e := other.ConsumeWrite(context.Background(), *newLease, projectionTestRecipient)
	require.NoError(t, e)
	require.Nil(t, body, "lease reclaim must observe, never resend the body")
	require.NoError(t, other.Complete(context.Background(), *newLease, types.CareerProjectionObservation{Matching: true}, false))
	body, e = r.Resolve(ctx, a.row.ID, "interview_practice", projectionTestRecipient)
	require.NoError(t, e)
	require.Equal(t, memory.Content, body.Content)
}
