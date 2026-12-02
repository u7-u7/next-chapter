package repository

import (
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCareerRoadmapGenerationPostgresDeletionApprovalBindsSendState(t *testing.T) {
	f, plans, ctx := roadmapPG(t)
	plan, e := plans.Create(ctx, roadmapCreate(roadmapContent()))
	require.NoError(t, e)
	generations := NewCareerRoadmapGenerationRepository(f.db)
	deletion := NewCareerDeletionImpactRepository(f.db)
	target := types.CareerDeletionTarget{Kind: "roadmap", ID: plan.ID, ExpectedRevision: plan.Revision, Operation: "delete"}
	preview := func() *types.CareerDeletionImpactPreview {
		p, e := deletion.Preview(ctx, types.CareerDeletionPreviewCreate{Target: target, Now: roadmapNow()})
		require.NoError(t, e)
		return p
	}
	apply := func(p *types.CareerDeletionImpactPreview) error {
		_, e := deletion.Apply(ctx, types.CareerDeletionApply{PreviewID: p.ID, ExpectedDigest: p.Digest, ExplicitCascadeConsent: true, RequestKey: roadmapKey(), Now: roadmapNow()})
		return e
	}
	before := preview()
	intent, e := generations.IssueIntent(ctx, rgIssue(plan))
	require.NoError(t, e)
	require.ErrorIs(t, apply(before), types.ErrCareerDeletionPreviewStale)
	pending := preview()
	require.Equal(t, 1, pending.Counts.PendingIntents)
	require.Equal(t, 1, pending.Counts.DisclosureSnapshots)
	confirm := rgConfirm(intent)
	run, fresh, e := generations.Confirm(ctx, confirm)
	require.NoError(t, e)
	require.True(t, fresh)
	require.ErrorIs(t, apply(pending), types.ErrCareerDeletionPreviewStale)
	running := preview()
	require.Zero(t, running.Counts.PendingIntents)
	require.Equal(t, 1, running.Counts.PendingRuns)
	found := false
	for _, item := range running.Items {
		if item.Kind == "roadmap_generation" {
			require.Equal(t, run.ID, item.ID)
			require.True(t, item.DeliveryMayHaveOccurred)
			found = true
		}
	}
	require.True(t, found)
	require.NoError(t, apply(running))
	var count int64
	require.NoError(t, f.db.Model(&types.CareerRoadmapGenerationRecord{}).Where("id=?", run.ID).Count(&count).Error)
	require.Zero(t, count)
	var receipt types.CareerRoadmapGenerationReceipt
	require.NoError(t, f.db.Where("request_key=?", confirm.RequestKey).Take(&receipt).Error)
	require.Nil(t, receipt.RunID)
	_, _, e = generations.Confirm(ctx, confirm)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
}
