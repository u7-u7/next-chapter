package handler

import (
	"context"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"strings"
	"testing"
)

type evaluationHTTPDouble struct {
	interfaces.CareerEvaluationService
	calls       int
	observation types.CareerEvaluationObservationWrite
}

func (s *evaluationHTTPDouble) Create(context.Context, types.CareerEvaluationDatasetCreateWrite) (*types.CareerEvaluationDatasetView, error) {
	s.calls++
	return &types.CareerEvaluationDatasetView{}, nil
}
func (s *evaluationHTTPDouble) ImportObservation(_ context.Context, _ string, in types.CareerEvaluationObservationWrite) (*types.CareerEvaluationObservationView, error) {
	s.calls++
	s.observation = in
	return &types.CareerEvaluationObservationView{}, nil
}
func (s *evaluationHTTPDouble) List(context.Context, int, int) ([]types.CareerEvaluationDatasetSummary, int64, error) {
	s.calls++
	return nil, 0, nil
}
func evaluationHTTP(t *testing.T, s *evaluationHTTPDouble, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	h := NewCareerEvaluationHandler(s)
	r.POST("/datasets", h.Create)
	r.GET("/datasets", h.List)
	r.POST("/datasets/:dataset_id/observations", h.ImportObservation)
	r.GET("/datasets/:dataset_id", h.Get)
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest(method, path, strings.NewReader(body)))
	require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	return out
}
func evaluationDatasetBody() map[string]any {
	return map[string]any{"title": "人工评测", "evidence": []any{map[string]any{"id": "e", "document_kind": "job", "document_id": "d", "version_id": "v", "start": 0, "end": 1}}, "cases": []any{map[string]any{"id": "c", "question": "原文问题", "annotation_state": "unlabeled", "relevant_evidence_ids": []string{}, "reference_answer": ""}}, "explicit_confirm": true, "idempotency_key": "k"}
}
func evaluationObservationBody() map[string]any {
	return map[string]any{"dataset_revision": 1, "k": 3, "provider_label": "用户自行报告", "cases": []any{map[string]any{"case_id": "c", "state": "observed", "reason": "", "retrieved_evidence_ids": []string{"b", "a"}, "answer": "回答", "citations": []any{}, "reported_latency_ms": nil}}, "explicit_confirm": true, "idempotency_key": "k"}
}
func TestCareerEvaluationHTTPStrictEvidenceAndConfirmation(t *testing.T) {
	encode := func(v any) string { b, e := json.Marshal(v); require.NoError(t, e); return string(b) }
	for _, mutate := range []func(map[string]any){func(m map[string]any) { m["owner"] = "fake" }, func(m map[string]any) { m["explicit_confirm"] = false }, func(m map[string]any) { m["cases"] = nil }, func(m map[string]any) { m["evidence"].([]any)[0].(map[string]any)["quote"] = "injected" }, func(m map[string]any) { m["evidence"].([]any)[0].(map[string]any)["extraction_run_id"] = nil }, func(m map[string]any) { m["cases"].([]any)[0].(map[string]any)["relevant_evidence_ids"] = nil }} {
		body := evaluationDatasetBody()
		mutate(body)
		s := &evaluationHTTPDouble{}
		require.Equal(t, 422, evaluationHTTP(t, s, "POST", "/datasets", encode(body)).Code)
		require.Zero(t, s.calls)
	}
	s := &evaluationHTTPDouble{}
	require.Equal(t, 201, evaluationHTTP(t, s, "POST", "/datasets", encode(evaluationDatasetBody())).Code)
	for _, body := range []string{`null`, `{"title":"a","title":"b"}`, `{"title":"\ud800"}`} {
		require.Equal(t, 422, evaluationHTTP(t, &evaluationHTTPDouble{}, "POST", "/datasets", body).Code)
	}
}
func TestCareerEvaluationHTTPObservationNullableLatencyButRequiredFields(t *testing.T) {
	encode := func(v any) string { b, e := json.Marshal(v); require.NoError(t, e); return string(b) }
	s := &evaluationHTTPDouble{}
	require.Equal(t, 201, evaluationHTTP(t, s, "POST", "/datasets/id/observations", encode(evaluationObservationBody())).Code)
	require.Nil(t, s.observation.Cases[0].ReportedLatencyMS)
	require.Equal(t, []string{"b", "a"}, s.observation.Cases[0].RetrievedEvidenceIDs)
	for _, mutate := range []func(map[string]any){func(m map[string]any) { delete(m["cases"].([]any)[0].(map[string]any), "reported_latency_ms") }, func(m map[string]any) { m["cases"].([]any)[0].(map[string]any)["answer"] = nil }, func(m map[string]any) { m["cases"].([]any)[0].(map[string]any)["citations"] = nil }, func(m map[string]any) { m["report"] = map[string]any{} }, func(m map[string]any) { m["origin"] = "native" }, func(m map[string]any) {
		m["cases"].([]any)[0].(map[string]any)["citations"] = []any{map[string]any{"answer_start": 0, "answer_end": 1, "evidence_id": "e", "support": "supported", "verified": true}}
	}} {
		body := evaluationObservationBody()
		mutate(body)
		s := &evaluationHTTPDouble{}
		require.Equal(t, 422, evaluationHTTP(t, s, "POST", "/datasets/id/observations", encode(body)).Code)
		require.Zero(t, s.calls)
	}
}

func TestCareerEvaluationHTTPObservationAcceptsOnlyReferenceIdentity(t *testing.T) {
	const path = "/datasets/id/observations"
	for _, ref := range []any{
		nil,
		map[string]any{"run_id": "run"},
		map[string]any{"run_id": "run", "arm": "native", "payload_digest": "client-supplied"},
	} {
		s := &evaluationHTTPDouble{}
		body := evaluationObservationBody()
		body["retrieval_ref"] = ref
		raw, _ := json.Marshal(body)
		require.Equal(t, 422, evaluationHTTP(t, s, "POST", path, string(raw)).Code)
		require.Zero(t, s.calls)
	}
	s := &evaluationHTTPDouble{}
	body := evaluationObservationBody()
	body["retrieval_ref"] = map[string]any{"run_id": "3bf855e3-697f-4136-a3ec-31dfe2f2362b", "arm": "native"}
	raw, _ := json.Marshal(body)
	require.Equal(t, 201, evaluationHTTP(t, s, "POST", path, string(raw)).Code)
	require.Equal(t, "native", s.observation.RetrievalRef.Arm)
}
func TestCareerEvaluationHTTPPagingAndBoundedBody(t *testing.T) {
	s := &evaluationHTTPDouble{}
	out := evaluationHTTP(t, s, "GET", "/datasets?limit=10&offset=0", "")
	require.Equal(t, 200, out.Code)
	require.JSONEq(t, `{"success":true,"data":{"items":[],"total":0,"limit":10,"offset":0}}`, out.Body.String())
	for _, q := range []string{"owner=x", "limit=1&limit=2", "offset=-1"} {
		require.Equal(t, 422, evaluationHTTP(t, s, "GET", "/datasets?"+q, "").Code)
	}
	for _, q := range []string{"revision=0", "revision=01", "revision=101"} {
		require.Equal(t, 422, evaluationHTTP(t, s, "GET", "/datasets/id?"+q, "").Code)
	}
	require.Equal(t, 413, evaluationHTTP(t, s, "POST", "/datasets", `{"title":"`+strings.Repeat("x", types.CareerEvaluationMaxRequestBytes)+`"}`).Code)
}

func TestCareerEvaluationHTTPMemorySourceShape(t *testing.T) {
	encode := func(v any) string { b, e := json.Marshal(v); require.NoError(t, e); return string(b) }
	memoryBody := func() map[string]any {
		body := evaluationDatasetBody()
		body["evidence"] = []any{map[string]any{"id": "e", "source_kind": "memory", "memory_ref": map[string]any{"memory_id": "m", "revision": 2}}}
		return body
	}
	service := &evaluationHTTPDouble{}
	require.Equal(t, 201, evaluationHTTP(t, service, "POST", "/datasets", encode(memoryBody())).Code)
	require.Equal(t, 1, service.calls)
	for _, field := range []string{"document_kind", "document_id", "version_id", "start", "end", "extraction_run_id", "basis", "memory_basis", "quote", "quote_sha256", "owner"} {
		t.Run(field, func(t *testing.T) {
			body := memoryBody()
			body["evidence"].([]any)[0].(map[string]any)[field] = 0
			service := &evaluationHTTPDouble{}
			require.Equal(t, 422, evaluationHTTP(t, service, "POST", "/datasets", encode(body)).Code)
			require.Zero(t, service.calls)
		})
	}
	for _, mutate := range []func(map[string]any){
		func(e map[string]any) { delete(e, "memory_ref") },
		func(e map[string]any) { e["memory_ref"] = nil },
		func(e map[string]any) { e["source_kind"] = nil },
		func(e map[string]any) { e["source_kind"] = "" },
		func(e map[string]any) { e["source_kind"] = "Memory" },
		func(e map[string]any) { delete(e, "source_kind") },
		func(e map[string]any) { e["memory_ref"].(map[string]any)["revision"] = nil },
		func(e map[string]any) { delete(e["memory_ref"].(map[string]any), "revision") },
		func(e map[string]any) { e["memory_ref"].(map[string]any)["content_sha256"] = "forged" },
	} {
		body := memoryBody()
		mutate(body["evidence"].([]any)[0].(map[string]any))
		service := &evaluationHTTPDouble{}
		require.Equal(t, 422, evaluationHTTP(t, service, "POST", "/datasets", encode(body)).Code)
		require.Zero(t, service.calls)
	}
	legacy := evaluationDatasetBody()
	legacy["evidence"].([]any)[0].(map[string]any)["source_kind"] = "document"
	require.Equal(t, 201, evaluationHTTP(t, &evaluationHTTPDouble{}, "POST", "/datasets", encode(legacy)).Code)
	legacy["evidence"].([]any)[0].(map[string]any)["memory_ref"] = map[string]any{"memory_id": "m", "revision": 2}
	require.Equal(t, 422, evaluationHTTP(t, &evaluationHTTPDouble{}, "POST", "/datasets", encode(legacy)).Code)
}
