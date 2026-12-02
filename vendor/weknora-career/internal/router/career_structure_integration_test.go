package router

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func registerStructureIntegrationRoutes(r *gin.Engine, h *handler.CareerStructureHandler) {
	r.POST("/resumes/:id/versions/:version_id/diagnosis", h.DiagnoseResume)
	r.POST("/resumes/:id/versions/:version_id/structures", h.GenerateResume)
	r.GET("/resumes/:id/versions/:version_id/structures", h.ListResumes)
	r.POST("/jobs/:id/versions/:version_id/structures", h.GenerateJob)
	r.GET("/jobs/:id/versions/:version_id/structures", h.ListJobs)
	r.GET("/structures/:structure_id", h.Get)
	r.PUT("/structures/:structure_id", h.Review)
	r.GET("/structures/:structure_id/revisions", h.Revisions)
}

// Invoked by the real PostgreSQL + production native parser HTTP + SyncTask
// test for synthetic PDF/DOCX and immutable manual JD text. Not browser/JWT E2E.
func exerciseStructureHTTP(t *testing.T, request func(context.Context, string, string, string, int) map[string]any, alice, bob context.Context, document, version string, run *string, sourceHash string) {
	t.Helper()
	kind := "jobs"
	if run != nil {
		kind = "resumes"
	}
	path := "/" + kind + "/" + document + "/versions/" + version + "/structures"
	input := map[string]any{"idempotency_key": uuid.NewString()}
	if run != nil {
		input["extraction_run_id"] = *run
	}
	encoded, _ := json.Marshal(input)
	body := string(encoded)
	decode := func(value any) *types.CareerStructure {
		raw, e := json.Marshal(value)
		require.NoError(t, e)
		var s types.CareerStructure
		require.NoError(t, json.Unmarshal(raw, &s))
		return &s
	}
	initial := decode(request(alice, "POST", path, body, 201)["data"])
	require.Equal(t, 1, initial.Revision)
	require.Equal(t, sourceHash, initial.Basis.SourceSHA256)
	require.NotEmpty(t, initial.Basis.TextSHA256)
	require.NotEmpty(t, initial.Claims)
	if run != nil {
		require.Equal(t, *run, *initial.Basis.ExtractionRunID)
		require.Equal(t, "career-private-docreader/v2", *initial.Basis.ParserVersion)
		require.Equal(t, "extracted_resume", initial.Basis.SourceProvenance)
	} else {
		require.Nil(t, initial.Basis.ExtractionRunID)
		require.Nil(t, initial.Basis.ParserVersion)
		require.Equal(t, "provided_job_text", initial.Basis.SourceProvenance)
	}
	review := types.CareerStructureReviewWrite{ExpectedRevision: 1, Claims: make([]types.CareerStructureClaimInput, 0, len(initial.Claims))}
	for i, c := range initial.Claims {
		require.Equal(t, "proposed", c.Status)
		require.Equal(t, "source_literal", c.Origin)
		v := types.CareerStructureClaimInput{ID: c.ID, GroupID: c.GroupID, Kind: c.Kind, Field: c.Field, Value: c.Value, Status: c.Status, Evidence: []types.CareerStructureEvidenceInput{}}
		for _, e := range c.Evidence {
			require.NotEmpty(t, e.Quote)
			require.NotEmpty(t, e.QuoteSHA256)
			for _, loc := range e.Locators {
				require.Equal(t, sourceHash, loc.SourceHash)
			}
			v.Evidence = append(v.Evidence, types.CareerStructureEvidenceInput{Start: e.Start, End: e.End})
		}
		if i == 0 {
			v.Status = "confirmed"
		}
		review.Claims = append(review.Claims, v)
	}
	raw, _ := json.Marshal(review)
	confirmed := decode(request(alice, "PUT", "/structures/"+initial.ID, string(raw), 200)["data"])
	require.Equal(t, 2, confirmed.Revision)
	require.Equal(t, "confirmed", confirmed.Claims[0].Status)
	if run != nil {
		diagnosisPath := "/resumes/" + document + "/versions/" + version + "/diagnosis"
		for _, pin := range []any{nil, map[string]any{"structure_id": confirmed.ID, "revision": confirmed.Revision}} {
			in := map[string]any{"extraction_run_id": *run}
			if pin != nil {
				in["review"] = pin
			}
			raw, _ := json.Marshal(in)
			body := string(raw)
			value := request(alice, "POST", diagnosisPath, body, 200)["data"]
			raw, _ = json.Marshal(value)
			var report types.CareerResumeDiagnosis
			require.NoError(t, json.Unmarshal(raw, &report))
			require.Equal(t, initial.Basis, report.Basis)
			require.Equal(t, "local_rules", report.Mode)
			require.Equal(t, report.TextRunes, report.ScannedRunes)
			request(bob, "POST", diagnosisPath, body, 404)
		}
	}
	request(alice, "PUT", "/structures/"+initial.ID, string(raw), 409)
	replay := decode(request(alice, "POST", path, body, 201)["data"])
	require.Equal(t, initial.ID, replay.ID)
	require.Equal(t, 2, replay.Revision)
	require.Equal(t, "confirmed", replay.Claims[0].Status)
	historical := decode(request(alice, "GET", "/structures/"+initial.ID+"?revision=1", "", 200)["data"])
	require.Equal(t, 1, historical.Revision)
	require.Equal(t, "proposed", historical.Claims[0].Status)
	history := request(alice, "GET", "/structures/"+initial.ID+"/revisions", "", 200)
	require.EqualValues(t, 2, history["total"])
	request(bob, "GET", "/structures/"+initial.ID, "", 404)
	request(bob, "GET", "/structures/"+initial.ID+"?revision=1", "", 404)
	request(bob, "GET", "/structures/"+initial.ID+"/revisions", "", 404)
	request(bob, "PUT", "/structures/"+initial.ID, string(raw), 404)
	request(bob, "GET", path, "", 404)
	input["idempotency_key"] = uuid.NewString()
	encoded, _ = json.Marshal(input)
	regenerated := decode(request(alice, "POST", path, string(encoded), 201)["data"])
	require.NotEqual(t, initial.ID, regenerated.ID)
	require.Equal(t, 1, regenerated.Revision)
	unchanged := decode(request(alice, "GET", "/structures/"+initial.ID, "", 200)["data"])
	require.Equal(t, 2, unchanged.Revision)
	require.Equal(t, "confirmed", unchanged.Claims[0].Status)
	list := request(alice, "GET", path, "", 200)
	require.EqualValues(t, 2, list["total"])
	review.ExpectedRevision = 2
	review.Claims[0].Value = "Synthetic user-authored statement not present in source"
	review.Claims[0].Status = "proposed"
	raw, _ = json.Marshal(review)
	edited := decode(request(alice, "PUT", "/structures/"+initial.ID, string(raw), 200)["data"])
	require.Equal(t, 3, edited.Revision)
	require.Equal(t, "manual", edited.Claims[0].Origin)
	require.Equal(t, "context", edited.Claims[0].EvidenceUse)
	require.Nil(t, edited.Claims[0].RuleID)
	t.Log(fmt.Sprintf("actual %s source → candidates → confirm → immutable history → new set → manual provenance verified", kind))
}
