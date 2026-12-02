package repository

import (
	"bytes"
	privatepg "github.com/Tencent/WeKnora/internal/application/repository/retriever/postgres"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"log"
	"os"
	"testing"
	"unicode/utf8"
)

// Real PostgreSQL schema/FK/rollback and fail-closed capability evidence. This is
// NOT a real pg_search search test; no fake operator/index/function is installed.
func TestCareerNativePrivatePostgresIndexFoundationUnavailableAndCascade(t *testing.T) {
	f, authority, ctx, in := nativePrivatePG(t)
	var encoding struct{ Encoding string }
	require.NoError(t, f.db.Raw("SELECT current_setting('server_encoding') AS encoding").Scan(&encoding).Error)
	require.Equal(t, "UTF8", encoding.Encoding, "private span/codepoint tests require a real UTF8 database; initdb must use -E UTF8")
	var exists bool
	require.NoError(t, f.db.Raw("SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_namespace WHERE nspname='career_private')").Scan(&exists).Error)
	if exists {
		t.Skip("fixed private namespace already exists; never overwrite an existing deployment")
	}
	up, err := os.ReadFile("../../../migrations/versioned/000150_career_native_private_chunks.up.sql")
	require.NoError(t, err)
	down, err := os.ReadFile("../../../migrations/versioned/000150_career_native_private_chunks.down.sql")
	require.NoError(t, err)
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(up)).Error }))
	created := true
	t.Cleanup(func() {
		if created {
			require.NoError(t, f.db.Exec("DROP SCHEMA career_private CASCADE").Error)
		}
	})
	policy, err := authority.CreatePolicy(ctx, in)
	require.NoError(t, err)
	var logs bytes.Buffer
	logged := f.db.Session(&gorm.Session{Logger: logger.New(log.New(&logs, "", 0), logger.Config{LogLevel: logger.Info})})
	provider := privatepg.NewCareerPrivateKeywordProvider(logged, NewCareerNativePrivateRepository(logged), privatepg.CareerPrivateKeywordConfig{Enabled: true})
	inspected := provider.Inspect(ctx)
	require.False(t, inspected.Available)
	var extension bool
	require.NoError(t, f.db.Raw("SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_extension WHERE extname='pg_search')").Scan(&extension).Error)
	if !extension {
		require.Equal(t, "extension_unavailable", inspected.Reason)
	}
	matches, err := provider.Search(ctx, []types.CareerNativeSourceSelection{{PolicyID: policy.ID, Generation: 1}}, "PRIVATE-NATIVE-QUERY-NEVER-LOG", 4)
	require.ErrorIs(t, err, privatepg.ErrPrivateKeywordUnavailable)
	require.Nil(t, matches)
	require.NotContains(t, logs.String(), "PRIVATE-NATIVE-QUERY")
	require.NotContains(t, logs.String(), "NATIVE-PRIVATE-CANARY")
	var count int64
	require.NoError(t, f.db.Table("career_private.source_chunks").Count(&count).Error)
	require.Zero(t, count)
	// Synthetic fixture-only row proves the storage FK; no production index API
	// exists and this insert is not a claim of index publication or BM25 readiness.
	var binding types.CareerNativeSourceBinding
	require.NoError(t, f.db.Where("policy_id=?", policy.ID).Take(&binding).Error)
	content := "合成😀片段"
	insert := `INSERT INTO career_private.source_chunks(tenant_id,subject_id,policy_id,policy_generation,source_sha256,text_sha256,span_start,span_end,content,chunk_sha256) VALUES(?,?,?,?,?,?,?,?,?,?)`
	require.Error(t, f.db.Exec(insert, 11, "web_user:bob", policy.ID, 1, binding.SourceSHA256, binding.TextSHA256, 0, utf8.RuneCountInString(content), content, structureDigest(content)).Error)
	require.NoError(t, f.db.Exec(insert, 11, "web_user:alice", policy.ID, 1, binding.SourceSHA256, binding.TextSHA256, 0, utf8.RuneCountInString(content), content, structureDigest(content)).Error)
	require.Error(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	require.NoError(t, f.db.Table("career_private.source_chunks").Count(&count).Error)
	require.EqualValues(t, 1, count)
	require.NoError(t, f.source.Delete(ctx, in.DocumentKind, in.DocumentID, 1))
	require.NoError(t, f.db.Table("career_private.source_chunks").Count(&count).Error)
	require.Zero(t, count)
	gone, err := authority.GetPolicy(ctx, policy.ID)
	require.NoError(t, err)
	require.EqualValues(t, 2, gone.Generation)
	require.Equal(t, "tombstoned", gone.Status)
	purges, err := authority.PendingPurges(ctx, 20)
	require.NoError(t, err)
	require.NotEmpty(t, purges)

	// Explicit revocation with an indexed fixture removes only its bound chunks.
	// Tenant deletion also cascades online rows, not external-index/backup proof.
	addFixtureChunk := func(label string) string {
		job := f.job(t, ctx, label)
		p, e := authority.CreatePolicy(ctx, types.CareerNativePolicyCreate{DocumentKind: "job", DocumentID: job.Document.ID, VersionID: job.Version.ID, RequestKey: structureDigest(uuid.NewString()), ExplicitConfirm: true})
		require.NoError(t, e)
		var b types.CareerNativeSourceBinding
		require.NoError(t, f.db.Where("policy_id=?", p.ID).Take(&b).Error)
		require.NoError(t, f.db.Exec(insert, 11, "web_user:alice", p.ID, 1, b.SourceSHA256, b.TextSHA256, 0, utf8.RuneCountInString(content), content, structureDigest(content)).Error)
		return p.ID
	}
	explicit := addFixtureChunk("合成-显式撤销")
	_, err = authority.TombstonePolicy(ctx, explicit, 1)
	require.NoError(t, err)
	require.NoError(t, f.db.Table("career_private.source_chunks").Where("policy_id=?", explicit).Count(&count).Error)
	require.Zero(t, count)
	tenantPolicy := addFixtureChunk("合成-租户删除")
	require.NoError(t, f.db.Exec("DELETE FROM tenants WHERE id=11").Error)
	require.NoError(t, f.db.Table("career_private.source_chunks").Where("policy_id=?", tenantPolicy).Count(&count).Error)
	require.Zero(t, count)
	// Empty down must not cascade through a future unrelated namespace object.
	require.NoError(t, f.db.Exec("CREATE TABLE career_private.extra_test_guard(id integer)").Error)
	require.Error(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	require.NoError(t, f.db.Table("career_private.source_chunks").Count(&count).Error)
	require.NoError(t, f.db.Exec("DROP TABLE career_private.extra_test_guard").Error)
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	created = false
}
