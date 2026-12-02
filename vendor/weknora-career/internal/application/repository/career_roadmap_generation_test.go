package repository

import (
	"context"
	"encoding/json"
	"fmt"
	model "github.com/Tencent/WeKnora/internal/application/careerroadmapmodel"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
	"time"
)

func rgIssue(plan *types.CareerRoadmapView) types.CareerRoadmapGenerationIssue {
	return types.CareerRoadmapGenerationIssue{RoadmapID: plan.ID, ExpectedRevision: plan.Revision, ModelID: "synthetic-never-sent", ModelDigest: structureDigest("model"), Provider: "openai", ModelName: "synthetic", Destination: "https://synthetic.invalid/v1", Now: roadmapNow()}
}
func rgConfirm(row *types.CareerRoadmapGenerationRecord) types.CareerRoadmapGenerationConfirm {
	return types.CareerRoadmapGenerationConfirm{IntentID: row.ID, RequestKey: roadmapKey(), ModelDigest: row.ModelDigest, Now: roadmapNow(), Timeout: 30 * time.Second}
}
func TestCareerRoadmapGenerationPostgresDurableNoResendUnknownAndReceipts(t *testing.T) {
	f, plans, ctx := roadmapPG(t)
	r := NewCareerRoadmapGenerationRepository(f.db)
	plan, e := plans.Create(ctx, roadmapCreate(roadmapContent()))
	require.NoError(t, e)
	intent, e := r.IssueIntent(ctx, rgIssue(plan))
	require.NoError(t, e)
	require.NotEmpty(t, intent.Messages)
	require.Nil(t, intent.Input.AdjustmentTaskIDs)
	legacyInput, e := json.Marshal(intent.Input)
	require.NoError(t, e)
	require.NotContains(t, string(legacyInput), "adjustment_task_ids")
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = r.Get(other, intent.ID, roadmapNow())
		require.ErrorIs(t, e, types.ErrCareerNotFound)
		_, _, e = r.Confirm(other, rgConfirm(intent))
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	confirm := rgConfirm(intent)
	run, fresh, e := r.Confirm(ctx, confirm)
	require.NoError(t, e)
	require.True(t, fresh)
	require.Equal(t, "running", run.Status)
	_, fresh, e = r.Confirm(ctx, confirm)
	require.NoError(t, e)
	require.False(t, fresh)
	confirm.Now = roadmapNow().Add(31 * time.Second)
	run, fresh, e = r.Confirm(ctx, confirm)
	require.NoError(t, e)
	require.False(t, fresh)
	require.Equal(t, "unknown", run.Status)
	require.True(t, run.DeliveryUnknown)
	issue := rgIssue(plan)
	issue.Now = confirm.Now
	next, e := r.IssueIntent(ctx, issue)
	require.NoError(t, e)
	require.True(t, next.DeliveryWarning)
	reused := rgConfirm(next)
	reused.RequestKey = confirm.RequestKey
	_, _, e = r.Confirm(ctx, reused)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.NoError(t, plans.Delete(ctx, plan.ID, types.CareerRoadmapDelete{ExpectedRevision: plan.Revision, RequestKey: roadmapKey()}))
	_, e = r.Get(ctx, intent.ID, confirm.Now)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	_, _, e = r.Confirm(ctx, confirm)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	var receipt types.CareerRoadmapGenerationReceipt
	require.NoError(t, f.db.Where("request_key=?", confirm.RequestKey).Take(&receipt).Error)
	require.Nil(t, receipt.RunID)
}
func TestCareerRoadmapGenerationPostgresCancelEditAndMembershipFence(t *testing.T) {
	for _, mutation := range []string{"cancel", "edit", "membership"} {
		t.Run(mutation, func(t *testing.T) {
			f, plans, ctx := roadmapPG(t)
			r := NewCareerRoadmapGenerationRepository(f.db)
			plan, e := plans.Create(ctx, roadmapCreate(roadmapContent()))
			require.NoError(t, e)
			intent, e := r.IssueIntent(ctx, rgIssue(plan))
			require.NoError(t, e)
			run, _, e := r.Confirm(ctx, rgConfirm(intent))
			require.NoError(t, e)
			switch mutation {
			case "cancel":
				_, e = r.Cancel(ctx, run.ID, roadmapNow())
			case "edit":
				_, e = plans.Edit(ctx, plan.ID, types.CareerRoadmapEdit{Content: plan.CareerRoadmapPlanContent, ExpectedRevision: plan.Revision, RequestKey: roadmapKey(), Now: roadmapNow()})
			case "membership":
				e = f.db.Exec("UPDATE tenant_members SET updated_at=updated_at+interval '1 second' WHERE user_id='alice' AND tenant_id=11").Error
			}
			require.NoError(t, e)
			ok, e := r.Continue(ctx, run.ID, roadmapNow())
			require.NoError(t, e)
			require.False(t, ok)
			final, e := r.Complete(ctx, run.ID, &plan.CareerRoadmapPlanContent, "", roadmapNow())
			require.NoError(t, e)
			require.Nil(t, final.Proposal)
			require.NotEqual(t, "succeeded", final.Status)
		})
	}
}
func TestCareerRoadmapGenerationPostgresEvidenceSourceDeleteAndFreshness(t *testing.T) {
	f, plans, ctx := roadmapPG(t)
	r := NewCareerRoadmapGenerationRepository(f.db)
	_, create := f.pair(t, ctx)
	report, e := f.matches.Create(ctx, create)
	require.NoError(t, e)
	content := roadmapContent()
	content.Tasks[0].SourceRefs = []types.CareerRoadmapSourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: report.Revision, RequirementID: report.Assessments[0].RequirementID}}
	plan, e := plans.Create(ctx, roadmapCreate(content))
	require.NoError(t, e)
	intent, e := r.IssueIntent(ctx, rgIssue(plan))
	require.NoError(t, e)
	require.Len(t, intent.Input.Evidence, 1)
	require.Contains(t, intent.Input.Evidence[0].Text, "confirmed_requirement")
	require.Contains(t, intent.Input.Evidence[0].Text, "selected_match_assessment")
	run, _, e := r.Confirm(ctx, rgConfirm(intent))
	require.NoError(t, e)
	require.NoError(t, f.matches.Delete(ctx, report.ID, report.Revision))
	ok, e := r.Continue(ctx, run.ID, roadmapNow())
	require.False(t, ok)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	var count int64
	require.NoError(t, f.db.Model(&types.CareerRoadmapGenerationRecord{}).Count(&count).Error)
	require.Zero(t, count)
}
func TestCareerRoadmapGenerationPostgresValidatedProposalOnlyNoAutoSave(t *testing.T) {
	f, plans, ctx := roadmapPG(t)
	r := NewCareerRoadmapGenerationRepository(f.db)
	plan, e := plans.Create(ctx, roadmapCreate(roadmapContent()))
	require.NoError(t, e)
	intent, e := r.IssueIntent(ctx, rgIssue(plan))
	require.NoError(t, e)
	run, _, e := r.Confirm(ctx, rgConfirm(intent))
	require.NoError(t, e)
	out, e := r.Complete(ctx, run.ID, &plan.CareerRoadmapPlanContent, "", roadmapNow())
	require.NoError(t, e)
	require.Equal(t, "succeeded", out.Status)
	require.NotNil(t, out.Proposal)
	saved, e := plans.Get(ctx, plan.ID, 0)
	require.NoError(t, e)
	require.Equal(t, plan.Revision, saved.Revision)
	intent, e = r.IssueIntent(ctx, rgIssue(plan))
	require.NoError(t, e)
	run, _, e = r.Confirm(ctx, rgConfirm(intent))
	require.NoError(t, e)
	bad := plan.CareerRoadmapPlanContent
	bad.DailyCapacityMinutes++
	out, e = r.Complete(ctx, run.ID, &bad, "", roadmapNow())
	require.NoError(t, e)
	require.Equal(t, "invalid_model_output", out.SafeCode)
	require.Nil(t, out.Proposal)
}

func TestCareerRoadmapGenerationPostgresAdjustmentScopeDurableCompleteAndReplay(t *testing.T) {
	for _, changeUnselected := range []bool{false, true} {
		t.Run(fmt.Sprint(changeUnselected), func(t *testing.T) {
			f, plans, ctx := roadmapPG(t)
			r := NewCareerRoadmapGenerationRepository(f.db)
			plan, e := plans.Create(ctx, roadmapCreate(roadmapContent()))
			require.NoError(t, e)
			issue := rgIssue(plan)
			issue.AdjustmentTaskIDs = []string{plan.Tasks[0].ID}
			intent, e := r.IssueIntent(ctx, issue)
			require.NoError(t, e)
			issue.AdjustmentTaskIDs[0] = plan.Tasks[1].ID
			require.Equal(t, []string{plan.Tasks[0].ID}, intent.Input.AdjustmentTaskIDs)
			require.Contains(t, intent.Messages[0].Content, "adjustment_task_ids")
			reloaded, e := r.Get(ctx, intent.ID, roadmapNow())
			require.NoError(t, e)
			require.Equal(t, intent.Input, reloaded.Input)
			require.Equal(t, intent.Messages, reloaded.Messages)
			confirm := rgConfirm(intent)
			run, fresh, e := r.Confirm(ctx, confirm)
			require.NoError(t, e)
			require.True(t, fresh)
			require.Equal(t, intent.Input.AdjustmentTaskIDs, run.Input.AdjustmentTaskIDs)
			proposal := plan.CareerRoadmapPlanContent
			proposal.Tasks = append([]types.CareerRoadmapTask{}, plan.Tasks...)
			proposal.Tasks[0].Title = "SYNTHETIC selected task adjustment"
			if changeUnselected {
				proposal.Tasks[1].Title = "SYNTHETIC forbidden unselected change"
			}
			completed, e := r.Complete(ctx, run.ID, &proposal, "", roadmapNow())
			require.NoError(t, e)
			if changeUnselected {
				require.Equal(t, "unknown", completed.Status)
				require.Equal(t, "invalid_model_output", completed.SafeCode)
				require.Nil(t, completed.Proposal)
			} else {
				require.Equal(t, "succeeded", completed.Status)
				require.Equal(t, &proposal, completed.Proposal)
			}
			for _, key := range []string{confirm.RequestKey, roadmapKey()} {
				confirm.RequestKey = key
				replay, fresh, e := r.Confirm(ctx, confirm)
				require.NoError(t, e)
				require.False(t, fresh)
				require.Equal(t, completed.Status, replay.Status)
				require.Equal(t, intent.Input.AdjustmentTaskIDs, replay.Input.AdjustmentTaskIDs)
			}
			require.EqualValues(t, 1, recallCount(t, f.db, "career_model_request_reservations", "operation='roadmap' AND run_id=?", run.ID))
			require.EqualValues(t, 1, recallCount(t, f.db, "career_roadmap_generation_receipts", "intent_id=?", intent.ID))
			current, e := plans.Get(ctx, plan.ID, 0)
			require.NoError(t, e)
			require.Equal(t, plan.CareerRoadmapSnapshot, current.CareerRoadmapSnapshot, "a validated model proposal still requires explicit adoption")
		})
	}
}

func TestCareerRoadmapGenerationPostgresAdjustmentRejectsUnknownAndAnyCheckin(t *testing.T) {
	for _, mode := range []string{"empty", "unknown", "progress", "complete", "revoked_progress", "revoked_complete"} {
		t.Run(mode, func(t *testing.T) {
			f, plans, ctx := roadmapPG(t)
			r := NewCareerRoadmapGenerationRepository(f.db)
			plan, e := plans.Create(ctx, roadmapCreate(roadmapContent()))
			require.NoError(t, e)
			if mode != "empty" && mode != "unknown" {
				check := roadmapComplete(plan, plan.Tasks[0].ID)
				check.Kind = strings.TrimPrefix(mode, "revoked_")
				plan, e = plans.Checkin(ctx, plan.ID, check)
				require.NoError(t, e)
				if strings.HasPrefix(mode, "revoked_") {
					plan, e = plans.Revoke(ctx, plan.ID, plan.Checkins[0].ID, types.CareerRoadmapCheckinRevoke{ExpectedRevision: plan.Revision, Reason: "SYNTHETIC correction", RequestKey: roadmapKey(), Now: roadmapNow()})
					require.NoError(t, e)
				}
			}
			issue := rgIssue(plan)
			issue.AdjustmentTaskIDs = []string{plan.Tasks[0].ID}
			if mode == "empty" {
				issue.AdjustmentTaskIDs = []string{}
			} else if mode == "unknown" {
				issue.AdjustmentTaskIDs = []string{uuid.NewString()}
			}
			_, e = r.IssueIntent(ctx, issue)
			require.ErrorIs(t, e, model.InvalidInput)
			require.Zero(t, recallCount(t, f.db, "career_roadmap_generations", "roadmap_id=?", plan.ID))
			require.Zero(t, recallCount(t, f.db, "career_model_request_reservations", "operation='roadmap'"))
		})
	}
}

func TestCareerRoadmapGenerationPostgresAdjustmentScopeCannotWidenBeforeConfirm(t *testing.T) {
	f, plans, ctx := roadmapPG(t)
	r := NewCareerRoadmapGenerationRepository(f.db)
	plan, e := plans.Create(ctx, roadmapCreate(roadmapContent()))
	require.NoError(t, e)
	issue := rgIssue(plan)
	issue.AdjustmentTaskIDs = []string{plan.Tasks[0].ID}
	intent, e := r.IssueIntent(ctx, issue)
	require.NoError(t, e)
	corrupted := intent.Input
	corrupted.AdjustmentTaskIDs = nil
	raw, e := json.Marshal(corrupted)
	require.NoError(t, e)
	require.NoError(t, f.db.Model(&types.CareerRoadmapGenerationRecord{}).Where("id=?", intent.ID).Update("input", string(raw)).Error)
	_, fresh, e := r.Confirm(ctx, rgConfirm(intent))
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.False(t, fresh)
	var stored types.CareerRoadmapGenerationRecord
	require.NoError(t, f.db.Take(&stored, "id=?", intent.ID).Error)
	require.Equal(t, "failed", stored.Status)
	require.Nil(t, stored.ConsumedAt)
	require.Nil(t, stored.Proposal)
}

func TestCareerRoadmapGenerationPostgresAdjustmentKeepsFreshnessFences(t *testing.T) {
	for _, mutation := range []string{"source", "revision", "membership", "credential"} {
		t.Run(mutation, func(t *testing.T) {
			f, plans, ctx := roadmapPG(t)
			sources, matchCreate := f.pair(t, ctx)
			report, e := f.matches.Create(ctx, matchCreate)
			require.NoError(t, e)
			content := roadmapContent()
			// Even an unselected task's evidence remains part of the full disclosure.
			content.Tasks[1].SourceRefs = []types.CareerRoadmapSourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: report.Revision, RequirementID: report.Assessments[0].RequirementID}}
			plan, e := plans.Create(ctx, roadmapCreate(content))
			require.NoError(t, e)
			r := NewCareerRoadmapGenerationRepository(f.db)
			issue := rgIssue(plan)
			issue.AdjustmentTaskIDs = []string{plan.Tasks[0].ID}
			intent, e := r.IssueIntent(ctx, issue)
			require.NoError(t, e)
			confirm := rgConfirm(intent)
			run, fresh, e := r.Confirm(ctx, confirm)
			require.NoError(t, e)
			require.True(t, fresh)
			switch mutation {
			case "source":
				_, e = f.matches.Review(ctx, report.ID, report.Revision, matchSupported(t, sources))
			case "revision":
				_, e = plans.Edit(ctx, plan.ID, types.CareerRoadmapEdit{Content: content, ExpectedRevision: plan.Revision, RequestKey: roadmapKey(), Now: roadmapNow()})
			case "membership":
				e = f.db.Exec("UPDATE tenant_members SET updated_at=updated_at+interval '1 second' WHERE user_id='alice' AND tenant_id=11").Error
			case "credential":
				_, e = NewCareerCredentialRepository(f.db).Put(ctx, run.ModelID, types.CareerCredentialWrite{Mode: "blocked"})
			}
			require.NoError(t, e)
			ok, e := r.Continue(ctx, run.ID, roadmapNow())
			require.NoError(t, e)
			require.False(t, ok)
			completed, e := r.Complete(ctx, run.ID, &content, "", roadmapNow())
			require.NoError(t, e)
			require.Equal(t, "unknown", completed.Status)
			require.Nil(t, completed.Proposal)
			replay, fresh, e := r.Confirm(ctx, confirm)
			require.NoError(t, e)
			require.False(t, fresh)
			require.Equal(t, "unknown", replay.Status)
			require.Equal(t, issue.AdjustmentTaskIDs, replay.Input.AdjustmentTaskIDs)
			require.EqualValues(t, 1, recallCount(t, f.db, "career_model_request_reservations", "operation='roadmap' AND run_id=?", run.ID))
		})
	}
}

func TestCareerRoadmapGenerationPostgresDisclosureDriftFailsBeforeConsume(t *testing.T) {
	for _, column := range []string{"messages", "payload_digest", "protocol_digest"} {
		t.Run(column, func(t *testing.T) {
			f, plans, ctx := roadmapPG(t)
			r := NewCareerRoadmapGenerationRepository(f.db)
			plan, e := plans.Create(ctx, roadmapCreate(roadmapContent()))
			require.NoError(t, e)
			intent, e := r.IssueIntent(ctx, rgIssue(plan))
			require.NoError(t, e)
			value := "corrupt"
			if column == "messages" {
				value = `[{"role":"system","content":"not the exact disclosed input"}]`
			}
			require.NoError(t, f.db.Model(&types.CareerRoadmapGenerationRecord{}).Where("id=?", intent.ID).Update(column, value).Error)
			_, fresh, e := r.Confirm(ctx, rgConfirm(intent))
			require.ErrorIs(t, e, types.ErrCareerConflict)
			require.False(t, fresh)
			var row types.CareerRoadmapGenerationRecord
			require.NoError(t, f.db.Where("id=?", intent.ID).Take(&row).Error)
			require.Nil(t, row.ConsumedAt)
			require.Equal(t, "failed", row.Status)
		})
	}
}

func TestCareerRoadmapGenerationPostgresExpiredIntentAndSourceEdit(t *testing.T) {
	f, plans, ctx := roadmapPG(t)
	r := NewCareerRoadmapGenerationRepository(f.db)
	sources, create := f.pair(t, ctx)
	report, e := f.matches.Create(ctx, create)
	require.NoError(t, e)
	content := roadmapContent()
	content.Tasks[0].SourceRefs = []types.CareerRoadmapSourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: report.Revision, RequirementID: report.Assessments[0].RequirementID}}
	plan, e := plans.Create(ctx, roadmapCreate(content))
	require.NoError(t, e)
	intent, e := r.IssueIntent(ctx, rgIssue(plan))
	require.NoError(t, e)
	confirm := rgConfirm(intent)
	confirm.Now = confirm.Now.Add(6 * time.Minute)
	_, fresh, e := r.Confirm(ctx, confirm)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.False(t, fresh)
	issue := rgIssue(plan)
	issue.Now = confirm.Now
	intent, e = r.IssueIntent(ctx, issue)
	require.NoError(t, e)
	confirm = rgConfirm(intent)
	confirm.Now = issue.Now
	run, _, e := r.Confirm(ctx, confirm)
	require.NoError(t, e)
	_, e = f.matches.Review(ctx, report.ID, 1, matchSupported(t, sources))
	require.NoError(t, e)
	ok, e := r.Continue(ctx, run.ID, confirm.Now)
	require.NoError(t, e)
	require.False(t, ok)
	_, e = r.IssueIntent(ctx, issue)
	require.ErrorIs(t, e, types.ErrCareerConflict)
}

func TestCareerRoadmapGenerationPostgresOtherRoadmapCrashDoesNotExhaustOwner(t *testing.T) {
	f, plans, ctx := roadmapPG(t)
	r := NewCareerRoadmapGenerationRepository(f.db)
	old := []string{}
	for i := 0; i < 2; i++ {
		plan, e := plans.Create(ctx, roadmapCreate(roadmapContent()))
		require.NoError(t, e)
		intent, e := r.IssueIntent(ctx, rgIssue(plan))
		require.NoError(t, e)
		run, fresh, e := r.Confirm(ctx, rgConfirm(intent))
		require.NoError(t, e)
		require.True(t, fresh)
		old = append(old, run.ID)
	}
	plan, e := plans.Create(ctx, roadmapCreate(roadmapContent()))
	require.NoError(t, e)
	issue := rgIssue(plan)
	issue.Now = issue.Now.Add(31 * time.Second)
	intent, e := r.IssueIntent(ctx, issue)
	require.NoError(t, e)
	confirm := rgConfirm(intent)
	confirm.Now = issue.Now
	_, fresh, e := r.Confirm(ctx, confirm)
	require.NoError(t, e)
	require.True(t, fresh)
	for _, id := range old {
		var row types.CareerRoadmapGenerationRecord
		require.NoError(t, f.db.Where("id=?", id).Take(&row).Error)
		require.Equal(t, "unknown", row.Status)
		require.True(t, row.DeliveryUnknown)
	}
}

func TestCareerRoadmapGenerationPostgresCancelBeforeConsentPreventsSend(t *testing.T) {
	f, plans, ctx := roadmapPG(t)
	r := NewCareerRoadmapGenerationRepository(f.db)
	plan, e := plans.Create(ctx, roadmapCreate(roadmapContent()))
	require.NoError(t, e)
	intent, e := r.IssueIntent(ctx, rgIssue(plan))
	require.NoError(t, e)
	cancelled, e := r.Cancel(ctx, intent.ID, roadmapNow())
	require.NoError(t, e)
	require.Equal(t, "cancelled", cancelled.Status)
	require.Nil(t, cancelled.ConsumedAt)
	require.False(t, cancelled.DeliveryUnknown)
	_, fresh, e := r.Confirm(ctx, rgConfirm(intent))
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.False(t, fresh)
	var n int64
	require.NoError(t, f.db.Model(&types.CareerRoadmapGenerationReceipt{}).Count(&n).Error)
	require.Zero(t, n)
}

// A goal seed has no invented placeholder task. Every source is still resolved
// through the real private match repository before the draft can be stored.
func rgSeedContent(report *types.CareerMatchReport) types.CareerRoadmapPlanContent {
	content := roadmapContent()
	content.Tasks = []types.CareerRoadmapTask{}
	content.GenerationSeed = &types.CareerRoadmapGenerationSeed{SourceRefs: []types.CareerRoadmapSourceRef{{Kind: "match_requirement", ReportID: report.ID, Revision: report.Revision, RequirementID: report.Assessments[0].RequirementID}}, Resources: []types.CareerRoadmapResource{{Title: "SYNTHETIC user-selected reference", URL: "https://example.invalid/learning"}}}
	return content
}
func rgSeedProposal(t *testing.T, content types.CareerRoadmapPlanContent) types.CareerRoadmapPlanContent {
	t.Helper()
	start, e := time.Parse("2006-01-02", content.WindowStart)
	require.NoError(t, e)
	out := content
	out.Tasks = []types.CareerRoadmapTask{}
	for i, day := range []int{0, 6, 12, 18, 24, 29} {
		out.Tasks = append(out.Tasks, types.CareerRoadmapTask{ID: uuid.NewString(), Title: fmt.Sprintf("SYNTHETIC phase %d", i+1), Description: "User must review this synthetic proposal", SkillKeys: append([]string{}, content.ConfirmedGoal.Skills...), EstimateMinutes: 30, ScheduledDate: start.AddDate(0, 0, day).Format("2006-01-02"), DependencyIDs: []string{}, Resources: append([]types.CareerRoadmapResource{}, content.GenerationSeed.Resources...), SourceRefs: append([]types.CareerRoadmapSourceRef{}, content.GenerationSeed.SourceRefs...)})
	}
	return out
}
func TestCareerRoadmapGenerationPostgresInitialSeedLifecycleAndAdoption(t *testing.T) {
	f, plans, ctx := roadmapPG(t)
	_, createMatch := f.pair(t, ctx)
	report, e := f.matches.Create(ctx, createMatch)
	require.NoError(t, e)
	command := roadmapCreate(rgSeedContent(report))
	draft, e := plans.Create(ctx, command)
	require.NoError(t, e)
	require.Empty(t, draft.Tasks)
	require.NotNil(t, draft.Tasks)
	require.Empty(t, draft.TaskProgress)
	require.Empty(t, draft.Checkins)
	require.NotNil(t, draft.GenerationSeed)
	require.False(t, draft.SourceState.Changed)
	require.EqualValues(t, 1, recallCount(t, f.db, "career_roadmap_source_links", "roadmap_id=?", draft.ID))
	summaries, total, e := plans.List(ctx, 20, 0)
	require.NoError(t, e)
	require.EqualValues(t, 1, total)
	require.Equal(t, 0, summaries[0].TaskCount)
	require.Equal(t, 0, summaries[0].CompletedTaskCount)
	history, total, e := plans.Revisions(ctx, draft.ID, 20, 0)
	require.NoError(t, e)
	require.EqualValues(t, 1, total)
	require.Len(t, history, 1)
	replay, e := plans.Create(ctx, command)
	require.NoError(t, e)
	require.Equal(t, draft.CareerRoadmapSnapshot, replay.CareerRoadmapSnapshot)
	conflict := command
	conflict.Content.ConfirmedGoal.Title = "different goal"
	_, e = plans.Create(ctx, conflict)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	invalid := command.Content
	invalid.GenerationSeed = nil
	_, e = plans.Create(ctx, roadmapCreate(invalid))
	require.ErrorIs(t, e, types.ErrCareerRoadmapLimit, "empty tasks cannot masquerade as a legacy normal plan")
	_, e = plans.Checkin(ctx, draft.ID, roadmapComplete(draft, uuid.NewString()))
	require.Error(t, e)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = plans.Get(other, draft.ID, 0)
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	generations := NewCareerRoadmapGenerationRepository(f.db)
	invalidSelection := rgIssue(draft)
	invalidSelection.AdjustmentTaskIDs = []string{uuid.NewString()}
	_, e = generations.IssueIntent(ctx, invalidSelection)
	require.ErrorIs(t, e, model.InvalidInput, "initial goal drafts cannot acquire a task-subset scope")
	intent, e := generations.IssueIntent(ctx, rgIssue(draft))
	require.NoError(t, e)
	require.Empty(t, intent.Input.Snapshot.Tasks)
	require.Len(t, intent.Input.Evidence, 1)
	require.Equal(t, command.Content.GenerationSeed.SourceRefs[0], intent.Input.Evidence[0].Ref)
	require.Contains(t, intent.Input.Evidence[0].Text, "confirmed_requirement")
	require.Contains(t, intent.Input.Evidence[0].Text, "selected_match_assessment")
	require.Contains(t, intent.Input.Evidence[0].Text, report.Assessments[0].RequirementID)
	for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice")} {
		_, e = generations.Get(other, intent.ID, roadmapNow())
		require.ErrorIs(t, e, types.ErrCareerNotFound)
	}
	run, fresh, e := generations.Confirm(ctx, rgConfirm(intent))
	require.NoError(t, e)
	require.True(t, fresh)
	proposal := rgSeedProposal(t, command.Content)
	generated, e := generations.Complete(ctx, run.ID, &proposal, "", roadmapNow())
	require.NoError(t, e)
	require.Equal(t, "succeeded", generated.Status)
	require.NotNil(t, generated.Proposal)
	saved, e := plans.Get(ctx, draft.ID, 0)
	require.NoError(t, e)
	require.EqualValues(t, 1, saved.Revision)
	require.Empty(t, saved.Tasks, "model output is not adoption")
	adopted, e := plans.Edit(ctx, draft.ID, types.CareerRoadmapEdit{Content: *generated.Proposal, ExpectedRevision: saved.Revision, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.NoError(t, e)
	require.EqualValues(t, 2, adopted.Revision)
	require.Len(t, adopted.Tasks, 6)
	require.Equal(t, command.Content.GenerationSeed, adopted.GenerationSeed)
	require.Equal(t, "unverified", adopted.ResourceVerification)
	require.EqualValues(t, 1, recallCount(t, f.db, "career_roadmap_source_links", "roadmap_id=?", draft.ID), "seed and repeated task refs deduplicate into one retained link")
	old, e := plans.Get(ctx, draft.ID, 1)
	require.NoError(t, e)
	require.Empty(t, old.Tasks)
	require.Equal(t, command.Content.GenerationSeed, old.GenerationSeed)
	saved, e = plans.Checkin(ctx, draft.ID, roadmapComplete(adopted, adopted.Tasks[0].ID))
	require.NoError(t, e)
	require.Len(t, saved.Checkins, 1)
	next, e := generations.IssueIntent(ctx, rgIssue(saved))
	require.NoError(t, e)
	require.Len(t, next.Input.Snapshot.Checkins, 1)
	nextRun, _, e := generations.Confirm(ctx, rgConfirm(next))
	require.NoError(t, e)
	adjusted := saved.CareerRoadmapPlanContent
	adjusted.Tasks = append([]types.CareerRoadmapTask{}, saved.Tasks...)
	adjusted.Tasks[1].Title = "SYNTHETIC revised unfinished task"
	proposed, e := generations.Complete(ctx, nextRun.ID, &adjusted, "", roadmapNow())
	require.NoError(t, e)
	require.Equal(t, "succeeded", proposed.Status)
	current, e := plans.Get(ctx, draft.ID, 0)
	require.NoError(t, e)
	require.Equal(t, saved.Revision, current.Revision)
	require.Equal(t, saved.Checkins, current.Checkins)
	require.NotEqual(t, adjusted.Tasks[1].Title, current.Tasks[1].Title)
	current, e = plans.Edit(ctx, draft.ID, types.CareerRoadmapEdit{Content: *proposed.Proposal, ExpectedRevision: current.Revision, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.NoError(t, e)
	require.Equal(t, saved.Checkins, current.Checkins)
	require.Equal(t, "completed", current.TaskProgress[0].Status)
	_, e = plans.Edit(ctx, draft.ID, types.CareerRoadmapEdit{Content: command.Content, ExpectedRevision: current.Revision, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.Error(t, e, "adopted tasks never return to a task-less draft")
}
func TestCareerRoadmapGenerationPostgresInitialSeedScopeFreshnessAndCascade(t *testing.T) {
	for _, action := range []string{"stale_create", "raw_stale_create", "foreign_source", "report_delete", "original_delete", "stale_before_confirm", "raw_stale_confirm", "stale_before_adopt", "raw_stale_adopt", "stale_inflight"} {
		t.Run(action, func(t *testing.T) {
			f, plans, ctx := roadmapPG(t)
			sources, matchCreate := f.pair(t, ctx)
			report, e := f.matches.Create(ctx, matchCreate)
			require.NoError(t, e)
			content := rgSeedContent(report)
			mutateSource := func() {
				t.Helper()
				if strings.HasPrefix(action, "raw_") {
					write := careerSourceCommand(types.CareerJob)
					write.DocumentID = report.Basis.Job.Source.DocumentID
					write.ExpectedRevision = 1
					_, e = f.source.Write(ctx, write)
					require.NoError(t, e)
				} else {
					_, e = f.matches.Review(ctx, report.ID, report.Revision, matchSupported(t, sources))
					require.NoError(t, e)
				}
			}

			if action == "stale_create" || action == "raw_stale_create" {
				mutateSource()
				_, e = plans.Create(ctx, roadmapCreate(content))
				require.ErrorIs(t, e, types.ErrCareerConflict)
				require.Zero(t, recallCount(t, f.db, "career_roadmaps", "subject_id='web_user:alice'"))
				manual := roadmapContent()
				manual.Tasks[0].SourceRefs = content.GenerationSeed.SourceRefs
				old, e := plans.Create(ctx, roadmapCreate(manual))
				require.NoError(t, e)
				require.Equal(t, action == "stale_create", old.SourceState.Changed, "legacy manual creation keeps its existing stale-read contract")
				return
			}
			if action == "foreign_source" {
				bob := careerRepoContext(11, "bob")
				_, foreign := f.pair(t, bob)
				other, e := f.matches.Create(bob, foreign)
				require.NoError(t, e)
				_, e = plans.Create(ctx, roadmapCreate(rgSeedContent(other)))
				require.ErrorIs(t, e, types.ErrCareerNotFound)
				require.Zero(t, recallCount(t, f.db, "career_roadmaps", "subject_id='web_user:alice'"))
				return
			}
			command := roadmapCreate(content)
			plan, e := plans.Create(ctx, command)
			require.NoError(t, e)
			generations := NewCareerRoadmapGenerationRepository(f.db)
			intent, e := generations.IssueIntent(ctx, rgIssue(plan))
			require.NoError(t, e)
			confirm := rgConfirm(intent)
			if action == "stale_before_confirm" || action == "raw_stale_confirm" {
				mutateSource()
				changed, e := plans.Get(ctx, plan.ID, 0)
				require.NoError(t, e)
				require.True(t, changed.SourceState.Changed)
				_, fresh, e := generations.Confirm(ctx, confirm)
				require.ErrorIs(t, e, types.ErrCareerConflict)
				require.False(t, fresh)
				var stored types.CareerRoadmapGenerationRecord
				require.NoError(t, f.db.Take(&stored, "id=?", intent.ID).Error)
				require.Nil(t, stored.ConsumedAt)
				require.Nil(t, stored.Proposal)
				return
			}
			run, _, e := generations.Confirm(ctx, confirm)
			require.NoError(t, e)
			if action == "stale_before_adopt" || action == "raw_stale_adopt" {
				proposal := rgSeedProposal(t, content)
				out, e := generations.Complete(ctx, run.ID, &proposal, "", roadmapNow())
				require.NoError(t, e)
				require.Equal(t, "succeeded", out.Status)
				cached := *out.Proposal
				mutateSource()
				_, e = plans.Edit(ctx, plan.ID, types.CareerRoadmapEdit{Content: cached, ExpectedRevision: plan.Revision, RequestKey: roadmapKey(), Now: roadmapNow()})
				require.ErrorIs(t, e, types.ErrCareerConflict)
				unchanged, e := plans.Get(ctx, plan.ID, 0)
				require.NoError(t, e)
				require.Empty(t, unchanged.Tasks)
				require.True(t, unchanged.SourceState.Changed)
				require.EqualValues(t, 1, unchanged.Revision)
				return
			}
			if action == "stale_inflight" {
				_, e = f.matches.Review(ctx, report.ID, report.Revision, matchSupported(t, sources))
				require.NoError(t, e)
				ok, e := generations.Continue(ctx, run.ID, roadmapNow())
				require.NoError(t, e)
				require.False(t, ok)
				proposal := rgSeedProposal(t, content)
				out, e := generations.Complete(ctx, run.ID, &proposal, "", roadmapNow())
				require.NoError(t, e)
				require.Equal(t, "unknown", out.Status)
				require.Nil(t, out.Proposal)
				return
			}
			if action == "report_delete" {
				e = f.matches.Delete(ctx, report.ID, report.Revision)
			} else {
				e = f.source.Delete(ctx, "resume", report.Basis.Resume.Source.DocumentID, 1)
			}
			require.NoError(t, e)
			for _, model := range []any{&types.CareerRoadmapRecord{}, &types.CareerRoadmapSnapshotRecord{}, &types.CareerRoadmapSourceLink{}, &types.CareerRoadmapGenerationRecord{}} {
				var count int64
				require.NoError(t, f.db.Model(model).Count(&count).Error)
				require.Zero(t, count)
			}
			_, e = plans.Get(ctx, plan.ID, 1)
			require.ErrorIs(t, e, types.ErrCareerNotFound)
			_, e = plans.Create(ctx, command)
			require.ErrorIs(t, e, types.ErrCareerNotFound)
			_, _, e = generations.Confirm(ctx, confirm)
			require.ErrorIs(t, e, types.ErrCareerNotFound)
		})
	}
}
func TestCareerRoadmapPostgresLegacyNilSeedFingerprintAndReplay(t *testing.T) {
	f, plans, ctx := roadmapPG(t)
	content := roadmapContent()
	command := roadmapCreate(content)
	// Exact pre-seed shape: omitempty on the new field must preserve old receipts.
	oldContent := struct {
		ConfirmedGoal        types.CareerRoadmapGoal   `json:"confirmed_goal"`
		Timezone             string                    `json:"timezone"`
		WindowStart          string                    `json:"window_start"`
		DailyCapacityMinutes int                       `json:"daily_capacity_minutes"`
		Tasks                []types.CareerRoadmapTask `json:"tasks"`
	}{content.ConfirmedGoal, content.Timezone, content.WindowStart, content.DailyCapacityMinutes, content.Tasks}
	oldCommand := struct {
		Content    any
		RequestKey string
		Now        time.Time
	}{Content: oldContent, RequestKey: command.RequestKey}
	oldFP, e := roadmapFingerprint("create", "", "", oldCommand)
	require.NoError(t, e)
	current := command
	current.Now = time.Time{}
	newFP, e := roadmapFingerprint("create", "", "", current)
	require.NoError(t, e)
	require.Equal(t, oldFP, newFP)
	plan, e := plans.Create(ctx, command)
	require.NoError(t, e)
	var receipt types.CareerRoadmapReceipt
	require.NoError(t, f.db.Take(&receipt, "request_key=?", command.RequestKey).Error)
	require.Equal(t, oldFP, receipt.Fingerprint)
	edited := plan.CareerRoadmapPlanContent
	edited.Tasks = append([]types.CareerRoadmapTask{}, plan.Tasks...)
	edited.Tasks[0].Title = "later manual edit"
	_, e = plans.Edit(ctx, plan.ID, types.CareerRoadmapEdit{Content: edited, ExpectedRevision: plan.Revision, RequestKey: roadmapKey(), Now: roadmapNow()})
	require.NoError(t, e)
	replay, e := plans.Create(ctx, command)
	require.NoError(t, e)
	require.EqualValues(t, 1, replay.Revision)
	require.Equal(t, plan.Tasks, replay.Tasks)
}
func TestCareerRoadmapSeedRefsStableUnion(t *testing.T) {
	a := types.CareerRoadmapSourceRef{Kind: "match_requirement", ReportID: uuid.NewString(), Revision: 1, RequirementID: uuid.NewString()}
	b := a
	b.RequirementID = uuid.NewString()
	c := a
	c.RequirementID = uuid.NewString()
	content := roadmapContent()
	content.GenerationSeed = &types.CareerRoadmapGenerationSeed{SourceRefs: []types.CareerRoadmapSourceRef{b, a}, Resources: []types.CareerRoadmapResource{}}
	content.Tasks[0].SourceRefs = []types.CareerRoadmapSourceRef{a, c}
	content.Tasks[1].SourceRefs = []types.CareerRoadmapSourceRef{b}
	require.Equal(t, []types.CareerRoadmapSourceRef{b, a, c}, roadmapRefs(content))
	content.GenerationSeed = nil
	require.Equal(t, []types.CareerRoadmapSourceRef{a, c, b}, roadmapRefs(content))
	raw, e := json.Marshal(content)
	require.NoError(t, e)
	require.NotContains(t, string(raw), "generation_seed")
}
