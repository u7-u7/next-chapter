package repository

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func intentPG(t *testing.T, legacy ...bool) (*generationFixture, interfaces.CareerGenerationIntentRepository, context.Context, types.CareerGenerationIntentIssue) {
	t.Helper()
	f := generationPG(t, legacy...)

	ctx, c := f.generationCommand(t)
	return f, NewCareerGenerationIntentRepository(f.db), ctx, types.CareerGenerationIntentIssue{CompositionID: c.CompositionID, BoundaryRevision: c.BoundaryRevision, ModelID: c.ModelID, ModelDigest: c.ModelDigest, Provider: "openai", ModelName: "synthetic-model", Destination: "https://synthetic.invalid/v1", Now: c.Now}
}
func intentConfirmation(v *types.CareerGenerationIntentView, in types.CareerGenerationIntentIssue) types.CareerGenerationIntentConfirm {
	return types.CareerGenerationIntentConfirm{IntentID: v.ID, RequestKey: structureDigest(uuid.NewString()), CurrentModelDigest: in.ModelDigest, Approved: true, Now: in.Now.Add(time.Second)}
}
func TestCareerGenerationIntentPostgresDisclosureConsentAndReplay(t *testing.T) {
	f, r, ctx, in := intentPG(t)
	v, e := r.Issue(ctx, in)
	require.NoError(t, e)
	require.NotEmpty(t, v.ExactPayload)
	require.True(t, json.Valid(v.ExactPayload))
	require.False(t, v.Consumed)
	require.Equal(t, in.Now.Add(5*time.Minute), v.ExpiresAt)
	var raw map[string]any
	wire, e := json.Marshal(v)
	require.NoError(t, e)
	require.NoError(t, json.Unmarshal(wire, &raw))
	require.NotContains(t, raw, "model_digest")
	require.NotContains(t, raw, "subject_id")
	loaded, e := r.Get(ctx, v.ID, in.Now)
	require.NoError(t, e)
	require.Equal(t, v.ExactPayload, loaded.ExactPayload)
	var row types.CareerGenerationIntent
	require.NoError(t, f.db.Take(&row, "id=?", v.ID).Error)
	require.Equal(t, structureDigest(string(v.ExactPayload)), row.PayloadDigest)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = r.Get(other, v.ID, in.Now)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	c := intentConfirmation(v, in)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = r.Confirm(other, c)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	bad := c
	bad.Approved = false
	_, e = r.Confirm(ctx, bad)
	require.ErrorIs(t, e, types.ErrCareerGenerationInvalid)
	bad = c
	bad.CurrentModelDigest = structureDigest("changed")
	_, e = r.Confirm(ctx, bad)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	run, e := r.Confirm(ctx, c)
	require.NoError(t, e)
	require.Equal(t, in.ModelID, run.ModelID)
	require.False(t, run.DeliveryMayHaveOccurred)
	same, e := r.Confirm(ctx, c)
	require.NoError(t, e)
	require.Equal(t, run.ID, same.ID)
	bad = c
	bad.RequestKey = structureDigest(uuid.NewString())
	_, e = r.Confirm(ctx, bad)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	loaded, e = r.Get(ctx, v.ID, in.Now.Add(10*time.Minute))
	require.NoError(t, e)
	require.True(t, loaded.Consumed)
	require.NoError(t, f.compositions.Delete(ctx, in.CompositionID, in.BoundaryRevision))
	_, e = r.Confirm(ctx, c)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	var intents int64
	require.NoError(t, f.db.Model(&types.CareerGenerationIntent{}).Count(&intents).Error)
	require.Zero(t, intents)
	var receipts int64
	require.NoError(t, f.db.Model(&types.CareerGenerationReceipt{}).Count(&receipts).Error)
	require.EqualValues(t, 1, receipts)
}
func TestCareerGenerationIntentPostgresExpiryMutationAndRevocation(t *testing.T) {
	for _, scenario := range []string{"expiry", "boundary", "revocation", "membership_version"} {
		t.Run(scenario, func(t *testing.T) {
			f, r, ctx, in := intentPG(t)
			v, e := r.Issue(ctx, in)
			require.NoError(t, e)
			c := intentConfirmation(v, in)
			switch scenario {
			case "expiry":
				c.Now = v.ExpiresAt
			case "boundary":
				base, e := f.compositions.Get(ctx, in.CompositionID, 0)
				require.NoError(t, e)
				_, e = f.compositions.Review(ctx, base.ID, base.Revision, base.BoundaryReview.Blocks)
				require.NoError(t, e)
			case "revocation":
				require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='inactive' WHERE user_id='alice' AND tenant_id=11").Error)
			case "membership_version":
				require.NoError(t, f.db.Exec("UPDATE tenant_members SET updated_at=updated_at+INTERVAL '1 second' WHERE user_id='alice' AND tenant_id=11").Error)
			}
			_, e = r.Confirm(ctx, c)
			require.Error(t, e)
			var n int64
			require.NoError(t, f.db.Model(&types.CareerGenerationRun{}).Count(&n).Error)
			require.Zero(t, n)
		})
	}
}
func TestCareerGenerationIntentPostgresAtomicConsumptionAndConcurrentReplay(t *testing.T) {
	f, r, ctx, in := intentPG(t)
	v, e := r.Issue(ctx, in)
	require.NoError(t, e)
	c := intentConfirmation(v, in)
	require.NoError(t, f.db.Exec(`CREATE FUNCTION intent_test_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic consumption failure'; END $$; CREATE TRIGGER intent_test_fail BEFORE UPDATE ON career_composition_generation_intents FOR EACH ROW EXECUTE FUNCTION intent_test_fail();`).Error)
	_, e = r.Confirm(ctx, c)
	require.Error(t, e)
	var n int64
	require.NoError(t, f.db.Model(&types.CareerGenerationRun{}).Count(&n).Error)
	require.Zero(t, n)
	require.NoError(t, f.db.Model(&types.CareerGenerationReceipt{}).Count(&n).Error)
	require.Zero(t, n)
	require.NoError(t, f.db.Exec("DROP TRIGGER intent_test_fail ON career_composition_generation_intents; DROP FUNCTION intent_test_fail();").Error)
	var wg sync.WaitGroup
	results := make(chan *types.CareerGenerationRun, 4)
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); run, e := r.Confirm(ctx, c); results <- run; errs <- e }()
	}
	wg.Wait()
	close(results)
	close(errs)
	for e := range errs {
		require.NoError(t, e)
	}
	id := ""
	for run := range results {
		if id == "" {
			id = run.ID
		}
		require.Equal(t, id, run.ID)
	}
	require.NoError(t, f.db.Model(&types.CareerGenerationRun{}).Count(&n).Error)
	require.EqualValues(t, 1, n)
	require.Error(t, f.db.Exec("UPDATE career_composition_generation_intents SET model_id='forged' WHERE id=?", v.ID).Error)
	require.Error(t, f.db.Exec("UPDATE career_composition_generation_intents SET consumed_at=NULL,request_key=NULL,run_id=NULL WHERE id=?", v.ID).Error)
}
func TestCareerGenerationIntentPostgresNewRetryRequiresNewIntent(t *testing.T) {
	f, r, ctx, in := intentPG(t)
	v, e := r.Issue(ctx, in)
	require.NoError(t, e)
	c := intentConfirmation(v, in)
	run, e := r.Confirm(ctx, c)
	require.NoError(t, e)
	lease, e := f.generations.Claim(context.Background(), run.ID, c.Now)
	require.NoError(t, e)
	ok, e := f.generations.ConsumeSend(context.Background(), run.ID, lease.Token, run.ModelDigest, run.PayloadDigest, c.Now.Add(time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	_, e = f.generations.Reconcile(context.Background(), c.Now.Add(time.Minute), 10)
	require.NoError(t, e)
	in.ParentRunID = run.ID
	in.Now = c.Now.Add(time.Minute)
	next, e := r.Issue(ctx, in)
	require.NoError(t, e)
	require.True(t, next.PriorDeliveryMayHaveOccurred)
	require.Equal(t, run.ID, *next.ParentRunID)
	retry, e := r.Confirm(ctx, intentConfirmation(next, in))
	require.NoError(t, e)
	require.Equal(t, 2, retry.Attempt)
	require.NotEqual(t, run.ID, retry.ID)
	require.False(t, retry.DeliveryMayHaveOccurred)
}
func TestCareerGenerationIntentInputDoesNotAcceptSecretDestinations(t *testing.T) {
	for _, bad := range []string{"https://secret@host/v1", "https://host/v1?api_key=secret", "https://host/v1#secret", "https://host/v1?", "file:///tmp/foo", "https://host/\n"} {
		require.False(t, intentDestination(bad), bad)
	}
	require.True(t, intentDestination("https://api.example.invalid/v1"))
}

func TestCareerGenerationIntentPostgresReclaimsOnlyExpiredUnconsumedPreviews(t *testing.T) {
	f, r, ctx, in := intentPG(t)
	used, e := r.Issue(ctx, in)
	require.NoError(t, e)
	run, e := r.Confirm(ctx, intentConfirmation(used, in))
	require.NoError(t, e)
	_, e = f.generations.Cancel(ctx, run.ID, in.Now.Add(2*time.Second))
	require.NoError(t, e)
	in.ParentRunID = run.ID
	in.Now = in.Now.Add(3 * time.Second)
	abandoned, e := r.Issue(ctx, in)
	require.NoError(t, e)
	// Fill the remaining preview quota without starting any provider work.
	var template types.CareerGenerationIntent
	require.NoError(t, f.db.Take(&template, "id=?", abandoned.ID).Error)
	copies := make([]types.CareerGenerationIntent, types.CareerGenerationMaxOwnerIntents-2)
	for i := range copies {
		copies[i] = template
		copies[i].ID = uuid.NewString()
	}
	require.NoError(t, f.db.CreateInBatches(copies, 100).Error)
	_, e = r.Issue(ctx, in)
	require.ErrorIs(t, e, types.ErrCareerGenerationLimit)
	in.Now = in.Now.Add(types.CareerGenerationIntentTTL)
	fresh, e := r.Issue(ctx, in)
	require.NoError(t, e)
	require.NotEqual(t, abandoned.ID, fresh.ID)
	_, e = r.Get(ctx, abandoned.ID, in.Now)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	retained, e := r.Get(ctx, used.ID, in.Now)
	require.NoError(t, e)
	require.True(t, retained.Consumed)
	var count int64
	require.NoError(t, f.db.Model(&types.CareerGenerationIntent{}).Count(&count).Error)
	require.EqualValues(t, 2, count)
	require.NoError(t, f.db.Model(&types.CareerGenerationReceipt{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
}
