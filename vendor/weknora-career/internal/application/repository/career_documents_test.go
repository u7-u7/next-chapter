package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func careerDocumentTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "sources.db")), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&types.CareerDocument{}, &types.CareerDocumentVersion{}, &types.CareerSourceBlob{}, &types.CareerDocumentReceipt{}, &types.CareerSourceQuota{}))
	careerSeedAccess(t, db)
	return db
}
func careerSourceCommand(kind string) types.CareerSourceWrite {
	content := []byte("synthetic private source")
	source := "file"
	file := "synthetic.pdf"
	media := "application/pdf"
	if kind == types.CareerJob {
		source = "manual"
		file = ""
		media = "text/plain; charset=utf-8"
	}
	sum := sha256.Sum256(content)
	key := sha256.Sum256([]byte(uuid.NewString()))
	return types.CareerSourceWrite{Kind: kind, Title: "合成测试", FileName: file, MediaType: media, SourceKind: source, RequestKey: hex.EncodeToString(key[:]), Fingerprint: strings.Repeat("a", 64), SHA256: hex.EncodeToString(sum[:]), Content: content}
}
func TestCareerDocumentsRepositoryCRUDIsolationDeletion(t *testing.T) {
	db := careerDocumentTestDB(t)
	exerciseCareerDocuments(t, NewCareerDocumentRepository(db), db)
}
func exerciseCareerDocuments(t *testing.T, repo interfaces.CareerDocumentRepository, db *gorm.DB) {
	t.Helper()
	alice := careerRepoContext(11, "alice")
	bob := careerRepoContext(11, "bob")
	other := careerRepoContext(12, "alice")
	for _, kind := range []string{types.CareerResume, types.CareerJob} {
		t.Run(kind, func(t *testing.T) {
			input := careerSourceCommand(kind)
			created, err := repo.Write(alice, input)
			require.NoError(t, err)
			require.EqualValues(t, 1, created.Document.Revision)
			require.EqualValues(t, 1, created.Version.VersionNumber)
			require.Equal(t, "web_user:alice", created.Document.SubjectID)
			require.False(t, created.Replayed)
			if kind == types.CareerResume {
				require.Nil(t, created.Version.ExtractedText)
				require.Equal(t, "not_started", created.Version.ExtractionStatus)
			} else {
				require.Equal(t, string(input.Content), *created.Version.ExtractedText)
				require.Equal(t, "provided", created.Version.ExtractionStatus)
			}
			replay, err := repo.Write(alice, input)
			require.NoError(t, err)
			require.True(t, replay.Replayed)
			require.Equal(t, created.Version.ID, replay.Version.ID)
			changed := input
			changed.Fingerprint = strings.Repeat("b", 64)
			_, err = repo.Write(alice, changed)
			require.ErrorIs(t, err, types.ErrCareerConflict)
			for _, ctx := range []context.Context{bob, other} {
				rows, total, err := repo.List(ctx, kind, 50, 0)
				require.NoError(t, err)
				require.Empty(t, rows)
				require.Zero(t, total)
				_, err = repo.Get(ctx, kind, created.Document.ID)
				require.ErrorIs(t, err, types.ErrCareerNotFound)
				_, _, err = repo.Download(ctx, created.Document.ID, created.Version.ID)
				require.ErrorIs(t, err, types.ErrCareerNotFound)
				require.ErrorIs(t, repo.Delete(ctx, kind, created.Document.ID, 1), types.ErrCareerNotFound)
				bad := careerSourceCommand(kind)
				bad.DocumentID = created.Document.ID
				bad.ExpectedRevision = 1
				_, err = repo.Write(ctx, bad)
				require.ErrorIs(t, err, types.ErrCareerNotFound)
				// A failed cross-scope append did not retain an idempotency receipt or blob.
				var count int64
				require.NoError(t, db.Model(&types.CareerDocumentReceipt{}).Where("request_key = ?", bad.RequestKey).Count(&count).Error)
				require.Zero(t, count)
			}
			rows, total, err := repo.List(alice, kind, 1, 0)
			require.NoError(t, err)
			require.Len(t, rows, 1)
			require.EqualValues(t, 1, total)
			detail, err := repo.Get(alice, kind, created.Document.ID)
			require.NoError(t, err)
			require.Len(t, detail.Versions, 1)
			if kind == types.CareerResume {
				v, content, err := repo.Download(alice, created.Document.ID, created.Version.ID)
				require.NoError(t, err)
				require.Equal(t, input.Content, content)
				require.Equal(t, created.Version.ID, v.ID)
			} else {
				_, _, err := repo.Download(alice, created.Document.ID, created.Version.ID)
				require.ErrorIs(t, err, types.ErrCareerNotFound)
			}
			next := careerSourceCommand(kind)
			next.DocumentID = created.Document.ID
			next.ExpectedRevision = 1
			next.Title = "新版"
			next.Fingerprint = strings.Repeat("c", 64)
			updated, err := repo.Write(alice, next)
			require.NoError(t, err)
			require.EqualValues(t, 2, updated.Document.Revision)
			require.EqualValues(t, 2, updated.Version.VersionNumber)
			detail, err = repo.Get(alice, kind, created.Document.ID)
			require.NoError(t, err)
			require.Len(t, detail.Versions, 2)
			require.Equal(t, "合成测试", detail.Versions[1].Title)
			require.Equal(t, "新版", detail.Versions[0].Title)
			stale := careerSourceCommand(kind)
			stale.DocumentID = created.Document.ID
			stale.ExpectedRevision = 1
			_, err = repo.Write(alice, stale)
			require.ErrorIs(t, err, types.ErrCareerConflict)
			require.ErrorIs(t, repo.Delete(alice, kind, created.Document.ID, 1), types.ErrCareerConflict)
			require.NoError(t, repo.Delete(alice, kind, created.Document.ID, 2))
			_, err = repo.Get(alice, kind, created.Document.ID)
			require.ErrorIs(t, err, types.ErrCareerNotFound)
			_, _, err = repo.Download(alice, created.Document.ID, created.Version.ID)
			require.ErrorIs(t, err, types.ErrCareerNotFound)
			_, err = repo.Write(alice, input)
			require.ErrorIs(t, err, types.ErrCareerNotFound)
			_, err = repo.Write(alice, next)
			require.ErrorIs(t, err, types.ErrCareerNotFound)
			for _, model := range []any{&types.CareerDocumentVersion{}, &types.CareerSourceBlob{}} {
				var n int64
				require.NoError(t, db.Model(model).Where("document_id = ?", created.Document.ID).Count(&n).Error)
				require.Zero(t, n)
			}
			var receipts []types.CareerDocumentReceipt
			require.NoError(t, db.Where("request_key IN ?", []string{input.RequestKey, next.RequestKey}).Find(&receipts).Error)
			require.Len(t, receipts, 2)
			for _, receipt := range receipts {
				require.True(t, receipt.Deleted)
				require.Nil(t, receipt.DocumentID)
				require.Nil(t, receipt.VersionID)
				require.Empty(t, receipt.Fingerprint)
			}
		})
	}
}
func TestCareerDocumentsRepositoryVersionBoundAndFailClosed(t *testing.T) {
	db := careerDocumentTestDB(t)
	repo := NewCareerDocumentRepository(db)
	ctx := careerRepoContext(11, "alice")
	input := careerSourceCommand(types.CareerResume)
	for _, bad := range []context.Context{context.Background(), careerRepoContext(0, "alice"), careerRepoContext(11, "")} {
		_, _, err := repo.List(bad, types.CareerResume, 50, 0)
		require.Error(t, err)
		_, err = repo.Write(bad, input)
		require.Error(t, err)
		_, err = repo.Get(bad, types.CareerResume, uuid.NewString())
		require.Error(t, err)
		_, _, err = repo.Download(bad, uuid.NewString(), uuid.NewString())
		require.Error(t, err)
		require.Error(t, repo.Delete(bad, types.CareerResume, uuid.NewString(), 1))
	}
	created, err := repo.Write(ctx, input)
	require.NoError(t, err)
	require.NoError(t, db.Model(&types.CareerDocument{}).Where("id = ?", created.Document.ID).Updates(map[string]any{"revision": 50, "version_count": 50}).Error)
	next := careerSourceCommand(types.CareerResume)
	next.DocumentID = created.Document.ID
	next.ExpectedRevision = 50
	_, err = repo.Write(ctx, next)
	require.ErrorIs(t, err, types.ErrCareerSourceLimit)
	for _, pair := range [][2]int{{0, 0}, {101, 0}, {1, -1}, {1, 10001}} {
		_, _, err = repo.List(ctx, types.CareerResume, pair[0], pair[1])
		require.Error(t, err)
	}
	require.NoError(t, db.Migrator().DropTable(&types.CareerSourceBlob{}))
	_, _, err = repo.Download(ctx, created.Document.ID, created.Version.ID)
	require.Error(t, err)
}
func TestCareerDocumentsPostgresMigration(t *testing.T) {
	dsn := os.Getenv("CAREER_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CAREER_TEST_POSTGRES_DSN not set; real PostgreSQL source verification not run")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	schema := "career_sources_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, db.Exec(`CREATE SCHEMA "`+schema+`"`).Error)
	t.Cleanup(func() { _ = db.Exec(`DROP SCHEMA "` + schema + `" CASCADE`).Error; _ = sqlDB.Close() })
	require.NoError(t, db.Exec(`SET search_path TO "`+schema+`"`).Error)
	careerSeedAccess(t, db)
	up, err := os.ReadFile("../../../migrations/versioned/000136_career_private_sources.up.sql")
	require.NoError(t, err)
	require.NoError(t, db.Exec(string(up)).Error)
	// Exercise today's Delete against real155, then remove only these empty
	// newer layers before the original136 rollback/reapply assertion.
	restoreLegacy := careerUpgradeTestSchema(t, db)
	exerciseCareerDocuments(t, NewCareerDocumentRepository(db), db)
	restoreLegacy()
	// Composite FK prevents a source blob from borrowing another owner's version.
	input := careerSourceCommand(types.CareerResume)
	created, err := NewCareerDocumentRepository(db).Write(careerRepoContext(11, "alice"), input)
	require.NoError(t, err)
	require.Error(t, db.Exec(`UPDATE career_source_blobs SET subject_id='web_user:bob' WHERE version_id=?`, created.Version.ID).Error)
	var stored types.CareerSourceBlob
	require.NoError(t, db.Where("version_id=?", created.Version.ID).Take(&stored).Error)
	require.Equal(t, "web_user:alice", stored.SubjectID)
	exerciseCareerSourceQuotaConcurrency(t, dsn, schema, db)
	down, err := os.ReadFile("../../../migrations/versioned/000136_career_private_sources.down.sql")
	require.NoError(t, err)
	require.NoError(t, db.Exec(string(down)).Error)
	require.False(t, db.Migrator().HasTable(&types.CareerSourceBlob{}))
	require.NoError(t, db.Exec(string(up)).Error)
	t.Log(fmt.Sprintf("verified source migration up/down/reapply and scoped CRUD in %s", schema))
}

func exerciseCareerSourceQuotaConcurrency(t *testing.T, dsn, schema string, db *gorm.DB) {
	t.Helper()
	// Independent PostgreSQL connections prove the owner row lock, not a Go mutex.
	parallel, err := gorm.Open(postgres.Open(dsn+" search_path="+schema), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	sqlDB, err := parallel.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(4)
	defer sqlDB.Close()
	ctx := careerRepoContext(11, "quota-race")
	for i := 0; i < 99; i++ {
		doc := types.CareerDocument{ID: uuid.NewString(), TenantID: 11, SubjectID: "web_user:quota-race", Kind: types.CareerResume, Title: "Synthetic quota fixture", Revision: 1, VersionCount: 1, CurrentVersionID: uuid.NewString(), CreatedAt: time.Now(), UpdatedAt: time.Now()}
		require.NoError(t, db.Create(&doc).Error)
	}
	repo := NewCareerDocumentRepository(parallel)
	start := make(chan struct{})
	results := make(chan error, 4)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := repo.Write(ctx, careerSourceCommand(types.CareerResume))
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	successes, limited := 0, 0
	for err := range results {
		if err == nil {
			successes++
		} else if errors.Is(err, types.ErrCareerSourceLimit) {
			limited++
		} else {
			t.Errorf("unexpected concurrent source failure: %v", err)
		}
	}
	require.Equal(t, 1, successes)
	require.Equal(t, 3, limited)
	var count int64
	require.NoError(t, db.Model(&types.CareerDocument{}).Where("subject_id=?", "web_user:quota-race").Count(&count).Error)
	require.EqualValues(t, 100, count)
	require.NoError(t, db.Model(&types.CareerDocumentReceipt{}).Where("subject_id=?", "web_user:quota-race").Count(&count).Error)
	require.EqualValues(t, 1, count)
	// Byte quota arithmetic is tested with synthetic metadata (not a 200MiB file fixture).
	byteCtx := careerRepoContext(11, "bytes-limit")
	created, err := repo.Write(byteCtx, careerSourceCommand(types.CareerResume))
	require.NoError(t, err)
	for i := 2; i <= 20; i++ {
		v := *created.Version
		v.ID = uuid.NewString()
		v.VersionNumber = i
		v.ByteSize = 10 * 1024 * 1024
		require.NoError(t, db.Create(&v).Error)
	}
	require.NoError(t, db.Model(&types.CareerDocumentVersion{}).Where("id=?", created.Version.ID).Update("byte_size", 10*1024*1024-1).Error)
	_, err = repo.Write(byteCtx, careerSourceCommand(types.CareerResume))
	require.ErrorIs(t, err, types.ErrCareerSourceLimit)
}
