package router

import (
	"context"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"testing"
)

func registerCompositionIntegrationRoutes(r *gin.Engine, h *handler.CareerCompositionHandler) {
	r.POST("/compositions", h.Create)
	r.GET("/compositions", h.List)
	r.GET("/compositions/:composition_id", h.Get)
	r.PUT("/compositions/:composition_id", h.Review)
	r.GET("/compositions/:composition_id/revisions", h.Revisions)
	r.DELETE("/compositions/:composition_id", h.Delete)
}

// Uses real owned sources from native PDF/DOCX extraction and real PostgreSQL.
// It intentionally starts before claim confirmation: baseline is not eligibility.
func exerciseCompositionBaselineHTTP(t *testing.T, request func(context.Context, string, string, string, int) map[string]any, alice, bob context.Context, resume, job types.CareerStructure) string {
	t.Helper()
	encode := func(v any) string { b, e := json.Marshal(v); require.NoError(t, e); return string(b) }
	decode := func(v any) types.CareerComposition {
		var out types.CareerComposition
		require.NoError(t, json.Unmarshal([]byte(encode(v)), &out))
		return out
	}
	create := types.CareerCompositionCreateWrite{ResumeStructureID: resume.ID, ResumeRevision: resume.Revision, JobStructureID: job.ID, JobRevision: job.Revision, IdempotencyKey: uuid.NewString()}
	draft := decode(request(alice, "POST", "/compositions", encode(create), 201)["data"])
	require.Equal(t, "baseline", draft.Stage)
	require.False(t, draft.GenerationAvailable)
	require.False(t, draft.ExportAvailable)
	require.Equal(t, draft.BeforeOrder, draft.AfterOrder)
	require.NotEmpty(t, draft.Groups)
	for _, g := range draft.Groups {
		require.False(t, g.Eligible)
	}
	replay := decode(request(alice, "POST", "/compositions", encode(create), 201)["data"])
	require.Equal(t, draft.ID, replay.ID)
	request(bob, "GET", "/compositions/"+draft.ID, "", 404)
	request(bob, "POST", "/compositions", encode(create), 404)
	request(alice, "GET", "/compositions/"+draft.ID+"/revisions", "", 200)
	request(alice, "DELETE", "/compositions/"+draft.ID+"?expected_revision=2", "", 409)
	blocks := make([]types.CareerCompositionBlock, 0, len(draft.Groups))
	for _, g := range draft.Groups {
		blocks = append(blocks, types.CareerCompositionBlock{ID: uuid.NewString(), GroupIDs: []string{g.ID}, Confirmed: false, Movable: false})
	}
	review := types.CareerCompositionReviewWrite{ExpectedRevision: 1, Blocks: blocks}
	request(bob, "PUT", "/compositions/"+draft.ID, encode(review), 404)
	saved := decode(request(alice, "PUT", "/compositions/"+draft.ID, encode(review), 200)["data"])
	require.Equal(t, 2, saved.Revision)
	require.Equal(t, "boundary_reviewed", saved.Stage)
	require.NotNil(t, saved.BoundaryReview)
	require.Equal(t, resume.Basis, saved.BoundaryReview.ResumeBasis)
	require.Equal(t, job.Basis, saved.BoundaryReview.JobBasis)
	require.False(t, saved.GenerationAvailable)
	require.False(t, saved.ExportAvailable)
	request(alice, "PUT", "/compositions/"+draft.ID, encode(review), 409)
	historical := decode(request(alice, "GET", "/compositions/"+draft.ID+"?revision=1", "", 200)["data"])
	require.Nil(t, historical.BoundaryReview)
	require.Equal(t, "baseline", historical.Stage)
	t.Log("native parser -> proposed source structures -> real composition baseline + explicit locked boundary review + immutable history; no model/export")
	return draft.ID
}
