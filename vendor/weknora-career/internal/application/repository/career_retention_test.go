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

func retentionAgeFixture(t *testing.T, db *gorm.DB, id string, hours int) {
	t.Helper()
	// Isolated fixture metadata only: this is not a claim of waiting a real day
	// and does not shorten the production one-day minimum or alter a DB clock.
	require.NoError(t, db.Exec("UPDATE career_documents SET updated_at=clock_timestamp()-(?*interval '1 hour') WHERE id=?", hours, id).Error)
}

func retentionActivate(t *testing.T, r interfaces.CareerRetentionRepository, ctx context.Context, revision int64, resume, job int) (*types.CareerRetentionPreview, types.CareerRetentionConfirm, *types.CareerRetentionConfirmation) {
	t.Helper()
	preview, err := r.Preview(ctx, types.CareerRetentionSettingsWrite{ExpectedRevision: revision, CareerRetentionFields: types.CareerRetentionFields{ResumeDays: resume, JobDays: job}})
	require.NoError(t, err)
	input := types.CareerRetentionConfirm{ExpectedDigest: preview.Digest, RequestKey: roadmapKey(), ExplicitAutomaticCascadeConsent: true, ActivationAllowed: true}
	confirmed, err := r.Confirm(ctx, preview.ID, input)
	require.NoError(t, err)
	return preview, input, confirmed
}

func TestCareerRetentionPostgresCASConsentAndOldReceiptCannotReenable(t *testing.T) {
	f := extractionPG(t)
	ctx := careerRepoContext(11, "alice")
	r := NewCareerRetentionRepository(f.db)
	page, err := r.Get(ctx)
	require.NoError(t, err)
	require.Zero(t, page.Policy.Revision)
	require.False(t, page.Policy.Enabled)
	require.Nil(t, page.Policy.CreatedAt)
	require.NotNil(t, page.Progress.Recent)
	source := f.resume(t, ctx)
	retentionAgeFixture(t, f.db, source.Document.ID, 25)
	preview, input, confirmed := retentionActivate(t, r, ctx, 0, 1, 0)
	require.Len(t, preview.Assets, 1)
	require.EqualValues(t, 1, confirmed.AppliedRevision)
	require.True(t, confirmed.Page.Policy.Enabled)
	require.False(t, f.db.Migrator().HasColumn(&careerRetentionPreviewRecord{}, "title"))
	require.False(t, f.db.Migrator().HasColumn(&careerRetentionPreviewRecord{}, "items"))
	require.False(t, f.db.Migrator().HasColumn(&careerRetentionPreviewRecord{}, "content"))
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, err = r.GetPreview(other, preview.ID)
		require.ErrorIs(t, err, types.ErrCareerNotFound)
		_, err = r.Confirm(other, preview.ID, input)
		require.ErrorIs(t, err, types.ErrCareerNotFound)
		own, err := r.Get(other)
		require.NoError(t, err)
		require.Zero(t, own.Policy.Revision)
	}
	_, err = r.SetDisabled(ctx, types.CareerRetentionSettingsWrite{CareerRetentionFields: preview.CareerRetentionFields})
	require.ErrorIs(t, err, types.ErrCareerConflict)
	page, err = r.SetDisabled(ctx, types.CareerRetentionSettingsWrite{ExpectedRevision: 1, CareerRetentionFields: preview.CareerRetentionFields})
	require.NoError(t, err)
	require.False(t, page.Policy.Enabled)
	input.ActivationAllowed = false
	replayed, err := r.Confirm(ctx, preview.ID, input)
	require.NoError(t, err)
	require.EqualValues(t, 1, replayed.AppliedRevision)
	require.EqualValues(t, 2, replayed.Page.Policy.Revision)
	require.False(t, replayed.Page.Policy.Enabled)
	changed := input
	changed.RequestKey = roadmapKey()
	_, err = r.Confirm(ctx, preview.ID, changed)
	require.ErrorIs(t, err, types.ErrCareerConflict)
	deleted, err := r.Sweep(context.Background())
	require.NoError(t, err)
	require.False(t, deleted)
	_, err = f.source.Get(ctx, types.CareerResume, source.Document.ID)
	require.NoError(t, err)
	next, err := r.Preview(ctx, types.CareerRetentionSettingsWrite{ExpectedRevision: 2, CareerRetentionFields: preview.CareerRetentionFields})
	require.NoError(t, err)
	_, err = r.Confirm(ctx, next.ID, types.CareerRetentionConfirm{ExpectedDigest: next.Digest, RequestKey: roadmapKey(), ExplicitAutomaticCascadeConsent: true})
	require.ErrorIs(t, err, types.ErrCareerRetentionUnavailable)
	require.Error(t, f.db.Exec("DELETE FROM career_retention_previews WHERE id=?", preview.ID).Error)
	require.Error(t, f.db.Exec("DELETE FROM career_retention_policies WHERE tenant_id=11 AND subject_id='web_user:alice'").Error)
}

func TestCareerRetentionPostgresPreviewUsesFixedDBClockAndRejectsChangedGraph(t *testing.T) {
	f := extractionPG(t)
	ctx := careerRepoContext(11, "alice")
	r := NewCareerRetentionRepository(f.db)
	due := f.resume(t, ctx)
	retentionAgeFixture(t, f.db, due.Document.ID, 25)
	future := f.resume(t, ctx)
	retentionAgeFixture(t, f.db, future.Document.ID, -48)
	job, err := f.source.Write(ctx, careerSourceCommand(types.CareerJob))
	require.NoError(t, err)
	retentionAgeFixture(t, f.db, job.Document.ID, 72)
	var before, after time.Time
	require.NoError(t, f.db.Raw("SELECT clock_timestamp()").Scan(&before).Error)
	preview, err := r.Preview(ctx, types.CareerRetentionSettingsWrite{CareerRetentionFields: types.CareerRetentionFields{ResumeDays: 1}})
	require.NoError(t, err)
	require.NoError(t, f.db.Raw("SELECT clock_timestamp()").Scan(&after).Error)
	require.False(t, preview.CreatedAt.Before(before))
	require.False(t, preview.CreatedAt.After(after))
	require.Equal(t, 5*time.Minute, preview.ExpiresAt.Sub(preview.CreatedAt))
	require.Len(t, preview.Assets, 1)
	require.Equal(t, due.Document.ID, preview.Assets[0].Target.ID)
	require.Equal(t, 24*time.Hour, preview.Assets[0].DueAt.Sub(preview.Assets[0].LastUpdatedAt))
	again, err := r.GetPreview(ctx, preview.ID)
	require.NoError(t, err)
	require.Equal(t, preview.Digest, again.Digest)
	// A new real extraction ledger belongs to the same immutable source and
	// changes the deletion graph without rewriting the preview metadata.
	_, err = f.repo.Create(ctx, f.command(due))
	require.NoError(t, err)
	_, err = r.GetPreview(ctx, preview.ID)
	require.ErrorIs(t, err, types.ErrCareerRetentionPreviewStale)
	_, err = r.Confirm(ctx, preview.ID, types.CareerRetentionConfirm{ExpectedDigest: preview.Digest, RequestKey: roadmapKey(), ExplicitAutomaticCascadeConsent: true, ActivationAllowed: true})
	require.ErrorIs(t, err, types.ErrCareerRetentionPreviewStale)
	page, err := r.Get(ctx)
	require.NoError(t, err)
	require.Zero(t, page.Policy.Revision)
}

func TestCareerRetentionPostgresInactiveOwnerErasureKeepsCleanupAndReplayFacts(t *testing.T) {
	f, memories, ctx := memoryPG(t)
	_, command := f.pair(t, ctx)
	report, err := f.matches.Create(ctx, command)
	require.NoError(t, err)
	create := memoryCreate()
	create.Content = "SYNTHETIC retention context only"
	create.SourceRefs = []types.CareerMemorySourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: int64(report.Revision), RequirementID: report.Assessments[0].RequirementID}}
	memory, err := memories.Create(ctx, create)
	require.NoError(t, err)
	memory, err = memories.Confirm(ctx, memory.ID, memoryUsageConfirm(t, f.db, memory.Revision))
	require.NoError(t, err)
	projections := NewCareerMemoryProjectionRepository(f.db)
	projection, _ := projectionGrant(t, f.db, projections, ctx, memory)
	lease, err := projections.Claim(context.Background())
	require.NoError(t, err)
	require.NotNil(t, lease)
	// Storage-only possible-delivery marker; there is no remote provider call.
	sent, err := projections.ConsumeWrite(context.Background(), *lease, projectionTestRecipient)
	require.NoError(t, err)
	require.NotNil(t, sent)
	var receipt types.CareerDocumentReceipt
	require.NoError(t, f.db.Where("document_id=?", report.Basis.Resume.Source.DocumentID).Take(&receipt).Error)
	manualReceipt := careerDeletionReceipt{TenantID: 11, SubjectID: "web_user:alice", RequestKey: roadmapKey(), Fingerprint: roadmapKey()}
	require.NoError(t, f.db.Create(&manualReceipt).Error)
	retentionAgeFixture(t, f.db, report.Basis.Resume.Source.DocumentID, 25)
	r := NewCareerRetentionRepository(f.db)
	preview, _, _ := retentionActivate(t, r, ctx, 0, 1, 0)
	require.Len(t, preview.Assets, 1)
	require.True(t, preview.Assets[0].DeliveryMayHaveOccurred)
	require.NoError(t, f.db.Exec("UPDATE users SET is_active=false,updated_at=clock_timestamp() WHERE id='alice'").Error)
	_, err = r.Get(ctx)
	require.ErrorIs(t, err, types.ErrCareerForbidden)
	deleted, err := r.Sweep(context.Background())
	require.NoError(t, err)
	require.True(t, deleted)
	require.Zero(t, contextCount(t, f.db, "career_documents", "id=?", report.Basis.Resume.Source.DocumentID))
	memoryAssertAbsent(t, f.db, memory.ID)
	remaining := projectionRow(t, f.db, projection.ID)
	require.NotNil(t, remaining.RetiredAt)
	require.NotEqual(t, "verified", remaining.CleanupState)
	require.EqualValues(t, 1, contextCount(t, f.db, "career_model_request_reservations", "operation='openviking_projection' AND run_id=?", projection.ID))
	require.EqualValues(t, 1, contextCount(t, f.db, "career_deletion_receipts", "request_key=?", manualReceipt.RequestKey))
	var tombstone types.CareerDocumentReceipt
	require.NoError(t, f.db.Where("request_key=? AND tenant_id=11 AND subject_id='web_user:alice'", receipt.RequestKey).Take(&tombstone).Error)
	require.True(t, tombstone.Deleted)
	require.Nil(t, tombstone.DocumentID)
	require.Empty(t, tombstone.Fingerprint)
	require.NoError(t, f.db.Exec("UPDATE users SET is_active=true,updated_at=clock_timestamp() WHERE id='alice'").Error)
	page, err := r.Get(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 1, page.Progress.DeletedSources)
	require.EqualValues(t, 1, page.Progress.PendingProjectionCleanup)
	require.Len(t, page.Progress.Recent, 1)
	require.True(t, page.Progress.Recent[0].DeliveryMayHaveOccurred)
	data, err := json.Marshal(page)
	require.NoError(t, err)
	require.NotContains(t, string(data), report.Basis.Resume.Source.DocumentID)
	require.NotContains(t, string(data), create.Content)
	replay := careerSourceCommand(types.CareerResume)
	replay.RequestKey = receipt.RequestKey
	_, err = f.source.Write(ctx, replay)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
}

func TestCareerRetentionPostgresDisableSerializesBeforeAutomaticDeletion(t *testing.T) {
	f := extractionPG(t)
	ctx := careerRepoContext(11, "alice")
	doc := f.resume(t, ctx)
	retentionAgeFixture(t, f.db, doc.Document.ID, 25)
	r := NewCareerRetentionRepository(f.db)
	retentionActivate(t, r, ctx, 0, 1, 0)
	peer := structureParallel(t, &structureFixture{extractionFixture: f})
	disabler := &careerRetentionRepository{db: peer}
	locked, release, finished := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		finished <- disabler.owned(ctx, func(tx *gorm.DB, scope types.CareerScope) error {
			policy, err := retentionPolicy(tx, scope)
			if err != nil {
				return err
			}
			close(locked)
			<-release
			now, err := retentionNow(tx)
			if err != nil {
				return err
			}
			return retentionSavePolicy(tx, scope, policy, types.CareerRetentionFields{ResumeDays: 1}, false, now)
		})
	}()
	select {
	case <-locked:
	case <-time.After(3 * time.Second):
		t.Fatal("disable transaction did not acquire owner lock")
	}
	deleted, err := r.Sweep(context.Background())
	close(release)
	require.NoError(t, err)
	require.False(t, deleted)
	require.NoError(t, <-finished)
	deleted, err = r.Sweep(context.Background())
	require.NoError(t, err)
	require.False(t, deleted)
	page, err := r.Get(ctx)
	require.NoError(t, err)
	require.False(t, page.Policy.Enabled)
	require.EqualValues(t, 2, page.Policy.Revision)
	_, err = f.source.Get(ctx, types.CareerResume, doc.Document.ID)
	require.NoError(t, err)
}

func TestCareerRetentionPostgresFailureRollsBackDeletionAndReportsOnlySafeCode(t *testing.T) {
	f := extractionPG(t)
	ctx := careerRepoContext(11, "alice")
	command := careerSourceCommand(types.CareerResume)
	doc, err := f.source.Write(ctx, command)
	require.NoError(t, err)
	retentionAgeFixture(t, f.db, doc.Document.ID, 25)
	r := NewCareerRetentionRepository(f.db)
	retentionActivate(t, r, ctx, 0, 1, 0)
	require.NoError(t, f.db.Exec("ALTER TABLE career_retention_events ADD CONSTRAINT synthetic_retention_event_failure CHECK(false) NOT VALID").Error)
	deleted, err := r.Sweep(context.Background())
	require.ErrorIs(t, err, types.ErrCareerRetentionUnavailable)
	require.False(t, deleted)
	_, err = f.source.Get(ctx, types.CareerResume, doc.Document.ID)
	require.NoError(t, err)
	replayed, err := f.source.Write(ctx, command)
	require.NoError(t, err)
	require.Equal(t, doc.Document.ID, replayed.Document.ID)
	page, err := r.Get(ctx)
	require.NoError(t, err)
	require.Zero(t, page.Progress.DeletedSources)
	require.Equal(t, "cleanup_failed", page.Progress.LastSafeCode)
	require.Empty(t, page.Progress.Recent)
	require.NoError(t, f.db.Exec("ALTER TABLE career_retention_events DROP CONSTRAINT synthetic_retention_event_failure").Error)
	deleted, err = r.Sweep(context.Background())
	require.NoError(t, err)
	require.True(t, deleted)
	page, err = r.Get(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 1, page.Progress.DeletedSources)
	require.Empty(t, page.Progress.LastSafeCode)
}

func TestCareerRetentionPostgresExpiredPreviewPurgeAndLiveCapacity(t *testing.T) {
	f := extractionPG(t)
	ctx := careerRepoContext(11, "alice")
	r := NewCareerRetentionRepository(f.db)
	_, err := r.Get(ctx)
	require.NoError(t, err)
	var now time.Time
	require.NoError(t, f.db.Raw("SELECT clock_timestamp()").Scan(&now).Error)
	old := careerRetentionPreviewRecord{ID: uuid.NewString(), TenantID: 11, SubjectID: "web_user:alice", Scope: types.CareerRetentionScope, ResumeDays: 1, Digest: roadmapKey(), CreatedAt: now.Add(-10 * time.Minute), ExpiresAt: now.Add(-5 * time.Minute)}
	require.NoError(t, f.db.Create(&old).Error)
	_, err = r.GetPreview(ctx, old.ID)
	require.ErrorIs(t, err, types.ErrCareerRetentionPreviewStale)
	require.ErrorIs(t, r.PurgeExpiredPreviews(ctx), types.ErrCareerForbidden)
	require.NoError(t, r.PurgeExpiredPreviews(context.Background()))
	require.Zero(t, contextCount(t, f.db, "career_retention_previews", "id=?", old.ID))
	for range retentionPreviewLimit {
		_, err = r.Preview(ctx, types.CareerRetentionSettingsWrite{CareerRetentionFields: types.CareerRetentionFields{ResumeDays: 1}})
		require.NoError(t, err)
	}
	_, err = r.Preview(ctx, types.CareerRetentionSettingsWrite{CareerRetentionFields: types.CareerRetentionFields{ResumeDays: 1}})
	require.ErrorIs(t, err, types.ErrCareerRetentionLimit)
}

func TestCareerRetentionPostgresDisplayBoundKeepsCumulativeAndAuthorization(t *testing.T) {
	f := extractionPG(t)
	ctx := careerRepoContext(11, "alice")
	doc := f.resume(t, ctx)
	retentionAgeFixture(t, f.db, doc.Document.ID, 25)
	r := NewCareerRetentionRepository(f.db)
	preview, _, _ := retentionActivate(t, r, ctx, 0, 1, 0)
	// Bounded display-history fixture, not evidence of 100 real erasures.
	require.NoError(t, f.db.Exec(`INSERT INTO career_retention_events(id,tenant_id,subject_id,kind,root_hash,policy_revision,deleted_at,impact_counts,delivery_may_have_occurred)
 SELECT gen_random_uuid(),11,'web_user:alice','resume',encode(sha256(convert_to(i::text,'UTF8')),'hex'),1,clock_timestamp(),'{}'::jsonb,false FROM generate_series(1,100) i`).Error)
	require.NoError(t, f.db.Exec("UPDATE career_retention_policies SET deleted_sources=100,last_run_at=clock_timestamp() WHERE tenant_id=11 AND subject_id='web_user:alice'").Error)
	deleted, err := r.Sweep(context.Background())
	require.NoError(t, err)
	require.True(t, deleted)
	page, err := r.Get(ctx)
	require.NoError(t, err)
	require.Len(t, page.Progress.Recent, 100)
	require.EqualValues(t, 101, page.Progress.DeletedSources)
	require.EqualValues(t, 100, contextCount(t, f.db, "career_retention_events", "tenant_id=11 AND subject_id='web_user:alice'"))
	require.EqualValues(t, 1, contextCount(t, f.db, "career_retention_previews", "id=? AND consumed_at IS NOT NULL", preview.ID))
}

func TestCareerRetentionPostgresFailedRootDoesNotStarveOtherDueSources(t *testing.T) {
	f := extractionPG(t)
	ctx := careerRepoContext(11, "alice")
	first, second := f.resume(t, ctx), f.resume(t, ctx)
	scope := types.CareerScope{TenantID: 11, SubjectID: "web_user:alice"}
	if retentionRootHash(scope, *first.Document) > retentionRootHash(scope, *second.Document) {
		first, second = second, first
	}
	retentionAgeFixture(t, f.db, first.Document.ID, 49)
	retentionAgeFixture(t, f.db, second.Document.ID, 25)
	r := NewCareerRetentionRepository(f.db)
	retentionActivate(t, r, ctx, 0, 1, 0)
	badHash := retentionRootHash(scope, *first.Document)
	// A deterministic per-root storage failure occurs after DELETE, requiring
	// rollback rather than dropping the failed root or counting it as success.
	require.NoError(t, f.db.Exec("ALTER TABLE career_retention_events ADD CONSTRAINT synthetic_retention_one_root_failure CHECK(root_hash<>'"+badHash+"') NOT VALID").Error)
	deleted, err := r.Sweep(context.Background())
	require.ErrorIs(t, err, types.ErrCareerRetentionUnavailable)
	require.False(t, deleted)
	page, err := r.Get(ctx)
	require.NoError(t, err)
	require.Zero(t, page.Progress.DeletedSources)
	var policy careerRetentionPolicyRecord
	require.NoError(t, f.db.Where("tenant_id=11 AND subject_id='web_user:alice'").Take(&policy).Error)
	require.Equal(t, badHash, policy.ScanCursor)
	deleted, err = r.Sweep(context.Background())
	require.NoError(t, err)
	require.True(t, deleted)
	_, err = f.source.Get(ctx, types.CareerResume, first.Document.ID)
	require.NoError(t, err, "failed source must not be erased as a shortcut")
	_, err = f.source.Get(ctx, types.CareerResume, second.Document.ID)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	page, err = r.Get(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 1, page.Progress.DeletedSources)
	// The ring wraps: the blocked root remains scheduled for a bounded retry.
	deleted, err = r.Sweep(context.Background())
	require.ErrorIs(t, err, types.ErrCareerRetentionUnavailable)
	require.False(t, deleted)
}

func retentionDeadlineConnection(t *testing.T, f *extractionFixture, name string) *gorm.DB {
	t.Helper()
	// Cancellation may discard a connection; set search_path in the DSN so a
	// replacement cannot accidentally query the fixture database's public schema.
	db, err := gorm.Open(postgres.Open(f.dsn+" search_path="+f.schema+" application_name="+name), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

func TestCareerRetentionPostgresInternalDeadlineReportsProgressButParentCancelDoesNot(t *testing.T) {
	for _, parentCancel := range []bool{false, true} {
		t.Run(map[bool]string{false: "internal_operation_deadline", true: "parent_cancellation"}[parentCancel], func(t *testing.T) {
			f := extractionPG(t)
			alice, bob := careerRepoContext(11, "alice"), careerRepoContext(11, "bob")
			a, b := f.resume(t, alice), f.resume(t, bob)
			retentionAgeFixture(t, f.db, a.Document.ID, 25)
			retentionAgeFixture(t, f.db, b.Document.ID, 25)
			base := NewCareerRetentionRepository(f.db)
			retentionActivate(t, base, alice, 0, 1, 0)
			retentionActivate(t, base, bob, 0, 1, 0)
			require.NoError(t, f.db.Exec(`CREATE FUNCTION synthetic_retention_slow_event() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.subject_id='web_user:alice' THEN PERFORM pg_sleep(6);END IF;RETURN NEW;END $$;
 CREATE TRIGGER synthetic_retention_slow_event BEFORE INSERT ON career_retention_events FOR EACH ROW EXECUTE FUNCTION synthetic_retention_slow_event();`).Error)
			name := "retention_deadline_" + strings.ReplaceAll(uuid.NewString(), "-", "")
			worker := NewCareerRetentionRepository(retentionDeadlineConnection(t, f, name))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if parentCancel {
				result := make(chan error, 1)
				go func() { _, err := worker.Sweep(ctx); result <- err }()
				require.Eventually(t, func() bool {
					var sleeping int64
					err := f.db.Raw("SELECT count(*) FROM pg_stat_activity WHERE application_name=? AND wait_event='PgSleep'", name).Scan(&sleeping).Error
					return err == nil && sleeping == 1
				}, 3*time.Second, 10*time.Millisecond)
				cancel()
				require.ErrorIs(t, <-result, context.Canceled)
			} else {
				deleted, err := worker.Sweep(ctx)
				require.False(t, deleted)
				require.ErrorIs(t, err, context.DeadlineExceeded)
				require.NoError(t, ctx.Err(), "only the worker's internal five-second budget expired")
			}
			page, err := base.Get(alice)
			require.NoError(t, err)
			require.Zero(t, page.Progress.DeletedSources)
			_, err = f.source.Get(alice, types.CareerResume, a.Document.ID)
			require.NoError(t, err, "cancelled DELETE must have rolled back")
			if parentCancel {
				require.Nil(t, page.Progress.LastRunAt)
				require.Empty(t, page.Progress.LastSafeCode)
				return
			}
			page, err = base.Get(alice)
			require.NoError(t, err)
			require.NotNil(t, page.Progress.LastRunAt)
			require.Equal(t, "cleanup_failed", page.Progress.LastSafeCode)
			deleted, err := worker.Sweep(context.Background())
			require.NoError(t, err)
			require.True(t, deleted, "failed owner must not starve another due owner")
			_, err = f.source.Get(bob, types.CareerResume, b.Document.ID)
			require.ErrorIs(t, err, types.ErrCareerNotFound)
		})
	}
}

func TestCareerRetentionPostgresMigrationGuardsAndWorkerContext(t *testing.T) {
	f := extractionPG(t)
	ctx := careerRepoContext(11, "alice")
	r := NewCareerRetentionRepository(f.db)
	_, err := r.Sweep(ctx)
	require.ErrorIs(t, err, types.ErrCareerForbidden)
	_, err = r.Sweep(nil)
	require.ErrorIs(t, err, types.ErrCareerForbidden)
	_, err = r.SetDisabled(ctx, types.CareerRetentionSettingsWrite{CareerRetentionFields: types.CareerRetentionFields{ResumeDays: 3651}})
	require.ErrorIs(t, err, types.ErrCareerRetentionInvalid)
	down, err := os.ReadFile("../../../migrations/versioned/000174_career_retention.down.sql")
	require.NoError(t, err)
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	careerRepositoryMigration(t, f.db, "000174_career_retention.up.sql")
	_, err = r.SetDisabled(ctx, types.CareerRetentionSettingsWrite{CareerRetentionFields: types.CareerRetentionFields{ResumeDays: 1}})
	require.NoError(t, err)
	require.Error(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	var policy careerRetentionPolicyRecord
	require.NoError(t, f.db.Where("tenant_id=11 AND subject_id='web_user:alice'").Take(&policy).Error)
	require.Error(t, f.db.Model(&policy).Updates(map[string]any{"enabled": true}).Error)
	require.Error(t, f.db.Model(&policy).Updates(map[string]any{"revision": 2, "enabled": true}).Error)
	_, err = r.Preview(ctx, types.CareerRetentionSettingsWrite{ExpectedRevision: -1})
	require.ErrorIs(t, err, types.ErrCareerRetentionInvalid)
	require.False(t, strings.Contains(err.Error(), "SELECT"))
}
