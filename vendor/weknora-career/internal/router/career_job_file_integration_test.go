package router

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"mime/multipart"
	"net/http/httptest"
	"testing"
	"time"
)

// This helper consumes actual synthetic PDF/DOCX originals via multipart HTTP and
// the running production native parser. No SQL-created run/output/structure/match.
func exerciseJobFileNativeHTTP(t *testing.T, r *gin.Engine, db *gorm.DB, request func(context.Context, string, string, string, int) map[string]any, docs interfaces.CareerDocumentService, alice, bob context.Context, fileType string, content []byte, resumeID, resumeVersion, resumeRun string) {
	t.Helper()
	encode := func(v any) string { b, e := json.Marshal(v); require.NoError(t, e); return string(b) }
	decode := func(v any, target any) { require.NoError(t, json.Unmarshal([]byte(encode(v)), target)) }
	key := uuid.NewString()
	upload := func(status int) types.CareerDocumentMutation {
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		part, e := writer.CreateFormFile("file", "synthetic-jd."+fileType)
		require.NoError(t, e)
		_, e = part.Write(content)
		require.NoError(t, e)
		for _, f := range [][2]string{{"title", "SYNTHETIC JD"}, {"company", "Synthetic"}, {"location", "Synthetic"}, {"idempotency_key", key}} {
			require.NoError(t, writer.WriteField(f[0], f[1]))
		}
		require.NoError(t, writer.Close())
		req := httptest.NewRequest("POST", "/jobs/files", &body).WithContext(alice)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		out := httptest.NewRecorder()
		r.ServeHTTP(out, req)
		require.Equal(t, status, out.Code, out.Body.String())
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
		var envelope struct {
			Data types.CareerDocumentMutation `json:"data"`
		}
		require.NoError(t, json.Unmarshal(out.Body.Bytes(), &envelope))
		return envelope.Data
	}
	source := upload(201)
	replay := upload(200)
	require.Equal(t, source.Document.ID, replay.Document.ID)
	require.Equal(t, types.CareerJob, source.Document.Kind)
	require.Equal(t, "file", source.Version.SourceKind)
	require.Nil(t, source.Version.ExtractedText)
	path := "/jobs/" + source.Document.ID + "/versions/" + source.Version.ID + "/extractions"
	startBody := encode(types.CareerExtractionWrite{IdempotencyKey: uuid.NewString()})
	request(bob, "POST", path, startBody, 404)
	request(alice, "POST", "/resumes/"+source.Document.ID+"/versions/"+source.Version.ID+"/extractions", startBody, 404)
	var run types.CareerExtractionRun
	decode(request(alice, "POST", path, startBody, 202)["data"], &run)
	runID := run.ID
	require.Equal(t, types.CareerJob, run.DocumentKind)
	require.Equal(t, runID, request(alice, "POST", path, startBody, 202)["data"].(map[string]any)["id"])
	require.Eventually(t, func() bool {
		decode(request(alice, "GET", "/extractions/"+runID, "", 200)["data"], &run)
		return types.CareerExtractionTerminal(run.Status)
	}, 15*time.Second, 50*time.Millisecond)
	require.Equal(t, types.CareerExtractionSucceeded, run.Status)
	var output types.CareerExtractionOutput
	decode(request(alice, "GET", "/extractions/"+runID+"/output", "", 200)["data"], &output)
	require.Contains(t, output.Markdown, "Python project experience")
	exportDelete := exerciseSourceTextHTTP(t, db, alice, bob, runID, output.Markdown, func() {
		require.NoError(t, docs.Delete(alice, types.CareerJob, source.Document.ID, source.Document.Revision))
	})
	require.NotEmpty(t, output.SourceBlocks)
	for _, b := range output.SourceBlocks {
		require.Equal(t, source.Version.SHA256, b.Locator.SourceHash)
	}
	structurePath := "/jobs/" + source.Document.ID + "/versions/" + source.Version.ID + "/structures"
	request(alice, "POST", structurePath, encode(map[string]any{"idempotency_key": uuid.NewString()}), 404)
	var job, resume types.CareerStructure
	decode(request(alice, "POST", structurePath, encode(map[string]any{"idempotency_key": uuid.NewString(), "extraction_run_id": runID}), 201)["data"], &job)
	require.Equal(t, "extracted_job", job.Basis.SourceProvenance)
	require.Equal(t, runID, *job.Basis.ExtractionRunID)
	require.NotNil(t, job.Basis.ParserVersion)
	require.NotEqual(t, job.Basis.SourceSHA256, job.Basis.TextSHA256)
	foundRequirement := false
	for _, c := range job.Claims {
		require.Contains(t, []string{"jd_requirement", "unclassified"}, c.Kind)
		require.Equal(t, "proposed", c.Status)
		if c.Kind == "jd_requirement" {
			foundRequirement = true
		}
		for _, e := range c.Evidence {
			for _, loc := range e.Locators {
				require.Equal(t, source.Version.SHA256, loc.SourceHash)
			}
		}
	}
	require.True(t, foundRequirement)
	decode(request(alice, "POST", "/resumes/"+resumeID+"/versions/"+resumeVersion+"/structures", encode(map[string]any{"idempotency_key": uuid.NewString(), "extraction_run_id": resumeRun}), 201)["data"], &resume)
	confirm := func(s types.CareerStructure) types.CareerStructure {
		claims := []types.CareerStructureClaimInput{}
		for _, c := range s.Claims {
			ev := []types.CareerStructureEvidenceInput{}
			for _, v := range c.Evidence {
				ev = append(ev, types.CareerStructureEvidenceInput{Start: v.Start, End: v.End})
			}
			claims = append(claims, types.CareerStructureClaimInput{ID: c.ID, GroupID: c.GroupID, Kind: c.Kind, Field: c.Field, Value: c.Value, Status: "confirmed", Evidence: ev})
		}
		var result types.CareerStructure
		decode(request(alice, "PUT", "/structures/"+s.ID, encode(types.CareerStructureReviewWrite{ExpectedRevision: s.Revision, Claims: claims}), 200)["data"], &result)
		return result
	}
	job, resume = confirm(job), confirm(resume)
	var match types.CareerMatchReport
	decode(request(alice, "POST", "/matches", encode(types.CareerMatchCreateWrite{ResumeStructureID: resume.ID, ResumeRevision: resume.Revision, JobStructureID: job.ID, JobRevision: job.Revision, IdempotencyKey: uuid.NewString()}), 201)["data"], &match)
	require.NotEmpty(t, match.Assessments)
	require.Equal(t, "extracted_job", match.Basis.Job.Source.SourceProvenance)
	// Existing controlled native model transport helpers remain synthetic: this is
	// compatibility validation, not a real model call or quality claim.
	generationID := exerciseCompositionConsentHTTP(t, db, alice, bob, resume, job)
	verifyInterview := exerciseInterviewSessionHTTP(t, db, alice, bob, resume, job)
	verifyInterviewGeneration := exerciseInterviewGenerationHTTP(t, db, alice, bob, resume, job)
	verifyRoadmap := exerciseRoadmapHTTP(t, db, alice, bob, match)
	verifyEvaluation := exerciseEvaluationHTTP(t, db, alice, bob, resume.Basis, job.Basis)
	exportDelete()
	request(alice, "GET", "/extractions/"+runID, "", 404)
	request(alice, "GET", "/extractions/"+runID+"/output", "", 404)
	request(alice, "POST", path, startBody, 404)
	request(alice, "GET", "/matches/"+match.ID, "", 404)
	verifyInterview()
	verifyInterviewGeneration()
	verifyRoadmap()
	verifyEvaluation()
	_, e := repository.NewCareerGenerationRepository(db).Get(alice, generationID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	for _, entry := range []struct{ table, column, id string }{{"career_extraction_outputs", "run_id", runID}, {"career_structure_sets", "document_id", source.Document.ID}, {"career_match_reports", "id", match.ID}} {
		var count int64
		require.NoError(t, db.Table(entry.table).Where(entry.column+"=?", entry.id).Count(&count).Error)
		require.Zero(t, count)
	}
	t.Log("actual file-JD " + fileType + " -> native parser -> reviewed requirements -> downstream private sources -> deletion verified")
}
