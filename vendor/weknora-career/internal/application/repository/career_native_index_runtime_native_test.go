//go:build career_native_index

package repository

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func nativeIndexRuntimePolicy(t *testing.T, f *structureFixture, ctx context.Context, text string) (*types.CareerNativePolicy, *types.CareerDocumentMutation) {
	t.Helper()
	doc := f.job(t, ctx, text)
	p, e := NewCareerNativePrivateRepository(f.db).CreatePolicy(ctx, types.CareerNativePolicyCreate{DocumentKind: "job", DocumentID: doc.Document.ID, VersionID: doc.Version.ID, RequestKey: structureDigest(uuid.NewString()), ExplicitConfirm: true})
	require.NoError(t, e)
	return p, doc
}
func nativeIndexRuntimeCommand(p *types.CareerNativePolicy) types.CareerNativeIndexPublish {
	return types.CareerNativeIndexPublish{PolicyID: p.ID, Generation: p.Generation, ExplicitConfirm: true}
}

func TestCareerNativeIndexRuntimeClockSkewKeepsPublishAndCleanupMonotonic(t *testing.T) {
	f := nativeIndexMaintenancePG(t)
	ctx := careerRepoContext(11, "alice")
	keep, _ := nativeIndexMaintenancePublish(t, f, ctx, "quasar retained")
	before := nativeIndexMaintenanceCorpus(t, f, 11, "alice")
	// A database or application clock can lead the other. Preserve the corpus
	// guard even when an existing timestamp is ahead of both current clocks.
	future := time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond)
	require.NoError(t, f.db.Exec("UPDATE career_native_index_corpora SET generation=generation+1,updated_at=? WHERE id=?", future, before.ID).Error)
	p, source := nativeIndexRuntimePolicy(t, f, ctx, "quasar removed")
	_, e := NewCareerNativeIndexRepository(f.db).Publish(ctx, nativeIndexRuntimeCommand(p))
	require.NoError(t, e)
	published := nativeIndexMaintenanceCorpus(t, f, 11, "alice")
	require.False(t, published.UpdatedAt.Before(future))
	require.Equal(t, before.Generation+2, published.Generation)
	require.NoError(t, f.source.Delete(ctx, "job", source.Document.ID, 1))
	done, e := NewCareerNativeIndexMaintenanceRepository(f.db).RebuildNext(context.Background())
	require.NoError(t, e)
	require.True(t, done)
	rebuilt := nativeIndexMaintenanceCorpus(t, f, 11, "alice")
	require.False(t, rebuilt.UpdatedAt.Before(published.UpdatedAt))
	require.Equal(t, published.Generation+1, rebuilt.Generation)
	hits, e := NewCareerNativeIndexRepository(f.db).Search(ctx, types.CareerNativeIndexSearch{
		Selections: []types.CareerNativeSourceSelection{{PolicyID: keep.ID, Generation: 1}}, Query: "quasar", TopK: 5,
	})
	require.NoError(t, e)
	require.Len(t, hits, 1)
	require.Equal(t, "quasar retained", hits[0].Evidence.Quote)
}

func TestCareerNativeIndexRuntimePublicationAndReplay(t *testing.T) {
	f := nativeIndexMaintenancePG(t)
	ctx := careerRepoContext(11, "alice")
	text := strings.Repeat("合成 quasar 😀e\u0301\r\n", 100)
	p, doc := nativeIndexRuntimePolicy(t, f, ctx, text)
	r := NewCareerNativeIndexRepository(f.db)
	result, e := r.Publish(ctx, nativeIndexRuntimeCommand(p))
	require.NoError(t, e)
	require.False(t, result.Replayed)
	require.Greater(t, result.ChunkCount, 1)
	var chunks []nativeIndexChunk
	require.NoError(t, f.db.Order("span_start").Find(&chunks).Error)
	require.Len(t, chunks, result.ChunkCount)
	for _, c := range chunks {
		require.Equal(t, string([]rune(text)[c.SpanStart:c.SpanEnd]), c.Content)
		require.Equal(t, structureDigest(c.Content), c.ChunkSHA256)
	}
	var c nativeIndexCorpus
	require.NoError(t, f.db.Take(&c).Error)
	initialGeneration := c.Generation
	replay, e := r.Publish(ctx, nativeIndexRuntimeCommand(p))
	require.NoError(t, e)
	require.True(t, replay.Replayed)
	var current nativeIndexCorpus
	require.NoError(t, f.db.Take(&current).Error)
	require.Equal(t, initialGeneration, current.Generation)
	// Another source changes the corpus generation, without making a previously
	// published source's immutable receipt stale or recreating its chunks.
	other, _ := nativeIndexRuntimePolicy(t, f, ctx, "合成另一个岗位 quasar")
	_, e = r.Publish(ctx, nativeIndexRuntimeCommand(other))
	require.NoError(t, e)
	replay, e = r.Publish(ctx, nativeIndexRuntimeCommand(p))
	require.NoError(t, e)
	require.True(t, replay.Replayed)
	require.NoError(t, f.source.Delete(ctx, "job", doc.Document.ID, 1))
	var n int64
	require.NoError(t, f.db.Model(&nativeIndexChunk{}).Where("policy_id=?", p.ID).Count(&n).Error)
	require.Zero(t, n)
	var receipt nativeIndexPublication
	require.NoError(t, f.db.Take(&receipt, "policy_id=?", p.ID).Error)
	require.NotNil(t, receipt.RetiredAt)
	value, e := r.Publish(ctx, nativeIndexRuntimeCommand(p))
	require.Error(t, e)
	require.Nil(t, value)
	var purges int64
	require.NoError(t, f.db.Model(&types.CareerNativePurgeIntent{}).Where("policy_id=? AND state='pending'", p.ID).Count(&purges).Error)
	require.EqualValues(t, 1, purges)
}

func TestCareerNativeIndexRuntimeIsolationCancellationAndRevocation(t *testing.T) {
	f := nativeIndexMaintenancePG(t)
	ctx := careerRepoContext(11, "alice")
	p, _ := nativeIndexRuntimePolicy(t, f, ctx, "合成 ALICE-PRIVATE-CANARY")
	r := NewCareerNativeIndexRepository(f.db)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		out, e := r.Publish(other, nativeIndexRuntimeCommand(p))
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		require.Nil(t, out)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	out, e := r.Publish(cancelled, nativeIndexRuntimeCommand(p))
	require.ErrorIs(t, e, context.Canceled)
	require.Nil(t, out)
	var count int64
	require.NoError(t, f.db.Model(&nativeIndexCorpus{}).Count(&count).Error)
	require.Zero(t, count)
	_, e = r.Publish(ctx, nativeIndexRuntimeCommand(p))
	require.NoError(t, e)
	bob := careerRepoContext(11, "bob")
	bp, _ := nativeIndexRuntimePolicy(t, f, bob, "合成 BOB-PRIVATE-CANARY")
	_, e = r.Publish(bob, nativeIndexRuntimeCommand(bp))
	require.NoError(t, e)
	var corpora []nativeIndexCorpus
	require.NoError(t, f.db.Find(&corpora).Error)
	require.Len(t, corpora, 2)
	require.NotEqual(t, corpora[0].RelationOID, corpora[1].RelationOID)
	require.NotEqual(t, corpora[0].IndexOID, corpora[1].IndexOID)
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET updated_at=updated_at+interval '1 second' WHERE user_id='alice' AND tenant_id=11").Error)
	out, e = r.Publish(ctx, nativeIndexRuntimeCommand(p))
	require.ErrorIs(t, e, types.ErrCareerForbidden)
	require.Nil(t, out)
	require.NoError(t, f.db.Model(&nativeIndexChunk{}).Where("subject_id='web_user:alice'").Count(&count).Error)
	require.Zero(t, count)
	require.NoError(t, f.db.Table("career_native_index_cleanup").Where("state='pending'").Count(&count).Error)
	require.EqualValues(t, 1, count)
	_, e = r.Publish(bob, nativeIndexRuntimeCommand(bp))
	require.NoError(t, e)
}

func TestCareerNativeIndexRuntimeAtomicFailureAndCatalogIntegrity(t *testing.T) {
	f := nativeIndexMaintenancePG(t)
	ctx := careerRepoContext(11, "alice")
	p, _ := nativeIndexRuntimePolicy(t, f, ctx, "合成 ATOMIC-PRIVATE-CANARY")
	r := NewCareerNativeIndexRepository(f.db)
	require.NoError(t, f.db.Exec(`CREATE FUNCTION reject_publication_probe() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'ATOMIC-PRIVATE-CANARY';END $$;
 CREATE TRIGGER reject_publication_probe BEFORE INSERT ON career_native_index_publications FOR EACH ROW EXECUTE FUNCTION reject_publication_probe()`).Error)
	out, e := r.Publish(ctx, nativeIndexRuntimeCommand(p))
	require.ErrorIs(t, e, types.ErrCareerNativeIndexUnavailable)
	require.Nil(t, out)
	require.NotContains(t, e.Error(), "CANARY")
	var n int64
	for _, table := range []string{"career_native_index_corpora", "career_native_index_publications", "career_private.corpus_chunks"} {
		require.NoError(t, f.db.Table(table).Count(&n).Error)
		require.Zero(t, n)
	}
	require.NoError(t, f.db.Raw("SELECT count(*) FROM pg_class t JOIN pg_namespace n ON n.oid=t.relnamespace WHERE n.nspname='career_private' AND t.relname ~ '^(source|search)_[0-9a-f]{32}$'").Scan(&n).Error)
	require.Zero(t, n)
	require.NoError(t, f.db.Exec("DROP TRIGGER reject_publication_probe ON career_native_index_publications; DROP FUNCTION reject_publication_probe()").Error)
	// Exercise final authority validation after the write, not just a failure
	// before insertion. Even this transaction-local revocation must roll back
	// all new DDL/text and return no publication result.
	require.NoError(t, f.db.Exec(`CREATE FUNCTION revoke_after_publication_probe() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 DELETE FROM career_native_source_bindings WHERE policy_id=NEW.policy_id;RETURN NEW;END $$;
 CREATE TRIGGER revoke_after_publication_probe AFTER INSERT ON career_native_index_publications FOR EACH ROW EXECUTE FUNCTION revoke_after_publication_probe()`).Error)
	out, e = r.Publish(ctx, nativeIndexRuntimeCommand(p))
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.Nil(t, out)
	require.NoError(t, f.db.Model(&nativeIndexCorpus{}).Count(&n).Error)
	require.Zero(t, n)
	live, e := NewCareerNativePrivateRepository(f.db).GetPolicy(ctx, p.ID)
	require.NoError(t, e)
	require.EqualValues(t, 1, live.Generation)
	require.NoError(t, f.db.Exec("DROP TRIGGER revoke_after_publication_probe ON career_native_index_publications; DROP FUNCTION revoke_after_publication_probe()").Error)
	_, e = r.Publish(ctx, nativeIndexRuntimeCommand(p))
	require.NoError(t, e)
	var c nativeIndexCorpus
	require.NoError(t, f.db.Take(&c).Error)
	require.NoError(t, f.db.Exec(fmt.Sprintf("ALTER INDEX career_private.%s RENAME TO renamed_private_probe", c.IndexName)).Error)
	out, e = r.Publish(ctx, nativeIndexRuntimeCommand(p))
	require.ErrorIs(t, e, types.ErrCareerNativeIndexUnavailable)
	require.Nil(t, out)
	require.NoError(t, f.db.Exec(fmt.Sprintf("ALTER INDEX career_private.renamed_private_probe RENAME TO %s", c.IndexName)).Error)
	require.NoError(t, f.db.Exec("DELETE FROM career_private.corpus_chunks WHERE policy_id=?", p.ID).Error)
	out, e = r.Publish(ctx, nativeIndexRuntimeCommand(p))
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.Nil(t, out)
}

func TestCareerNativeIndexRuntimeConcurrentReplayAndLimits(t *testing.T) {
	f := nativeIndexMaintenancePG(t)
	ctx := careerRepoContext(11, "alice")
	p, _ := nativeIndexRuntimePolicy(t, f, ctx, "合成 CONCURRENT-CANARY")
	r := NewCareerNativeIndexRepository(structureParallel(t, f))
	var wg sync.WaitGroup
	type result struct {
		value *types.CareerNativeIndexPublication
		err   error
	}
	results := make(chan result, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			value, e := r.Publish(ctx, nativeIndexRuntimeCommand(p))
			results <- result{value, e}
		}()
	}
	wg.Wait()
	close(results)
	replayed := 0
	for res := range results {
		require.NoError(t, res.err)
		require.NotNil(t, res.value)
		if res.value.Replayed {
			replayed++
		}
	}
	require.Equal(t, 1, replayed)
	// Capacity includes already committed rows. The candidate batch remains in
	// memory: overflow is rejected before any additional private content is saved.
	var corpus nativeIndexCorpus
	require.NoError(t, f.db.Take(&corpus).Error)
	e := nativeIndexCapacity(f.db, &corpus, make([]nativeIndexChunk, types.CareerNativeIndexMaxChunks))
	require.ErrorIs(t, e, types.ErrCareerNativeLimit)
	command := nativeIndexRuntimeCommand(p)
	command.ExplicitConfirm = false
	out, e := r.Publish(ctx, command)
	require.ErrorIs(t, e, types.ErrCareerNativeInvalid)
	require.Nil(t, out)
	// Already-expired requests must return no result before database work.
	deadline, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer cancel()
	out, e = r.Publish(deadline, nativeIndexRuntimeCommand(p))
	require.ErrorIs(t, e, context.DeadlineExceeded)
	require.Nil(t, out)
	func() {
		held := f.db.Begin()
		require.NoError(t, held.Error)
		defer func() { require.NoError(t, held.Rollback().Error) }()
		require.NoError(t, held.Exec("SELECT 1 FROM career_source_quotas WHERE tenant_id=11 AND subject_id='web_user:alice' FOR UPDATE").Error)
		waiting, stop := context.WithTimeout(ctx, 150*time.Millisecond)
		defer stop()
		out, e := r.Publish(waiting, nativeIndexRuntimeCommand(p))
		require.ErrorIs(t, e, context.DeadlineExceeded)
		require.Nil(t, out)
	}()
}

func TestCareerNativeIndexRuntimeExtractedSources(t *testing.T) {
	for _, kind := range []string{"resume", "job_pdf", "job_docx"} {
		t.Run(kind, func(t *testing.T) {
			f := nativeIndexMaintenancePG(t)
			ctx := careerRepoContext(11, "alice")
			command := careerSourceCommand("resume")
			if kind == "job_pdf" {
				command = jobFileCommand("application/pdf")
			}
			if kind == "job_docx" {
				command = jobFileCommand("application/vnd.openxmlformats-officedocument.wordprocessingml.document")
			}
			doc, e := f.source.Write(ctx, command)
			require.NoError(t, e)
			var source *types.CareerStructureSource
			if kind == "resume" {
				source = f.basis(t, ctx, doc)
			} else {
				_, source = completeJobFixture(t, f, ctx, doc)
			}
			p, e := NewCareerNativePrivateRepository(f.db).CreatePolicy(ctx, types.CareerNativePolicyCreate{DocumentKind: doc.Document.Kind, DocumentID: doc.Document.ID, VersionID: doc.Version.ID, ExtractionRunID: source.Basis.ExtractionRunID, RequestKey: structureDigest(uuid.NewString()), ExplicitConfirm: true})
			require.NoError(t, e)
			out, e := NewCareerNativeIndexRepository(f.db).Publish(ctx, nativeIndexRuntimeCommand(p))
			require.NoError(t, e)
			require.Equal(t, 1, out.ChunkCount)
			var c nativeIndexChunk
			require.NoError(t, f.db.Take(&c, "policy_id=?", p.ID).Error)
			require.Equal(t, source.Text, c.Content)
			require.Equal(t, source.Basis.SourceSHA256, c.SourceSHA256)
			require.Equal(t, source.Basis.TextSHA256, c.TextSHA256)
			require.NotEqual(t, c.SourceSHA256, c.TextSHA256)
			query := "岗位"
			if kind == "resume" {
				query = "证据"
			}
			hits, e := NewCareerNativeIndexRepository(f.db).Search(ctx, types.CareerNativeIndexSearch{Selections: []types.CareerNativeSourceSelection{{PolicyID: p.ID, Generation: 1}}, Query: query, TopK: 1})
			require.NoError(t, e)
			require.Len(t, hits, 1)
			require.Equal(t, source.Text, hits[0].Evidence.Quote)
			require.Equal(t, source.Basis, hits[0].Source)
			require.Len(t, hits[0].Evidence.Locators, 1)
			require.Equal(t, source.Blocks[0].Locator.Type, hits[0].Evidence.Locators[0].Type)
			require.True(t, hits[0].Evidence.Locators[0].Partial, "v1 parser coverage must not be upgraded")
		})
	}
}

func TestCareerNativeIndexRuntimeSearchSelectionAndDeletion(t *testing.T) {
	f := nativeIndexMaintenancePG(t)
	ctx := careerRepoContext(11, "alice")
	r := NewCareerNativeIndexRepository(f.db)
	p, doc := nativeIndexRuntimePolicy(t, f, ctx, "合成 quasar "+strings.Repeat("filler ", 100))
	other, _ := nativeIndexRuntimePolicy(t, f, ctx, "quasar")
	for _, policy := range []*types.CareerNativePolicy{p, other} {
		_, e := r.Publish(ctx, nativeIndexRuntimeCommand(policy))
		require.NoError(t, e)
	}
	query := types.CareerNativeIndexSearch{Selections: []types.CareerNativeSourceSelection{{PolicyID: p.ID, Generation: 1}}, Query: "quasar", TopK: 1}
	before, e := r.Search(ctx, query)
	require.NoError(t, e)
	require.Len(t, before, 1)
	require.Equal(t, p.ID, before[0].PolicyID)
	require.Equal(t, doc.Version.ID, before[0].Source.VersionID)
	require.Equal(t, "full", before[0].Evidence.Coverage)
	for _, otherCtx := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		hits, e := r.Search(otherCtx, query)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		require.Nil(t, hits)
	}
	bob := careerRepoContext(11, "bob")
	bp, _ := nativeIndexRuntimePolicy(t, f, bob, strings.Repeat("rival ", 500))
	_, e = r.Publish(bob, nativeIndexRuntimeCommand(bp))
	require.NoError(t, e)
	after, e := r.Search(ctx, query)
	require.NoError(t, e)
	require.Equal(t, before, after, "another owner's corpus must not change result scores")
	multi := query
	multi.TopK = 2
	multi.Selections = append(multi.Selections, types.CareerNativeSourceSelection{PolicyID: other.ID, Generation: 1})
	hits, e := r.Search(ctx, multi)
	require.NoError(t, e)
	require.Len(t, hits, 2)
	require.Equal(t, other.ID, hits[0].PolicyID, "the unselected source would have won an unfiltered top-1")
	empty := query
	empty.Query = "absentcanaryword"
	hits, e = r.Search(ctx, empty)
	require.NoError(t, e)
	require.NotNil(t, hits)
	require.Empty(t, hits)
	require.NoError(t, f.source.Delete(ctx, "job", doc.Document.ID, 1))
	remaining := query
	remaining.Selections = []types.CareerNativeSourceSelection{{PolicyID: other.ID, Generation: 1}}
	hits, e = r.Search(ctx, remaining)
	require.ErrorIs(t, e, types.ErrCareerNativeIndexUnavailable)
	require.Nil(t, hits)
	hits, e = r.Search(ctx, query)
	require.Error(t, e)
	require.Nil(t, hits)
}
