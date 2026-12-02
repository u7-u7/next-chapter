//go:build career_native_index

package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Native-only external integration tests share this isolated synthetic schema;
// this helper is compiled solely into the package-under-test, never production.
func NativeKnowledgeAcceptanceDB(t *testing.T) *gorm.DB {
	t.Helper()
	return nativeIndexMaintenancePG(t).db
}

// Real scoped source/composition rows for the external credential/worker test.
// The consent input is conspicuously synthetic; no parser/vendor is contacted.
func NativeCredentialGenerationFixture(t *testing.T) (*gorm.DB, types.CareerGenerationCreate, []byte) {
	t.Helper()
	f := generationPG(t)
	ctx, command := f.generationCommand(t)
	composition, e := f.compositions.Get(ctx, command.CompositionID, 0)
	require.NoError(t, e)
	sources, e := f.compositions.Sources(ctx, composition.Basis.Resume.StructureID, composition.Basis.Resume.Revision, composition.Basis.Job.StructureID, composition.Basis.Job.Revision)
	require.NoError(t, e)
	prepared, e := generationPrepared(sources, composition.BoundaryReview)
	require.NoError(t, e)
	order := []string{}
	for _, group := range prepared.ModelInput().Groups {
		order = append(order, group.ID)
	}
	proposal, e := json.Marshal(map[string]any{"group_order": order, "requirement_links": []any{}})
	require.NoError(t, e)
	return f.db, command, proposal
}

func nativeIndexMaintenancePG(t *testing.T) *structureFixture {
	t.Helper()
	f := nativeIndexActualStoragePG(t)
	require.NoError(t, nativeIndexMigrationFile(t, f, "000158_career_native_index_purge_receipts", "up"))
	require.NoError(t, nativeIndexMigrationFile(t, f, "000159_career_native_visible_heap", "up"))
	return f
}
func nativeIndexMaintenanceCorpus(t *testing.T, f *structureFixture, tenant uint64, user string) nativeIndexCorpus {
	t.Helper()
	var c nativeIndexCorpus
	require.NoError(t, f.db.Take(&c, "tenant_id=? AND subject_id=?", tenant, "web_user:"+user).Error)
	return c
}
func nativeIndexMaintenancePublish(t *testing.T, f *structureFixture, ctx context.Context, text string) (*types.CareerNativePolicy, *types.CareerDocumentMutation) {
	t.Helper()
	p, d := nativeIndexRuntimePolicy(t, f, ctx, text)
	_, e := NewCareerNativeIndexRepository(f.db).Publish(ctx, nativeIndexRuntimeCommand(p))
	require.NoError(t, e)
	return p, d
}
func nativeIndexMaintenanceAbsent(t *testing.T, f *structureFixture, c nativeIndexCorpus) {
	t.Helper()
	var n int64
	require.NoError(t, f.db.Raw("SELECT count(*) FROM pg_catalog.pg_class WHERE oid IN(?::oid,?::oid) OR oid=to_regclass(?) OR oid=to_regclass(?)", c.RelationOID, c.IndexOID, "career_private."+c.RelationName, "career_private."+c.IndexName).Scan(&n).Error)
	require.Zero(t, n)
}

func TestCareerNativeIndexMaintenanceCommittedRebuild(t *testing.T) {
	f := nativeIndexMaintenancePG(t)
	ctx := careerRepoContext(11, "alice")
	keep, _ := nativeIndexMaintenancePublish(t, f, ctx, "quasar retained")
	doomed, source := nativeIndexMaintenancePublish(t, f, ctx, strings.Repeat("quasar ", 80)+"deletedcanary")
	before := nativeIndexMaintenanceCorpus(t, f, 11, "alice")
	reader := structureParallel(t, f).Begin(&sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	require.NoError(t, reader.Error)
	defer func() { require.NoError(t, reader.Rollback().Error) }()
	var pinned int64
	require.NoError(t, reader.Raw("SELECT count(*) FROM tenants WHERE id=11").Scan(&pinned).Error)
	require.NoError(t, f.source.Delete(ctx, "job", source.Document.ID, 1))
	query := types.CareerNativeIndexSearch{Selections: []types.CareerNativeSourceSelection{{PolicyID: keep.ID, Generation: 1}}, Query: "quasar", TopK: 20}
	r := NewCareerNativeIndexRepository(f.db)
	hits, e := r.Search(ctx, query)
	require.ErrorIs(t, e, types.ErrCareerNativeIndexUnavailable)
	require.Nil(t, hits)
	var d types.CareerNativePurgeIntent
	require.NoError(t, f.db.Take(&d, "policy_id=?", doomed.ID).Error)
	fake := nativeIndexReceipt(d, "index_rebuilt")
	fake.CorpusID = &before.ID
	fake.CorpusGeneration = &before.Generation
	fake.RelationOID = &before.RelationOID
	fake.IndexOID = &before.IndexOID
	fake.OldFilenode = &before.IndexFilenode
	fake.NewFilenode = &before.IndexFilenode
	require.Error(t, f.db.Create(&fake).Error, "no direct fake rebuild acknowledgement")
	done, e := NewCareerNativeIndexMaintenanceRepository(f.db).RebuildNext(context.Background())
	require.NoError(t, e)
	require.True(t, done)
	after := nativeIndexMaintenanceCorpus(t, f, 11, "alice")
	require.Equal(t, before.ID, after.ID)
	require.Equal(t, before.IndexOID, after.IndexOID)
	require.NotEqual(t, before.IndexFilenode, after.IndexFilenode)
	require.Equal(t, before.Generation+1, after.Generation)
	var receipt nativeIndexPurgeReceipt
	require.NoError(t, f.db.Take(&receipt, "intent_id=?", d.ID).Error)
	require.Equal(t, "index_rebuilt", receipt.Method)
	require.Equal(t, &before.IndexFilenode, receipt.OldFilenode)
	require.Equal(t, &after.IndexFilenode, receipt.NewFilenode)
	hits, e = r.Search(ctx, query)
	require.NoError(t, e)
	require.Len(t, hits, 1)
	require.Equal(t, "quasar retained", hits[0].Evidence.Quote)
	// Build an independent native reference from only committed surviving rows.
	// Matching scores prove more than merely filtering out deleted heap tuples.
	require.NoError(t, f.db.Exec(fmt.Sprintf("CREATE TABLE fresh_native_reference AS SELECT corpus_id,id,tenant_id,subject_id,policy_id,policy_generation,source_sha256,text_sha256,content FROM career_private.%s", after.RelationName)).Error)
	require.NoError(t, f.db.Exec(`CREATE INDEX fresh_native_reference_bm25 ON fresh_native_reference USING bm25(id,tenant_id,subject_id,policy_id,policy_generation,source_sha256,text_sha256,content) WITH(key_field='id',text_fields='{"content":{"tokenizer":{"type":"chinese_lindera"}}}')`).Error)
	var reference []struct{ Score float64 }
	// Native predicate pushdown contributes metadata terms to score, too. Use
	// the same full owner/source/hash predicates, rather than a content-only
	// oracle with a different score expression. The reference index is fresh.
	var binding types.CareerNativeSourceBinding
	require.NoError(t, f.db.Take(&binding, "policy_id=?", keep.ID).Error)
	require.NoError(t, f.db.Raw(`SELECT paradedb.score(c.id) AS score FROM fresh_native_reference c
 JOIN career_native_source_policies p ON p.id=c.policy_id AND p.generation=c.policy_generation AND p.tenant_id=c.tenant_id AND p.subject_id=c.subject_id
 JOIN career_native_source_bindings b ON b.policy_id=c.policy_id AND b.generation=c.policy_generation AND b.tenant_id=c.tenant_id AND b.subject_id=c.subject_id
 WHERE c.tenant_id=? AND c.subject_id=? AND p.scope='career_private' AND p.status='active'
 AND b.source_sha256=c.source_sha256 AND b.text_sha256=c.text_sha256
 AND (c.policy_id=? AND c.policy_generation=? AND c.source_sha256=? AND c.text_sha256=?)
 AND c.content OPERATOR(pg_catalog.|||) ? AND c.corpus_id=? ORDER BY score DESC,c.id ASC LIMIT ?`, 11, "web_user:alice", keep.ID, 1, binding.SourceSHA256, binding.TextSHA256, query.Query, after.ID, 20).Scan(&reference).Error)
	require.Len(t, reference, 1)
	require.Equal(t, reference[0].Score, hits[0].Score)
	query.Query = "deletedcanary"
	hits, e = r.Search(ctx, query)
	require.NoError(t, e)
	require.Empty(t, hits)
	pending, e := NewCareerNativePrivateRepository(f.db).PendingPurges(ctx, 20)
	require.NoError(t, e)
	require.Empty(t, pending)
	done, e = NewCareerNativeIndexMaintenanceRepository(f.db).RebuildNext(context.Background())
	require.NoError(t, e)
	require.False(t, done)
	require.Error(t, f.db.Exec("UPDATE career_native_index_purge_receipts SET method='never_published' WHERE intent_id=?", d.ID).Error)
	require.NoError(t, f.db.Exec("DELETE FROM tenants WHERE id=11").Error)
	var remaining int64
	require.NoError(t, f.db.Model(&nativeIndexPurgeReceipt{}).Count(&remaining).Error)
	require.Zero(t, remaining, "tenant cascade may erase source receipts, but the independent physical cleanup outbox remains")
	require.NoError(t, f.db.Table("career_native_index_cleanup").Where("corpus_id=? AND state='pending'", before.ID).Count(&remaining).Error)
	require.EqualValues(t, 1, remaining)
}

func TestCareerNativeIndexMaintenanceLegacyHeapRepair(t *testing.T) {
	f := nativeIndexActualStoragePG(t)
	require.NoError(t, nativeIndexMigrationFile(t, f, "000158_career_native_index_purge_receipts", "up"))
	c := nativeCorpusStorageProbeCreate(t, f.db)
	p, _ := nativeCorpusStorageProbePublish(t, f, c)
	require.NoError(t, nativeIndexMigrationFile(t, f, "000159_career_native_visible_heap", "up"))
	r := NewCareerNativeIndexRepository(f.db)
	ctx := careerRepoContext(11, "alice")
	query := types.CareerNativeIndexSearch{Selections: []types.CareerNativeSourceSelection{{PolicyID: p.ID, Generation: 1}}, Query: "项目", TopK: 1}
	hits, e := r.Search(ctx, query)
	require.ErrorIs(t, e, types.ErrCareerNativeIndexUnavailable)
	require.Nil(t, hits)
	require.Error(t, f.db.Exec("UPDATE career_native_index_heap_states SET needs_rebuild=false,verified_at=clock_timestamp() WHERE corpus_id=?", c.ID).Error)
	require.NoError(t, f.db.Exec("REINDEX INDEX career_private."+c.IndexName).Error)
	require.NoError(t, f.db.Exec("UPDATE career_native_index_corpora SET generation=generation+1,index_filenode=pg_relation_filenode(index_oid),updated_at=clock_timestamp() WHERE id=?", c.ID).Error)
	hits, e = r.Search(ctx, query)
	require.ErrorIs(t, e, types.ErrCareerNativeIndexUnavailable)
	require.Nil(t, hits, "index-file replacement alone must not clear legacy repair")
	done, e := NewCareerNativeIndexMaintenanceRepository(f.db).RebuildNext(context.Background())
	require.NoError(t, e)
	require.True(t, done)
	hits, e = r.Search(ctx, query)
	require.NoError(t, e)
	require.Len(t, hits, 1)
	require.Error(t, nativeIndexMigrationFile(t, f, "000159_career_native_visible_heap", "down"))
}

func TestCareerNativeIndexMaintenanceTenantDeletion(t *testing.T) {
	f := nativeIndexMaintenancePG(t)
	ctx := careerRepoContext(11, "alice")
	nativeIndexMaintenancePublish(t, f, ctx, "合成 tenant deletion canary")
	old := nativeIndexMaintenanceCorpus(t, f, 11, "alice")
	require.NoError(t, f.db.Exec("DELETE FROM tenants WHERE id=11").Error)
	otherCtx := careerRepoContext(12, "alice")
	other, _ := nativeIndexMaintenancePublish(t, f, otherCtx, "合成 another tenant retained")
	fresh := nativeIndexMaintenanceCorpus(t, f, 12, "alice")
	r := NewCareerNativeIndexMaintenanceRepository(structureParallel(t, f))
	type claimResult struct {
		lease *types.CareerNativeIndexCleanupLease
		err   error
	}
	claims := make(chan claimResult, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			value, e := r.ClaimCleanup(context.Background())
			claims <- claimResult{value, e}
		}()
	}
	wg.Wait()
	close(claims)
	var lease *types.CareerNativeIndexCleanupLease
	for result := range claims {
		require.NoError(t, result.err)
		if result.lease != nil {
			require.Nil(t, lease, "only one worker may claim a pending task")
			lease = result.lease
		}
	}
	require.NotNil(t, lease)
	require.Equal(t, old.ID, lease.CorpusID)
	done, e := r.CompleteCleanup(context.Background(), *lease)
	require.NoError(t, e)
	require.True(t, done)
	nativeIndexMaintenanceAbsent(t, f, old)
	var task nativeIndexCleanup
	require.NoError(t, f.db.Take(&task, "corpus_id=?", old.ID).Error)
	require.Equal(t, "verified_online", task.State)
	require.Equal(t, fresh, nativeIndexMaintenanceCorpus(t, f, 12, "alice"))
	hits, e := NewCareerNativeIndexRepository(f.db).Search(otherCtx, types.CareerNativeIndexSearch{Selections: []types.CareerNativeSourceSelection{{PolicyID: other.ID, Generation: 1}}, Query: "retained", TopK: 1})
	require.NoError(t, e)
	require.Len(t, hits, 1)
	lease, e = r.ClaimCleanup(context.Background())
	require.NoError(t, e)
	require.Nil(t, lease)
}

func TestCareerNativeIndexMaintenanceStaleLeaseAndNewCorpus(t *testing.T) {
	f := nativeIndexMaintenancePG(t)
	ctx := careerRepoContext(11, "alice")
	nativeIndexMaintenancePublish(t, f, ctx, "合成 original corpus")
	old := nativeIndexMaintenanceCorpus(t, f, 11, "alice")
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET updated_at=updated_at+interval '1 second' WHERE tenant_id=11 AND user_id='alice'").Error)
	p, _ := nativeIndexMaintenancePublish(t, f, ctx, "合成 new retained corpus")
	fresh := nativeIndexMaintenanceCorpus(t, f, 11, "alice")
	require.NotEqual(t, old.ID, fresh.ID)
	oldToken := uuid.NewString()
	require.NoError(t, f.db.Exec("UPDATE career_native_index_cleanup SET state='running',attempts=attempts+1,lease_token=?,lease_until=clock_timestamp()+interval '50 milliseconds' WHERE corpus_id=?", oldToken, old.ID).Error)
	time.Sleep(60 * time.Millisecond)
	r := NewCareerNativeIndexMaintenanceRepository(f.db)
	lease, e := r.ClaimCleanup(context.Background())
	require.NoError(t, e)
	require.NotNil(t, lease)
	require.NotEqual(t, oldToken, lease.Token)
	done, e := r.CompleteCleanup(context.Background(), types.CareerNativeIndexCleanupLease{CorpusID: old.ID, Token: oldToken})
	require.NoError(t, e)
	require.False(t, done)
	done, e = r.CompleteCleanup(context.Background(), types.CareerNativeIndexCleanupLease{CorpusID: fresh.ID, Token: lease.Token})
	require.NoError(t, e)
	require.False(t, done)
	done, e = r.CompleteCleanup(context.Background(), *lease)
	require.NoError(t, e)
	require.True(t, done)
	nativeIndexMaintenanceAbsent(t, f, old)
	require.Equal(t, fresh, nativeIndexMaintenanceCorpus(t, f, 11, "alice"))
	hits, e := NewCareerNativeIndexRepository(f.db).Search(ctx, types.CareerNativeIndexSearch{Selections: []types.CareerNativeSourceSelection{{PolicyID: p.ID, Generation: 1}}, Query: "retained", TopK: 1})
	require.NoError(t, e)
	require.Len(t, hits, 1)
}

func TestCareerNativeIndexMaintenanceIdentityAndRestrictRetry(t *testing.T) {
	for _, mode := range []string{"table_replacement", "index_replacement", "dependency"} {
		t.Run(mode, func(t *testing.T) {
			f := nativeIndexMaintenancePG(t)
			ctx := careerRepoContext(11, "alice")
			nativeIndexMaintenancePublish(t, f, ctx, "合成 old object canary")
			old := nativeIndexMaintenanceCorpus(t, f, 11, "alice")
			require.NoError(t, f.db.Exec("UPDATE users SET is_active=false,updated_at=clock_timestamp() WHERE id='alice'").Error)
			switch mode {
			case "table_replacement":
				require.NoError(t, f.db.Exec("ALTER TABLE career_private."+old.RelationName+" RENAME TO retained_original_probe").Error)
				require.NoError(t, f.db.Exec("CREATE TABLE career_private."+old.RelationName+"(value TEXT)").Error)
				require.NoError(t, f.db.Exec("INSERT INTO career_private."+old.RelationName+" VALUES('FOREIGN-RELATION-CANARY')").Error)
			case "index_replacement":
				require.NoError(t, f.db.Exec("DROP INDEX career_private."+old.IndexName).Error)
				require.NoError(t, f.db.Exec("CREATE INDEX "+old.IndexName+" ON career_private."+old.RelationName+"(id)").Error)
			case "dependency":
				require.NoError(t, f.db.Exec("CREATE VIEW retained_dependency_probe AS SELECT id FROM career_private."+old.RelationName).Error)
			}
			r := NewCareerNativeIndexMaintenanceRepository(f.db)
			lease, e := r.ClaimCleanup(context.Background())
			require.NoError(t, e)
			require.NotNil(t, lease)
			done, e := r.CompleteCleanup(context.Background(), *lease)
			require.ErrorIs(t, e, types.ErrCareerNativeIndexUnavailable)
			require.False(t, done)
			var task struct {
				State, ErrorCode string
				Attempts         int
			}
			require.NoError(t, f.db.Table("career_native_index_cleanup").Where("corpus_id=?", old.ID).Take(&task).Error)
			require.Equal(t, "pending", task.State)
			require.Equal(t, 1, task.Attempts)
			if mode == "dependency" {
				require.Equal(t, "cleanup_unavailable", task.ErrorCode)
			} else {
				require.Equal(t, "identity_mismatch", task.ErrorCode)
			}
			switch mode {
			case "table_replacement":
				var text string
				require.NoError(t, f.db.Raw("SELECT value FROM career_private."+old.RelationName).Scan(&text).Error)
				require.Equal(t, "FOREIGN-RELATION-CANARY", text)
				require.NoError(t, f.db.Exec("DROP TABLE career_private."+old.RelationName).Error)
				require.NoError(t, f.db.Exec("ALTER TABLE career_private.retained_original_probe RENAME TO "+old.RelationName).Error)
			case "index_replacement":
				require.NoError(t, f.db.Exec("DROP INDEX career_private."+old.IndexName).Error)
			case "dependency":
				require.NoError(t, f.db.Exec("DROP VIEW retained_dependency_probe").Error)
			}
			// Reconstructing the repository simulates losing every in-process handle.
			r = NewCareerNativeIndexMaintenanceRepository(structureParallel(t, f))
			fresh, e := r.ClaimCleanup(context.Background())
			require.NoError(t, e)
			require.NotNil(t, fresh)
			require.NotEqual(t, lease.Token, fresh.Token)
			done, e = r.CompleteCleanup(context.Background(), *lease)
			require.NoError(t, e)
			require.False(t, done)
			done, e = r.CompleteCleanup(context.Background(), *fresh)
			require.NoError(t, e)
			require.True(t, done)
			nativeIndexMaintenanceAbsent(t, f, old)
		})
	}
}

func TestCareerNativeIndexMaintenanceRebuildFailureRecovery(t *testing.T) {
	f := nativeIndexMaintenancePG(t)
	ctx := careerRepoContext(11, "alice")
	keep, _ := nativeIndexMaintenancePublish(t, f, ctx, "quasar retained")
	doomed, doc := nativeIndexMaintenancePublish(t, f, ctx, "quasar doomed")
	old := nativeIndexMaintenanceCorpus(t, f, 11, "alice")
	require.NoError(t, f.source.Delete(ctx, "job", doc.Document.ID, 1))
	require.NoError(t, f.db.Exec(`CREATE FUNCTION reject_purge_receipt_probe() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'PRIVATE-RECEIPT-FAIL-CANARY';END $$;
 CREATE TRIGGER reject_purge_receipt_probe BEFORE INSERT ON career_native_index_purge_receipts FOR EACH ROW EXECUTE FUNCTION reject_purge_receipt_probe()`).Error)
	r := NewCareerNativeIndexMaintenanceRepository(f.db)
	done, e := r.RebuildNext(context.Background())
	require.ErrorIs(t, e, types.ErrCareerNativeIndexUnavailable)
	require.False(t, done)
	require.NotContains(t, e.Error(), "CANARY")
	require.Equal(t, old, nativeIndexMaintenanceCorpus(t, f, 11, "alice"), "failed receipt rolls back the actual REINDEX/file transition")
	var task nativeIndexPurgeTask
	require.NoError(t, f.db.Take(&task, "policy_id=?", doomed.ID).Error)
	require.Equal(t, "pending", task.State)
	require.Equal(t, 1, task.Attempts)
	var n int64
	require.NoError(t, f.db.Model(&nativeIndexPurgeReceipt{}).Count(&n).Error)
	require.Zero(t, n)
	require.NoError(t, f.db.Exec("DROP TRIGGER reject_purge_receipt_probe ON career_native_index_purge_receipts; DROP FUNCTION reject_purge_receipt_probe()").Error)
	r = NewCareerNativeIndexMaintenanceRepository(structureParallel(t, f))
	done, e = r.RebuildNext(context.Background())
	require.NoError(t, e)
	require.True(t, done)
	hits, e := NewCareerNativeIndexRepository(f.db).Search(ctx, types.CareerNativeIndexSearch{Selections: []types.CareerNativeSourceSelection{{PolicyID: keep.ID, Generation: 1}}, Query: "retained", TopK: 1})
	require.NoError(t, e)
	require.Len(t, hits, 1)
}

func TestCareerNativeIndexMaintenanceRemovedReceiptAnchorsOldCorpus(t *testing.T) {
	f := nativeIndexMaintenancePG(t)
	ctx := careerRepoContext(11, "alice")
	p, _ := nativeIndexMaintenancePublish(t, f, ctx, "合成 retired source")
	old := nativeIndexMaintenanceCorpus(t, f, 11, "alice")
	_, e := NewCareerNativePrivateRepository(f.db).TombstonePolicy(ctx, p.ID, 1)
	require.NoError(t, e)
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET updated_at=updated_at+interval '1 second' WHERE tenant_id=11 AND user_id='alice'").Error)
	keep, _ := nativeIndexMaintenancePublish(t, f, ctx, "合成 new corpus retained")
	fresh := nativeIndexMaintenanceCorpus(t, f, 11, "alice")
	r := NewCareerNativeIndexMaintenanceRepository(f.db)
	done, e := r.RebuildNext(context.Background())
	require.NoError(t, e)
	require.False(t, done, "old corpus is not physically removed yet")
	lease, e := r.ClaimCleanup(context.Background())
	require.NoError(t, e)
	require.NotNil(t, lease)
	done, e = r.CompleteCleanup(context.Background(), *lease)
	require.NoError(t, e)
	require.True(t, done)
	done, e = r.RebuildNext(context.Background())
	require.NoError(t, e)
	require.True(t, done)
	var receipt nativeIndexPurgeReceipt
	require.NoError(t, f.db.Take(&receipt, "policy_id=?", p.ID).Error)
	require.Equal(t, "corpus_removed", receipt.Method)
	require.Equal(t, &old.ID, receipt.CorpusID)
	require.Equal(t, fresh, nativeIndexMaintenanceCorpus(t, f, 11, "alice"), "acknowledge the old physical corpus without rebuilding the new one")
	hits, e := NewCareerNativeIndexRepository(f.db).Search(ctx, types.CareerNativeIndexSearch{Selections: []types.CareerNativeSourceSelection{{PolicyID: keep.ID, Generation: 1}}, Query: "retained", TopK: 1})
	require.NoError(t, e)
	require.Len(t, hits, 1)
}

func TestCareerNativeIndexMaintenanceRejectsRequestAndNestedTransaction(t *testing.T) {
	f := nativeIndexMaintenancePG(t)
	r := NewCareerNativeIndexMaintenanceRepository(f.db)
	ctx := careerRepoContext(11, "alice")
	lease, e := r.ClaimCleanup(ctx)
	require.ErrorIs(t, e, types.ErrCareerForbidden)
	require.Nil(t, lease)
	done, e := r.RebuildNext(ctx)
	require.ErrorIs(t, e, types.ErrCareerForbidden)
	require.False(t, done)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	done, e = r.RebuildNext(cancelled)
	require.ErrorIs(t, e, context.Canceled)
	require.False(t, done)
	tx := f.db.Begin()
	require.NoError(t, tx.Error)
	defer func() { require.NoError(t, tx.Rollback().Error) }()
	nested := NewCareerNativeIndexMaintenanceRepository(tx)
	done, e = nested.RebuildNext(context.Background())
	require.ErrorIs(t, e, types.ErrCareerNativeInvalid)
	require.False(t, done)
	lease, e = nested.ClaimCleanup(context.Background())
	require.ErrorIs(t, e, types.ErrCareerNativeInvalid)
	require.Nil(t, lease)
}

func TestCareerNativeIndexMaintenanceLeaseExpiryRollsBackDrop(t *testing.T) {
	f := nativeIndexMaintenancePG(t)
	ctx := careerRepoContext(11, "alice")
	nativeIndexMaintenancePublish(t, f, ctx, "合成 expiry canary")
	old := nativeIndexMaintenanceCorpus(t, f, 11, "alice")
	require.NoError(t, f.db.Exec("UPDATE users SET is_active=false,updated_at=clock_timestamp() WHERE id='alice'").Error)
	name := "career_cleanup_expiry_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, f.db.Exec(fmt.Sprintf(`CREATE FUNCTION %s() RETURNS event_trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_sleep(0.2);END $$;
 CREATE EVENT TRIGGER %s ON sql_drop WHEN TAG IN ('DROP TABLE') EXECUTE FUNCTION %s.%s()`, name, name, f.schema, name)).Error)
	t.Cleanup(func() { require.NoError(t, f.db.Exec("DROP EVENT TRIGGER IF EXISTS "+name).Error) })
	token := uuid.NewString()
	require.NoError(t, f.db.Exec("UPDATE career_native_index_cleanup SET state='running',attempts=attempts+1,lease_token=?,lease_until=clock_timestamp()+interval '100 milliseconds' WHERE corpus_id=?", token, old.ID).Error)
	r := NewCareerNativeIndexMaintenanceRepository(f.db)
	done, e := r.CompleteCleanup(context.Background(), types.CareerNativeIndexCleanupLease{CorpusID: old.ID, Token: token})
	require.NoError(t, e)
	require.False(t, done)
	var exists bool
	require.NoError(t, f.db.Raw("SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_class WHERE oid=?::oid)", old.RelationOID).Scan(&exists).Error)
	require.True(t, exists, "an expired completion must roll back its DROP, not leave an unacknowledged partial commit")
	require.NoError(t, f.db.Exec("DROP EVENT TRIGGER "+name).Error)
	lease, e := r.ClaimCleanup(context.Background())
	require.NoError(t, e)
	require.NotNil(t, lease)
	require.NotEqual(t, token, lease.Token)
	done, e = r.CompleteCleanup(context.Background(), *lease)
	require.NoError(t, e)
	require.True(t, done)
	nativeIndexMaintenanceAbsent(t, f, old)
}
