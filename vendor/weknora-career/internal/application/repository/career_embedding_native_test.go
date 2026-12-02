//go:build career_native_index

package repository

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func nativeEmbeddingPG(t *testing.T) *structureFixture {
	t.Helper()
	f := nativeIndexMaintenancePG(t)
	var version string
	require.NoError(t, f.db.Raw("SELECT extversion FROM pg_extension WHERE extname='vector'").Scan(&version).Error)
	require.NotEmpty(t, version, "native embedding acceptance requires an explicitly initialized pgvector test database")
	// Generic current-schema fixtures install the metadata before the private
	// namespace exists. Exercise the guarded empty DOWN/UP in the complete native
	// topology; production migrations already have 150's private namespace.
	careerRepositoryMigration(t, f.db, "000165_career_agent_sessions.down.sql")
	careerRepositoryMigration(t, f.db, "000164_career_private_answers.down.sql")
	careerRepositoryMigration(t, f.db, "000163_career_private_vector_queries.down.sql")
	careerRepositoryMigration(t, f.db, "000162_career_embedding_consent.down.sql")
	careerRepositoryMigration(t, f.db, "000162_career_embedding_consent.up.sql")
	careerRepositoryMigration(t, f.db, "000163_career_private_vector_queries.up.sql")
	careerRepositoryMigration(t, f.db, "000164_career_private_answers.up.sql")
	careerRepositoryMigration(t, f.db, "000165_career_agent_sessions.up.sql")
	careerSeedModelPreferenceFixture(t, f.db)
	require.NoError(t, NewCareerEmbeddingRepository(f.db).Available(careerRepoContext(11, "alice")))
	return f
}
func NativeEmbeddingAcceptanceFixture(t *testing.T) (*gorm.DB, *types.CareerNativePolicy) {
	t.Helper()
	f := nativeEmbeddingPG(t)
	p, _ := nativeIndexRuntimePolicy(t, f, careerRepoContext(11, "alice"), strings.Repeat("合成来源😀e\u0301及 Go 经验。", 60))
	return f.db, p
}
func embeddingCommand(p *types.CareerNativePolicy) types.CareerEmbeddingPrepare {
	return types.CareerEmbeddingPrepare{CareerEmbeddingIssue: types.CareerEmbeddingIssue{PolicyID: p.ID, Generation: 1, ModelID: "synthetic-embedding", Offset: 0}, ModelDigest: strings.Repeat("a", 64), Provider: "openai", ModelName: "synthetic", Destination: "https://synthetic.example", Dimensions: 2, BatchSize: 20, MaxInputRunes: 8192}
}
func TestCareerEmbeddingNativeConsentBudgetVectorsAndDeletion(t *testing.T) {
	f := nativeEmbeddingPG(t)
	ctx := careerRepoContext(11, "alice")
	p, doc := nativeIndexRuntimePolicy(t, f, ctx, strings.Repeat("合成原文😀\r\n", 150))
	r := NewCareerEmbeddingRepository(f.db)
	v, e := r.Issue(ctx, embeddingCommand(p))
	require.NoError(t, e)
	require.False(t, v.Consumed)
	require.Greater(t, len(v.ExactPayload), 1)
	for _, x := range v.ExactPayload {
		require.Equal(t, x.Text, string([]rune(strings.Repeat("合成原文😀\r\n", 150))[x.Start:x.End]))
	}
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = r.Intent(other, v.ID)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, e = r.Consume(other, v.ID, strings.Repeat("a", 64), structureDigest(uuid.NewString()))
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	_, e = r.Consume(ctx, v.ID, strings.Repeat("b", 64), structureDigest(uuid.NewString()))
	require.ErrorIs(t, e, types.ErrCareerConflict)
	key := structureDigest(uuid.NewString())
	d, e := r.Consume(ctx, v.ID, strings.Repeat("a", 64), key)
	require.NoError(t, e)
	require.False(t, d.Replayed)
	replay, e := r.Consume(ctx, v.ID, strings.Repeat("a", 64), key)
	require.NoError(t, e)
	require.True(t, replay.Replayed)
	require.Empty(t, replay.Texts)
	vectors := make([][]float32, len(d.Texts))
	for i := range vectors {
		vectors[i] = []float32{float32(i + 1), 2}
	}
	out, e := r.Complete(ctx, d.Run.ID, strings.Repeat("a", 64), vectors)
	require.NoError(t, e)
	require.Equal(t, "succeeded", out.Status)
	require.True(t, out.SourceComplete)
	var nativeType bool
	require.NoError(t, f.db.Raw("SELECT pg_typeof(embedding)='public.vector'::regtype FROM career_private.embedding_vectors LIMIT 1").Scan(&nativeType).Error)
	require.True(t, nativeType)
	_, e = r.Issue(ctx, embeddingCommand(p))
	require.ErrorIs(t, e, types.ErrCareerConflict)
	var n int64
	require.NoError(t, f.db.Table("career_model_request_reservations").Where("operation='embedding'").Count(&n).Error)
	require.EqualValues(t, 1, n)
	require.NoError(t, f.source.Delete(ctx, "job", doc.Document.ID, 1))
	for _, table := range []string{"career_private.embedding_vectors", "career_embedding_intents", "career_embedding_runs"} {
		require.NoError(t, f.db.Table(table).Count(&n).Error)
		require.Zero(t, n)
	}
	require.NoError(t, f.db.Table("career_model_request_reservations").Where("operation='embedding'").Count(&n).Error)
	require.EqualValues(t, 1, n, "possible delivery fact is not refunded with its source")
	_, e = r.Complete(ctx, d.Run.ID, strings.Repeat("a", 64), vectors)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}
func TestCareerEmbeddingNativePreferenceChangeAndConcurrentFinalBudget(t *testing.T) {
	f := nativeEmbeddingPG(t)
	ctx := careerRepoContext(11, "alice")
	r := NewCareerEmbeddingRepository(f.db)
	p, _ := nativeIndexRuntimePolicy(t, f, ctx, "合成原文一")
	q, _ := nativeIndexRuntimePolicy(t, f, ctx, "合成原文二")
	a, e := r.Issue(ctx, embeddingCommand(p))
	require.NoError(t, e)
	b, e := r.Issue(ctx, embeddingCommand(q))
	require.NoError(t, e)
	prefs := NewCareerPreferencesRepository(f.db)
	saved, e := prefs.Get(ctx)
	require.NoError(t, e)
	fields := saved.Preferences.CareerPreferenceFields
	fields.DailyModelCallLimit = 1
	_, e = prefs.Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: saved.Preferences.Revision, CareerPreferenceFields: fields})
	require.NoError(t, e)
	var wg sync.WaitGroup
	results := make(chan *types.CareerEmbeddingDispatch, 2)
	for _, id := range []string{a.ID, b.ID} {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			v, e := r.Consume(ctx, id, strings.Repeat("a", 64), structureDigest(uuid.NewString()))
			if e == nil {
				results <- v
			} else {
				require.ErrorIs(t, e, types.ErrCareerConflict)
			}
		}(id)
	}
	wg.Wait()
	close(results)
	var admitted []*types.CareerEmbeddingDispatch
	for d := range results {
		admitted = append(admitted, d)
	}
	require.Len(t, admitted, 1)
	saved, e = prefs.Get(ctx)
	require.NoError(t, e)
	require.Equal(t, 1, saved.Usage.ReservedRequests)
	fields = saved.Preferences.CareerPreferenceFields
	fields.AllowModelTransmission = false
	_, e = prefs.Put(ctx, types.CareerPreferenceWrite{ExpectedRevision: saved.Preferences.Revision, CareerPreferenceFields: fields})
	require.NoError(t, e)
	out, e := r.Complete(ctx, admitted[0].Run.ID, strings.Repeat("a", 64), [][]float32{{1, 2}})
	require.NoError(t, e)
	require.Equal(t, "unknown", out.Status)
	var n int64
	require.NoError(t, f.db.Table("career_private.embedding_vectors").Count(&n).Error)
	require.Zero(t, n)
	// Nonempty delivery facts make DOWN refuse, including after vectors are absent.
	require.Error(t, nativeIndexMigrationFile(t, f, "000162_career_embedding_consent", "down"))
}

func TestCareerEmbeddingNativeExpiredConsentUnknownAndExplicitNewAttempt(t *testing.T) {
	f := nativeEmbeddingPG(t)
	ctx := careerRepoContext(11, "alice")
	r := NewCareerEmbeddingRepository(f.db)
	p, _ := nativeIndexRuntimePolicy(t, f, ctx, "合成未知投递来源")
	view, e := r.Issue(ctx, embeddingCommand(p))
	require.NoError(t, e)
	var expired types.CareerEmbeddingIntent
	require.NoError(t, f.db.Take(&expired, "id=?", view.ID).Error)
	expired.ID = uuid.NewString()
	expired.CreatedAt = expired.CreatedAt.Add(-6 * time.Minute)
	expired.ExpiresAt = expired.CreatedAt.Add(5 * time.Minute)
	require.NoError(t, f.db.Create(&expired).Error)
	_, e = r.Consume(ctx, expired.ID, strings.Repeat("a", 64), structureDigest(uuid.NewString()))
	require.ErrorIs(t, e, types.ErrCareerConflict)
	first, e := r.Consume(ctx, view.ID, strings.Repeat("a", 64), structureDigest(uuid.NewString()))
	require.NoError(t, e)
	_, e = r.Issue(ctx, embeddingCommand(p))
	require.ErrorIs(t, e, types.ErrCareerConflict, "an active batch cannot overlap another send")
	unknown, e := r.Fail(ctx, first.Run.ID, "provider_failed")
	require.NoError(t, e)
	require.Equal(t, "unknown", unknown.Status)
	late, e := r.Complete(ctx, first.Run.ID, strings.Repeat("a", 64), [][]float32{{1, 2}})
	require.NoError(t, e)
	require.Equal(t, "unknown", late.Status)
	require.Zero(t, late.IndexedChunks)
	next, e := r.Issue(ctx, embeddingCommand(p))
	require.NoError(t, e)
	require.True(t, next.PriorDeliveryMayHaveOccurred)
	second, e := r.Consume(ctx, next.ID, strings.Repeat("a", 64), structureDigest(uuid.NewString()))
	require.NoError(t, e)
	complete, e := r.Complete(ctx, second.Run.ID, strings.Repeat("a", 64), [][]float32{{1, 2}})
	require.NoError(t, e)
	require.True(t, complete.SourceComplete)
	var count int64
	require.NoError(t, f.db.Table("career_model_request_reservations").Where("operation='embedding'").Count(&count).Error)
	require.EqualValues(t, 2, count, "an explicit new send is independently charged")
}

func TestCareerEmbeddingNativeMembershipUserAndTenantInvalidation(t *testing.T) {
	for name, sql := range map[string]string{
		"membership": "UPDATE tenant_members SET updated_at=updated_at+interval '1 second' WHERE tenant_id=11 AND user_id='alice'",
		"user":       "UPDATE users SET is_active=false WHERE id='alice'",
		"tenant":     "UPDATE tenants SET status='suspended' WHERE id=11",
	} {
		t.Run(name, func(t *testing.T) {
			f := nativeEmbeddingPG(t)
			ctx := careerRepoContext(11, "alice")
			r := NewCareerEmbeddingRepository(f.db)
			p, _ := nativeIndexRuntimePolicy(t, f, ctx, "合成身份变更来源")
			v, e := r.Issue(ctx, embeddingCommand(p))
			require.NoError(t, e)
			d, e := r.Consume(ctx, v.ID, strings.Repeat("a", 64), structureDigest(uuid.NewString()))
			require.NoError(t, e)
			_, e = r.Complete(ctx, d.Run.ID, strings.Repeat("a", 64), [][]float32{{1, 2}})
			require.NoError(t, e)
			require.NoError(t, f.db.Exec(sql).Error)
			var n int64
			for _, table := range []string{"career_private.embedding_vectors", "career_embedding_intents", "career_embedding_runs"} {
				require.NoError(t, f.db.Table(table).Count(&n).Error)
				require.Zero(t, n)
			}
			require.NoError(t, f.db.Table("career_model_request_reservations").Where("operation='embedding'").Count(&n).Error)
			require.EqualValues(t, 1, n)
			_, e = r.Run(ctx, d.Run.ID)
			require.Error(t, e)
		})
	}
}
