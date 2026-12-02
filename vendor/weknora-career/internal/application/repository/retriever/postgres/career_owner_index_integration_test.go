//go:build career_native_index

package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// These are native engine/storage probes, not proof of Career publication,
// authenticated retrieval, model quality, vector search or safe purge workers.
// Only newly generated scratch relations and conspicuously synthetic text exist.
func ownerIndexPG(t *testing.T) (*gorm.DB, string) {
	t.Helper()
	dsn := os.Getenv("CAREER_NATIVE_INDEX_TEST_POSTGRES_DSN")
	require.NotEmpty(t, dsn, "native-index build requires an explicit synthetic ParadeDB DSN")
	db, err := gorm.Open(gormpostgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	t.Cleanup(cancel)
	db = db.WithContext(ctx)
	var info struct{ Database, Encoding, Extension string }
	require.NoError(t, db.Raw(`SELECT current_database() AS database,
 current_setting('server_encoding') AS encoding,
 (SELECT extversion FROM pg_extension WHERE extname='pg_search') AS extension`).Scan(&info).Error)
	require.True(t, strings.HasPrefix(info.Database, "career_"), "use a named synthetic Career database")
	require.Equal(t, "UTF8", info.Encoding)
	require.Equal(t, "0.25.11", info.Extension, "a version change needs separate engine acceptance")
	schema := "career_owner_probe_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, db.Exec("CREATE SCHEMA "+schema).Error)
	t.Cleanup(func() {
		// Cleanup must still work if the probe's query context has expired.
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		clean := db.WithContext(cleanup)
		require.NoError(t, clean.Exec("DROP SCHEMA "+schema+" CASCADE").Error)
		var count int64
		require.NoError(t, clean.Raw("SELECT count(*) FROM pg_namespace WHERE nspname=?", schema).Scan(&count).Error)
		require.Zero(t, count, "scratch schema must not survive the probe")
	})
	return db, schema
}

type ownerProbeHit struct {
	ID    int64
	Score float64
}

func ownerProbeSearch(t *testing.T, db *gorm.DB, relation, query string, filterOwner bool) []ownerProbeHit {
	t.Helper()
	// Relation identifiers are generated test-only names, never request input.
	where, args := "content ||| ?", []any{query}
	if filterOwner {
		where, args = "owner='A' AND content ||| ?", []any{query}
	}
	var result []ownerProbeHit
	require.NoError(t, db.Raw("SELECT id,paradedb.score(id) AS score FROM "+relation+" WHERE "+where+" ORDER BY paradedb.score(id) DESC,id LIMIT 20", args...).Scan(&result).Error)
	return result
}

func TestCareerOwnerIndexNativeStatisticsIsolationAndSharedNegativeControl(t *testing.T) {
	db, schema := ownerIndexPG(t)
	for _, table := range []string{"owner_a", "owner_b", "shared"} {
		extra := ""
		if table == "shared" {
			extra = ",owner TEXT NOT NULL"
		}
		require.NoError(t, db.Exec("CREATE TABLE "+schema+"."+table+"(id BIGINT PRIMARY KEY,content TEXT NOT NULL"+extra+")").Error)
	}
	a, b, shared := schema+".owner_a", schema+".owner_b", schema+".shared"
	require.NoError(t, db.Exec("INSERT INTO "+a+" VALUES(1,repeat('quasar ',10)||repeat('alpha ',90)),(2,'quasar beta')").Error)
	require.NoError(t, db.Exec("INSERT INTO "+shared+" SELECT id,content,'A' FROM "+a).Error)
	for _, table := range []string{"owner_a", "owner_b", "shared"} {
		columns := "id,content"
		if table == "shared" {
			columns += ",owner"
		}
		require.NoError(t, db.Exec("CREATE INDEX "+table+"_bm25 ON "+schema+"."+table+" USING bm25("+columns+") WITH(key_field='id')").Error)
	}
	before := ownerProbeSearch(t, db, a, "quasar", false)
	sharedBefore := ownerProbeSearch(t, db, shared, "quasar", true)
	require.Len(t, before, 2)
	require.EqualValues(t, 1, before[0].ID)
	require.Equal(t, before, sharedBefore)
	// B's corpus does not contain the query. Its length/frequency statistics
	// still change A's ranking when both owners share the same native index.
	require.NoError(t, db.Exec("INSERT INTO "+b+" SELECT i,'rival' FROM generate_series(1001,2000) i").Error)
	require.NoError(t, db.Exec("INSERT INTO "+shared+" SELECT id,content,'B' FROM "+b).Error)
	after := ownerProbeSearch(t, db, a, "quasar", false)
	sharedAfter := ownerProbeSearch(t, db, shared, "quasar", true)
	require.Equal(t, before, after)
	require.Len(t, sharedAfter, 2)
	require.EqualValues(t, 2, sharedAfter[0].ID, "owner filtering does not prevent cross-owner statistics changing rank")
	require.EqualValues(t, 1, sharedAfter[1].ID)
	t.Logf("isolated score/rank stable; shared filtered rank changed 1,2 -> 2,1; synthetic only")
}

func TestCareerOwnerIndexNativeCommittedDeletionAndRebuild(t *testing.T) {
	db, schema := ownerIndexPG(t)
	pool, e := db.DB()
	require.NoError(t, e)
	pool.SetMaxOpenConns(2)
	// PostgreSQL list partitions retain a single standard parent/FK boundary;
	// each owner queries its own physical child and its independent BM25 index.
	require.NoError(t, db.Exec("CREATE TABLE "+schema+".chunks(corpus UUID NOT NULL,id BIGINT GENERATED ALWAYS AS IDENTITY,content TEXT NOT NULL,PRIMARY KEY(corpus,id)) PARTITION BY LIST(corpus)").Error)
	require.NoError(t, db.Exec("CREATE TABLE "+schema+".owner_a PARTITION OF "+schema+".chunks FOR VALUES IN ('00000000-0000-4000-8000-000000000001')").Error)
	require.NoError(t, db.Exec("CREATE TABLE "+schema+".reference(id BIGINT PRIMARY KEY,content TEXT NOT NULL)").Error)
	require.NoError(t, db.Exec("INSERT INTO "+schema+".chunks(corpus,content) VALUES('00000000-0000-4000-8000-000000000001','quasar deletedcanary'),('00000000-0000-4000-8000-000000000001','quasar retained')").Error)
	require.NoError(t, db.Exec("INSERT INTO "+schema+".reference VALUES(2,'quasar retained')").Error)
	for _, table := range []string{"owner_a", "reference"} {
		require.NoError(t, db.Exec("CREATE INDEX "+table+"_bm25 ON "+schema+"."+table+" USING bm25(id,content) WITH(key_field='id')").Error)
	}
	var oldFile int64
	require.NoError(t, db.Raw("SELECT pg_relation_filenode(?::regclass)", schema+".owner_a_bm25").Scan(&oldFile).Error)
	require.Positive(t, oldFile)
	before := ownerProbeSearch(t, db, schema+".owner_a", "quasar", false)
	require.Len(t, before, 2)
	// An unrelated old snapshot pins recently-dead tuples without locking the
	// target heap. REINDEX alone is not a sufficient statistics-purge protocol.
	reader := db.Begin(&sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	require.NoError(t, reader.Error)
	defer func() { require.NoError(t, reader.Rollback().Error) }()
	var pinned int64
	require.NoError(t, reader.Raw("SELECT count(*) FROM "+schema+".reference").Scan(&pinned).Error)
	// These are separate committed statements. Rebuilding within the deleting
	// transaction is not evidence of a fresh committed-corpus snapshot.
	require.NoError(t, db.Exec("DELETE FROM "+schema+".chunks WHERE id=1").Error)
	require.Empty(t, ownerProbeSearch(t, db, schema+".owner_a", "deletedcanary", false))
	require.NoError(t, db.Exec("REINDEX INDEX "+schema+".owner_a_bm25").Error)
	stale := ownerProbeSearch(t, db, schema+".owner_a", "quasar", false)
	freshReference := ownerProbeSearch(t, db, schema+".reference", "quasar", false)
	require.Len(t, stale, 1)
	require.Len(t, freshReference, 1)
	t.Logf("held unrelated snapshot: REINDEX-only %.9f, fresh reference %.9f; visible-heap rebuild below must match", stale[0].Score, freshReference[0].Score)
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("CREATE TEMP TABLE visible_owner_rebuild ON COMMIT DROP AS SELECT * FROM " + schema + ".owner_a").Error; e != nil {
			return e
		}
		if e := tx.Exec("TRUNCATE TABLE ONLY " + schema + ".owner_a CONTINUE IDENTITY RESTRICT").Error; e != nil {
			return e
		}
		if e := tx.Exec("INSERT INTO " + schema + ".owner_a OVERRIDING SYSTEM VALUE SELECT * FROM visible_owner_rebuild").Error; e != nil {
			return e
		}
		return tx.Exec("REINDEX INDEX " + schema + ".owner_a_bm25").Error
	}))
	var newFile int64
	require.NoError(t, db.Raw("SELECT pg_relation_filenode(?::regclass)", schema+".owner_a_bm25").Scan(&newFile).Error)
	require.Positive(t, newFile)
	require.NotEqual(t, oldFile, newFile)
	after := ownerProbeSearch(t, db, schema+".owner_a", "quasar", false)
	reference := ownerProbeSearch(t, db, schema+".reference", "quasar", false)
	require.Len(t, after, 1)
	require.Len(t, reference, 1)
	require.EqualValues(t, 2, after[0].ID)
	require.InDelta(t, reference[0].Score, after[0].Score, 0.000001, "rebuilt statistics must match a fresh index of the retained corpus")
	require.Empty(t, ownerProbeSearch(t, db, schema+".owner_a", "deletedcanary", false))
	t.Logf("committed delete -> fresh native rebuild -> retained reference score; old/new files differ")
}

func TestCareerOwnerIndexNativeChineseTokenizer(t *testing.T) {
	db, schema := ownerIndexPG(t)
	require.NoError(t, db.Exec("CREATE TABLE "+schema+".chinese(id BIGINT PRIMARY KEY,content TEXT NOT NULL)").Error)
	require.NoError(t, db.Exec("INSERT INTO "+schema+".chinese VALUES(1,?),(2,?)", "合成验收：后端项目使用数据库事务与检索。", "合成验收：仅用于中文定位，不代表真实经历。").Error)
	ddl := fmt.Sprintf(`CREATE INDEX chinese_bm25 ON %s.chinese USING bm25(id,content)
 WITH(key_field='id',text_fields='{"content":{"tokenizer":{"type":"chinese_lindera"}}}')`, schema)
	require.NoError(t, db.Exec(ddl).Error)
	hits := ownerProbeSearch(t, db, schema+".chinese", "项目", false)
	require.Len(t, hits, 1)
	require.EqualValues(t, 1, hits[0].ID)
}
