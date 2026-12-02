package repository

import (
	"context"
	"database/sql"
	"github.com/Tencent/WeKnora/internal/types"
	pgmigrate "github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Storage probes use the existing real owner/source fixture. They are not a
// production publication API and never authorize HTTP callers from fixture IDs.
func nativeIndexStorageMigration(t *testing.T, f *structureFixture, direction string) error {
	t.Helper()
	return nativeIndexMigrationFile(t, f, "000157_career_native_owner_corpora", direction)
}

func nativeIndexMigrationFile(t *testing.T, f *structureFixture, name, direction string) error {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../../../migrations/versioned", name+"."+direction+".sql"))
	require.NoError(t, err)
	// Exercise the same whole-file lib/pq driver path as production, including
	// implicit transaction behavior for LOCK and failed multi-statement DOWN.
	dsn := f.dsn
	if strings.Contains(dsn, "://") {
		u, e := url.Parse(dsn)
		require.NoError(t, e)
		q := u.Query()
		q.Set("search_path", f.schema)
		u.RawQuery = q.Encode()
		dsn = u.String()
	} else {
		dsn += " search_path=" + f.schema
	}
	connection, e := sql.Open("postgres", dsn)
	require.NoError(t, e)
	driver, e := pgmigrate.WithInstance(connection, &pgmigrate.Config{SchemaName: f.schema, MigrationsTable: "native_corpus_probe_versions"})
	if e != nil {
		_ = connection.Close()
		require.NoError(t, e)
	}
	defer func() { require.NoError(t, driver.Close()) }()
	return driver.Run(strings.NewReader(string(data)))
}

func TestCareerNativeIndexPurgeStorageMigrationAndNeverPublished(t *testing.T) {
	f := nativeIndexStoragePG(t)
	require.NoError(t, nativeIndexStorageMigration(t, f, "up"))
	require.NoError(t, nativeIndexMigrationFile(t, f, "000158_career_native_index_purge_receipts", "up"))
	require.NoError(t, f.db.Exec("CREATE VIEW retained_purge_dependency_probe AS SELECT intent_id FROM career_native_index_purge_receipts").Error)
	require.Error(t, nativeIndexMigrationFile(t, f, "000158_career_native_index_purge_receipts", "down"))
	var restored int64
	require.NoError(t, f.db.Raw("SELECT count(*) FROM pg_trigger WHERE tgname='career_native_index_rebuilt_receipts' AND NOT tgisinternal").Scan(&restored).Error)
	require.EqualValues(t, 1, restored)
	require.NoError(t, f.db.Exec("DROP VIEW retained_purge_dependency_probe").Error)
	require.NoError(t, nativeIndexMigrationFile(t, f, "000158_career_native_index_purge_receipts", "down"))
	require.NoError(t, nativeIndexMigrationFile(t, f, "000158_career_native_index_purge_receipts", "up"))
	ctx := careerRepoContext(11, "alice")
	job := f.job(t, ctx, "合成从未发布岗位")
	p, e := NewCareerNativePrivateRepository(f.db).CreatePolicy(ctx, types.CareerNativePolicyCreate{DocumentKind: "job", DocumentID: job.Document.ID, VersionID: job.Version.ID, ExplicitConfirm: true, RequestKey: structureDigest(uuid.NewString())})
	require.NoError(t, e)
	require.NoError(t, f.source.Delete(ctx, "job", job.Document.ID, 1))
	require.Error(t, f.db.Exec("UPDATE career_native_purge_intents SET state='verified_online' WHERE policy_id=?", p.ID).Error)
	done, e := NewCareerNativeIndexMaintenanceRepository(f.db).RebuildNext(context.Background())
	require.NoError(t, e)
	require.True(t, done)
	var d types.CareerNativePurgeIntent
	require.NoError(t, f.db.Take(&d, "policy_id=?", p.ID).Error)
	require.Equal(t, "never_published", d.State)
	var receipt nativeIndexPurgeReceipt
	require.NoError(t, f.db.Take(&receipt, "intent_id=?", d.ID).Error)
	require.Equal(t, "never_published", receipt.Method)
	require.Nil(t, receipt.CorpusID)
	require.Error(t, f.db.Exec("DELETE FROM career_native_index_purge_receipts WHERE intent_id=?", d.ID).Error)
	require.Error(t, nativeIndexMigrationFile(t, f, "000158_career_native_index_purge_receipts", "down"))
	done, e = NewCareerNativeIndexMaintenanceRepository(f.db).RebuildNext(context.Background())
	require.NoError(t, e)
	require.False(t, done)
}

func TestCareerNativeIndexHeapStorageMigrationRollback(t *testing.T) {
	f := nativeIndexStoragePG(t)
	require.NoError(t, nativeIndexStorageMigration(t, f, "up"))
	require.NoError(t, nativeIndexMigrationFile(t, f, "000158_career_native_index_purge_receipts", "up"))
	require.NoError(t, nativeIndexMigrationFile(t, f, "000159_career_native_visible_heap", "up"))
	require.NoError(t, nativeIndexMigrationFile(t, f, "000159_career_native_visible_heap", "down"))
	require.NoError(t, nativeIndexMigrationFile(t, f, "000159_career_native_visible_heap", "up"))
	require.NoError(t, f.db.Exec("CREATE VIEW retained_heap_probe AS SELECT corpus_id FROM career_native_index_heap_states").Error)
	require.Error(t, nativeIndexMigrationFile(t, f, "000159_career_native_visible_heap", "down"))
	var restored int64
	require.NoError(t, f.db.Raw("SELECT count(*) FROM pg_trigger WHERE tgname='career_native_index_heap_created' AND NOT tgisinternal").Scan(&restored).Error)
	require.EqualValues(t, 1, restored)
	require.NoError(t, f.db.Exec("DROP VIEW retained_heap_probe").Error)
	require.NoError(t, nativeIndexMigrationFile(t, f, "000159_career_native_visible_heap", "down"))
}

func nativeIndexStoragePG(t *testing.T) *structureFixture {
	t.Helper()
	f, _, _, _ := nativePrivatePG(t)
	var exists bool
	require.NoError(t, f.db.Raw("SELECT EXISTS(SELECT 1 FROM pg_namespace WHERE nspname='career_private')").Scan(&exists).Error)
	require.False(t, exists, "requires an isolated test database; never replace a private namespace")
	data, err := os.ReadFile("../../../migrations/versioned/000150_career_native_private_chunks.up.sql")
	require.NoError(t, err)
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(data)).Error }))
	t.Cleanup(func() { require.NoError(t, f.db.Exec("DROP SCHEMA career_private CASCADE").Error) })
	return f
}

func TestCareerNativeIndexStorageEmptyMigrationRollbackAndNoExtensionInstallation(t *testing.T) {
	f := nativeIndexStoragePG(t)
	var before, after int64
	require.NoError(t, f.db.Raw("SELECT count(*) FROM pg_extension WHERE extname IN ('pg_search','vector')").Scan(&before).Error)
	require.NoError(t, nativeIndexStorageMigration(t, f, "up"))
	require.NoError(t, f.db.Raw("SELECT count(*) FROM pg_extension WHERE extname IN ('pg_search','vector')").Scan(&after).Error)
	require.Equal(t, before, after)
	require.NoError(t, nativeIndexStorageMigration(t, f, "down"))
	require.NoError(t, nativeIndexStorageMigration(t, f, "up"))
	// RESTRICT and transaction rollback must preserve an unknown extra object
	// and restore every lifecycle trigger if down encounters a dependency.
	require.NoError(t, f.db.Exec("CREATE VIEW retained_probe AS SELECT id FROM career_native_index_corpora").Error)
	require.Error(t, nativeIndexStorageMigration(t, f, "down"))
	var count int64
	require.NoError(t, f.db.Raw("SELECT count(*) FROM pg_trigger WHERE tgname='career_native_index_member_changed' AND NOT tgisinternal").Scan(&count).Error)
	require.EqualValues(t, 1, count)
	require.NoError(t, f.db.Exec("SELECT * FROM retained_probe").Error)
	require.NoError(t, f.db.Exec("DROP VIEW retained_probe").Error)
	require.NoError(t, nativeIndexStorageMigration(t, f, "down"))
}
