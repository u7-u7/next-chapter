package repository

import (
	"context"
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

type structureFixture struct {
	*extractionFixture
	structures interfaces.CareerStructureRepository
}

func structurePG(t *testing.T, legacy ...bool) *structureFixture {
	t.Helper()
	f := extractionPG(t, legacy...)
	return &structureFixture{f, NewCareerStructureRepository(f.db)}
}
func (f *structureFixture) job(t *testing.T, ctx context.Context, text string) *types.CareerDocumentMutation {
	t.Helper()
	cmd := careerSourceCommand(types.CareerJob)
	cmd.Content = []byte(text)
	cmd.SHA256 = structureDigest(text)
	value, err := f.source.Write(ctx, cmd)
	require.NoError(t, err)
	return value
}
func (f *structureFixture) basis(t *testing.T, ctx context.Context, source *types.CareerDocumentMutation) *types.CareerStructureSource {
	t.Helper()
	var runID *string
	if source.Document.Kind == types.CareerResume {
		run, err := f.repo.Create(ctx, f.command(source))
		require.NoError(t, err)
		lease, err := f.repo.Claim(context.Background(), run.ID, f.now)
		require.NoError(t, err)
		ok, err := f.repo.Complete(context.Background(), run.ID, lease.Token, types.CareerExtractionSucceeded, "", extractionOutput(), f.now.Add(time.Second))
		require.NoError(t, err)
		require.True(t, ok)
		runID = &run.ID
	}
	value, err := f.structures.Basis(ctx, source.Document.Kind, source.Document.ID, source.Version.ID, runID)
	require.NoError(t, err)
	return value
}
func structureClaim(source *types.CareerStructureSource) types.CareerStructureClaim {
	return types.CareerStructureClaim{ID: uuid.NewString(), GroupID: uuid.NewString(), Kind: "unclassified", Field: "statement", Value: source.Text, Status: "proposed", Origin: "source_literal", EvidenceUse: "support", Evidence: []types.CareerStructureEvidence{{Start: 0, End: len([]rune(source.Text)), Quote: source.Text, QuoteSHA256: structureDigest(source.Text), Coverage: "unknown", Locators: []types.SourceLocator{}}}}
}
func structureCommand(source *types.CareerStructureSource) types.CareerStructureCreate {
	return types.CareerStructureCreate{Basis: source.Basis, Claims: []types.CareerStructureClaim{structureClaim(source)}, Diagnostics: []types.CareerStructureDiagnostic{}, IdempotencyKey: structureDigest(uuid.NewString())}
}
func structureParallel(t *testing.T, f *structureFixture) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(postgres.Open(f.dsn+" search_path="+f.schema), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(6)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}
func TestCareerStructurePostgresLifecycleAndReplay(t *testing.T) {
	f := structurePG(t, true)
	ctx := careerRepoContext(11, "alice")
	document := f.job(t, ctx, "Java 或 Python\r\n无需资历 😀")
	basis := f.basis(t, ctx, document)
	require.Equal(t, "provided_job_text", basis.Basis.SourceProvenance)
	require.Equal(t, document.Version.SHA256, basis.Basis.TextSHA256)
	require.Nil(t, basis.Basis.ExtractionRunID)
	require.Nil(t, basis.Basis.ParserVersion)
	input := structureCommand(basis)
	created, err := f.structures.Create(ctx, input)
	require.NoError(t, err)
	require.Equal(t, 1, created.Revision)
	require.Equal(t, basis.Basis, created.Basis)
	loaded, err := f.structures.Get(ctx, created.ID, 0)
	require.NoError(t, err)
	require.Equal(t, created, loaded)
	claims := created.Claims
	claims[0].Status = "confirmed"
	edited, err := f.structures.Review(ctx, created.ID, 1, claims, nil)
	require.NoError(t, err)
	require.Equal(t, 2, edited.Revision)
	replay, err := f.structures.Create(ctx, input)
	require.NoError(t, err)
	require.Equal(t, created.ID, replay.ID)
	require.Equal(t, 2, replay.Revision)
	require.Equal(t, "confirmed", replay.Claims[0].Status)
	original, err := f.structures.Get(ctx, created.ID, 1)
	require.NoError(t, err)
	require.Equal(t, "proposed", original.Claims[0].Status)
	_, err = f.structures.Review(ctx, created.ID, 1, claims, nil)
	require.ErrorIs(t, err, types.ErrCareerConflict)
	_, err = f.structures.Get(ctx, created.ID, 3)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	rows, total, err := f.structures.List(ctx, types.CareerJob, document.Document.ID, document.Version.ID, 20, 0)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, rows, 1)
	require.Equal(t, 1, rows[0].ConfirmedCount)
	history, total, err := f.structures.Revisions(ctx, created.ID, 1, 1)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, history, 1)
	require.Equal(t, 1, history[0].Revision)
	changed := input
	changed.Basis.TextSHA256 = structureDigest("changed")
	_, err = f.structures.Create(ctx, changed)
	require.ErrorIs(t, err, types.ErrCareerConflict)
	changed.IdempotencyKey = structureDigest(uuid.NewString())
	_, err = f.structures.Create(ctx, changed)
	require.ErrorIs(t, err, types.ErrCareerConflict)
	require.Error(t, f.db.Model(&types.CareerStructureSnapshot{}).Where("set_id=? AND revision=1", created.ID).Update("claim_count", 0).Error)
	restoreCurrent1 := careerUpgradeTestSchema(t, f.db)
	require.NoError(t, f.source.Delete(ctx, types.CareerJob, document.Document.ID, 1))
	restoreCurrent1() // Return to the deliberate historical migration schema.
	_, err = f.structures.Get(ctx, created.ID, 0)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	_, err = f.structures.Create(ctx, input)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	var receipt types.CareerStructureReceipt
	require.NoError(t, f.db.Where("request_key=?", input.IdempotencyKey).Take(&receipt).Error)
	require.Nil(t, receipt.SetID)
	require.Empty(t, receipt.Fingerprint)
	var count int64
	require.NoError(t, f.db.Model(&types.CareerStructureSnapshot{}).Count(&count).Error)
	require.Zero(t, count)
	careerRepositoryMigration(t, f.db, "000154_career_job_files.down.sql")
	down, err := os.ReadFile("../../../migrations/versioned/000138_career_structures.down.sql")
	require.NoError(t, err)
	require.NoError(t, f.db.Exec(string(down)).Error)
	require.False(t, f.db.Migrator().HasTable(&types.CareerStructureSet{}))
	up, err := os.ReadFile("../../../migrations/versioned/000138_career_structures.up.sql")
	require.NoError(t, err)
	require.NoError(t, f.db.Exec(string(up)).Error)
	careerRepositoryMigration(t, f.db, "000154_career_job_files.up.sql")
}
func TestCareerStructureResumeBindingAndRunCascade(t *testing.T) {
	f := structurePG(t)
	ctx := careerRepoContext(11, "alice")
	document := f.resume(t, ctx)
	basis := f.basis(t, ctx, document)
	require.Equal(t, "extracted_resume", basis.Basis.SourceProvenance)
	require.NotNil(t, basis.Basis.ExtractionRunID)
	require.NotNil(t, basis.Basis.ParserVersion)
	require.NotEqual(t, basis.Basis.SourceSHA256, basis.Basis.TextSHA256)
	require.Len(t, basis.Blocks, 1)
	input := structureCommand(basis)
	created, err := f.structures.Create(ctx, input)
	require.NoError(t, err)
	foreignDoc := f.resume(t, ctx)
	_, err = f.structures.Basis(ctx, types.CareerResume, foreignDoc.Document.ID, foreignDoc.Version.ID, basis.Basis.ExtractionRunID)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	queued, err := f.repo.Create(ctx, f.command(foreignDoc))
	require.NoError(t, err)
	_, err = f.structures.Basis(ctx, types.CareerResume, foreignDoc.Document.ID, foreignDoc.Version.ID, &queued.ID)
	require.ErrorIs(t, err, types.ErrCareerConflict)
	forged := input
	forged.IdempotencyKey = structureDigest(uuid.NewString())
	parser := "forged-parser"
	forged.Basis.ParserVersion = &parser
	_, err = f.structures.Create(ctx, forged)
	require.ErrorIs(t, err, types.ErrCareerConflict)
	// Database FK binds the complete document/version/owner/parser, not separate loose IDs.
	var set types.CareerStructureSet
	require.NoError(t, f.db.Where("id=?", created.ID).Take(&set).Error)
	forgedSet := set
	forgedSet.ID = uuid.NewString()
	forgedSet.ParserVersion = &parser
	require.Error(t, f.db.Create(&forgedSet).Error)
	// Output is immutable through the production API; simulated out-of-band corruption
	// must fail exact-text binding rather than publish a stale review.
	require.NoError(t, f.db.Model(&types.CareerExtractionOutput{}).Where("run_id=?", *basis.Basis.ExtractionRunID).Update("markdown", "changed text").Error)
	_, err = f.structures.Review(ctx, created.ID, 1, created.Claims, nil)
	require.ErrorIs(t, err, types.ErrCareerConflict)
	require.NoError(t, f.db.Model(&types.CareerExtractionOutput{}).Where("run_id=?", *basis.Basis.ExtractionRunID).Update("markdown", basis.Text).Error)
	require.NoError(t, f.db.Where("id=?", *basis.Basis.ExtractionRunID).Delete(&types.CareerExtractionRun{}).Error)
	_, err = f.structures.Get(ctx, created.ID, 0)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	_, err = f.structures.Create(ctx, input)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	var count int64
	require.NoError(t, f.db.Model(&types.CareerStructureSnapshot{}).Where("set_id=?", created.ID).Count(&count).Error)
	require.Zero(t, count)
	var receipt types.CareerStructureReceipt
	require.NoError(t, f.db.Where("request_key=?", input.IdempotencyKey).Take(&receipt).Error)
	require.Nil(t, receipt.SetID)
	require.Empty(t, receipt.Fingerprint)
}
func TestCareerStructureScopeAndRevocation(t *testing.T) {
	f := structurePG(t)
	ctx := careerRepoContext(11, "alice")
	document := f.job(t, ctx, "SQL required")
	basis := f.basis(t, ctx, document)
	input := structureCommand(basis)
	created, err := f.structures.Create(ctx, input)
	require.NoError(t, err)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, err = f.structures.Basis(other, types.CareerJob, document.Document.ID, document.Version.ID, nil)
		require.ErrorIs(t, err, types.ErrCareerNotFound)
		_, err = f.structures.Create(other, input)
		require.ErrorIs(t, err, types.ErrCareerNotFound)
		_, err = f.structures.Get(other, created.ID, 0)
		require.ErrorIs(t, err, types.ErrCareerNotFound)
		_, err = f.structures.Review(other, created.ID, 1, created.Claims, nil)
		require.ErrorIs(t, err, types.ErrCareerNotFound)
		_, _, err = f.structures.List(other, types.CareerJob, document.Document.ID, document.Version.ID, 20, 0)
		require.ErrorIs(t, err, types.ErrCareerNotFound)
		_, _, err = f.structures.Revisions(other, created.ID, 20, 0)
		require.ErrorIs(t, err, types.ErrCareerNotFound)
	}
	joined := careerRepoContext(11, "joined")
	joinDoc := f.job(t, joined, "home-less active member")
	joinBasis := f.basis(t, joined, joinDoc)
	_, err = f.structures.Create(joined, structureCommand(joinBasis))
	require.NoError(t, err)
	require.NoError(t, f.db.Exec(`UPDATE tenant_members SET status='removed',updated_at=CURRENT_TIMESTAMP WHERE user_id='alice' AND tenant_id=11`).Error)
	for _, id := range []string{created.ID, uuid.NewString()} {
		_, err = f.structures.Get(ctx, id, 0)
		require.ErrorIs(t, err, types.ErrCareerForbidden)
		_, err = f.structures.Review(ctx, id, 1, created.Claims, nil)
		require.ErrorIs(t, err, types.ErrCareerForbidden)
		_, _, err = f.structures.Revisions(ctx, id, 20, 0)
		require.ErrorIs(t, err, types.ErrCareerForbidden)
		_, _, err = f.structures.List(ctx, types.CareerJob, id, uuid.NewString(), 20, 0)
		require.ErrorIs(t, err, types.ErrCareerForbidden)
		_, err = f.structures.Basis(ctx, types.CareerJob, id, uuid.NewString(), nil)
		require.ErrorIs(t, err, types.ErrCareerForbidden)
	}
	_, err = f.structures.Create(ctx, input)
	require.ErrorIs(t, err, types.ErrCareerForbidden)
	_, err = f.structures.Get(context.Background(), created.ID, 0)
	require.ErrorIs(t, err, types.ErrCareerUnauthorized)
}
func TestCareerStructureValidationAndBounds(t *testing.T) {
	f := structurePG(t)
	ctx := careerRepoContext(11, "alice")
	document := f.job(t, ctx, "证据 😀 repeated repeated")
	basis := f.basis(t, ctx, document)
	cases := []struct {
		name   string
		mutate func(*types.CareerStructureCreate)
		want   error
	}{
		{"forged quote", func(c *types.CareerStructureCreate) { c.Claims[0].Evidence[0].Quote = "forged" }, types.ErrCareerStructureInvalid},
		{"forged quote hash", func(c *types.CareerStructureCreate) { c.Claims[0].Evidence[0].QuoteSHA256 = structureDigest("forged") }, types.ErrCareerStructureInvalid},
		{"range out of bounds", func(c *types.CareerStructureCreate) { c.Claims[0].Evidence[0].End = 10000 }, types.ErrCareerStructureInvalid},
		{"duplicate id", func(c *types.CareerStructureCreate) { c.Claims = append(c.Claims, c.Claims[0]) }, types.ErrCareerStructureInvalid},
		{"unknown kind", func(c *types.CareerStructureCreate) { c.Claims[0].Kind = "invented" }, types.ErrCareerStructureInvalid},
		{"kind field mismatch", func(c *types.CareerStructureCreate) { c.Claims[0].Field = "degree" }, types.ErrCareerStructureInvalid},
		{"mixed group kind", func(c *types.CareerStructureCreate) {
			v := c.Claims[0]
			v.ID = uuid.NewString()
			v.Kind = "skill"
			c.Claims = append(c.Claims, v)
		}, types.ErrCareerStructureInvalid},
		{"forged origin", func(c *types.CareerStructureCreate) { c.Claims[0].Origin = "verified" }, types.ErrCareerStructureInvalid},
		{"manual cannot support", func(c *types.CareerStructureCreate) { c.Claims[0].Origin = "manual" }, types.ErrCareerStructureInvalid},
		{"value limit", func(c *types.CareerStructureCreate) { c.Claims[0].Value = strings.Repeat("界", 4001) }, types.ErrCareerStructureLimit},
		{"range limit", func(c *types.CareerStructureCreate) {
			v := c.Claims[0].Evidence[0]
			c.Claims[0].Evidence = []types.CareerStructureEvidence{v, v, v, v, v, v}
		}, types.ErrCareerStructureLimit},
		{"claim limit", func(c *types.CareerStructureCreate) {
			for i := 0; i < 200; i++ {
				v := c.Claims[0]
				v.ID = uuid.NewString()
				c.Claims = append(c.Claims, v)
			}
		}, types.ErrCareerStructureLimit},
		{"serialized limit", func(c *types.CareerStructureCreate) {
			c.Diagnostics = []types.CareerStructureDiagnostic{{Code: "test", Message: strings.Repeat("x", 1<<20)}}
		}, types.ErrCareerStructureLimit},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := structureCommand(basis)
			tc.mutate(&input)
			_, err := f.structures.Create(ctx, input)
			require.ErrorIs(t, err, tc.want)
		})
	}
	// Explicitly allowed manual text is not given source support or automatic rules.
	input := structureCommand(basis)
	input.Claims[0].Value = "user statement"
	input.Claims[0].Origin = "manual"
	input.Claims[0].EvidenceUse = "none"
	input.Claims[0].Evidence = nil
	created, err := f.structures.Create(ctx, input)
	require.NoError(t, err)
	require.NotNil(t, created.Claims[0].Evidence)
	for rev := 1; rev < 50; rev++ {
		created, err = f.structures.Review(ctx, created.ID, rev, created.Claims, nil)
		require.NoError(t, err)
	}
	_, err = f.structures.Review(ctx, created.ID, 50, created.Claims, nil)
	require.ErrorIs(t, err, types.ErrCareerStructureLimit)
	for i := 1; i < 20; i++ {
		_, err = f.structures.Create(ctx, structureCommand(basis))
		require.NoError(t, err)
	}
	_, err = f.structures.Create(ctx, structureCommand(basis))
	require.ErrorIs(t, err, types.ErrCareerStructureLimit)
	_, err = f.structures.Review(ctx, created.ID, 49, created.Claims, nil)
	require.ErrorIs(t, err, types.ErrCareerConflict)
}
func TestCareerStructureConcurrentCASIdempotencyAndDelete(t *testing.T) {
	f := structurePG(t)
	ctx := careerRepoContext(11, "alice")
	document := f.job(t, ctx, "private concurrency fixture")
	basis := f.basis(t, ctx, document)
	input := structureCommand(basis)
	db := structureParallel(t, f)
	repo := NewCareerStructureRepository(db)
	sources := NewCareerDocumentRepository(db)
	start := make(chan struct{})
	results := make(chan *types.CareerStructure, 4)
	errs := make(chan error, 4)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; v, err := repo.Create(ctx, input); results <- v; errs <- err }()
	}
	close(start)
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	id := ""
	for v := range results {
		if id == "" {
			id = v.ID
		}
		require.Equal(t, id, v.ID)
	}
	loaded, err := repo.Get(ctx, id, 0)
	require.NoError(t, err)
	errs = make(chan error, 4)
	start = make(chan struct{})
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; _, err := repo.Review(ctx, id, 1, loaded.Claims, nil); errs <- err }()
	}
	close(start)
	wg.Wait()
	close(errs)
	success, conflicts := 0, 0
	for err := range errs {
		if err == nil {
			success++
		} else if errors.Is(err, types.ErrCareerConflict) {
			conflicts++
		} else {
			require.NoError(t, err)
		}
	}
	require.Equal(t, 1, success)
	require.Equal(t, 3, conflicts)
	errs = make(chan error, 2)
	start = make(chan struct{})
	wg.Add(2)
	go func() { defer wg.Done(); <-start; _, err := repo.Review(ctx, id, 2, loaded.Claims, nil); errs <- err }()
	go func() {
		defer wg.Done()
		<-start
		errs <- sources.Delete(ctx, types.CareerJob, document.Document.ID, 1)
	}()
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		require.True(t, err == nil || errors.Is(err, types.ErrCareerNotFound), "unexpected race error: %v", err)
	}
	_, err = repo.Get(ctx, id, 0)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	_, err = repo.Create(ctx, input)
	require.ErrorIs(t, err, types.ErrCareerNotFound)
	var count int64
	require.NoError(t, f.db.Model(&types.CareerStructureSnapshot{}).Where("set_id=?", id).Count(&count).Error)
	require.Zero(t, count)
}
func TestCareerStructureMembershipLockAndOwnerQuota(t *testing.T) {
	f := structurePG(t)
	ctx := careerRepoContext(11, "alice")
	document := f.job(t, ctx, "private review fixture")
	basis := f.basis(t, ctx, document)
	input := structureCommand(basis)
	created, err := f.structures.Create(ctx, input)
	require.NoError(t, err)
	db := structureParallel(t, f)
	repo := NewCareerStructureRepository(db)
	tx := db.Begin()
	require.NoError(t, tx.Error)
	require.NoError(t, tx.Exec(`UPDATE tenant_members SET status='removed',updated_at=CURRENT_TIMESTAMP WHERE user_id='alice' AND tenant_id=11`).Error)
	done := make(chan error, 1)
	go func() { _, err := repo.Review(ctx, created.ID, 1, created.Claims, nil); done <- err }()
	select {
	case err := <-done:
		t.Fatalf("review bypassed pending membership mutation: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	require.NoError(t, tx.Commit().Error)
	require.ErrorIs(t, <-done, types.ErrCareerForbidden)
	require.NoError(t, f.db.Exec(`UPDATE tenant_members SET status='active',updated_at=CURRENT_TIMESTAMP WHERE user_id='alice' AND tenant_id=11`).Error)
	// Seed bounded historical snapshots with synthetic byte-size metadata to test
	// quota arithmetic; this is NOT a 100MiB parsing or memory-load benchmark.
	var set types.CareerStructureSet
	require.NoError(t, f.db.Where("id=?", created.ID).Take(&set).Error)
	for i := 0; i < 2; i++ {
		seed := set
		seed.ID = uuid.NewString()
		seed.CurrentRevision = 50
		require.NoError(t, f.db.Create(&seed).Error)
		for rev := 1; rev <= 50; rev++ {
			snapshot := types.CareerStructureSnapshot{SetID: seed.ID, Revision: rev, TenantID: 11, SubjectID: "web_user:alice", Claims: []types.CareerStructureClaim{}, Diagnostics: []types.CareerStructureDiagnostic{}, ByteSize: 1 << 20, CreatedAt: f.now}
			require.NoError(t, f.db.Create(&snapshot).Error)
		}
	}
	_, err = repo.Review(ctx, created.ID, 1, created.Claims, nil)
	require.ErrorIs(t, err, types.ErrCareerStructureLimit)
	_, err = repo.Create(ctx, structureCommand(basis))
	require.ErrorIs(t, err, types.ErrCareerStructureLimit)
	loaded, err := repo.Get(ctx, created.ID, 0)
	require.NoError(t, err)
	require.Equal(t, 1, loaded.Revision)
	require.NoError(t, f.source.Delete(ctx, types.CareerJob, document.Document.ID, 1))
	var count int64
	require.NoError(t, f.db.Model(&types.CareerStructureSnapshot{}).Count(&count).Error)
	require.Zero(t, count)
	nextDoc := f.job(t, ctx, "quota released after delete")
	_, err = repo.Create(ctx, structureCommand(f.basis(t, ctx, nextDoc)))
	require.NoError(t, err)
}

func TestCareerStructurePinnedHistoryAndConcurrentSetCapacity(t *testing.T) {
	f := structurePG(t)
	ctx := careerRepoContext(11, "alice")
	document := f.job(t, ctx, "immutable historical text")
	basis := f.basis(t, ctx, document)
	created, err := f.structures.Create(ctx, structureCommand(basis))
	require.NoError(t, err)
	// A prior pinned version remains read-only-readable after a future code upgrade.
	var saved types.CareerStructureSet
	require.NoError(t, f.db.Where("id=?", created.ID).Take(&saved).Error)
	saved.ID = uuid.NewString()
	saved.RulesetVersion = "literal-sections-historical"
	saved.SchemaVersion = "career-structure-historical"
	require.NoError(t, f.db.Create(&saved).Error)
	snapshot := types.CareerStructureSnapshot{SetID: saved.ID, Revision: 1, TenantID: 11, SubjectID: "web_user:alice", Claims: created.Claims, Diagnostics: []types.CareerStructureDiagnostic{}, ClaimCount: 1, ByteSize: 4096, CreatedAt: f.now}
	require.NoError(t, f.db.Create(&snapshot).Error)
	old, err := f.structures.Get(ctx, saved.ID, 1)
	require.NoError(t, err)
	require.Equal(t, saved.RulesetVersion, old.Basis.RulesetVersion)
	require.Equal(t, saved.SchemaVersion, old.Basis.SchemaVersion)
	_, _, err = f.structures.List(ctx, types.CareerJob, document.Document.ID, document.Version.ID, 20, 0)
	require.NoError(t, err)
	_, _, err = f.structures.Revisions(ctx, saved.ID, 20, 0)
	require.NoError(t, err)
	require.Error(t, f.db.Model(&types.CareerStructureSet{}).Where("id=?", created.ID).Update("text_sha256", structureDigest("forged")).Error)
	// Current create cannot claim arbitrary historical engine versions.
	forged := structureCommand(basis)
	forged.Basis.RulesetVersion = saved.RulesetVersion
	_, err = f.structures.Create(ctx, forged)
	require.ErrorIs(t, err, types.ErrCareerConflict)
	for i := 2; i < 19; i++ {
		_, err = f.structures.Create(ctx, structureCommand(basis))
		require.NoError(t, err)
	}
	repo := NewCareerStructureRepository(structureParallel(t, f))
	start := make(chan struct{})
	errs := make(chan error, 4)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		input := structureCommand(basis)
		wg.Add(1)
		go func() { defer wg.Done(); <-start; _, err := repo.Create(ctx, input); errs <- err }()
	}
	close(start)
	wg.Wait()
	close(errs)
	success, limited := 0, 0
	for err := range errs {
		if err == nil {
			success++
		} else if errors.Is(err, types.ErrCareerStructureLimit) {
			limited++
		} else {
			require.NoError(t, err)
		}
	}
	require.Equal(t, 1, success)
	require.Equal(t, 3, limited)
}
