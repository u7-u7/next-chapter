package repository

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"os"
	"sync"
	"testing"
	"time"
)

func generationMigration(t *testing.T, db *gorm.DB, name, direction string) {
	t.Helper()
	b, e := os.ReadFile("../../../migrations/versioned/" + name + "." + direction + ".sql")
	require.NoError(t, e)
	require.NoError(t, db.Exec(string(b)).Error)
}
func TestCareerGenerationSlotPostgresPresignedDisclosureCannotReplayUnknown(t *testing.T) {
	f, r, ctx, in := intentPG(t)
	a, e := r.Issue(ctx, in)
	require.NoError(t, e)
	b, e := r.Issue(ctx, in)
	require.NoError(t, e)
	require.False(t, b.PriorDeliveryMayHaveOccurred)
	ca := intentConfirmation(a, in)
	run, e := r.Confirm(ctx, ca)
	require.NoError(t, e)
	cb := intentConfirmation(b, in)
	_, e = r.Confirm(ctx, cb)
	require.ErrorIs(t, e, types.ErrCareerGenerationDisclosureStale)
	lease, e := f.generations.Claim(context.Background(), run.ID, in.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.NotNil(t, lease)
	ok, e := f.generations.ConsumeSend(context.Background(), run.ID, lease.Token, in.ModelDigest, lease.Run.PayloadDigest, in.Now.Add(3*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	_, e = f.generations.Reconcile(context.Background(), in.Now.Add(40*time.Second), 20)
	require.NoError(t, e)
	cb.Now = in.Now.Add(41 * time.Second)
	_, e = r.Confirm(ctx, cb)
	require.ErrorIs(t, e, types.ErrCareerGenerationDisclosureStale)
	// A new preview without the latest uncertain parent is not a new initial run.
	in.Now = in.Now.Add(42 * time.Second)
	_, e = r.Issue(ctx, in)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	in.ParentRunID = run.ID
	fresh, e := r.Issue(ctx, in)
	require.NoError(t, e)
	require.True(t, fresh.PriorDeliveryMayHaveOccurred)
	retry, e := r.Confirm(ctx, intentConfirmation(fresh, in))
	require.NoError(t, e)
	require.Equal(t, 2, retry.Attempt)
	restored, e := r.Confirm(ctx, ca)
	require.NoError(t, e)
	require.Equal(t, run.ID, restored.ID)
	require.Equal(t, "unknown", restored.Status)
	// The old no-epoch trusted command cannot bypass the lower-level guard.
	_, e = f.generations.Create(ctx, types.CareerGenerationCreate{CompositionID: in.CompositionID, BoundaryRevision: in.BoundaryRevision, ModelID: in.ModelID, ModelDigest: in.ModelDigest, PayloadDigest: lease.Run.PayloadDigest, ConsentDigest: structureDigest(uuid.NewString()), RequestKey: structureDigest(uuid.NewString()), Now: in.Now})
	require.ErrorIs(t, e, types.ErrCareerGenerationDisclosureStale)
	require.NoError(t, f.compositions.Delete(ctx, in.CompositionID, in.BoundaryRevision))
	_, e = r.Confirm(ctx, ca)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	var slots int64
	require.NoError(t, f.db.Model(&types.CareerGenerationSlot{}).Count(&slots).Error)
	require.Zero(t, slots)
	var receipts int64
	require.NoError(t, f.db.Model(&types.CareerGenerationReceipt{}).Count(&receipts).Error)
	require.EqualValues(t, 2, receipts)
}
func TestCareerGenerationSlotPostgresConcurrentConfirmAndSuccessfulNewPlan(t *testing.T) {
	f, r, ctx, in := intentPG(t)
	a, e := r.Issue(ctx, in)
	require.NoError(t, e)
	b, e := r.Issue(ctx, in)
	require.NoError(t, e)
	parallel := structureParallel(t, f.structureFixture)
	repo := NewCareerGenerationIntentRepository(parallel)
	var wg sync.WaitGroup
	results := make(chan error, 2)
	runs := make(chan *types.CareerGenerationRun, 2)
	for _, v := range []*types.CareerGenerationIntentView{a, b} {
		command := intentConfirmation(v, in)
		wg.Add(1)
		go func(c types.CareerGenerationIntentConfirm) {
			defer wg.Done()
			run, e := repo.Confirm(ctx, c)
			results <- e
			if e == nil {
				runs <- run
			}
		}(command)
	}
	wg.Wait()
	close(results)
	close(runs)
	successes := 0
	for e := range results {
		if e == nil {
			successes++
		} else {
			require.ErrorIs(t, e, types.ErrCareerGenerationDisclosureStale)
		}
	}
	require.Equal(t, 1, successes)
	run := <-runs
	lease, e := f.generations.Claim(context.Background(), run.ID, in.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.NotNil(t, lease)
	ok, e := f.generations.ConsumeSend(context.Background(), run.ID, lease.Token, in.ModelDigest, lease.Run.PayloadDigest, in.Now.Add(3*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	ok, e = f.generations.Complete(context.Background(), types.CareerGenerationCompletion{RunID: run.ID, LeaseToken: lease.Token, Status: "succeeded", ProposalJSON: generationResult(t, lease)}, in.Now.Add(4*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	// Success permits a newly disclosed plan, never the pre-signed loser.
	in.Now = in.Now.Add(5 * time.Second)
	fresh, e := r.Issue(ctx, in)
	require.NoError(t, e)
	require.False(t, fresh.PriorDeliveryMayHaveOccurred)
	next, e := r.Confirm(ctx, intentConfirmation(fresh, in))
	require.NoError(t, e)
	require.NotEqual(t, run.ID, next.ID)
}
func TestCareerGenerationSlotPostgresLegacyIntentsAndRootsQuarantined(t *testing.T) {
	// Construct the genuine pre-147 schema, not a weakened current down migration.
	base := compositionPG(t, true)
	generationMigration(t, base.db, "000142_career_composition_generations", "up")
	generationMigration(t, base.db, "000143_career_generation_intents", "up")
	f := &generationFixture{base, NewCareerGenerationRepository(base.db)}
	ctx, c := f.generationCommand(t)
	member, e := extractionMember(f.db.WithContext(ctx), types.CareerScope{TenantID: 11, SubjectID: "web_user:alice"})
	require.NoError(t, e)
	now := c.Now
	// Two historical roots, one unknown and one successful, may not be flattened
	// into a single apparently safe latest-success head.
	unknown := types.CareerGenerationRun{ID: uuid.NewString(), TenantID: 11, SubjectID: "web_user:alice", CompositionID: c.CompositionID, BoundaryRevision: c.BoundaryRevision, ModelID: c.ModelID, ModelDigest: c.ModelDigest, PayloadDigest: c.PayloadDigest, ConsentDigest: c.ConsentDigest, Status: "unknown", Attempt: 1, CreatedAt: now, ConsentedAt: now, DeadlineAt: now.Add(time.Minute), FinishedAt: &now, SendConsumedAt: &now, MembershipID: member.MembershipID, MembershipUpdatedAt: member.MembershipUpdatedAt, UserUpdatedAt: member.UserUpdatedAt, NextDispatchAt: now}
	require.NoError(t, f.db.Omit("Operation", "RewriteTargetIDs", "BaseApprovedID", "ProtocolDigest", "IncludeRewriteReason").Create(&unknown).Error)
	success := unknown
	success.ID = uuid.NewString()
	success.ConsentDigest = structureDigest(uuid.NewString())
	success.Status = "succeeded"
	success.HasProposal = true
	require.NoError(t, f.db.Omit("Operation", "RewriteTargetIDs", "BaseApprovedID", "ProtocolDigest", "IncludeRewriteReason").Create(&success).Error)
	legacy := types.CareerGenerationIntent{ID: uuid.NewString(), TenantID: 11, SubjectID: "web_user:alice", CompositionID: c.CompositionID, BoundaryRevision: c.BoundaryRevision, ModelID: c.ModelID, ModelDigest: c.ModelDigest, PayloadDigest: c.PayloadDigest, Provider: "openai", ModelName: "synthetic", Destination: "https://synthetic.invalid", MembershipID: member.MembershipID, MembershipUpdatedAt: member.MembershipUpdatedAt, UserUpdatedAt: member.UserUpdatedAt, CreatedAt: now, ExpiresAt: now.Add(5 * time.Minute)}
	// Old schema does not have epoch fields: omit these explicitly for insertion.
	require.NoError(t, f.db.Omit("ExpectedSlotEpoch", "ExpectedHeadRunID", "Operation", "RewriteTargetIDs", "BaseApprovedID", "ProtocolDigest", "IncludeRewriteReason").Create(&legacy).Error)
	used := legacy
	used.ID = uuid.NewString()
	key := structureDigest(uuid.NewString())
	used.ConsumedAt = &now
	used.RequestKey = &key
	used.RunID = &unknown.ID
	require.NoError(t, f.db.Omit("ExpectedSlotEpoch", "ExpectedHeadRunID", "Operation", "RewriteTargetIDs", "BaseApprovedID", "ProtocolDigest", "IncludeRewriteReason").Create(&used).Error)
	// Genuine pre-upgrade active roots: no current slot authority exists.
	legacyActive := make([]types.CareerGenerationRun, 5)
	for i := range legacyActive {
		v := unknown
		v.ID = uuid.NewString()
		v.ConsentDigest = structureDigest(uuid.NewString())
		v.Status = "queued"
		v.SendConsumedAt = nil
		v.FinishedAt = nil
		if i == 1 || i == 2 || i == 4 {
			v.Status = "running"
			v.StartedAt = &now
			v.LeaseToken = uuid.NewString()
		}
		if i == 2 {
			v.SendConsumedAt = &now
		}
		if i == 4 {
			v.DeadlineAt = now.Add(-time.Second)
		}
		require.NoError(t, f.db.Omit("Operation", "RewriteTargetIDs", "BaseApprovedID", "ProtocolDigest", "IncludeRewriteReason").Create(&v).Error)
		legacyActive[i] = v
	}
	generationMigration(t, f.db, "000147_career_composition_generation_slots", "up")
	generationMigration(t, f.db, "000144_career_proposal_reviews", "up")
	generationMigration(t, f.db, "000170_career_text_rewrite", "up")
	generationMigration(t, f.db, "000175_career_rewrite_reasons", "up")
	worker := context.Background()
	lease, e := f.generations.Claim(worker, legacyActive[0].ID, now)
	require.NoError(t, e)
	require.Nil(t, lease)
	ok, e := f.generations.ConsumeSend(worker, legacyActive[1].ID, legacyActive[1].LeaseToken, c.ModelDigest, c.PayloadDigest, now)
	require.NoError(t, e)
	require.False(t, ok)
	ok, e = f.generations.ContinueSend(worker, legacyActive[2].ID, legacyActive[2].LeaseToken, now)
	require.NoError(t, e)
	require.False(t, ok)
	dispatched, e := f.generations.Reconcile(worker, now, 50)
	require.NoError(t, e)
	require.Empty(t, dispatched)
	for i, v := range legacyActive {
		var stored types.CareerGenerationRun
		require.NoError(t, f.db.Where("id=?", v.ID).Take(&stored).Error)
		require.Empty(t, stored.LeaseToken)
		require.Zero(t, stored.Dispatches)
		if i == 2 {
			require.Equal(t, "unknown", stored.Status)
			require.NotNil(t, stored.SendConsumedAt)
		} else {
			require.Equal(t, "failed", stored.Status)
			require.Nil(t, stored.SendConsumedAt)
		}
	}

	repo := NewCareerGenerationIntentRepository(f.db)
	_, e = repo.Confirm(ctx, types.CareerGenerationIntentConfirm{IntentID: legacy.ID, RequestKey: structureDigest(uuid.NewString()), CurrentModelDigest: c.ModelDigest, Approved: true, Now: now})
	require.ErrorIs(t, e, types.ErrCareerGenerationDisclosureStale)
	restored, e := repo.Confirm(ctx, types.CareerGenerationIntentConfirm{IntentID: used.ID, RequestKey: key, CurrentModelDigest: c.ModelDigest, Approved: true, Now: now})
	require.NoError(t, e)
	require.Equal(t, unknown.ID, restored.ID)
	_, e = repo.Issue(ctx, types.CareerGenerationIntentIssue{CompositionID: c.CompositionID, BoundaryRevision: c.BoundaryRevision, ModelID: c.ModelID, ModelDigest: c.ModelDigest, Provider: "openai", ModelName: "synthetic", Destination: "https://synthetic.invalid", Now: now})
	require.ErrorIs(t, e, types.ErrCareerGenerationLegacyBlocked)
	var slot types.CareerGenerationSlot
	require.NoError(t, f.db.Take(&slot).Error)
	require.True(t, slot.LegacyBlocked)
	require.Nil(t, slot.HeadRunID)
	current, e := f.compositions.Get(ctx, c.CompositionID, c.BoundaryRevision)
	require.NoError(t, e)
	reviewed, e := f.compositions.Review(ctx, c.CompositionID, c.BoundaryRevision, current.BoundaryReview.Blocks)
	require.NoError(t, e)
	_, e = repo.Issue(ctx, types.CareerGenerationIntentIssue{CompositionID: c.CompositionID, BoundaryRevision: reviewed.Revision, ModelID: c.ModelID, ModelDigest: c.ModelDigest, Provider: "openai", ModelName: "synthetic", Destination: "https://synthetic.invalid", Now: now})
	require.ErrorIs(t, e, types.ErrCareerGenerationLegacyBlocked)
}

func TestCareerGenerationSlotPostgresSameBlocksNewBoundaryCannotResetDelivery(t *testing.T) {
	for _, status := range []string{"running", "unknown", "succeeded"} {
		t.Run(status, func(t *testing.T) {
			f, r, ctx, in := intentPG(t)
			preview, e := r.Issue(ctx, in)
			require.NoError(t, e)
			run, e := r.Confirm(ctx, intentConfirmation(preview, in))
			require.NoError(t, e)
			worker := context.Background()
			lease, e := f.generations.Claim(worker, run.ID, in.Now.Add(time.Second))
			require.NoError(t, e)
			require.NotNil(t, lease)
			ok, e := f.generations.ConsumeSend(worker, run.ID, lease.Token, in.ModelDigest, lease.Run.PayloadDigest, in.Now.Add(2*time.Second))
			require.NoError(t, e)
			require.True(t, ok)
			if status == "unknown" {
				_, e = f.generations.Reconcile(worker, in.Now.Add(40*time.Second), 20)
				require.NoError(t, e)
			} else if status == "succeeded" {
				ok, e = f.generations.Complete(worker, types.CareerGenerationCompletion{RunID: run.ID, LeaseToken: lease.Token, Status: "succeeded", ProposalJSON: generationResult(t, lease)}, in.Now.Add(3*time.Second))
				require.NoError(t, e)
				require.True(t, ok)
			}
			review, e := f.compositions.Review(ctx, in.CompositionID, in.BoundaryRevision, lease.BoundaryReview.Blocks)
			require.NoError(t, e)
			in.BoundaryRevision = review.Revision
			in.Now = in.Now.Add(4 * time.Second)
			if status == "unknown" {
				in.Now = in.Now.Add(40 * time.Second)
			}
			_, e = r.Issue(ctx, in)
			require.ErrorIs(t, e, types.ErrCareerConflict)
			in.ParentRunID = run.ID
			fresh, e := r.Issue(ctx, in)
			if status == "running" {
				require.ErrorIs(t, e, types.ErrCareerConflict)
				return
			}
			require.NoError(t, e)
			require.True(t, fresh.PriorDeliveryMayHaveOccurred)
			retry, e := r.Confirm(ctx, intentConfirmation(fresh, in))
			require.NoError(t, e)
			require.Equal(t, 2, retry.Attempt)
			require.Equal(t, run.ID, *retry.ParentRunID)
			require.Equal(t, review.Revision, retry.BoundaryRevision)
			var slots int64
			require.NoError(t, f.db.Model(&types.CareerGenerationSlot{}).Count(&slots).Error)
			require.EqualValues(t, 1, slots)
		})
	}
}

func TestCareerGenerationSlotPostgresNonHeadCannotDispatch(t *testing.T) {
	f := generationPG(t)
	ctx, c := f.generationCommand(t)
	head, e := f.generations.Create(ctx, c)
	require.NoError(t, e)
	// Synthetic corrupt/legacy sibling row is not made authoritative by existence.
	sibling := *head
	sibling.ID = uuid.NewString()
	sibling.ConsentDigest = structureDigest(uuid.NewString())
	require.NoError(t, f.db.Create(&sibling).Error)
	lease, e := f.generations.Claim(context.Background(), sibling.ID, c.Now.Add(time.Second))
	require.NoError(t, e)
	require.Nil(t, lease)
	var stored types.CareerGenerationRun
	require.NoError(t, f.db.Where("id=?", sibling.ID).Take(&stored).Error)
	require.Equal(t, "failed", stored.Status)
	require.Nil(t, stored.SendConsumedAt)
	lease, e = f.generations.Claim(context.Background(), head.ID, c.Now.Add(time.Second))
	require.NoError(t, e)
	require.NotNil(t, lease)
}
