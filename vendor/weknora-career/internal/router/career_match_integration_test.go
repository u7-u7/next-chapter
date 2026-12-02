package router

import (
	"context"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"testing"
)

func registerMatchIntegrationRoutes(r *gin.Engine, h *handler.CareerMatchHandler) {
	r.POST("/matches", h.Create)
	r.GET("/matches", h.List)
	r.GET("/matches/:match_id", h.Get)
	r.PUT("/matches/:match_id", h.Review)
	r.GET("/matches/:match_id/revisions", h.Revisions)
	r.DELETE("/matches/:match_id", h.Delete)
}

// Extends the real native PDF/DOCX HTTP-parser + PostgreSQL flow. Identities
// remain injected typed principals; this is not browser or signed-JWT E2E.
func exerciseMatchHTTP(t *testing.T, db *gorm.DB, request func(context.Context, string, string, string, int) map[string]any, docs interfaces.CareerDocumentService, alice, bob context.Context, resume, version, run string) {
	t.Helper()
	encode := func(v any) string { b, e := json.Marshal(v); require.NoError(t, e); return string(b) }
	decodeStructure := func(v any) types.CareerStructure {
		var s types.CareerStructure
		require.NoError(t, json.Unmarshal([]byte(encode(v)), &s))
		return s
	}
	decodeReport := func(v any) types.CareerMatchReport {
		var s types.CareerMatchReport
		require.NoError(t, json.Unmarshal([]byte(encode(v)), &s))
		return s
	}
	generatedResume := decodeStructure(request(alice, "POST", "/resumes/"+resume+"/versions/"+version+"/structures", encode(types.CareerStructureCreateWrite{ExtractionRunID: &run, IdempotencyKey: uuid.NewString()}), 201)["data"])
	job, e := docs.WriteJob(alice, "", types.CareerJobWrite{Title: "Synthetic match JD", Text: "岗位要求\n- Java or Python\n- 不要求工作经验", IdempotencyKey: uuid.NewString()})
	require.NoError(t, e)
	generatedJob := decodeStructure(request(alice, "POST", "/jobs/"+job.Document.ID+"/versions/"+job.Version.ID+"/structures", encode(map[string]string{"idempotency_key": uuid.NewString()}), 201)["data"])
	confirm := func(s types.CareerStructure) types.CareerStructure {
		claims := make([]types.CareerStructureClaimInput, 0, len(s.Claims))
		for _, c := range s.Claims {
			evidence := []types.CareerStructureEvidenceInput{}
			for _, v := range c.Evidence {
				evidence = append(evidence, types.CareerStructureEvidenceInput{Start: v.Start, End: v.End})
			}
			claims = append(claims, types.CareerStructureClaimInput{ID: c.ID, GroupID: c.GroupID, Kind: c.Kind, Field: c.Field, Value: c.Value, Status: "confirmed", Evidence: evidence})
		}
		return decodeStructure(request(alice, "PUT", "/structures/"+s.ID, encode(types.CareerStructureReviewWrite{ExpectedRevision: s.Revision, Claims: claims}), 200)["data"])
	}
	compositionID := exerciseCompositionBaselineHTTP(t, request, alice, bob, generatedResume, generatedJob)
	confirmedResume, confirmedJob := confirm(generatedResume), confirm(generatedJob)
	verifyInterviewSourceDeletion := exerciseInterviewSessionHTTP(t, db, alice, bob, confirmedResume, confirmedJob)
	verifyInterviewGenerationDeletion := exerciseInterviewGenerationHTTP(t, db, alice, bob, confirmedResume, confirmedJob)
	generationID := exerciseCompositionConsentHTTP(t, db, alice, bob, confirmedResume, confirmedJob)
	create := types.CareerMatchCreateWrite{ResumeStructureID: confirmedResume.ID, ResumeRevision: confirmedResume.Revision, JobStructureID: confirmedJob.ID, JobRevision: confirmedJob.Revision, IdempotencyKey: uuid.NewString()}
	report := decodeReport(request(alice, "POST", "/matches", encode(create), 201)["data"])
	require.Nil(t, report.Totals.ScoreBasisPoints)
	require.NotEmpty(t, report.Assessments)
	require.Equal(t, confirmedResume.Basis, report.Basis.Resume.Source)
	require.Equal(t, confirmedJob.Basis, report.Basis.Job.Source)
	request(bob, "GET", "/matches/"+report.ID, "", 404)
	request(bob, "POST", "/matches", encode(create), 404)
	review := types.CareerMatchReviewWrite{ExpectedRevision: 1, Assessments: []types.CareerMatchAssessmentInput{}}
	for _, a := range report.Assessments {
		review.Assessments = append(review.Assessments, types.CareerMatchAssessmentInput{RequirementID: a.RequirementID, Weight: 1, Status: "supported", EvidenceClaimIDs: []string{confirmedResume.Claims[0].ID}, Reason: "Synthetic explicit reviewer decision, not proof of qualifications"})
	}
	saved := decodeReport(request(alice, "PUT", "/matches/"+report.ID, encode(review), 200)["data"])
	require.Equal(t, 2, saved.Revision)
	require.NotNil(t, saved.Totals.ScoreBasisPoints)
	require.Equal(t, 10000, *saved.Totals.ScoreBasisPoints)
	verifyRoadmapSourceDeletion := exerciseRoadmapHTTP(t, db, alice, bob, saved)
	verifyEvaluationSourceDeletion := exerciseEvaluationHTTP(t, db, alice, bob, confirmedResume.Basis, confirmedJob.Basis)
	request(alice, "PUT", "/matches/"+report.ID, encode(review), 409)
	historic := decodeReport(request(alice, "GET", "/matches/"+report.ID+"?revision=1", "", 200)["data"])
	require.Nil(t, historic.Totals.ScoreBasisPoints)
	replay := decodeReport(request(alice, "POST", "/matches", encode(create), 201)["data"])
	require.Equal(t, 2, replay.Revision)
	// A later review is metadata, not silent rebinding or mutation of a report.
	newest := confirm(confirmedJob)
	require.Equal(t, 3, newest.Revision)
	pinned := decodeReport(request(alice, "GET", "/matches/"+report.ID, "", 200)["data"])
	require.True(t, pinned.ReviewState.JobChanged)
	require.Equal(t, 2, pinned.Basis.Job.Revision)
	require.Equal(t, saved.CareerMatchContent, pinned.CareerMatchContent)
	require.NoError(t, docs.Delete(alice, types.CareerJob, job.Document.ID, job.Document.Revision))
	verifyInterviewSourceDeletion()
	verifyRoadmapSourceDeletion()
	verifyEvaluationSourceDeletion()
	verifyInterviewGenerationDeletion()
	_, deletedGenerationErr := repository.NewCareerGenerationRepository(db).Get(alice, generationID)
	require.ErrorIs(t, deletedGenerationErr, types.ErrCareerNotFound)
	request(alice, "GET", "/compositions/"+compositionID, "", 404)
	request(alice, "GET", "/matches/"+report.ID, "", 404)
	request(alice, "GET", "/matches/"+report.ID+"?revision=1", "", 404)
	request(alice, "POST", "/matches", encode(create), 404)
	t.Log("native parser -> persisted extraction -> human structure review -> pinned match -> immutable history -> source deletion verified")
}
