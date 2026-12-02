//go:build career_native_index

package repository

import (
	"context"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func publishVectorFixture(t *testing.T, f *structureFixture, ctx context.Context, p *types.CareerNativePolicy, value []float32) {
	t.Helper()
	r := NewCareerEmbeddingRepository(f.db)
	command := embeddingCommand(p)
	for offset := 0; ; offset += 20 {
		command.Offset = offset
		v, e := r.Issue(ctx, command)
		require.NoError(t, e)
		d, e := r.Consume(ctx, v.ID, command.ModelDigest, structureDigest(uuid.NewString()))
		require.NoError(t, e)
		vectors := make([][]float32, len(d.Texts))
		for i := range vectors {
			vectors[i] = append([]float32(nil), value...)
		}
		out, e := r.Complete(ctx, d.Run.ID, command.ModelDigest, vectors)
		require.NoError(t, e)
		if out.SourceComplete {
			return
		}
	}
}
func vectorQueryCommand(policies ...*types.CareerNativePolicy) types.CareerVectorQueryPrepare {
	in := types.CareerVectorQueryPrepare{CareerVectorQueryIssue: types.CareerVectorQueryIssue{ModelID: "synthetic-embedding", Query: "quasar", Mode: "vector", TopK: 5}, ModelDigest: strings.Repeat("a", 64), Provider: "synthetic", ModelName: "synthetic", Destination: "https://synthetic.example", Dimensions: 2, MaxInputRunes: 8192}
	for _, p := range policies {
		in.Selections = append(in.Selections, types.CareerKnowledgeSearchSelection{PolicyID: p.ID, Generation: 1})
	}
	return in
}
func TestCareerVectorQueryNativeExactHybridIsolationAndSourceDeletion(t *testing.T) {
	f := nativeEmbeddingPG(t)
	ctx := careerRepoContext(11, "alice")
	a, _ := nativeIndexRuntimePolicy(t, f, ctx, "quasar quasar alpha")
	b, doc := nativeIndexRuntimePolicy(t, f, ctx, "quasar beta")
	for _, p := range []*types.CareerNativePolicy{a, b} {
		_, e := NewCareerNativeIndexRepository(f.db).Publish(ctx, nativeIndexRuntimeCommand(p))
		require.NoError(t, e)
	}
	queries := NewCareerVectorQueryRepository(f.db)
	_, e := queries.Issue(ctx, vectorQueryCommand(a, b))
	require.ErrorIs(t, e, types.ErrCareerConflict, "partial/unpublished source space cannot be queried")
	publishVectorFixture(t, f, ctx, a, []float32{1, 0})
	publishVectorFixture(t, f, ctx, b, []float32{0.01, 1})
	v, e := queries.Issue(ctx, vectorQueryCommand(a, b))
	require.NoError(t, e)
	require.Equal(t, "awaiting_consent", v.Status)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e := queries.View(other, v.ID)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	d, e := queries.Consume(ctx, v.ID, strings.Repeat("a", 64), structureDigest(uuid.NewString()))
	require.NoError(t, e)
	require.Equal(t, "quasar", d.Text)
	require.NoError(t, queries.Complete(ctx, v.ID, strings.Repeat("a", 64), []float32{0, 1}))
	before, e := queries.Result(ctx, v.ID, strings.Repeat("a", 64))
	require.NoError(t, e)
	require.True(t, before.Available)
	require.Len(t, before.Hits, 2)
	require.Equal(t, b.ID, before.Hits[0].Citation.PolicyID)
	for _, hit := range before.Hits {
		require.NotNil(t, hit.CosineSimilarity)
		require.Equal(t, hit.Citation.Evidence.Quote, map[string]string{a.ID: "quasar quasar alpha", b.ID: "quasar beta"}[hit.Citation.PolicyID])
	}
	bob := careerRepoContext(11, "bob")
	bp, _ := nativeIndexRuntimePolicy(t, f, bob, strings.Repeat("quasar bob-private-only ", 700))
	publishVectorFixture(t, f, bob, bp, []float32{0, 1})
	after, e := NewCareerVectorQueryRepository(structureParallel(t, f)).Result(ctx, v.ID, strings.Repeat("a", 64))
	require.NoError(t, e)
	require.Equal(t, before.Hits, after.Hits, "fresh connection and other-owner nearer candidates do not affect ranking")
	var foreign int64
	require.NoError(t, f.db.Raw(`SELECT count(*) FROM (SELECT subject_id FROM career_private.embedding_vectors ORDER BY embedding OPERATOR(public.<=>) '[0,1]'::public.vector LIMIT 20) x WHERE subject_id='web_user:bob'`).Scan(&foreign).Error)
	require.EqualValues(t, 20, foreign, "unfiltered nearest-neighbour negative control would exclude Alice")
	command := vectorQueryCommand(a, b)
	command.Mode = "hybrid"
	h, e := queries.Issue(ctx, command)
	require.NoError(t, e)
	_, e = queries.Consume(ctx, h.ID, command.ModelDigest, structureDigest(uuid.NewString()))
	require.NoError(t, e)
	require.NoError(t, queries.Complete(ctx, h.ID, command.ModelDigest, []float32{0, 1}))
	hybrid, e := queries.Result(ctx, h.ID, command.ModelDigest)
	require.NoError(t, e)
	require.True(t, hybrid.Available)
	require.Equal(t, "hybrid_rrf_60_v1", hybrid.Ranking)
	recent, e := queries.Recent(ctx)
	require.NoError(t, e)
	require.Len(t, recent, 2)
	for _, hit := range hybrid.Hits {
		require.NotNil(t, hit.KeywordRank)
		require.NotNil(t, hit.VectorRank)
		require.InDelta(t, 1/float64(60+*hit.KeywordRank)+1/float64(60+*hit.VectorRank), hit.Citation.Score, 1e-12)
	}
	var used int64
	require.NoError(t, f.db.Table("career_model_request_reservations").Where("tenant_id=11 AND subject_id='web_user:alice' AND operation='embedding'").Count(&used).Error)
	require.NoError(t, f.source.Delete(ctx, "job", doc.Document.ID, 1))
	for _, id := range []string{v.ID, h.ID} {
		_, e := queries.View(ctx, id)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	recent, e = queries.Recent(ctx)
	require.NoError(t, e)
	require.Empty(t, recent)
	var remain int64
	require.NoError(t, f.db.Table("career_private.query_vectors").Count(&remain).Error)
	require.Zero(t, remain)
	require.NoError(t, f.db.Table("career_model_request_reservations").Where("tenant_id=11 AND subject_id='web_user:alice' AND operation='embedding'").Count(&remain).Error)
	require.Equal(t, used, remain)
}

func TestCareerVectorQueryNativeCredentialAndMembershipInvalidation(t *testing.T) {
	f := nativeEmbeddingPG(t)
	ctx := careerRepoContext(11, "alice")
	p, _ := nativeIndexRuntimePolicy(t, f, ctx, "synthetic quasar")
	publishVectorFixture(t, f, ctx, p, []float32{1, 2})
	r := NewCareerVectorQueryRepository(f.db)
	first, e := r.Issue(ctx, vectorQueryCommand(p))
	require.NoError(t, e)
	unconsumed, e := r.Issue(ctx, vectorQueryCommand(p))
	require.NoError(t, e)
	_, e = r.Consume(ctx, first.ID, strings.Repeat("a", 64), structureDigest(uuid.NewString()))
	require.NoError(t, e)
	_, e = NewCareerCredentialRepository(f.db).Put(ctx, "synthetic-embedding", types.CareerCredentialWrite{ExpectedRevision: 0, Mode: "deployment"})
	require.NoError(t, e)
	_, e = r.Consume(ctx, unconsumed.ID, strings.Repeat("a", 64), structureDigest(uuid.NewString()))
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.NoError(t, r.Complete(ctx, first.ID, strings.Repeat("a", 64), []float32{1, 2}))
	v, e := r.View(ctx, first.ID)
	require.NoError(t, e)
	require.Equal(t, "unknown", v.Status)
	var n int64
	require.NoError(t, f.db.Table("career_private.query_vectors").Count(&n).Error)
	require.Zero(t, n)
	require.NoError(t, f.db.Exec("UPDATE tenant_members SET updated_at=updated_at+interval '1 second' WHERE tenant_id=11 AND user_id='alice'").Error)
	for _, table := range []string{"career_vector_queries", "career_vector_query_sources", "career_private.query_vectors"} {
		require.NoError(t, f.db.Table(table).Count(&n).Error)
		require.Zero(t, n)
	}
	_, e = r.View(ctx, first.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	require.NoError(t, f.db.Table("career_model_request_reservations").Where("subject_id='web_user:alice' AND operation='embedding'").Count(&n).Error)
	require.EqualValues(t, 2, n)
}
