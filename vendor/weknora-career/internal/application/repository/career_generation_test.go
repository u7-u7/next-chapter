package repository

import (
	"context"
	"encoding/json"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type generationFixture struct {
	*compositionFixture
	generations interfaces.CareerGenerationRepository
}

func generationPG(t *testing.T, legacy ...bool) *generationFixture {
	t.Helper()
	f := compositionPG(t, legacy...)
	if careerLegacyFixture(legacy) {
		b, e := os.ReadFile("../../../migrations/versioned/000142_career_composition_generations.up.sql")
		require.NoError(t, e)
		require.NoError(t, f.db.Exec(string(b)).Error)
		for _, name := range []string{"000143_career_generation_intents", "000144_career_proposal_reviews", "000147_career_composition_generation_slots", "000170_career_text_rewrite", "000175_career_rewrite_reasons"} {
			generationMigration(t, f.db, name, "up")
		}
	}
	careerSeedModelPreferenceFixture(t, f.db)
	return &generationFixture{f, NewCareerGenerationRepository(f.db)}
}
func (f *generationFixture) generationCommand(t *testing.T) (context.Context, types.CareerGenerationCreate) {
	t.Helper()
	ctx := careerRepoContext(11, "alice")
	return f.generationCommandFor(t, ctx)
}
func (f *generationFixture) generationCommandFor(t *testing.T, ctx context.Context) (context.Context, types.CareerGenerationCreate) {
	t.Helper()
	_, c := f.command(t, ctx)
	base, e := f.compositions.Create(ctx, c)
	require.NoError(t, e)
	blocks := lockedCompositionBlocks(base)
	for i := range blocks {
		blocks[i].Confirmed = true
		blocks[i].Movable = true
	}
	reviewed, e := f.compositions.Review(ctx, base.ID, 1, blocks)
	require.NoError(t, e)
	sources, e := f.compositions.Sources(ctx, c.Basis.Resume.StructureID, c.Basis.Resume.Revision, c.Basis.Job.StructureID, c.Basis.Job.Revision)
	require.NoError(t, e)
	p, e := generationPrepared(sources, reviewed.BoundaryReview)
	require.NoError(t, e)
	return ctx, types.CareerGenerationCreate{CompositionID: base.ID, BoundaryRevision: 2, ModelID: "synthetic-model", ModelDigest: structureDigest("synthetic-model-configuration"), PayloadDigest: generationPayload(p), ConsentDigest: structureDigest(uuid.NewString()), RequestKey: structureDigest(uuid.NewString()), Now: time.Now().UTC().Truncate(time.Microsecond)}
}
func generationResult(t *testing.T, lease *types.CareerGenerationLease) []byte {
	t.Helper()
	p, e := generationPrepared(lease.Sources, lease.BoundaryReview)
	require.NoError(t, e)
	ids := []string{}
	for _, g := range p.ModelInput().Groups {
		ids = append(ids, g.ID)
	}
	raw, e := json.Marshal(map[string]any{"group_order": ids, "requirement_links": []any{}})
	require.NoError(t, e)
	return raw
}
func TestCareerGenerationPostgresLifecycleProposalAndReplay(t *testing.T) {
	f := generationPG(t)
	ctx, c := f.generationCommand(t)
	worker := context.Background()
	run, e := f.generations.Create(ctx, c)
	require.NoError(t, e)
	require.Equal(t, "queued", run.Status)
	replay, e := f.generations.Create(ctx, c)
	require.NoError(t, e)
	require.Equal(t, run.ID, replay.ID)
	c2 := c
	c2.RequestKey = structureDigest(uuid.NewString())
	_, e = f.generations.Create(ctx, c2)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	lease, e := f.generations.Claim(worker, run.ID, c.Now.Add(time.Second))
	require.NoError(t, e)
	require.NotNil(t, lease)
	second, e := f.generations.Claim(worker, run.ID, c.Now.Add(time.Second))
	require.NoError(t, e)
	require.Nil(t, second)
	raw := generationResult(t, lease)
	ok, e := f.generations.Complete(worker, types.CareerGenerationCompletion{RunID: run.ID, LeaseToken: lease.Token, Status: "succeeded", ProposalJSON: raw}, c.Now.Add(2*time.Second))
	require.ErrorIs(t, e, types.ErrCareerGenerationInvalid)
	require.False(t, ok)
	ok, e = f.generations.ConsumeSend(worker, run.ID, lease.Token, c.ModelDigest, c.PayloadDigest, c.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	ok, e = f.generations.ConsumeSend(worker, run.ID, lease.Token, c.ModelDigest, c.PayloadDigest, c.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.False(t, ok)
	ok, e = f.generations.Complete(worker, types.CareerGenerationCompletion{RunID: run.ID, LeaseToken: lease.Token, Status: "succeeded", ProposalJSON: raw}, c.Now.Add(3*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	got, e := f.generations.Get(ctx, run.ID)
	require.NoError(t, e)
	require.Equal(t, "succeeded", got.Status)
	require.True(t, got.DeliveryMayHaveOccurred)
	proposal, e := f.generations.Proposal(ctx, run.ID)
	require.NoError(t, e)
	require.Equal(t, run.ID, proposal.RunID)
	require.Equal(t, 2, proposal.BoundaryRevision)
	p, e := generationPrepared(lease.Sources, lease.BoundaryReview)
	require.NoError(t, e)
	parsed, e := p.Parse(raw)
	require.NoError(t, e)
	require.Equal(t, parsed.ValidatedJSON(), proposal.CanonicalJSON)
	ok, e = f.generations.Complete(worker, types.CareerGenerationCompletion{RunID: run.ID, LeaseToken: lease.Token, Status: "succeeded", ProposalJSON: raw}, c.Now.Add(4*time.Second))
	require.NoError(t, e)
	require.False(t, ok)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = f.generations.Get(other, run.ID)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, e = f.generations.Proposal(other, run.ID)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	rows, total, e := f.generations.List(ctx, c.CompositionID, 10, 0)
	require.NoError(t, e)
	require.Len(t, rows, 1)
	require.EqualValues(t, 1, total)
	require.NoError(t, f.compositions.Delete(ctx, c.CompositionID, 2))
	_, e = f.generations.Create(ctx, c)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	var count int64
	require.NoError(t, f.db.Model(&types.CareerGenerationProposal{}).Count(&count).Error)
	require.Zero(t, count)
}
func TestCareerGenerationPostgresConsumedCrashNeverRedispatches(t *testing.T) {
	f := generationPG(t)
	ctx, c := f.generationCommand(t)
	w := context.Background()
	run, e := f.generations.Create(ctx, c)
	require.NoError(t, e)
	lease, e := f.generations.Claim(w, run.ID, c.Now)
	require.NoError(t, e)
	ok, e := f.generations.ConsumeSend(w, run.ID, lease.Token, c.ModelDigest, c.PayloadDigest, c.Now.Add(time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	ready, e := f.generations.Reconcile(w, c.Now.Add(31*time.Second), 20)
	require.NoError(t, e)
	require.Empty(t, ready)
	got, e := f.generations.Get(ctx, run.ID)
	require.NoError(t, e)
	require.Equal(t, "unknown", got.Status)
	require.True(t, got.DeliveryMayHaveOccurred)
	again, e := f.generations.Claim(w, run.ID, c.Now.Add(32*time.Second))
	require.NoError(t, e)
	require.Nil(t, again)
	ok, e = f.generations.Complete(w, types.CareerGenerationCompletion{RunID: run.ID, LeaseToken: lease.Token, Status: "succeeded", ProposalJSON: generationResult(t, lease)}, c.Now.Add(32*time.Second))
	require.NoError(t, e)
	require.False(t, ok)
	retry := c
	retry.ParentRunID = run.ID
	epoch := int64(1)
	retry.ExpectedSlotEpoch = &epoch
	retry.ExpectedHeadRunID = &run.ID
	retry.PriorDeliveryMayHaveOccurred = true
	retry.ConsentDigest = structureDigest(uuid.NewString())
	retry.RequestKey = structureDigest(uuid.NewString())
	retry.Now = c.Now.Add(33 * time.Second)
	next, e := f.generations.Create(ctx, retry)
	require.NoError(t, e)
	require.Equal(t, 2, next.Attempt)
	require.NotEqual(t, run.ID, next.ID)
	_, e = f.generations.Create(ctx, retry)
	require.NoError(t, e)
	retry.RequestKey = structureDigest(uuid.NewString())
	retry.ConsentDigest = structureDigest(uuid.NewString())
	_, e = f.generations.Create(ctx, retry)
	require.ErrorIs(t, e, types.ErrCareerConflict)
}
func TestCareerGenerationPostgresPreSendLeaseRecoveryAndFence(t *testing.T) {
	f := generationPG(t)
	ctx, c := f.generationCommand(t)
	w := context.Background()
	run, e := f.generations.Create(ctx, c)
	require.NoError(t, e)
	first, e := f.generations.Claim(w, run.ID, c.Now)
	require.NoError(t, e)
	ready, e := f.generations.Reconcile(w, c.Now.Add(31*time.Second), 20)
	require.NoError(t, e)
	require.Len(t, ready, 1)
	second, e := f.generations.Claim(w, run.ID, c.Now.Add(32*time.Second))
	require.NoError(t, e)
	require.NotNil(t, second)
	require.NotEqual(t, first.Token, second.Token)
	ok, e := f.generations.ConsumeSend(w, run.ID, first.Token, c.ModelDigest, c.PayloadDigest, c.Now.Add(33*time.Second))
	require.NoError(t, e)
	require.False(t, ok)
	ok, e = f.generations.ConsumeSend(w, run.ID, second.Token, c.ModelDigest, c.PayloadDigest, c.Now.Add(33*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	cancelled, e := f.generations.Cancel(ctx, run.ID, c.Now.Add(34*time.Second))
	require.NoError(t, e)
	require.Equal(t, "cancelled", cancelled.Status)
	require.True(t, cancelled.DeliveryMayHaveOccurred)
	ok, e = f.generations.Complete(w, types.CareerGenerationCompletion{RunID: run.ID, LeaseToken: second.Token, Status: "succeeded", ProposalJSON: generationResult(t, second)}, c.Now.Add(35*time.Second))
	require.NoError(t, e)
	require.False(t, ok)
}
func TestCareerGenerationPostgresSourceMembershipAndDigestRevocation(t *testing.T) {
	for _, kind := range []string{"boundary", "membership", "model", "payload", "delete"} {
		t.Run(kind, func(t *testing.T) {
			f := generationPG(t)
			ctx, c := f.generationCommand(t)
			w := context.Background()
			run, e := f.generations.Create(ctx, c)
			require.NoError(t, e)
			lease, e := f.generations.Claim(w, run.ID, c.Now)
			require.NoError(t, e)
			model, payload := c.ModelDigest, c.PayloadDigest
			switch kind {
			case "boundary":
				_, e = f.compositions.Review(ctx, c.CompositionID, 2, lease.BoundaryReview.Blocks)
				require.NoError(t, e)
			case "membership":
				require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='inactive' WHERE user_id='alice' AND tenant_id=11").Error)
			case "model":
				model = structureDigest("changed")
			case "payload":
				payload = structureDigest("changed")
			case "delete":
				require.NoError(t, f.db.Delete(&types.CareerDocument{}, "id=?", lease.Sources.Resume.Basis.DocumentID).Error)
			}
			ok, e := f.generations.ConsumeSend(w, run.ID, lease.Token, model, payload, c.Now.Add(time.Second))
			require.NoError(t, e)
			require.False(t, ok)
			if kind != "delete" && kind != "membership" {
				got, e := f.generations.Get(ctx, run.ID)
				require.NoError(t, e)
				require.Equal(t, "failed", got.Status)
				require.False(t, got.DeliveryMayHaveOccurred)
			}
		})
	}
}
func TestCareerGenerationPostgresConcurrentSingleSendAndInvalidOutput(t *testing.T) {
	f := generationPG(t)
	ctx, c := f.generationCommand(t)
	w := context.Background()
	run, e := f.generations.Create(ctx, c)
	require.NoError(t, e)
	lease, e := f.generations.Claim(w, run.ID, c.Now)
	require.NoError(t, e)
	successes := make(chan bool, 2)
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, e := f.generations.ConsumeSend(w, run.ID, lease.Token, c.ModelDigest, c.PayloadDigest, c.Now.Add(time.Second))
			successes <- ok
			errs <- e
		}()
	}
	wg.Wait()
	close(successes)
	close(errs)
	n := 0
	for v := range successes {
		if v {
			n++
		}
	}
	require.Equal(t, 1, n)
	for e := range errs {
		require.NoError(t, e)
	}
	for _, bad := range []string{`{"group_order":[],"requirement_links":[]}`, `{"group_order":["foreign"],"new_fact":"fiction"}`, `{"group_order":[],"group_order":[]}`} {
		ok, e := f.generations.Complete(w, types.CareerGenerationCompletion{RunID: run.ID, LeaseToken: lease.Token, Status: "succeeded", ProposalJSON: []byte(bad)}, c.Now.Add(2*time.Second))
		require.ErrorIs(t, e, types.ErrCareerGenerationInvalid)
		require.False(t, ok)
	}
	ok, e := f.generations.Complete(w, types.CareerGenerationCompletion{RunID: run.ID, LeaseToken: lease.Token, Status: "failed", SafeCode: "model_failed"}, c.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	got, e := f.generations.Get(ctx, run.ID)
	require.NoError(t, e)
	require.Equal(t, "unknown", got.Status)
	_, e = f.generations.Claim(ctx, run.ID, c.Now)
	require.ErrorIs(t, e, types.ErrCareerForbidden)
	require.Error(t, f.db.Model(&types.CareerGenerationRun{}).Where("id=?", run.ID).Update("send_consumed_at", nil).Error)
}

func TestCareerGenerationPostgresQuotaRetryAndMigration(t *testing.T) {
	f := generationPG(t, true)
	ctx, c := f.generationCommand(t)
	w := context.Background()
	first, e := f.generations.Create(ctx, c)
	require.NoError(t, e)
	_, secondCommand := f.generationCommand(t)
	secondCommand.ConsentDigest = structureDigest(uuid.NewString())
	secondCommand.RequestKey = structureDigest(uuid.NewString())
	second, e := f.generations.Create(ctx, secondCommand)
	require.NoError(t, e)
	_, third := f.generationCommand(t)
	third.ConsentDigest = structureDigest(uuid.NewString())
	third.RequestKey = structureDigest(uuid.NewString())
	_, e = f.generations.Create(ctx, third)
	require.ErrorIs(t, e, types.ErrCareerGenerationLimit)
	_, e = f.generations.Cancel(ctx, second.ID, c.Now.Add(time.Second))
	require.NoError(t, e)
	previous := first
	for attempt := 1; attempt <= types.CareerGenerationMaxAttempts; attempt++ {
		lease, e := f.generations.Claim(w, previous.ID, c.Now.Add(time.Duration(attempt)*time.Second))
		require.NoError(t, e)
		require.NotNil(t, lease)
		ok, e := f.generations.Complete(w, types.CareerGenerationCompletion{RunID: previous.ID, LeaseToken: lease.Token, Status: "failed", SafeCode: "model_unavailable"}, c.Now.Add(time.Duration(attempt)*time.Second))
		require.NoError(t, e)
		require.True(t, ok)
		retry := c
		retry.ParentRunID = previous.ID
		epoch := int64(attempt)
		retry.ExpectedSlotEpoch = &epoch
		retry.ExpectedHeadRunID = &previous.ID
		retry.ConsentDigest = structureDigest(uuid.NewString())
		retry.RequestKey = structureDigest(uuid.NewString())
		retry.Now = c.Now.Add(time.Duration(attempt) * time.Second)
		next, e := f.generations.Create(ctx, retry)
		if attempt == types.CareerGenerationMaxAttempts {
			require.ErrorIs(t, e, types.ErrCareerConflict)
		} else {
			require.NoError(t, e)
			require.Equal(t, attempt+1, next.Attempt)
			previous = next
		}
	}
	down, e := os.ReadFile("../../../migrations/versioned/000142_career_composition_generations.down.sql")
	require.NoError(t, e)
	require.Error(t, f.db.Exec(string(down)).Error)
	require.NoError(t, f.compositions.Delete(ctx, c.CompositionID, 2))
	// Source deletion preserves consent tombstones; rollback must not erase them.
	require.Error(t, f.db.Exec(string(down)).Error)
}

func TestCareerGenerationPostgresLateCompletionAfterBoundaryChange(t *testing.T) {
	f := generationPG(t)
	ctx, c := f.generationCommand(t)
	w := context.Background()
	run, e := f.generations.Create(ctx, c)
	require.NoError(t, e)
	lease, e := f.generations.Claim(w, run.ID, c.Now)
	require.NoError(t, e)
	ok, e := f.generations.ConsumeSend(w, run.ID, lease.Token, c.ModelDigest, c.PayloadDigest, c.Now.Add(time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	_, e = f.compositions.Review(ctx, c.CompositionID, 2, lease.BoundaryReview.Blocks)
	require.NoError(t, e)
	ok, e = f.generations.Complete(w, types.CareerGenerationCompletion{RunID: run.ID, LeaseToken: lease.Token, Status: "succeeded", ProposalJSON: generationResult(t, lease)}, c.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.False(t, ok)
	got, e := f.generations.Get(ctx, run.ID)
	require.NoError(t, e)
	require.Equal(t, "unknown", got.Status)
	require.True(t, got.DeliveryMayHaveOccurred)
	_, e = f.generations.Proposal(ctx, run.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	ready, e := f.generations.Reconcile(w, c.Now.Add(time.Minute), 10)
	require.NoError(t, e)
	require.Empty(t, ready)
}

func TestCareerGenerationPostgresDeletedConsentCannotReplayUnderNewKey(t *testing.T) {
	f := generationPG(t)
	ctx, c := f.generationCommand(t)
	run, e := f.generations.Create(ctx, c)
	require.NoError(t, e)
	base, e := f.compositions.Get(ctx, c.CompositionID, 2)
	require.NoError(t, e)
	require.NoError(t, f.db.Delete(&types.CareerDocument{}, "id=?", base.Basis.Resume.Source.DocumentID).Error)
	var receipt types.CareerGenerationReceipt
	require.NoError(t, f.db.Take(&receipt, "request_key=?", c.RequestKey).Error)
	require.Nil(t, receipt.RunID)
	require.Empty(t, receipt.Fingerprint)
	require.Equal(t, c.ConsentDigest, receipt.ConsentDigest)
	_, next := f.generationCommand(t)
	next.ConsentDigest = c.ConsentDigest // New source, boundary and request key cannot revive consumed consent.
	_, e = f.generations.Create(ctx, next)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.NotEqual(t, c.RequestKey, next.RequestKey)
	_, e = f.generations.Get(ctx, run.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	next.ConsentDigest = structureDigest(uuid.NewString())
	_, e = f.generations.Create(ctx, next)
	require.NoError(t, e)
}
