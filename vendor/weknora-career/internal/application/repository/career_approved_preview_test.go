package repository

import (
	"context"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCareerApprovedPreviewPostgresHistoryStabilityAndServerOnly(t *testing.T) {
	f, r, ctx, run := proposalReviewPG(t)
	v, e := r.Review(ctx, run.ID, 0)
	require.NoError(t, e)
	_, e = r.SaveReview(ctx, run.ID, 0, acceptedReview(v))
	require.NoError(t, e)
	approved, e := r.Approve(ctx, run.ID, 1, true, structureDigest(uuid.NewString()))
	require.NoError(t, e)
	previews := NewCareerApprovedPreviewRepository(f.db)
	before, e := previews.ApprovedPreview(ctx, approved.ID)
	require.NoError(t, e)
	require.Equal(t, approved.BlockOrder, before.BlockOrder)
	require.Len(t, before.Groups, len(before.BlockOrder))
	for i, g := range before.Groups {
		require.Equal(t, before.BlockOrder[i], g.ID)
		require.NotEmpty(t, g.Members)
	}
	wire, e := json.Marshal(before)
	require.NoError(t, e)
	require.JSONEq(t, `{}`, string(wire))
	base, e := f.compositions.Get(ctx, run.CompositionID, 0)
	require.NoError(t, e)
	_, e = f.compositions.Review(ctx, base.ID, base.Revision, base.BoundaryReview.Blocks)
	require.NoError(t, e)
	source, e := f.structures.Get(ctx, approved.Basis.Resume.StructureID, approved.Basis.Resume.Revision)
	require.NoError(t, e)
	claims := append([]types.CareerStructureClaim{}, source.Claims...)
	claims[0].Status = "rejected"
	_, e = f.structures.Review(ctx, source.ID, source.Revision, claims, source.Diagnostics)
	require.NoError(t, e)
	after, e := previews.ApprovedPreview(ctx, approved.ID)
	require.NoError(t, e)
	require.Equal(t, before, after)
	// Caller mutation cannot alter persisted history or the next reconstruction.
	after.BlockOrder[0] = uuid.NewString()
	after.Groups[0].Members[0].Value = "mutated local copy"
	again, e := previews.ApprovedPreview(ctx, approved.ID)
	require.NoError(t, e)
	require.Equal(t, before, again)
}
func TestCareerApprovedPreviewPostgresScopeRevocationAndDeletion(t *testing.T) {
	for _, scenario := range []string{"revocation", "delete_source", "delete_composition"} {
		t.Run(scenario, func(t *testing.T) {
			f, r, ctx, run := proposalReviewPG(t)
			v, e := r.Review(ctx, run.ID, 0)
			require.NoError(t, e)
			_, e = r.SaveReview(ctx, run.ID, 0, acceptedReview(v))
			require.NoError(t, e)
			approved, e := r.Approve(ctx, run.ID, 1, true, structureDigest(uuid.NewString()))
			require.NoError(t, e)
			previews := NewCareerApprovedPreviewRepository(f.db)
			for _, other := range []context.Context{careerRepoContext(11, "bob"), careerRepoContext(12, "alice"), context.Background()} {
				out, e := previews.ApprovedPreview(other, approved.ID)
				require.Error(t, e)
				require.Nil(t, out)
			}
			switch scenario {
			case "revocation":
				require.NoError(t, f.db.Exec("UPDATE tenant_members SET status='inactive' WHERE user_id='alice' AND tenant_id=11").Error)
			case "delete_source":
				require.NoError(t, f.db.Delete(&types.CareerDocument{}, "id=?", approved.Basis.Resume.Source.DocumentID).Error)
			case "delete_composition":
				require.NoError(t, f.compositions.Delete(ctx, run.CompositionID, 2))
			}
			out, e := previews.ApprovedPreview(ctx, approved.ID)
			require.Error(t, e)
			require.Nil(t, out)
		})
	}
}
