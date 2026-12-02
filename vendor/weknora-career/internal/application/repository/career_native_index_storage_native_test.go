//go:build career_native_index

package repository

import (
	"fmt"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

type nativeCorpusStorageProbe struct {
	ID, RelationName, IndexName, OwnerKey string
	RelationOID, IndexOID, IndexFilenode  uint32
}

func nativeIndexActualStoragePG(t *testing.T) *structureFixture {
	t.Helper()
	dsn := os.Getenv("CAREER_NATIVE_INDEX_TEST_POSTGRES_DSN")
	require.NotEmpty(t, dsn, "native-index build requires an explicit synthetic ParadeDB DSN")
	t.Setenv("CAREER_TEST_POSTGRES_DSN", dsn)
	f := nativeIndexStoragePG(t)
	var version string
	require.NoError(t, f.db.Raw("SELECT extversion FROM pg_extension WHERE extname='pg_search'").Scan(&version).Error)
	require.Equal(t, "0.25.11", version)
	require.NoError(t, nativeIndexStorageMigration(t, f, "up"))
	return f
}

func nativeCorpusStorageProbeCreate(t *testing.T, db *gorm.DB) nativeCorpusStorageProbe {
	t.Helper()
	id := uuid.NewString()
	p := nativeCorpusStorageProbe{ID: id, RelationName: "source_" + strings.ReplaceAll(id, "-", ""), IndexName: "search_" + strings.ReplaceAll(id, "-", ""), OwnerKey: structureDigest("11\nweb_user:alice")}
	require.NoError(t, db.Exec(fmt.Sprintf("CREATE TABLE career_private.%s PARTITION OF career_private.corpus_chunks FOR VALUES IN ('%s')", p.RelationName, p.ID)).Error)
	require.NoError(t, db.Exec(fmt.Sprintf(`CREATE INDEX %s ON career_private.%s USING bm25(id,tenant_id,subject_id,policy_id,policy_generation,source_sha256,text_sha256,content) WITH(key_field='id',text_fields='{"content":{"tokenizer":{"type":"chinese_lindera"}}}')`, p.IndexName, p.RelationName)).Error)
	var catalog struct {
		RelationOID   uint32 `gorm:"column:relation_oid"`
		IndexOID      uint32 `gorm:"column:index_oid"`
		IndexFilenode uint32 `gorm:"column:index_filenode"`
	}
	require.NoError(t, db.Raw("SELECT ?::regclass::oid AS relation_oid,?::regclass::oid AS index_oid,pg_relation_filenode(?::regclass) AS index_filenode", "career_private."+p.RelationName, "career_private."+p.IndexName, "career_private."+p.IndexName).Scan(&catalog).Error)
	p.RelationOID, p.IndexOID, p.IndexFilenode = catalog.RelationOID, catalog.IndexOID, catalog.IndexFilenode
	require.NotEmpty(t, p.ID)
	require.NoError(t, db.Exec(`INSERT INTO career_native_index_corpora(id,tenant_id,subject_id,owner_key,generation,relation_name,index_name,relation_oid,index_oid,index_filenode,created_at,updated_at) VALUES(?,11,'web_user:alice',?,1,?,?,?,?,?,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`, p.ID, p.OwnerKey, p.RelationName, p.IndexName, p.RelationOID, p.IndexOID, p.IndexFilenode).Error)
	return p
}

// Direct inserts below are deliberately synthetic storage fixtures. Runtime
// publication must reconstruct and authorize the original source separately.
func nativeCorpusStorageProbePublish(t *testing.T, f *structureFixture, corpus nativeCorpusStorageProbe, content ...string) (*types.CareerNativePolicy, *types.CareerDocumentMutation) {
	t.Helper()
	ctx := careerRepoContext(11, "alice")
	text := "合成😀NATIVE-CORPUS-PRIVATE-CANARY 项目"
	if len(content) > 0 {
		text = content[0]
	}
	source := f.job(t, ctx, text)
	authority := NewCareerNativePrivateRepository(f.db)
	policy, err := authority.CreatePolicy(ctx, types.CareerNativePolicyCreate{DocumentKind: "job", DocumentID: source.Document.ID, VersionID: source.Version.ID, ExplicitConfirm: true, RequestKey: structureDigest(uuid.NewString())})
	require.NoError(t, err)
	var binding types.CareerNativeSourceBinding
	require.NoError(t, f.db.Where("policy_id=?", policy.ID).Take(&binding).Error)
	insert := `INSERT INTO career_private.corpus_chunks(corpus_id,tenant_id,subject_id,policy_id,policy_generation,source_sha256,text_sha256,span_start,span_end,content,chunk_sha256) VALUES(?,11,?,?,1,?,?,0,?,?,?)`
	require.Error(t, f.db.Exec(insert, corpus.ID, "web_user:bob", policy.ID, binding.SourceSHA256, binding.TextSHA256, utf8.RuneCountInString(text), text, structureDigest(text)).Error)
	require.Error(t, f.db.Exec(insert, corpus.ID, "web_user:alice", policy.ID, strings.Repeat("0", 64), binding.TextSHA256, utf8.RuneCountInString(text), text, structureDigest(text)).Error)
	require.Error(t, f.db.Exec(insert, corpus.ID, "web_user:alice", policy.ID, binding.SourceSHA256, binding.TextSHA256, utf8.RuneCountInString(text), text, strings.Repeat("0", 64)).Error)
	require.NoError(t, f.db.Exec(insert, corpus.ID, "web_user:alice", policy.ID, binding.SourceSHA256, binding.TextSHA256, utf8.RuneCountInString(text), text, structureDigest(text)).Error)
	publication := `INSERT INTO career_native_index_publications(policy_id,policy_generation,tenant_id,subject_id,corpus_id,corpus_generation,source_sha256,text_sha256,chunk_count,created_at) VALUES(?,1,11,'web_user:alice',?,1,?,?,?,CURRENT_TIMESTAMP)`
	require.Error(t, f.db.Exec(publication, policy.ID, corpus.ID, binding.SourceSHA256, binding.TextSHA256, 2).Error)
	require.NoError(t, f.db.Exec(publication, policy.ID, corpus.ID, binding.SourceSHA256, binding.TextSHA256, 1).Error)
	return policy, source
}

func TestCareerNativeIndexStorageSourceCascadeAndDurablePhysicalCleanup(t *testing.T) {
	f := nativeIndexActualStoragePG(t)
	corpus := nativeCorpusStorageProbeCreate(t, f.db)
	require.Error(t, f.db.Exec("UPDATE career_native_index_corpora SET subject_id='web_user:bob',owner_key=? WHERE id=?", structureDigest("11\nweb_user:bob"), corpus.ID).Error)
	policy, source := nativeCorpusStorageProbePublish(t, f, corpus)
	decoy, decoySource := nativeCorpusStorageProbePublish(t, f, corpus, strings.Repeat("项目 ", 100)+"未选择的合成来源")
	require.Error(t, f.db.Exec(`UPDATE career_private.corpus_chunks SET content=content||'甲',span_end=span_end+1,chunk_sha256=encode(sha256(convert_to(content||'甲','UTF8')),'hex') WHERE corpus_id=?`, corpus.ID).Error, "even a self-consistent altered quote must not replace original chunks")
	var operatorSchema string
	require.NoError(t, f.db.Raw(`SELECT n.nspname FROM pg_operator o JOIN pg_namespace n ON n.oid=o.oprnamespace JOIN pg_depend d ON d.classid='pg_operator'::regclass AND d.objid=o.oid AND d.deptype='e' JOIN pg_extension e ON d.refobjid=e.oid WHERE o.oprname='|||' AND e.extname='pg_search' AND n.nspname IN('pg_catalog','public','paradedb','pgsearch') AND o.oprleft IN('text'::regtype,'anyelement'::regtype) AND o.oprright='text'::regtype LIMIT 1`).Scan(&operatorSchema).Error)
	require.Contains(t, []string{"pg_catalog", "public", "paradedb", "pgsearch"}, operatorSchema)
	var unfiltered string
	require.NoError(t, f.db.Raw(fmt.Sprintf(`SELECT c.policy_id FROM career_private.%s c WHERE c.content OPERATOR(%s.|||) ? ORDER BY paradedb.score(c.id) DESC,c.id LIMIT 1`, corpus.RelationName, operatorSchema), "项目").Scan(&unfiltered).Error)
	require.Equal(t, decoy.ID, unfiltered, "fixture must put an unselected source ahead of the selected result")
	var hits []struct {
		ID    int64
		Score float64
	}
	query := fmt.Sprintf(`SELECT c.id,paradedb.score(c.id) AS score FROM career_private.%s c WHERE c.tenant_id=? AND c.subject_id=? AND c.policy_id=? AND c.policy_generation=1 AND c.source_sha256=? AND c.text_sha256=? AND c.content OPERATOR(%s.|||) ? ORDER BY score DESC,c.id LIMIT 1`, corpus.RelationName, operatorSchema)
	require.NoError(t, f.db.Raw(query, 11, "web_user:alice", policy.ID, source.Version.SHA256, source.Version.SHA256, "项目").Scan(&hits).Error)
	require.Len(t, hits, 1, "native scope/policy/generation/hash predicates must execute before LIMIT")
	var selectedID int64
	require.NoError(t, f.db.Raw("SELECT id FROM career_private.corpus_chunks WHERE corpus_id=? AND policy_id=?", corpus.ID, policy.ID).Scan(&selectedID).Error)
	require.Positive(t, selectedID)
	require.Equal(t, selectedID, hits[0].ID, "the higher-scored unselected source must not consume the selected source's LIMIT")
	var multiple []struct{ PolicyID string }
	multi := fmt.Sprintf(`SELECT c.policy_id FROM career_private.%s c WHERE c.tenant_id=? AND c.subject_id=? AND c.policy_generation=1 AND ((c.policy_id=? AND c.source_sha256=? AND c.text_sha256=?) OR (c.policy_id=? AND c.source_sha256=? AND c.text_sha256=?)) AND c.content OPERATOR(%s.|||) ? ORDER BY paradedb.score(c.id) DESC,c.id LIMIT 2`, corpus.RelationName, operatorSchema)
	require.NoError(t, f.db.Raw(multi, 11, "web_user:alice", policy.ID, source.Version.SHA256, source.Version.SHA256, decoy.ID, decoySource.Version.SHA256, decoySource.Version.SHA256, "项目").Scan(&multiple).Error)
	require.Len(t, multiple, 2)
	require.ElementsMatch(t, []string{policy.ID, decoy.ID}, []string{multiple[0].PolicyID, multiple[1].PolicyID})
	var foreignHits []struct {
		ID    int64
		Score float64
	}
	foreign := f.db.Raw(query, 11, "web_user:bob", policy.ID, source.Version.SHA256, source.Version.SHA256, "项目").Scan(&foreignHits)
	require.NoError(t, foreign.Error)
	require.Zero(t, foreign.RowsAffected)
	require.Empty(t, foreignHits)
	var wrongHashHits []struct {
		ID    int64
		Score float64
	}
	wrongHash := f.db.Raw(query, 11, "web_user:alice", policy.ID, strings.Repeat("0", 64), source.Version.SHA256, "项目").Scan(&wrongHashHits)
	require.NoError(t, wrongHash.Error)
	require.Zero(t, wrongHash.RowsAffected)
	require.Empty(t, wrongHashHits)
	require.Error(t, nativeIndexStorageMigration(t, f, "down"))
	require.NoError(t, f.source.Delete(careerRepoContext(11, "alice"), types.CareerJob, source.Document.ID, source.Document.Revision))
	var count int64
	require.NoError(t, f.db.Table("career_private.corpus_chunks").Count(&count).Error)
	require.EqualValues(t, 1, count, "source deletion must retain the unrelated source's indexed row")
	require.NoError(t, f.db.Raw("SELECT count(*) FROM career_native_index_publications WHERE policy_id=? AND retired_at IS NOT NULL", policy.ID).Scan(&count).Error)
	require.EqualValues(t, 1, count)
	require.NoError(t, f.db.Raw("SELECT count(*) FROM career_native_purge_intents WHERE policy_id=? AND state='pending'", policy.ID).Scan(&count).Error)
	require.EqualValues(t, 1, count, "FK removal is not a purge acknowledgement")
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='inactive',updated_at=CURRENT_TIMESTAMP WHERE tenant_id=11 AND user_id='alice'").Error)
	require.NoError(t, f.db.Table("career_native_index_corpora").Count(&count).Error)
	require.Zero(t, count)
	require.NoError(t, f.db.Raw("SELECT count(*) FROM career_native_index_cleanup WHERE corpus_id=? AND state='pending'", corpus.ID).Scan(&count).Error)
	require.EqualValues(t, 1, count)
	require.NoError(t, f.db.Exec("DELETE FROM tenants WHERE id=11").Error)
	require.NoError(t, f.db.Raw("SELECT count(*) FROM career_native_index_cleanup WHERE corpus_id=? AND state='pending'", corpus.ID).Scan(&count).Error)
	require.EqualValues(t, 1, count, "physical cleanup must survive tenant deletion")
	lease := uuid.NewString()
	require.NoError(t, f.db.Exec("UPDATE career_native_index_cleanup SET state='running',attempts=attempts+1,lease_token=?,lease_until=clock_timestamp()+interval '1 minute' WHERE corpus_id=? AND state='pending'", lease, corpus.ID).Error)
	finish := `UPDATE career_native_index_cleanup SET state='verified_online',lease_token=NULL,lease_until=NULL,verified_at=CURRENT_TIMESTAMP WHERE corpus_id=? AND lease_token=?`
	require.Error(t, f.db.Exec(finish, corpus.ID, lease).Error, "online relations still exist")
	require.Error(t, f.db.Exec("UPDATE career_native_index_cleanup SET state='running',attempts=attempts+1,lease_token=?,lease_until=clock_timestamp()+interval '1 minute' WHERE corpus_id=?", uuid.NewString(), corpus.ID).Error, "an unexpired claim cannot be stolen")
	require.NoError(t, f.db.Exec("ALTER TABLE career_private."+corpus.RelationName+" RENAME TO retained_relation_probe").Error)
	require.NoError(t, f.db.Exec("ALTER INDEX career_private."+corpus.IndexName+" RENAME TO retained_index_probe").Error)
	require.Error(t, f.db.Exec(finish, corpus.ID, lease).Error, "renaming does not remove the original relation OIDs")
	require.NoError(t, f.db.Exec("ALTER TABLE career_private.retained_relation_probe RENAME TO "+corpus.RelationName).Error)
	require.NoError(t, f.db.Exec("ALTER INDEX career_private.retained_index_probe RENAME TO "+corpus.IndexName).Error)
	require.NoError(t, f.db.Exec("DROP TABLE career_private."+corpus.RelationName).Error)
	stale := f.db.Exec(finish, corpus.ID, uuid.NewString())
	require.NoError(t, stale.Error)
	require.Zero(t, stale.RowsAffected)
	require.NoError(t, f.db.Exec(finish, corpus.ID, lease).Error)
	require.Error(t, f.db.Exec("UPDATE career_native_index_cleanup SET state='pending',verified_at=NULL WHERE corpus_id=?", corpus.ID).Error)
	require.Error(t, f.db.Exec("DELETE FROM career_native_index_cleanup WHERE corpus_id=?", corpus.ID).Error)
	require.Error(t, nativeIndexStorageMigration(t, f, "down"), "verified receipts cannot be silently dropped")
}

func TestCareerNativeIndexStorageRejectsNonisolatedCatalogIdentity(t *testing.T) {
	for _, mode := range []string{"ordinary_table", "wrong_partition_bound", "incomplete_index"} {
		t.Run(mode, func(t *testing.T) {
			f := nativeIndexActualStoragePG(t)
			id := uuid.NewString()
			relation := "source_" + strings.ReplaceAll(id, "-", "")
			index := "search_" + strings.ReplaceAll(id, "-", "")
			if mode == "ordinary_table" {
				require.NoError(t, f.db.Exec("CREATE TABLE career_private."+relation+"(id BIGINT PRIMARY KEY,content TEXT)").Error)
			} else {
				bound := id
				if mode == "wrong_partition_bound" {
					bound = uuid.NewString()
				}
				require.NoError(t, f.db.Exec(fmt.Sprintf("CREATE TABLE career_private.%s PARTITION OF career_private.corpus_chunks FOR VALUES IN ('%s')", relation, bound)).Error)
			}
			require.NoError(t, f.db.Exec(fmt.Sprintf("CREATE INDEX %s ON career_private.%s USING bm25(id,content) WITH(key_field='id')", index, relation)).Error)
			sql := `INSERT INTO career_native_index_corpora(id,tenant_id,subject_id,owner_key,generation,relation_name,index_name,relation_oid,index_oid,index_filenode,created_at,updated_at) VALUES(?,11,'web_user:alice',?,1,?,?,?::regclass::oid,?::regclass::oid,pg_relation_filenode(?::regclass),CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`
			require.Error(t, f.db.Exec(sql, id, structureDigest("11\nweb_user:alice"), relation, index, "career_private."+relation, "career_private."+index, "career_private."+index).Error)
			var count int64
			require.NoError(t, f.db.Table("career_native_index_corpora").Count(&count).Error)
			require.Zero(t, count)
			require.NoError(t, f.db.Table("career_native_index_cleanup").Count(&count).Error)
			require.Zero(t, count, "rejected external objects were never adopted")
		})
	}
}

func TestCareerNativeIndexStoragePrincipalAndTenantInvalidation(t *testing.T) {
	for _, mode := range []string{"user", "tenant_status", "tenant_delete"} {
		t.Run(mode, func(t *testing.T) {
			f := nativeIndexActualStoragePG(t)
			corpus := nativeCorpusStorageProbeCreate(t, f.db)
			nativeCorpusStorageProbePublish(t, f, corpus)
			switch mode {
			case "user":
				require.NoError(t, f.db.Exec("UPDATE users SET is_active=false,updated_at=CURRENT_TIMESTAMP WHERE id='alice'").Error)
			case "tenant_status":
				require.NoError(t, f.db.Exec("UPDATE tenants SET status='inactive' WHERE id=11").Error)
			case "tenant_delete":
				require.NoError(t, f.db.Exec("DELETE FROM tenants WHERE id=11").Error)
			}
			var count int64
			require.NoError(t, f.db.Table("career_native_index_corpora").Count(&count).Error)
			require.Zero(t, count)
			require.NoError(t, f.db.Table("career_private.corpus_chunks").Count(&count).Error)
			require.Zero(t, count)
			require.NoError(t, f.db.Raw("SELECT count(*) FROM career_native_index_cleanup WHERE corpus_id=? AND state='pending'", corpus.ID).Scan(&count).Error)
			require.EqualValues(t, 1, count)
		})
	}
}
