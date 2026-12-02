package repository

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/careermatchreview"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerrewrite"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type rewriteFixture struct {
	f       *generationFixture
	intents interfaces.CareerGenerationIntentRepository
	reviews interfaces.CareerProposalReviewRepository
	ctx     context.Context
	issue   types.CareerGenerationIntentIssue
	sources *types.CareerMatchSources
}

func rewritePG(t *testing.T, movable bool) *rewriteFixture {
	t.Helper()
	f := generationPG(t)
	ctx := careerRepoContext(11, "alice")
	sources, command := f.command(t, ctx)
	claims := append([]types.CareerStructureClaim{}, sources.Resume.Claims...)
	manual := claims[0]
	manual.ID, manual.GroupID = uuid.NewString(), uuid.NewString()
	manual.Field = "description"
	manual.Value = "SYNTHETIC_PRIVATE 未主导项目，只参与验证 😀é"
	manual.Origin = "manual"
	manual.EvidenceUse = "none"
	manual.Evidence = []types.CareerStructureEvidence{}
	claims = append(claims, manual)
	updated, e := f.structures.Review(ctx, sources.Resume.ID, sources.Resume.Revision, claims, nil)
	require.NoError(t, e)
	sources, e = f.compositions.Sources(ctx, updated.ID, updated.Revision, sources.Job.ID, sources.Job.Revision)
	require.NoError(t, e)
	command.Basis, e = careermatchreview.Pins(sources)
	require.NoError(t, e)
	base, e := f.compositions.Create(ctx, command)
	require.NoError(t, e)
	blocks := lockedCompositionBlocks(base)
	for i := range blocks {
		blocks[i].Confirmed = true
		blocks[i].Movable = movable
	}
	reviewed, e := f.compositions.Review(ctx, base.ID, 1, blocks)
	require.NoError(t, e)
	issue := types.CareerGenerationIntentIssue{CompositionID: base.ID, BoundaryRevision: reviewed.Revision, ModelID: "synthetic-model", ModelDigest: structureDigest("rewrite-model"), Provider: "openai", ModelName: "synthetic-no-network", Destination: "https://synthetic.invalid/v1", Now: time.Now().UTC().Truncate(time.Microsecond), Operation: types.CareerGenerationRewrite, RewriteTargetIDs: []string{claims[0].ID, claims[1].ID}}
	return &rewriteFixture{f, NewCareerGenerationIntentRepository(f.db), NewCareerProposalReviewRepository(f.db), ctx, issue, sources}
}
func rewriteOutput(t *testing.T, input careerrewrite.ModelInput, suffix string) []byte {
	t.Helper()
	edits := []map[string]any{}
	for _, target := range input.Targets {
		var unit types.CareerRewriteSourceUnit
		for _, block := range input.Blocks {
			if block.ID == target.BlockID {
				for _, candidate := range block.SourceUnits {
					if candidate.ClaimID == target.ClaimID {
						unit = candidate
						if candidate.Kind == "user_approved_rewrite" {
							break
						}
					}
				}
			}
		}
		require.NotEmpty(t, unit.ID)
		proposed := target.BeforeText + suffix
		change := map[string]any{"block_id": target.BlockID, "claim_id": target.ClaimID, "proposed_text": proposed, "evidence_links": []types.CareerRewriteEvidenceLink{{Start: 0, End: len([]rune(proposed)), References: []types.CareerRewriteReference{{UnitID: unit.ID, Start: 0, End: len([]rune(unit.Text)), Quote: unit.Text}}}}}
		if input.IncludeRewriteReason {
			change["reason"] = "SYNTHETIC edit explanation; semantics not verified."
		}
		edits = append(edits, change)
	}
	raw, e := json.Marshal(map[string]any{"edits": edits})
	require.NoError(t, e)
	return raw
}
func (f *rewriteFixture) start(t *testing.T, issue types.CareerGenerationIntentIssue) (*types.CareerGenerationIntentView, *types.CareerGenerationRun, *types.CareerGenerationLease) {
	t.Helper()
	intent, e := f.intents.Issue(f.ctx, issue)
	require.NoError(t, e)
	run, e := f.intents.Confirm(f.ctx, intentConfirmation(intent, issue))
	require.NoError(t, e)
	lease, e := f.f.generations.Claim(context.Background(), run.ID, issue.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.NotNil(t, lease)
	return intent, run, lease
}
func (f *rewriteFixture) finish(t *testing.T, lease *types.CareerGenerationLease, intent *types.CareerGenerationIntentView, suffix string) {
	t.Helper()
	var input careerrewrite.ModelInput
	require.NoError(t, json.Unmarshal(intent.ExactPayload, &input))
	ok, e := f.f.generations.ConsumeSend(context.Background(), lease.Run.ID, lease.Token, lease.Run.ModelDigest, lease.Run.PayloadDigest, f.issue.Now.Add(3*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	ok, e = f.f.generations.Complete(context.Background(), types.CareerGenerationCompletion{RunID: lease.Run.ID, LeaseToken: lease.Token, Status: "succeeded", ProposalJSON: rewriteOutput(t, input, suffix)}, f.issue.Now.Add(4*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
}
func TestCareerGenerationRewritePostgresPartialApprovalAndContinuousBase(t *testing.T) {
	f := rewritePG(t, false)
	intent, run, lease := f.start(t, f.issue)
	require.Equal(t, types.CareerGenerationRewrite, intent.Operation)
	require.Len(t, intent.Messages, 2)
	require.NotNil(t, lease.ResumeSource)
	require.Nil(t, lease.BaseApproved)
	_, e := f.reviews.Review(f.ctx, run.ID, 0)
	require.ErrorIs(t, e, types.ErrCareerConflict, "old ordering client cannot review rewrite")
	f.finish(t, lease, intent, "（合成措辞调整）")
	view, e := f.reviews.Review(f.ctx, run.ID, 0, types.CareerGenerationRewrite)
	require.NoError(t, e)
	require.False(t, view.CanApprove)
	require.Len(t, view.RewriteSuggestions, 2)
	for _, v := range view.RewriteSuggestions {
		require.Equal(t, "pending", v.Status)
		require.Equal(t, "not_verified", v.SemanticSupport)
	}
	decisions := append([]types.CareerProposalDecision{}, view.Review.Decisions...)
	decisions[0].Status = "accepted"
	decisions[1].Status = "rejected"
	saved, e := f.reviews.SaveReview(f.ctx, run.ID, 0, decisions, types.CareerGenerationRewrite)
	require.NoError(t, e)
	require.True(t, saved.CanApprove)
	approved, e := f.reviews.Approve(f.ctx, run.ID, saved.Review.Revision, true, roadmapKey(), types.CareerGenerationRewrite)
	require.NoError(t, e)
	require.NotEmpty(t, approved.RewriteJSON)
	require.Equal(t, saved.RenderedDigest, approved.RewriteDigest)
	preview, e := NewCareerApprovedPreviewRepository(f.f.db).ApprovedPreview(f.ctx, approved.ID, types.CareerGenerationRewrite)
	require.NoError(t, e)
	require.NotNil(t, preview.RewriteDocument)
	require.Equal(t, f.sources.Resume.Claims[0].Value, preview.Groups[0].Members[0].Value, "the original claim/provenance is never overwritten")
	require.Equal(t, f.sources.Resume.Claims[0].Value+"（合成措辞调整）", preview.RewriteDocument.Blocks[0].Members[0].Text)
	require.Equal(t, "user_accepted_model", preview.RewriteDocument.Blocks[0].Members[0].Origin)
	require.Equal(t, f.sources.Resume.Claims[1].Value, preview.RewriteDocument.Blocks[1].Members[0].Text)
	require.Equal(t, "manual", preview.RewriteDocument.Blocks[1].Members[0].Origin)
	_, e = NewCareerApprovedPreviewRepository(f.f.db).ApprovedPreview(f.ctx, approved.ID)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	_, e = f.reviews.Approved(f.ctx, approved.ID)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	legacy, total, e := f.reviews.ListApproved(f.ctx, run.CompositionID, 20, 0)
	require.NoError(t, e)
	require.Zero(t, total)
	require.Empty(t, legacy)
	all, total, e := f.reviews.ListApproved(f.ctx, run.CompositionID, 20, 0, "all")
	require.NoError(t, e)
	require.EqualValues(t, 1, total)
	require.Len(t, all, 1)
	more := f.issue
	more.ParentRunID = run.ID
	more.BaseApprovedID = &approved.ID
	more.RewriteTargetIDs = []string{f.issue.RewriteTargetIDs[0]}
	more.Now = more.Now.Add(5 * time.Second)
	next, e := f.intents.Issue(f.ctx, more)
	require.NoError(t, e)
	var nextInput careerrewrite.ModelInput
	require.NoError(t, json.Unmarshal(next.ExactPayload, &nextInput))
	require.Equal(t, preview.RewriteDocument.Blocks[0].Members[0].Text, nextInput.Targets[0].BeforeText)
	_, run2, lease2 := f.start(t, more)
	require.Equal(t, 2, run2.Attempt)
	require.NotNil(t, lease2.BaseApproved)
	f.finish(t, lease2, next, "（另一合成建议）")
	v2, e := f.reviews.Review(f.ctx, run2.ID, 0, types.CareerGenerationRewrite)
	require.NoError(t, e)
	for i := range v2.Review.Decisions {
		v2.Review.Decisions[i].Status = "rejected"
	}
	v2, e = f.reviews.SaveReview(f.ctx, run2.ID, 0, v2.Review.Decisions, types.CareerGenerationRewrite)
	require.NoError(t, e)
	a2, e := f.reviews.Approve(f.ctx, run2.ID, v2.Review.Revision, true, roadmapKey(), types.CareerGenerationRewrite)
	require.NoError(t, e)
	p2, e := NewCareerApprovedPreviewRepository(f.f.db).ApprovedPreview(f.ctx, a2.ID, types.CareerGenerationRewrite)
	require.NoError(t, e)
	require.Equal(t, preview.RewriteDocument.Blocks, p2.RewriteDocument.Blocks, "rejecting an iteration retains the explicitly selected approved base")
	current, e := f.f.structures.Get(f.ctx, f.sources.Resume.ID, 0)
	require.NoError(t, e)
	require.Equal(t, f.sources.Resume.Claims, current.Claims)
	rows, total, e := f.f.generations.List(f.ctx, run.CompositionID, 20, 0)
	require.NoError(t, e)
	require.Zero(t, total)
	require.Empty(t, rows)
	rows, total, e = f.f.generations.List(f.ctx, run.CompositionID, 20, 0, "all")
	require.NoError(t, e)
	require.EqualValues(t, 2, total)
	require.Len(t, rows, 2)
}
func TestCareerGenerationRewritePostgresConsentRecoveryAndSourceFences(t *testing.T) {
	for _, stage := range []string{"before_issue", "before_confirm", "before_send", "inflight", "before_approve"} {
		t.Run(stage, func(t *testing.T) {
			f := rewritePG(t, false)
			change := func() {
				write := careerSourceCommand(types.CareerJob)
				write.DocumentID = f.sources.Job.Basis.DocumentID
				write.ExpectedRevision = 1
				_, e := f.f.source.Write(f.ctx, write)
				require.NoError(t, e)
			}
			if stage == "before_issue" {
				change()
				_, e := f.intents.Issue(f.ctx, f.issue)
				require.ErrorIs(t, e, types.ErrCareerConflict)
				return
			}
			intent, e := f.intents.Issue(f.ctx, f.issue)
			require.NoError(t, e)
			confirm := intentConfirmation(intent, f.issue)
			if stage == "before_confirm" {
				change()
				_, e = f.intents.Confirm(f.ctx, confirm)
				require.ErrorIs(t, e, types.ErrCareerConflict)
				return
			}
			run, e := f.intents.Confirm(f.ctx, confirm)
			require.NoError(t, e)
			if stage == "before_send" {
				change()
				lease, e := f.f.generations.Claim(context.Background(), run.ID, f.issue.Now.Add(2*time.Second))
				require.NoError(t, e)
				require.Nil(t, lease)
			} else {
				lease, e := f.f.generations.Claim(context.Background(), run.ID, f.issue.Now.Add(2*time.Second))
				require.NoError(t, e)
				require.NotNil(t, lease)
				if stage == "inflight" {
					ok, e := f.f.generations.ConsumeSend(context.Background(), run.ID, lease.Token, run.ModelDigest, run.PayloadDigest, f.issue.Now.Add(3*time.Second))
					require.NoError(t, e)
					require.True(t, ok)
					change()
					ok, e = f.f.generations.ContinueSend(context.Background(), run.ID, lease.Token, f.issue.Now.Add(4*time.Second))
					require.NoError(t, e)
					require.False(t, ok)
				} else {
					f.finish(t, lease, intent, "（合成）")
					v, e := f.reviews.Review(f.ctx, run.ID, 0, types.CareerGenerationRewrite)
					require.NoError(t, e)
					for i := range v.Review.Decisions {
						v.Review.Decisions[i].Status = "accepted"
					}
					v, e = f.reviews.SaveReview(f.ctx, run.ID, 0, v.Review.Decisions, types.CareerGenerationRewrite)
					require.NoError(t, e)
					change()
					_, e = f.reviews.Approve(f.ctx, run.ID, v.Review.Revision, true, roadmapKey(), types.CareerGenerationRewrite)
					require.ErrorIs(t, e, types.ErrCareerConflict)
				}
			}
			// Same consent/key after a raw version change only restores its old run;
			// it does not re-resolve a model, expose the prompt or grant another send.
			confirm.CurrentModelDigest = ""
			restored, e := f.intents.Confirm(f.ctx, confirm)
			require.NoError(t, e)
			require.Equal(t, run.ID, restored.ID)
			view, e := f.intents.Get(f.ctx, intent.ID, f.issue.Now.Add(time.Hour))
			require.NoError(t, e)
			require.True(t, view.Consumed)
			require.Equal(t, &run.ID, view.RunID)
			require.Empty(t, view.Messages)
			require.Empty(t, view.ExactPayload)
			confirm.RequestKey = roadmapKey()
			_, e = f.intents.Confirm(f.ctx, confirm)
			require.ErrorIs(t, e, types.ErrCareerConflict)
		})
	}
}
func TestCareerGenerationRewritePostgresMigrationImmutabilityAndLegacyFingerprint(t *testing.T) {
	f := rewritePG(t, true)
	generationMigration(t, f.f.db, "000175_career_rewrite_reasons", "down")
	down, e := os.ReadFile("../../../migrations/versioned/000170_career_text_rewrite.down.sql")
	require.NoError(t, e)
	require.NoError(t, f.f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	oldApproved := rewriteLegacyApprovedFixture(t, f)
	before, _ := json.Marshal(oldApproved)
	generationMigration(t, f.f.db, "000170_career_text_rewrite", "up")
	generationMigration(t, f.f.db, "000175_career_rewrite_reasons", "up")
	unchanged, e := f.reviews.Approved(f.ctx, oldApproved.ID)
	require.NoError(t, e)
	after, _ := json.Marshal(unchanged)
	require.Equal(t, string(before), string(after), "pre170 approved metadata remains byte-identical")
	preview, e := NewCareerApprovedPreviewRepository(f.f.db).ApprovedPreview(f.ctx, oldApproved.ID)
	require.NoError(t, e)
	require.Nil(t, preview.RewriteDocument)
	require.Equal(t, oldApproved.BlockOrder, preview.BlockOrder)
	for i, g := range preview.Groups {
		require.Equal(t, f.sources.Resume.Claims[i].Value, g.Members[0].Value)
	}
	intent, e := f.intents.Issue(f.ctx, f.issue)
	require.NoError(t, e)
	require.Error(t, f.f.db.Model(&types.CareerGenerationIntent{}).Where("id=?", intent.ID).Update("rewrite_target_ids", gorm.Expr("'[]'::jsonb")).Error)
	require.Error(t, f.f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }))
	var stored types.CareerGenerationIntent
	require.NoError(t, f.f.db.Take(&stored, "id=?", intent.ID).Error)
	require.Equal(t, types.CareerGenerationRewrite, stored.Operation)
	legacy := types.CareerGenerationCreate{CompositionID: f.issue.CompositionID, BoundaryRevision: f.issue.BoundaryRevision, ModelID: f.issue.ModelID, ModelDigest: f.issue.ModelDigest, PayloadDigest: roadmapKey(), ConsentDigest: roadmapKey(), RequestKey: roadmapKey()}
	old := struct {
		CompositionID                                                  string
		BoundaryRevision                                               int
		ModelID, ModelDigest, PayloadDigest, ConsentDigest, RequestKey string
		ParentRunID                                                    string
		Now                                                            time.Time
	}{legacy.CompositionID, legacy.BoundaryRevision, legacy.ModelID, legacy.ModelDigest, legacy.PayloadDigest, legacy.ConsentDigest, legacy.RequestKey, "", time.Time{}}
	a, _ := json.Marshal(old)
	b, _ := json.Marshal(legacy)
	require.Equal(t, string(a), string(b), "optional new fields do not change the pre170 trusted receipt shape")
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = f.intents.Get(other, intent.ID, f.issue.Now)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	require.True(t, reflect.DeepEqual(stored.RewriteTargetIDs, f.issue.RewriteTargetIDs))
}

func TestCareerGenerationRewritePostgresOrderingBaseAndSourceDeletion(t *testing.T) {
	f := rewritePG(t, true)
	base, e := f.f.compositions.Get(f.ctx, f.issue.CompositionID, 0)
	require.NoError(t, e)
	ordering, e := generationPrepared(f.sources, base.BoundaryReview)
	require.NoError(t, e)
	command := types.CareerGenerationCreate{CompositionID: base.ID, BoundaryRevision: base.Revision, ModelID: f.issue.ModelID, ModelDigest: f.issue.ModelDigest, PayloadDigest: generationPayload(ordering), ConsentDigest: roadmapKey(), RequestKey: roadmapKey(), Now: f.issue.Now}
	run, e := f.f.generations.Create(f.ctx, command)
	require.NoError(t, e)
	lease, e := f.f.generations.Claim(context.Background(), run.ID, command.Now.Add(time.Second))
	require.NoError(t, e)
	require.NotNil(t, lease)
	ok, e := f.f.generations.ConsumeSend(context.Background(), run.ID, lease.Token, run.ModelDigest, run.PayloadDigest, command.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	order := []string{}
	for i := len(ordering.ModelInput().Groups) - 1; i >= 0; i-- {
		order = append(order, ordering.ModelInput().Groups[i].ID)
	}
	raw, e := json.Marshal(map[string]any{"group_order": order, "requirement_links": []any{}})
	require.NoError(t, e)
	ok, e = f.f.generations.Complete(context.Background(), types.CareerGenerationCompletion{RunID: run.ID, LeaseToken: lease.Token, Status: "succeeded", ProposalJSON: raw}, command.Now.Add(3*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	review, e := f.reviews.Review(f.ctx, run.ID, 0)
	require.NoError(t, e)
	review, e = f.reviews.SaveReview(f.ctx, run.ID, 0, acceptedReview(review))
	require.NoError(t, e)
	ordered, e := f.reviews.Approve(f.ctx, run.ID, review.Review.Revision, true, roadmapKey())
	require.NoError(t, e)
	require.Equal(t, order, ordered.BlockOrder)
	require.Empty(t, ordered.RewriteJSON)
	f.issue.BaseApprovedID = &ordered.ID
	intent, rewritten, lease2 := f.start(t, f.issue)
	require.Equal(t, 1, rewritten.Attempt, "ordering and rewrite own independent slots")
	f.finish(t, lease2, intent, "（合成优化）")
	view, e := f.reviews.Review(f.ctx, rewritten.ID, 0, types.CareerGenerationRewrite)
	require.NoError(t, e)
	require.Equal(t, order, view.BeforeOrder)
	require.Equal(t, order, view.AfterOrder)
	view, e = f.reviews.SaveReview(f.ctx, rewritten.ID, 0, acceptedReview(view), types.CareerGenerationRewrite)
	require.NoError(t, e)
	approved, e := f.reviews.Approve(f.ctx, rewritten.ID, view.Review.Revision, true, roadmapKey(), types.CareerGenerationRewrite)
	require.NoError(t, e)
	preview, e := NewCareerApprovedPreviewRepository(f.f.db).ApprovedPreview(f.ctx, approved.ID, types.CareerGenerationRewrite)
	require.NoError(t, e)
	for i, b := range preview.RewriteDocument.Blocks {
		require.Equal(t, order[i], b.ID)
		require.Equal(t, order[i], preview.Groups[i].ID)
	}
	// A newer original invalidates new rewriting, not the chosen approved history.
	write := careerSourceCommand(types.CareerJob)
	write.DocumentID = f.sources.Job.Basis.DocumentID
	write.ExpectedRevision = 1
	_, e = f.f.source.Write(f.ctx, write)
	require.NoError(t, e)
	_, e = NewCareerApprovedPreviewRepository(f.f.db).ApprovedPreview(f.ctx, approved.ID, types.CareerGenerationRewrite)
	require.NoError(t, e)
	more := f.issue
	more.ParentRunID = rewritten.ID
	_, e = f.intents.Issue(f.ctx, more)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.NoError(t, f.f.source.Delete(f.ctx, types.CareerResume, f.sources.Resume.Basis.DocumentID, 1))
	for _, table := range []string{"career_compositions", "career_composition_generations", "career_composition_generation_intents", "career_composition_proposals", "career_proposal_reviews", "career_approved_compositions", "career_composition_generation_slots"} {
		require.Zero(t, recallCount(t, f.f.db, table, "tenant_id=11 AND subject_id='web_user:alice'"))
	}
	_, e = NewCareerApprovedPreviewRepository(f.f.db).ApprovedPreview(f.ctx, approved.ID, types.CareerGenerationRewrite)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	require.EqualValues(t, 2, recallCount(t, f.f.db, "career_model_request_reservations", "operation='composition'"), "source erasure does not refund possible transmissions")
}
func TestCareerGenerationRewritePostgresConcurrentConfirmAndAuthority(t *testing.T) {
	f := rewritePG(t, false)
	intent, e := f.intents.Issue(f.ctx, f.issue)
	require.NoError(t, e)
	confirmation := intentConfirmation(intent, f.issue)
	parallel := NewCareerGenerationIntentRepository(structureParallel(t, f.f.structureFixture))
	type answer struct {
		run *types.CareerGenerationRun
		e   error
	}
	answers := make(chan answer, 2)
	for _, repo := range []interfaces.CareerGenerationIntentRepository{f.intents, parallel} {
		go func(repo interfaces.CareerGenerationIntentRepository) {
			run, e := repo.Confirm(f.ctx, confirmation)
			answers <- answer{run, e}
		}(repo)
	}
	a, b := <-answers, <-answers
	require.NoError(t, a.e)
	require.NoError(t, b.e)
	require.Equal(t, a.run.ID, b.run.ID)
	require.EqualValues(t, 1, recallCount(t, f.f.db, "career_composition_generations", "operation='rewrite'"))
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = f.intents.Confirm(other, confirmation)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	bad := f.issue
	bad.ParentRunID = a.run.ID
	bad.Operation = ""
	bad.RewriteTargetIDs = nil
	_, e = f.intents.Issue(f.ctx, bad)
	require.Error(t, e, "an ordering operation cannot inherit a rewrite parent")
	bad = f.issue
	bad.RewriteTargetIDs = []string{f.sources.Job.Claims[0].ID}
	_, e = f.intents.Issue(f.ctx, bad)
	require.ErrorIs(t, e, types.ErrCareerGenerationInvalid)
}

func TestCareerGenerationRewritePostgresApprovedTextSharesOwnerCapacity(t *testing.T) {
	f := rewritePG(t, false)
	intent, run, lease := f.start(t, f.issue)
	f.finish(t, lease, intent, "（合成优化）")
	view, e := f.reviews.Review(f.ctx, run.ID, 0, types.CareerGenerationRewrite)
	require.NoError(t, e)
	view, e = f.reviews.SaveReview(f.ctx, run.ID, 0, acceptedReview(view), types.CareerGenerationRewrite)
	require.NoError(t, e)
	approved, e := f.reviews.Approve(f.ctx, run.ID, view.Review.Revision, true, roadmapKey(), types.CareerGenerationRewrite)
	require.NoError(t, e)
	decisions := acceptedReview(view)
	for i := range decisions {
		decisions[i].Status = "rejected"
	}
	next, e := f.reviews.SaveReview(f.ctx, run.ID, view.Review.Revision, decisions, types.CareerGenerationRewrite)
	require.NoError(t, e)
	nextDoc := types.CareerApprovedRewriteDocument{SchemaVersion: careerrewrite.DocumentSchemaVersion, Blocks: next.RenderedBlocks}
	raw, e := json.Marshal(nextDoc)
	require.NoError(t, e)
	var used int64
	require.NoError(t, f.f.db.Model(&types.CareerGenerationProposal{}).Select("COALESCE(SUM(byte_size),0)").Scan(&used).Error)
	fill := int64(types.CareerGenerationMaxOwnerBytes) - used - approved.RewriteByteSize - int64(len(raw)) + 1
	require.Positive(t, fill)
	// Pure capacity fixture: opaque proposal bytes and synthetic terminal rows,
	// not evidence of actual model calls, successful answers or provider billing.
	require.NoError(t, f.f.db.Transaction(func(tx *gorm.DB) error {
		for fill > 0 {
			size := min(fill, int64(types.CareerGenerationMaxProposalBytes))
			now := time.Now().UTC()
			item := *run
			item.ID = uuid.NewString()
			item.Operation = ""
			item.RewriteTargetIDs = nil
			item.BaseApprovedID = nil
			item.ProtocolDigest = ""
			item.ConsentDigest = roadmapKey()
			item.Status = "succeeded"
			item.HasProposal = true
			item.FinishedAt = &now
			item.SendConsumedAt = &now
			item.LeaseToken = ""
			item.ParentRunID = nil
			if e := tx.Create(&item).Error; e != nil {
				return e
			}
			data := make([]byte, int(size))
			if e := tx.Create(&types.CareerGenerationProposal{RunID: item.ID, TenantID: item.TenantID, SubjectID: item.SubjectID, CompositionID: item.CompositionID, BoundaryRevision: item.BoundaryRevision, CanonicalJSON: data, ByteSize: size, CreatedAt: now}).Error; e != nil {
				return e
			}
			fill -= size
		}
		return nil
	}))
	_, e = f.reviews.Approve(f.ctx, run.ID, next.Review.Revision, true, roadmapKey(), types.CareerGenerationRewrite)
	require.ErrorIs(t, e, types.ErrCareerGenerationLimit, "existing approved text and proposal storage share the 16MiB owner cap")
	require.EqualValues(t, 1, recallCount(t, f.f.db, "career_approved_compositions", "operation='rewrite'"))
}

// Genuine pre170 record shape. These synthetic terminal/approval ledger rows
// assert migration compatibility only; they do not assert a model call occurred.
func rewriteLegacyApprovedFixture(t *testing.T, f *rewriteFixture) *types.CareerApprovedComposition {
	t.Helper()
	base, e := f.f.compositions.Get(f.ctx, f.issue.CompositionID, 0)
	require.NoError(t, e)
	prepared, e := generationPrepared(f.sources, base.BoundaryReview)
	require.NoError(t, e)
	scope, e := types.CareerScopeFromContext(f.ctx)
	require.NoError(t, e)
	member, e := extractionMember(f.f.db.WithContext(f.ctx), scope)
	require.NoError(t, e)
	now := time.Now().UTC().Truncate(time.Microsecond)
	run := types.CareerGenerationRun{ID: uuid.NewString(), TenantID: scope.TenantID, SubjectID: scope.SubjectID, CompositionID: base.ID, BoundaryRevision: base.Revision, ModelID: f.issue.ModelID, ModelDigest: f.issue.ModelDigest, PayloadDigest: generationPayload(prepared), ConsentDigest: roadmapKey(), Status: "succeeded", HasProposal: true, Attempt: 1, CreatedAt: now, ConsentedAt: now, StartedAt: &now, FinishedAt: &now, SendConsumedAt: &now, DeadlineAt: now.Add(time.Minute), MembershipID: member.MembershipID, MembershipUpdatedAt: member.MembershipUpdatedAt, UserUpdatedAt: member.UserUpdatedAt, NextDispatchAt: now}
	require.NoError(t, f.f.db.Omit("Operation", "RewriteTargetIDs", "BaseApprovedID", "ProtocolDigest", "IncludeRewriteReason").Create(&run).Error)
	order := []string{}
	decisions := []types.CareerProposalDecision{}
	for _, g := range prepared.ModelInput().Groups {
		order = append(order, g.ID)
		decisions = append(decisions, types.CareerProposalDecision{BlockID: g.ID, Status: "accepted"})
	}
	raw, e := json.Marshal(map[string]any{"group_order": order, "requirement_links": []any{}})
	require.NoError(t, e)
	p, e := prepared.Parse(raw)
	require.NoError(t, e)
	raw = p.ValidatedJSON()
	require.NoError(t, f.f.db.Create(&types.CareerGenerationProposal{RunID: run.ID, TenantID: scope.TenantID, SubjectID: scope.SubjectID, CompositionID: base.ID, BoundaryRevision: base.Revision, CanonicalJSON: raw, ByteSize: int64(len(raw)), CreatedAt: now}).Error)
	require.NoError(t, f.f.db.Create(&types.CareerProposalReview{RunID: run.ID, Revision: 1, TenantID: scope.TenantID, SubjectID: scope.SubjectID, Decisions: decisions, CreatedAt: now}).Error)
	approved := &types.CareerApprovedComposition{ID: uuid.NewString(), TenantID: scope.TenantID, SubjectID: scope.SubjectID, RunID: run.ID, ReviewRevision: 1, CompositionID: base.ID, BoundaryRevision: base.Revision, Basis: base.Basis, BlockOrder: order, RequestKey: roadmapKey(), CreatedAt: now}
	require.NoError(t, f.f.db.Omit("Operation", "BaseApprovedID", "RewriteJSON", "RewriteDigest", "RewriteByteSize").Create(approved).Error)
	// Re-read under old schema so timezone representation is compared fairly.
	require.NoError(t, f.f.db.Take(approved, "id=?", approved.ID).Error)
	return approved
}

func TestCareerGenerationRewritePostgresDeletionApprovalBindsEveryStage(t *testing.T) {
	f := rewritePG(t, false)
	scope, e := types.CareerScopeFromContext(f.ctx)
	require.NoError(t, e)
	resume, e := documentFind(f.f.db.WithContext(f.ctx), scope, types.CareerResume, f.sources.Resume.Basis.DocumentID, false)
	require.NoError(t, e)
	deletions := NewCareerDeletionImpactRepository(f.f.db)
	target := types.CareerDeletionTarget{Kind: "resume", ID: resume.ID, ExpectedRevision: resume.Revision, Operation: "delete"}
	preview := func() *types.CareerDeletionImpactPreview {
		t.Helper()
		p, e := deletions.Preview(f.ctx, types.CareerDeletionPreviewCreate{Target: target})
		require.NoError(t, e)
		raw, e := json.Marshal(p)
		require.NoError(t, e)
		require.NotContains(t, string(raw), "SYNTHETIC_PRIVATE", "deletion disclosure contains scoped identities/counts, never plaintext wording")
		return p
	}
	apply := func(p *types.CareerDeletionImpactPreview) (*types.CareerDeletionResult, error) {
		return deletions.Apply(f.ctx, types.CareerDeletionApply{PreviewID: p.ID, ExpectedDigest: p.Digest, ExplicitCascadeConsent: true, RequestKey: roadmapKey()})
	}
	item := func(p *types.CareerDeletionImpactPreview, kind, id string) types.CareerDeletionImpactItem {
		t.Helper()
		for _, v := range p.Items {
			if v.Kind == kind && v.ID == id {
				return v
			}
		}
		t.Fatalf("missing deletion child %s %s", kind, id)
		return types.CareerDeletionImpactItem{}
	}
	stale := func(p *types.CareerDeletionImpactPreview) {
		t.Helper()
		result, e := apply(p)
		require.Nil(t, result)
		require.ErrorIs(t, e, types.ErrCareerDeletionPreviewStale)
		require.EqualValues(t, 1, recallCount(t, f.f.db, "career_documents", "id=?", resume.ID))
	}
	initial := preview()
	intent, e := f.intents.Issue(f.ctx, f.issue)
	require.NoError(t, e)
	pending := preview()
	stale(initial)
	require.Equal(t, 1, pending.Counts.PendingIntents)
	require.Zero(t, pending.Counts.PendingRuns)
	require.Equal(t, 1, pending.Counts.DisclosureSnapshots)
	require.Zero(t, pending.Counts.Outputs)
	require.False(t, item(pending, "composition_intent", intent.ID).DeliveryMayHaveOccurred)
	confirmation := intentConfirmation(intent, f.issue)
	run, e := f.intents.Confirm(f.ctx, confirmation)
	require.NoError(t, e)
	queued := preview()
	stale(pending)
	require.Zero(t, queued.Counts.PendingIntents)
	require.Equal(t, 1, queued.Counts.PendingRuns)
	require.False(t, item(queued, "composition_intent", intent.ID).DeliveryMayHaveOccurred)
	require.False(t, item(queued, "composition_run", run.ID).DeliveryMayHaveOccurred, "a queued consent is not a consumed transmission")
	lease, e := f.f.generations.Claim(context.Background(), run.ID, f.issue.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.NotNil(t, lease)
	claimed := preview()
	require.Equal(t, queued.Items, claimed.Items)
	require.Equal(t, queued.Counts, claimed.Counts)
	require.NotEqual(t, queued.Digest, claimed.Digest, "lease/status changes bind approval even with identical public IDs/counts")
	stale(queued)
	ok, e := f.f.generations.ConsumeSend(context.Background(), run.ID, lease.Token, run.ModelDigest, run.PayloadDigest, f.issue.Now.Add(3*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	sent := preview()
	stale(claimed)
	require.True(t, item(sent, "composition_intent", intent.ID).DeliveryMayHaveOccurred)
	require.True(t, item(sent, "composition_run", run.ID).DeliveryMayHaveOccurred)
	require.Equal(t, 1, sent.Counts.PendingRuns)
	var input careerrewrite.ModelInput
	require.NoError(t, json.Unmarshal(intent.ExactPayload, &input))
	ok, e = f.f.generations.Complete(context.Background(), types.CareerGenerationCompletion{RunID: run.ID, LeaseToken: lease.Token, Status: "succeeded", ProposalJSON: rewriteOutput(t, input, "（合成审阅措辞）")}, f.issue.Now.Add(4*time.Second))
	require.NoError(t, e)
	require.True(t, ok)
	completed := preview()
	stale(sent)
	require.Zero(t, completed.Counts.PendingRuns)
	require.Equal(t, 1, completed.Counts.Outputs)
	require.Equal(t, "delete", item(completed, "composition_proposal", run.ID).Action)
	view, e := f.reviews.Review(f.ctx, run.ID, 0, types.CareerGenerationRewrite)
	require.NoError(t, e)
	view, e = f.reviews.SaveReview(f.ctx, run.ID, 0, acceptedReview(view), types.CareerGenerationRewrite)
	require.NoError(t, e)
	reviewed := preview()
	require.Equal(t, completed.Items, reviewed.Items)
	require.Equal(t, completed.Counts, reviewed.Counts)
	require.NotEqual(t, completed.Digest, reviewed.Digest, "review decisions change digest without creating public impact IDs")
	stale(completed)
	approved, e := f.reviews.Approve(f.ctx, run.ID, view.Review.Revision, true, roadmapKey(), types.CareerGenerationRewrite)
	require.NoError(t, e)
	fresh := preview()
	stale(reviewed)
	require.Equal(t, "delete", item(fresh, "approved_composition", approved.ID).Action)
	require.NotEmpty(t, approved.RewriteJSON)
	require.Equal(t, 1, fresh.Counts.Outputs)
	require.Equal(t, 1, fresh.Counts.DisclosureSnapshots)
	result, e := apply(fresh)
	require.NoError(t, e)
	require.True(t, result.Deleted)
	require.Equal(t, "db_absence_verified", result.DatabaseState)
	require.Equal(t, "not_recalled", result.ExternalDeliveryState)
	for _, table := range []string{"career_compositions", "career_composition_snapshots", "career_composition_generation_intents", "career_composition_generations", "career_composition_proposals", "career_proposal_reviews", "career_approved_compositions", "career_composition_generation_slots"} {
		require.Zero(t, recallCount(t, f.f.db, table, "tenant_id=? AND subject_id=?", scope.TenantID, scope.SubjectID), table)
	}
	var remaining int64
	require.NoError(t, f.f.db.Model(&types.CareerApprovedComposition{}).Select("COALESCE(SUM(octet_length(rewrite_json)),0)").Scan(&remaining).Error)
	require.Zero(t, remaining)
	_, e = f.intents.Get(f.ctx, intent.ID, time.Now())
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	confirmation.CurrentModelDigest = ""
	_, e = f.intents.Confirm(f.ctx, confirmation)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = f.f.generations.Get(f.ctx, run.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = f.f.generations.Proposal(f.ctx, run.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = f.reviews.Review(f.ctx, run.ID, 0, types.CareerGenerationRewrite)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = f.reviews.Approved(f.ctx, approved.ID, types.CareerGenerationRewrite)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, e = NewCareerApprovedPreviewRepository(f.f.db).ApprovedPreview(f.ctx, approved.ID, types.CareerGenerationRewrite)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	var receipt types.CareerGenerationReceipt
	require.NoError(t, f.f.db.Take(&receipt, "request_key=?", confirmation.RequestKey).Error)
	require.Nil(t, receipt.RunID)
	require.Empty(t, receipt.Fingerprint)
	require.NotEmpty(t, receipt.ConsentDigest)
	require.EqualValues(t, 1, recallCount(t, f.f.db, "career_model_request_reservations", "operation='composition' AND run_id=?", run.ID))
}
func TestCareerGenerationRewritePostgresDeletionPinsHashActualPlaintext(t *testing.T) {
	f := rewritePG(t, false)
	intent, run, lease := f.start(t, f.issue)
	f.finish(t, lease, intent, "（合成）")
	view, e := f.reviews.Review(f.ctx, run.ID, 0, types.CareerGenerationRewrite)
	require.NoError(t, e)
	view, e = f.reviews.SaveReview(f.ctx, run.ID, 0, acceptedReview(view), types.CareerGenerationRewrite)
	require.NoError(t, e)
	approved, e := f.reviews.Approve(f.ctx, run.ID, view.Review.Revision, true, roadmapKey(), types.CareerGenerationRewrite)
	require.NoError(t, e)
	var proposal types.CareerGenerationProposal
	require.NoError(t, f.f.db.Take(&proposal, "run_id=?", run.ID).Error)
	require.NoError(t, (&careerMatchRepository{f.f.db}).transaction(f.ctx, func(tx *gorm.DB, s types.CareerScope) error {
		out := &types.CareerDeletionImpactPreview{Items: []types.CareerDeletionImpactItem{}}
		pins, e := deletionCompositionPins(tx, s, []string{run.CompositionID}, out, func(v types.CareerDeletionImpactItem) error { out.Items = append(out.Items, v); return nil })
		if e != nil {
			return e
		}
		seen := map[string]bool{}
		for _, pin := range pins {
			kind, _ := pin["kind"].(string)
			seen[kind] = true
			switch kind {
			case "composition_intent":
				require.Equal(t, run.PayloadDigest, pin["payload"])
				require.Equal(t, run.ProtocolDigest, pin["protocol"])
				require.Equal(t, run.ModelDigest, pin["model"])
			case "composition_run":
				require.Equal(t, "succeeded", pin["status"])
				require.Equal(t, true, pin["has_proposal"])
				require.NotNil(t, pin["consumed_at"])
			case "composition_proposal":
				require.Equal(t, structureDigest(string(proposal.CanonicalJSON)), pin["digest"])
				require.Equal(t, proposal.ByteSize, pin["bytes"])
			case "composition_review":
				raw, e := json.Marshal(view.Review.Decisions)
				require.NoError(t, e)
				require.Equal(t, structureDigest(string(raw)), pin["digest"])
				require.Equal(t, view.Review.Revision, pin["revision"])
			case "approved_composition":
				require.Equal(t, structureDigest(string(approved.RewriteJSON)), pin["actual_body_digest"])
				require.Equal(t, approved.RewriteDigest, pin["rewrite_digest"])
				require.Equal(t, approved.RewriteByteSize, pin["bytes"])
			}
		}
		for _, kind := range []string{"composition_intent", "composition_run", "composition_proposal", "composition_review", "approved_composition"} {
			require.True(t, seen[kind], kind)
		}
		require.Equal(t, 1, out.Counts.Outputs)
		require.Equal(t, 1, out.Counts.DisclosureSnapshots)
		require.Zero(t, out.Counts.PendingIntents)
		require.Zero(t, out.Counts.PendingRuns)
		return nil
	}))
}

func TestCareerGenerationRewritePostgresFirstApprovalMetadataMatchesStoredPreview(t *testing.T) {
	f := rewritePG(t, false)
	intent, run, lease := f.start(t, f.issue)
	f.finish(t, lease, intent, "（合成措辞）")
	view, e := f.reviews.Review(f.ctx, run.ID, 0, types.CareerGenerationRewrite)
	require.NoError(t, e)
	view, e = f.reviews.SaveReview(f.ctx, run.ID, 0, acceptedReview(view), types.CareerGenerationRewrite)
	require.NoError(t, e)
	key := roadmapKey()
	first, e := f.reviews.Approve(f.ctx, run.ID, view.Review.Revision, true, key, types.CareerGenerationRewrite)
	require.NoError(t, e)
	stored, e := f.reviews.Approved(f.ctx, first.ID, types.CareerGenerationRewrite)
	require.NoError(t, e)
	preview, e := NewCareerApprovedPreviewRepository(f.f.db).ApprovedPreview(f.ctx, first.ID, types.CareerGenerationRewrite)
	require.NoError(t, e)
	t.Logf("producer CreatedAt=%s nano=%d; stored=%s nano=%d", first.CreatedAt.Format(time.RFC3339Nano), first.CreatedAt.Nanosecond(), stored.CreatedAt.Format(time.RFC3339Nano), stored.CreatedAt.Nanosecond())
	encode := func(v any) string { raw, e := json.Marshal(v); require.NoError(t, e); return string(raw) }
	require.Equal(t, encode(stored), encode(first), "initial producer response must equal stored metadata consumed by the UI")
	require.Equal(t, encode(first), encode(preview.Version), "TextPreview uses this exact owner-authorized stored Version")
	recovered, e := f.reviews.Approve(f.ctx, run.ID, view.Review.Revision, true, key, types.CareerGenerationRewrite)
	require.NoError(t, e)
	require.Equal(t, first.ID, recovered.ID)
	require.Equal(t, encode(first), encode(recovered))
	require.EqualValues(t, 1, recallCount(t, f.f.db, "career_approved_compositions", "operation='rewrite' AND run_id=?", run.ID))
}

func TestCareerGenerationRewriteReasonPostgresImmutableConsentRunAndBody(t *testing.T) {
	f := rewritePG(t, false)
	f.issue.IncludeRewriteReason = true
	intent, e := f.intents.Issue(f.ctx, f.issue)
	require.NoError(t, e)
	require.True(t, intent.IncludeRewriteReason)
	var input careerrewrite.ModelInput
	require.NoError(t, json.Unmarshal(intent.ExactPayload, &input))
	require.True(t, input.IncludeRewriteReason)
	require.Equal(t, "career-text-rewrite-input/v2", input.SchemaVersion)
	var stored types.CareerGenerationIntent
	require.NoError(t, f.f.db.Take(&stored, "id=?", intent.ID).Error)
	require.True(t, stored.IncludeRewriteReason)
	require.Error(t, f.f.db.Model(&stored).Update("include_rewrite_reason", false).Error)
	down, e := os.ReadFile("../../../migrations/versioned/000175_career_rewrite_reasons.down.sql")
	require.NoError(t, e)
	require.Error(t, f.f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }), "unconsumed reason disclosure also prevents rollback")
	// A raw run with every old binding correct but the new bit wrong must not
	// consume this intent. Ordinary service creation also checks payload/protocol.
	fake := types.CareerGenerationRun{ID: uuid.NewString(), TenantID: stored.TenantID, SubjectID: stored.SubjectID, CompositionID: stored.CompositionID, BoundaryRevision: stored.BoundaryRevision, ModelID: stored.ModelID, ModelDigest: stored.ModelDigest, PayloadDigest: stored.PayloadDigest, ConsentDigest: structureDigest("career-generation-intent:" + stored.ID), Operation: stored.Operation, RewriteTargetIDs: stored.RewriteTargetIDs, BaseApprovedID: stored.BaseApprovedID, ProtocolDigest: stored.ProtocolDigest, Status: "queued", Attempt: 1, CreatedAt: f.issue.Now, ConsentedAt: f.issue.Now, DeadlineAt: f.issue.Now.Add(time.Minute), NextDispatchAt: f.issue.Now, MembershipID: stored.MembershipID, MembershipUpdatedAt: stored.MembershipUpdatedAt, UserUpdatedAt: stored.UserUpdatedAt}
	require.NoError(t, f.f.db.Create(&fake).Error)
	mismatch := f.f.db.Transaction(func(tx *gorm.DB) error {
		return tx.Model(&types.CareerGenerationIntent{}).Where("id=?", stored.ID).Updates(map[string]any{"consumed_at": f.issue.Now, "request_key": roadmapKey(), "run_id": fake.ID}).Error
	})
	require.ErrorContains(t, mismatch, "rewrite reason consent/run binding invalid")
	require.NoError(t, f.f.db.Delete(&fake).Error)
	confirmation := intentConfirmation(intent, f.issue)
	run, e := f.intents.Confirm(f.ctx, confirmation)
	require.NoError(t, e)
	require.True(t, run.IncludeRewriteReason)
	require.Error(t, f.f.db.Model(run).Update("include_rewrite_reason", false).Error)
	consumed, e := f.intents.Get(f.ctx, intent.ID, f.issue.Now.Add(time.Hour))
	require.NoError(t, e)
	require.True(t, consumed.Consumed)
	require.True(t, consumed.IncludeRewriteReason)
	require.Empty(t, consumed.Messages)
	replay := confirmation
	replay.CurrentModelDigest = ""
	same, e := f.intents.Confirm(f.ctx, replay)
	require.NoError(t, e)
	require.Equal(t, run.ID, same.ID)
	require.True(t, same.IncludeRewriteReason)
	lease, e := f.f.generations.Claim(context.Background(), run.ID, f.issue.Now.Add(2*time.Second))
	require.NoError(t, e)
	require.NotNil(t, lease)
	require.True(t, lease.Run.IncludeRewriteReason)
	f.finish(t, lease, intent, "（SYNTHETIC措辞）")
	history, e := f.f.generations.Get(f.ctx, run.ID)
	require.NoError(t, e)
	require.True(t, history.IncludeRewriteReason)
	view, e := f.reviews.Review(f.ctx, run.ID, 0, types.CareerGenerationRewrite)
	require.NoError(t, e)
	for _, suggestion := range view.RewriteSuggestions {
		require.Equal(t, "SYNTHETIC edit explanation; semantics not verified.", suggestion.Reason)
		require.Equal(t, "not_verified", suggestion.SemanticSupport)
	}
	saved, e := f.reviews.SaveReview(f.ctx, run.ID, 0, acceptedReview(view), types.CareerGenerationRewrite)
	require.NoError(t, e)
	approved, e := f.reviews.Approve(f.ctx, run.ID, saved.Review.Revision, true, roadmapKey(), types.CareerGenerationRewrite)
	require.NoError(t, e)
	require.NotContains(t, string(approved.RewriteJSON), `"reason"`)
	require.NotContains(t, string(approved.RewriteJSON), "edit explanation")
	require.Error(t, f.f.db.Transaction(func(tx *gorm.DB) error { return tx.Exec(string(down)).Error }), "reason-enabled history must not be silently discarded")
}
