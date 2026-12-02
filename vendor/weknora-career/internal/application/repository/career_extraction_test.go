package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"sync"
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

type extractionFixture struct {
	db          *gorm.DB
	repo        interfaces.CareerExtractionRepository
	source      interfaces.CareerDocumentRepository
	schema, dsn string
	now         time.Time
}

func extractionPG(t *testing.T, legacy ...bool) *extractionFixture {
	t.Helper()
	dsn := os.Getenv("CAREER_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CAREER_TEST_POSTGRES_DSN unset; actual extraction PostgreSQL verification not run")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	schema := "career_extract_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, db.Exec(`CREATE SCHEMA "`+schema+`"`).Error)
	require.NoError(t, db.Exec(`SET search_path TO "`+schema+`"`).Error)
	t.Cleanup(func() { _ = db.Exec(`DROP SCHEMA "` + schema + `" CASCADE`).Error; _ = sqlDB.Close() })
	require.NoError(t, db.Exec(`CREATE TABLE tenants(id BIGINT PRIMARY KEY,status TEXT NOT NULL DEFAULT 'active',deleted_at TIMESTAMPTZ);
 CREATE TABLE users(id VARCHAR(36) PRIMARY KEY,tenant_id BIGINT NOT NULL DEFAULT 0,is_active BOOLEAN NOT NULL DEFAULT true,updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,deleted_at TIMESTAMPTZ);
 CREATE TABLE tenant_members(id BIGSERIAL PRIMARY KEY,user_id VARCHAR(36) NOT NULL,tenant_id BIGINT NOT NULL,status TEXT NOT NULL DEFAULT 'active',updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,deleted_at TIMESTAMPTZ);
 INSERT INTO tenants(id)VALUES(11),(12);INSERT INTO users(id,tenant_id)VALUES('alice',11),('bob',11),('joined',0);
 INSERT INTO tenant_members(user_id,tenant_id)VALUES('alice',11),('alice',12),('bob',11),('joined',11);`).Error)
	if careerLegacyFixture(legacy) {
		for _, name := range []string{"000136_career_private_sources", "000137_career_extractions", "000138_career_structures", "000149_career_native_private_policy", "000154_career_job_files"} {
			up, err := os.ReadFile("../../../migrations/versioned/" + name + ".up.sql")
			require.NoError(t, err)
			require.NoError(t, db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(up)).Error }))
		}
	} else {
		careerUpgradeTestSchema(t, db)
	}
	return &extractionFixture{db: db, repo: NewCareerExtractionRepository(db), source: NewCareerDocumentRepository(db), schema: schema, dsn: dsn, now: time.Now().UTC().Truncate(time.Microsecond)}
}
func extractionHash(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}
func (f *extractionFixture) resume(t *testing.T, ctx context.Context) *types.CareerDocumentMutation {
	t.Helper()
	created, err := f.source.Write(ctx, careerSourceCommand(types.CareerResume))
	require.NoError(t, err)
	return created
}
func (f *extractionFixture) command(source *types.CareerDocumentMutation) types.CareerExtractionCreate {
	return types.CareerExtractionCreate{DocumentKind: source.Document.Kind, DocumentID: source.Document.ID, VersionID: source.Version.ID, RequestKey: extractionHash(uuid.NewString()), Fingerprint: extractionHash(uuid.NewString()), ParserVersion: "career-private-docreader/v1", Now: f.now}
}
func extractionOutput() *types.CareerExtractionOutput {
	return &types.CareerExtractionOutput{Markdown: "证据 ABC", SourceBlocks: []types.CareerExtractionBlock{{Start: 0, End: 6, Locator: types.SourceLocator{Type: "pdf", Page: 1, Mapping: "exact"}}}, Metadata: map[string]string{"parser": "native-pdf", "coverage": "text_only"}}
}
func TestCareerExtractionPostgresLifecycle(t *testing.T) {
	f := extractionPG(t, true)
	alice := careerRepoContext(11, "alice")
	source := f.resume(t, alice)
	input := f.command(source)
	run, err := f.repo.Create(alice, input)
	require.NoError(t, err)
	require.Equal(t, types.CareerExtractionQueued, run.Status)
	require.Equal(t, source.Version.SHA256, run.SourceSHA256)
	require.Equal(t, input.Now.Add(5*time.Minute), run.DeadlineAt)
	require.Equal(t, 1, run.Attempt)
	replay, err := f.repo.Create(alice, input)
	require.NoError(t, err)
	require.Equal(t, run.ID, replay.ID)
	changed := input
	changed.Fingerprint = extractionHash("different")
	_, err = f.repo.Create(alice, changed)
	require.ErrorIs(t, err, types.ErrCareerConflict)
	_, err = f.repo.Create(alice, f.command(source))
	require.ErrorIs(t, err, types.ErrCareerConflict)
	_, err = f.repo.Output(alice, run.ID)
	require.ErrorIs(t, err, types.ErrCareerConflict)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, err = f.repo.Get(other, run.ID)
		require.ErrorIs(t, err, types.ErrCareerNotFound)
		_, err = f.repo.Output(other, run.ID)
		require.ErrorIs(t, err, types.ErrCareerNotFound)
		_, err = f.repo.Cancel(other, run.ID, f.now)
		require.ErrorIs(t, err, types.ErrCareerNotFound)
		_, _, err = f.repo.List(other, source.Document.ID, source.Version.ID, 20, 0)
		require.ErrorIs(t, err, types.ErrCareerNotFound)
		_, err = f.repo.Create(other, f.command(source))
		require.ErrorIs(t, err, types.ErrCareerNotFound)
	}
	rows, total, err := f.repo.List(alice, source.Document.ID, source.Version.ID, 20, 0)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.EqualValues(t, 1, total)
	ready, err := f.repo.Reconcile(context.Background(), f.now, 100)
	require.NoError(t, err)
	require.Len(t, ready, 1)
	require.Equal(t, 1, ready[0].EnqueueAttempts)
	ready, err = f.repo.Reconcile(context.Background(), f.now.Add(time.Second), 100)
	require.NoError(t, err)
	require.Empty(t, ready)
	ready, err = f.repo.Reconcile(context.Background(), f.now.Add(16*time.Second), 100)
	require.NoError(t, err)
	require.Len(t, ready, 1)
	require.Equal(t, 2, ready[0].EnqueueAttempts)
	lease, err := f.repo.Claim(context.Background(), run.ID, f.now.Add(17*time.Second))
	require.NoError(t, err)
	require.NotNil(t, lease)
	require.Equal(t, source.Version.ID, lease.Version.ID)
	require.Equal(t, []byte("synthetic private source"), lease.Content)
	duplicate, err := f.repo.Claim(context.Background(), run.ID, f.now.Add(17*time.Second))
	require.NoError(t, err)
	require.Nil(t, duplicate)
	valid, err := f.repo.CheckLease(context.Background(), run.ID, lease.Token, f.now.Add(18*time.Second))
	require.NoError(t, err)
	require.True(t, valid)
	committed, err := f.repo.Complete(context.Background(), run.ID, "wrong-token", types.CareerExtractionSucceeded, "", extractionOutput(), f.now.Add(18*time.Second))
	require.NoError(t, err)
	require.False(t, committed)
	committed, err = f.repo.Complete(context.Background(), run.ID, lease.Token, types.CareerExtractionSucceeded, "", extractionOutput(), f.now.Add(19*time.Second))
	require.NoError(t, err)
	require.True(t, committed)
	loaded, err := f.repo.Get(alice, run.ID)
	require.NoError(t, err)
	require.Equal(t, types.CareerExtractionSucceeded, loaded.Status)
	require.True(t, loaded.HasOutput)
	require.Len(t, loaded.Events, 3)
	output, err := f.repo.Output(alice, run.ID)
	require.NoError(t, err)
	require.Equal(t, extractionOutput().Markdown, output.Markdown)
	require.Positive(t, output.ByteSize)
	_, err = f.repo.Cancel(alice, run.ID, f.now.Add(20*time.Second))
	require.ErrorIs(t, err, types.ErrCareerConflict)
	committed, err = f.repo.Complete(context.Background(), run.ID, lease.Token, types.CareerExtractionFailed, "parser_failure", nil, f.now.Add(20*time.Second))
	require.NoError(t, err)
	require.False(t, committed)
	// Composite source deletion removes output and leaves only opaque replay tombstone.
	restoreCurrent1 := careerUpgradeTestSchema(t, f.db)
	require.NoError(t, f.source.Delete(alice, types.CareerResume, source.Document.ID, 1))
	restoreCurrent1() // Return to the deliberate historical migration schema.
	_, err = f.repo.Get(alice, run.ID)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	_, err = f.repo.Output(alice, run.ID)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	lease, err = f.repo.Claim(context.Background(), run.ID, f.now)
	require.NoError(t, err)
	require.Nil(t, lease)
	_, err = f.repo.Create(alice, input)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	var receipt types.CareerExtractionReceipt
	require.NoError(t, f.db.Where("request_key=?", input.RequestKey).Take(&receipt).Error)
	require.Nil(t, receipt.RunID)
	require.Empty(t, receipt.Fingerprint)
	var outputs int64
	require.NoError(t, f.db.Model(&types.CareerExtractionOutput{}).Count(&outputs).Error)
	require.Zero(t, outputs)
	for _, name := range []string{"000154_career_job_files.down.sql", "000149_career_native_private_policy.down.sql", "000138_career_structures.down.sql"} {
		careerRepositoryMigration(t, f.db, name)
	}
	down, err := os.ReadFile("../../../migrations/versioned/000137_career_extractions.down.sql")
	require.NoError(t, err)
	require.NoError(t, f.db.Exec(string(down)).Error)
	require.False(t, f.db.Migrator().HasTable(&types.CareerExtractionRun{}))
	up, err := os.ReadFile("../../../migrations/versioned/000137_career_extractions.up.sql")
	require.NoError(t, err)
	require.NoError(t, f.db.Exec(string(up)).Error)
	for _, name := range []string{"000138_career_structures.up.sql", "000149_career_native_private_policy.up.sql", "000154_career_job_files.up.sql"} {
		careerRepositoryMigration(t, f.db, name)
	}
}
func TestCareerExtractionCancelRetryTimeoutAndWorkerFences(t *testing.T) {
	f := extractionPG(t)
	ctx := careerRepoContext(11, "alice")
	source := f.resume(t, ctx)
	input := f.command(source)
	run, err := f.repo.Create(ctx, input)
	require.NoError(t, err)
	for _, bad := range []context.Context{ctx, types.WithCaller(context.Background(), types.Caller{}), types.WithTenantAPIKeyScope(context.Background(), types.TenantAPIKeyScope{FullAccess: true}), context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11))} {
		_, err = f.repo.Claim(bad, run.ID, f.now)
		require.ErrorIs(t, err, types.ErrCareerForbidden)
		_, err = f.repo.Complete(bad, run.ID, "token", types.CareerExtractionSucceeded, "", extractionOutput(), f.now)
		require.ErrorIs(t, err, types.ErrCareerForbidden)
		_, err = f.repo.CheckLease(bad, run.ID, "token", f.now)
		require.ErrorIs(t, err, types.ErrCareerForbidden)
		_, err = f.repo.Reconcile(bad, f.now, 100)
		require.ErrorIs(t, err, types.ErrCareerForbidden)
	}
	unknown, err := f.repo.Claim(context.Background(), "malformed", f.now)
	require.NoError(t, err)
	require.Nil(t, unknown)
	lease, err := f.repo.Claim(context.Background(), run.ID, f.now)
	require.NoError(t, err)
	cancelled, err := f.repo.Cancel(ctx, run.ID, f.now.Add(time.Second))
	require.NoError(t, err)
	require.Equal(t, types.CareerExtractionCancelled, cancelled.Status)
	again, err := f.repo.Cancel(ctx, run.ID, f.now.Add(2*time.Second))
	require.NoError(t, err)
	require.Len(t, again.Events, 3)
	committed, err := f.repo.Complete(context.Background(), run.ID, lease.Token, types.CareerExtractionSucceeded, "", extractionOutput(), f.now.Add(2*time.Second))
	require.NoError(t, err)
	require.False(t, committed)
	parent := run
	for attempt := 2; attempt <= 5; attempt++ {
		retry := f.command(source)
		retry.ParentRunID = parent.ID
		next, err := f.repo.Create(ctx, retry)
		require.NoError(t, err)
		require.Equal(t, attempt, next.Attempt)
		require.Equal(t, parent.ID, *next.ParentRunID)
		replay, err := f.repo.Create(ctx, retry)
		require.NoError(t, err)
		require.Equal(t, next.ID, replay.ID)
		duplicate := f.command(source)
		duplicate.ParentRunID = parent.ID
		_, err = f.repo.Create(ctx, duplicate)
		require.ErrorIs(t, err, types.ErrCareerConflict)
		_, err = f.repo.Cancel(ctx, next.ID, f.now.Add(time.Second))
		require.NoError(t, err)
		parent = next
	}
	exhausted := f.command(source)
	exhausted.ParentRunID = parent.ID
	_, err = f.repo.Create(ctx, exhausted)
	require.ErrorIs(t, err, types.ErrCareerConflict)
	// A second source exercises worker loss, queue loss and permanent-error retry denial.
	source2 := f.resume(t, ctx)
	input2 := f.command(source2)
	queued, err := f.repo.Create(ctx, input2)
	require.NoError(t, err)
	_, err = f.repo.Reconcile(context.Background(), f.now.Add(6*time.Minute), 100)
	require.NoError(t, err)
	expired, err := f.repo.Get(ctx, queued.ID)
	require.NoError(t, err)
	require.Equal(t, types.CareerExtractionTimedOut, expired.Status)
	require.Equal(t, "queue_timeout", expired.ErrorCode)
	retry := f.command(source2)
	retry.ParentRunID = queued.ID
	running, err := f.repo.Create(ctx, retry)
	require.NoError(t, err)
	lease, err = f.repo.Claim(context.Background(), running.ID, f.now)
	require.NoError(t, err)
	valid, err := f.repo.CheckLease(context.Background(), running.ID, lease.Token, f.now.Add(31*time.Second))
	require.NoError(t, err)
	require.False(t, valid)
	expired, err = f.repo.Get(ctx, running.ID)
	require.NoError(t, err)
	require.Equal(t, "execution_timeout", expired.ErrorCode)
	retry = f.command(source2)
	retry.ParentRunID = running.ID
	permanent, err := f.repo.Create(ctx, retry)
	require.NoError(t, err)
	lease, err = f.repo.Claim(context.Background(), permanent.ID, f.now)
	require.NoError(t, err)
	_, err = f.repo.Complete(context.Background(), permanent.ID, lease.Token, types.CareerExtractionFailed, "ocr_unreadable", nil, f.now.Add(time.Second))
	require.NoError(t, err)
	failed, err := f.repo.Get(ctx, permanent.ID)
	require.NoError(t, err)
	require.Equal(t, "ocr_unreadable", failed.ErrorCode)
	retry = f.command(source2)
	retry.ParentRunID = permanent.ID
	_, err = f.repo.Create(ctx, retry)
	require.ErrorIs(t, err, types.ErrCareerConflict)
}
func TestCareerExtractionMembershipAndDeletedSourceFences(t *testing.T) {
	f := extractionPG(t)
	ctx := careerRepoContext(11, "joined")
	source := f.resume(t, ctx)
	run, err := f.repo.Create(ctx, f.command(source))
	require.NoError(t, err) // home-less member is valid
	lease, err := f.repo.Claim(context.Background(), run.ID, f.now)
	require.NoError(t, err)
	require.NoError(t, f.db.Exec(`UPDATE tenant_members SET deleted_at=CURRENT_TIMESTAMP,status='removed' WHERE user_id='joined' AND tenant_id=11`).Error)
	valid, err := f.repo.CheckLease(context.Background(), run.ID, lease.Token, f.now.Add(time.Second))
	require.NoError(t, err)
	require.False(t, valid)
	require.NoError(t, f.db.Exec(`INSERT INTO tenant_members(user_id,tenant_id)VALUES('joined',11)`).Error)
	loaded, err := f.repo.Get(ctx, run.ID)
	require.NoError(t, err)
	require.Equal(t, "access_revoked", loaded.ErrorCode)
	committed, err := f.repo.Complete(context.Background(), run.ID, lease.Token, types.CareerExtractionSucceeded, "", extractionOutput(), f.now.Add(time.Second))
	require.NoError(t, err)
	require.False(t, committed)
	// Revocation + rejoin before any poll is caught by membership identity snapshot.
	source2 := f.resume(t, ctx)
	run2, err := f.repo.Create(ctx, f.command(source2))
	require.NoError(t, err)
	lease2, err := f.repo.Claim(context.Background(), run2.ID, f.now)
	require.NoError(t, err)
	require.NoError(t, f.db.Exec(`UPDATE tenant_members SET deleted_at=CURRENT_TIMESTAMP,status='removed' WHERE user_id='joined' AND tenant_id=11 AND deleted_at IS NULL;INSERT INTO tenant_members(user_id,tenant_id)VALUES('joined',11)`).Error)
	committed, err = f.repo.Complete(context.Background(), run2.ID, lease2.Token, types.CareerExtractionSucceeded, "", extractionOutput(), f.now.Add(time.Second))
	require.NoError(t, err)
	require.False(t, committed)
	loaded, err = f.repo.Get(ctx, run2.ID)
	require.NoError(t, err)
	require.Equal(t, "access_revoked", loaded.ErrorCode)
	// No real member row cannot start, even if a legacy request context calls itself admin.
	missing := careerRepoContext(12, "joined")
	require.NoError(t, f.db.Exec(`INSERT INTO tenant_members(user_id,tenant_id)VALUES('joined',12)`).Error)
	foreign := f.resume(t, missing)
	require.NoError(t, f.db.Exec(`UPDATE tenant_members SET status='removed',deleted_at=CURRENT_TIMESTAMP WHERE user_id='joined' AND tenant_id=12`).Error)
	_, err = f.repo.Create(missing, f.command(foreign))
	require.ErrorIs(t, err, types.ErrCareerForbidden)
	source3 := f.resume(t, ctx)
	run3, err := f.repo.Create(ctx, f.command(source3))
	require.NoError(t, err)
	lease3, err := f.repo.Claim(context.Background(), run3.ID, f.now)
	require.NoError(t, err)
	require.NoError(t, f.source.Delete(ctx, types.CareerResume, source3.Document.ID, 1))
	committed, err = f.repo.Complete(context.Background(), run3.ID, lease3.Token, types.CareerExtractionSucceeded, "", extractionOutput(), f.now.Add(time.Second))
	require.NoError(t, err)
	require.False(t, committed)
}
func TestCareerExtractionOutputBoundsAndConcurrentCapacity(t *testing.T) {
	f := extractionPG(t)
	ctx := careerRepoContext(11, "alice")
	source := f.resume(t, ctx)
	run, err := f.repo.Create(ctx, f.command(source))
	require.NoError(t, err)
	lease, err := f.repo.Claim(context.Background(), run.ID, f.now)
	require.NoError(t, err)
	huge := extractionOutput()
	huge.Markdown = strings.Repeat("a", 1<<20+1)
	committed, err := f.repo.Complete(context.Background(), run.ID, lease.Token, types.CareerExtractionSucceeded, "", huge, f.now.Add(time.Second))
	require.NoError(t, err)
	require.True(t, committed)
	failed, err := f.repo.Get(ctx, run.ID)
	require.NoError(t, err)
	require.Equal(t, types.CareerExtractionFailed, failed.Status)
	require.Equal(t, "resource_limit", failed.ErrorCode)
	require.False(t, failed.HasOutput)
	parallel, err := gorm.Open(postgres.Open(f.dsn+" search_path="+f.schema), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	sqlDB, err := parallel.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(4)
	defer sqlDB.Close()
	repo := NewCareerExtractionRepository(parallel)
	commands := make([]types.CareerExtractionCreate, 4)
	for i := range commands {
		commands[i] = f.command(f.resume(t, ctx))
	}
	start := make(chan struct{})
	results := make(chan error, 4)
	var wg sync.WaitGroup
	for _, input := range commands {
		wg.Add(1)
		go func(input types.CareerExtractionCreate) {
			defer wg.Done()
			<-start
			_, err := repo.Create(ctx, input)
			results <- err
		}(input)
	}
	close(start)
	wg.Wait()
	close(results)
	success, limited := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else if errors.Is(err, types.ErrCareerExtractionLimit) {
			limited++
		} else {
			t.Errorf("unexpected concurrent error: %v", err)
		}
	}
	require.Equal(t, 2, success)
	require.Equal(t, 2, limited)
	var active int64
	require.NoError(t, f.db.Model(&types.CareerExtractionRun{}).Where("status IN ?", []string{"queued", "running"}).Count(&active).Error)
	require.EqualValues(t, 2, active)
	// Distinct workers racing one queued run only obtain one attempt lease.
	var queued types.CareerExtractionRun
	require.NoError(t, f.db.Where("status='queued'").First(&queued).Error)
	claimResults := make(chan *types.CareerExtractionLease, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			lease, err := repo.Claim(context.Background(), queued.ID, f.now)
			if err != nil {
				t.Errorf("claim error: %v", err)
			}
			claimResults <- lease
		}()
	}
	wg.Wait()
	close(claimResults)
	claims := 0
	for lease := range claimResults {
		if lease != nil {
			claims++
		}
	}
	require.Equal(t, 1, claims)
}

func TestCareerExtractionDeleteAndMembershipCommitRaces(t *testing.T) {
	f := extractionPG(t)
	ctx := careerRepoContext(11, "alice")
	parallel, err := gorm.Open(postgres.Open(f.dsn+" search_path="+f.schema), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	sqlDB, err := parallel.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(4)
	defer sqlDB.Close()
	repo := NewCareerExtractionRepository(parallel)
	sources := NewCareerDocumentRepository(parallel)
	source := f.resume(t, ctx)
	run, err := repo.Create(ctx, f.command(source))
	require.NoError(t, err)
	lease, err := repo.Claim(context.Background(), run.ID, f.now)
	require.NoError(t, err)
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, err := repo.Complete(context.Background(), run.ID, lease.Token, types.CareerExtractionSucceeded, "", extractionOutput(), f.now.Add(time.Second))
		results <- err
	}()
	go func() {
		defer wg.Done()
		<-start
		results <- sources.Delete(ctx, types.CareerResume, source.Document.ID, 1)
	}()
	close(start)
	wg.Wait()
	close(results)
	for err := range results {
		require.NoError(t, err)
	}
	_, err = repo.Get(ctx, run.ID)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	var count int64
	require.NoError(t, f.db.Model(&types.CareerExtractionOutput{}).Where("run_id=?", run.ID).Count(&count).Error)
	require.Zero(t, count)
	source = f.resume(t, ctx)
	run, err = repo.Create(ctx, f.command(source))
	require.NoError(t, err)
	lease, err = repo.Claim(context.Background(), run.ID, f.now)
	require.NoError(t, err)
	// Hold the native membership mutation uncommitted: publishing must block on
	// its FOR SHARE check, then observe revocation rather than save stale output.
	tx := parallel.Begin()
	require.NoError(t, tx.Error)
	require.NoError(t, tx.Exec(`UPDATE tenant_members SET status='removed',updated_at=CURRENT_TIMESTAMP WHERE user_id='alice' AND tenant_id=11`).Error)
	completed := make(chan error, 1)
	go func() {
		_, err := repo.Complete(context.Background(), run.ID, lease.Token, types.CareerExtractionSucceeded, "", extractionOutput(), f.now.Add(time.Second))
		completed <- err
	}()
	select {
	case err := <-completed:
		t.Fatalf("publication bypassed uncommitted membership lock: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	require.NoError(t, tx.Commit().Error)
	require.NoError(t, <-completed)
	var persisted types.CareerExtractionRun
	require.NoError(t, f.db.Where("id=?", run.ID).Take(&persisted).Error)
	require.Equal(t, types.CareerExtractionFailed, persisted.Status)
	require.Equal(t, "access_revoked", persisted.ErrorCode)
	require.False(t, persisted.HasOutput)
	_, err = repo.Get(ctx, run.ID)
	require.ErrorIs(t, err, types.ErrCareerForbidden)
	_, err = repo.Output(ctx, run.ID)
	require.ErrorIs(t, err, types.ErrCareerForbidden)
	_, _, err = repo.List(ctx, source.Document.ID, source.Version.ID, 20, 0)
	require.ErrorIs(t, err, types.ErrCareerForbidden)
	_, err = repo.Cancel(ctx, run.ID, f.now)
	require.ErrorIs(t, err, types.ErrCareerForbidden)
	missing := uuid.NewString()
	_, err = repo.Get(ctx, missing)
	require.ErrorIs(t, err, types.ErrCareerForbidden)
	_, err = repo.Output(ctx, missing)
	require.ErrorIs(t, err, types.ErrCareerForbidden)
	_, err = repo.Cancel(ctx, missing, f.now)
	require.ErrorIs(t, err, types.ErrCareerForbidden)
	_, _, err = repo.List(ctx, missing, uuid.NewString(), 20, 0)
	require.ErrorIs(t, err, types.ErrCareerForbidden)
}
func TestCareerExtractionSerializedAndOwnerOutputQuota(t *testing.T) {
	f := extractionPG(t)
	ctx := careerRepoContext(11, "alice")
	source := f.resume(t, ctx)
	run, err := f.repo.Create(ctx, f.command(source))
	require.NoError(t, err)
	lease, err := f.repo.Claim(context.Background(), run.ID, f.now)
	require.NoError(t, err)
	huge := extractionOutput()
	huge.Metadata["oversized_test_only"] = strings.Repeat("a", 4<<20)
	_, err = f.repo.Complete(context.Background(), run.ID, lease.Token, types.CareerExtractionSucceeded, "", huge, f.now.Add(time.Second))
	require.NoError(t, err)
	failed, err := f.repo.Get(ctx, run.ID)
	require.NoError(t, err)
	require.Equal(t, "resource_limit", failed.ErrorCode)
	// Populate synthetic byte-size metadata to prove aggregate quota arithmetic;
	// this is deliberately not represented as a real 100MiB workload test.
	for i := 0; i < 25; i++ {
		seeded := *run
		seeded.ID = uuid.NewString()
		seeded.ParserVersion = "quota-fixture-" + uuid.NewString()
		seeded.Status = types.CareerExtractionSucceeded
		finished := f.now
		seeded.FinishedAt = &finished
		seeded.HasOutput = true
		require.NoError(t, f.db.Create(&seeded).Error)
		output := extractionOutput()
		output.RunID = seeded.ID
		output.TenantID = 11
		output.SubjectID = "web_user:alice"
		output.ByteSize = 4 << 20
		require.NoError(t, f.db.Create(output).Error)
	}
	next := f.command(source)
	next.ParserVersion = "quota-next"
	run, err = f.repo.Create(ctx, next)
	require.NoError(t, err)
	lease, err = f.repo.Claim(context.Background(), run.ID, f.now)
	require.NoError(t, err)
	_, err = f.repo.Complete(context.Background(), run.ID, lease.Token, types.CareerExtractionSucceeded, "", extractionOutput(), f.now.Add(time.Second))
	require.NoError(t, err)
	failed, err = f.repo.Get(ctx, run.ID)
	require.NoError(t, err)
	require.Equal(t, "resource_limit", failed.ErrorCode)
	require.False(t, failed.HasOutput)
	var count int64
	require.NoError(t, f.db.Model(&types.CareerExtractionOutput{}).Where("run_id=?", run.ID).Count(&count).Error)
	require.Zero(t, count)
}

func TestCareerExtractionRetainedLimitIdempotencyAndSafeErrors(t *testing.T) {
	f := extractionPG(t, true)
	ctx := careerRepoContext(11, "alice")
	source := f.resume(t, ctx)
	input := f.command(source)
	parallel, err := gorm.Open(postgres.Open(f.dsn+" search_path="+f.schema), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	sqlDB, err := parallel.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(4)
	defer sqlDB.Close()
	repo := NewCareerExtractionRepository(parallel)
	start := make(chan struct{})
	results := make(chan *types.CareerExtractionRun, 4)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			run, err := repo.Create(ctx, input)
			if err != nil {
				t.Errorf("idempotent create failed: %v", err)
			}
			results <- run
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	var id string
	for run := range results {
		require.NotNil(t, run)
		if id == "" {
			id = run.ID
		}
		require.Equal(t, id, run.ID)
	}
	lease, err := repo.Claim(context.Background(), id, f.now)
	require.NoError(t, err)
	_, err = repo.Complete(context.Background(), id, lease.Token, types.CareerExtractionFailed, "SECRET RAW READER TEXT", nil, f.now.Add(time.Second))
	require.NoError(t, err)
	safe, err := repo.Get(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "parser_failure", safe.ErrorCode)
	require.Equal(t, "parser_failure", *safe.Events[2].Code)
	// Safe historical records fill only the retained-count cap, not active quota.
	seeded := make([]types.CareerExtractionRun, 999)
	for i := range seeded {
		seeded[i] = *safe
		seeded[i].ID = uuid.NewString()
		seeded[i].ParserVersion = "retained-fixture-" + uuid.NewString()
	}
	require.NoError(t, f.db.CreateInBatches(seeded, 100).Error)
	extra := f.command(source)
	extra.ParserVersion = "retained-overflow"
	_, err = repo.Create(ctx, extra)
	require.ErrorIs(t, err, types.ErrCareerExtractionLimit)
	// Replay does not consume another slot even at the retained quota limit.
	replay, err := repo.Create(ctx, input)
	require.NoError(t, err)
	require.Equal(t, id, replay.ID)
	restoreCurrent1 := careerUpgradeTestSchema(t, f.db)
	require.NoError(t, f.source.Delete(ctx, types.CareerResume, source.Document.ID, 1))
	restoreCurrent1() // Return to the deliberate historical migration schema.
	var count int64
	require.NoError(t, f.db.Model(&types.CareerExtractionRun{}).Count(&count).Error)
	require.Zero(t, count)
	source = f.resume(t, ctx)
	fresh := f.command(source)
	fresh.Now = f.now.Add(-6 * time.Minute)
	expired, err := repo.Create(ctx, fresh)
	require.NoError(t, err)
	_, err = repo.Cancel(ctx, expired.ID, f.now)
	require.ErrorIs(t, err, types.ErrCareerConflict)
	persisted, err := repo.Get(ctx, expired.ID)
	require.NoError(t, err)
	require.Equal(t, types.CareerExtractionTimedOut, persisted.Status)
	require.Equal(t, "queue_timeout", persisted.ErrorCode)
}

// Explicit fixture schema dependencies, never a missing-table production fallback.
func careerRepositoryMigration(t *testing.T, db *gorm.DB, name string) {
	t.Helper()
	raw, e := os.ReadFile("../../../migrations/versioned/" + name)
	require.NoError(t, e)
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(raw)).Error }))
}

// legacy=true is reserved for isolated historical migration tests. Production
// repository paths use the complete current schema, never missing-table fallback.
func careerLegacyFixture(legacy []bool) bool { return len(legacy) > 0 && legacy[0] }

// careerUpgradeTestSchema applies real migrations and returns a reversal of only
// the newly installed layers. Tests use the reversal only to resume a deliberate
// historical migration assertion; it never drops a nonempty layer silently.
func careerUpgradeTestSchema(t *testing.T, db *gorm.DB) func() {
	t.Helper()
	layers := []struct{ name, table string }{
		{"000136_career_private_sources", "career_documents"},
		{"000137_career_extractions", "career_extraction_runs"},
		{"000138_career_structures", "career_structure_sets"},
		{"000139_career_matches", "career_match_reports"},
		{"000140_career_compositions", "career_compositions"},
		{"000141_career_composition_boundaries", ""},
		{"000142_career_composition_generations", "career_composition_generations"},
		{"000143_career_generation_intents", "career_composition_generation_intents"},
		{"000144_career_proposal_reviews", "career_proposal_reviews"},
		{"000145_career_applications", "career_applications"},
		{"000146_career_interview_sessions", "career_interview_sessions"},
		{"000147_career_composition_generation_slots", "career_composition_generation_slots"},
		{"000148_career_interview_generation", "career_interview_generation_runs"},
		{"000149_career_native_private_policy", "career_native_source_policies"},
		{"000151_career_roadmaps", "career_roadmaps"},
		{"000152_career_memories", "career_memories"},
		{"000153_career_evaluation", "career_evaluation_datasets"},
		{"000154_career_job_files", ""},
		{"000155_career_memory_context", "career_interview_intent_disclosures"},
		{"000156_career_roadmap_generation", "career_roadmap_generations"},
		{"000160_career_preferences_and_request_budget", "career_preferences"},
		{"000161_career_private_model_credentials", "career_model_credentials"},
		{"000162_career_embedding_consent", "career_embedding_intents"},
		{"000163_career_private_vector_queries", "career_vector_queries"},
		{"000164_career_private_answers", "career_answers"},
		{"000165_career_agent_sessions", "career_agent_sessions"},
		{"000166_career_memory_projections", "career_memory_projections"},
		{"000167_career_memory_recall", "career_memory_recalls"},
		{"000168_career_interview_recall_context", "career_interview_intent_projection_links"},
		{"000169_career_memory_usage_policy", ""},
		{"000170_career_text_rewrite", ""},
		{"000171_career_evaluation_memory", ""},
		{"000172_career_evaluation_runs", "career_evaluation_runs"},
		{"000173_career_whole_resume_diagnosis", "career_diagnosis_reports"},
		{"000174_career_retention", "career_retention_policies"},
		{"000175_career_rewrite_reasons", ""},
	}
	added := []string{}
	for _, layer := range layers {
		exists := false
		switch layer.name {
		case "000175_career_rewrite_reasons":
			exists = db.Migrator().HasColumn("career_composition_generation_intents", "include_rewrite_reason")
		case "000171_career_evaluation_memory":
			exists = db.Migrator().HasColumn("career_evaluation_evidence", "memory_id")
		case "000170_career_text_rewrite":
			exists = db.Migrator().HasColumn("career_composition_generation_slots", "operation")
		case "000169_career_memory_usage_policy":
			var n int64
			require.NoError(t, db.Raw("SELECT count(*) FROM pg_constraint WHERE conname='career_memory_usage_policy_shape' AND conrelid='career_memory_snapshots'::regclass").Scan(&n).Error)
			exists = n > 0
		case "000141_career_composition_boundaries":
			exists = db.Migrator().HasColumn("career_composition_snapshots", "boundary_review")
		case "000154_career_job_files":
			exists = db.Migrator().HasColumn("career_extraction_runs", "document_kind")
		default:
			exists = db.Migrator().HasTable(layer.table)
		}
		if exists {
			continue
		}
		careerRepositoryMigration(t, db, layer.name+".up.sql")
		added = append(added, layer.name)
	}
	if db.Migrator().HasTable("career_preferences") {
		require.NoError(t, db.Exec("SELECT career_install_preferences_guards()").Error)
	}
	return func() {
		for i := len(added) - 1; i >= 0; i-- {
			careerRepositoryMigration(t, db, added[i]+".down.sql")
		}
	}
}
