package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type structureServiceDouble struct {
	calls  int
	err    error
	review types.CareerStructureReviewWrite
}

func (s *structureServiceDouble) Diagnose(context.Context, string, string, types.CareerResumeDiagnosisWrite) (*types.CareerResumeDiagnosis, error) {
	s.calls++
	return &types.CareerResumeDiagnosis{}, s.err
}

func (s *structureServiceDouble) Generate(context.Context, string, string, string, types.CareerStructureCreateWrite) (*types.CareerStructure, error) {
	s.calls++
	return &types.CareerStructure{}, s.err
}
func (s *structureServiceDouble) Get(context.Context, string, int) (*types.CareerStructure, error) {
	s.calls++
	return &types.CareerStructure{}, s.err
}
func (s *structureServiceDouble) List(context.Context, string, string, string, int, int) ([]*types.CareerStructureSummary, int64, error) {
	s.calls++
	return []*types.CareerStructureSummary{}, 0, s.err
}
func (s *structureServiceDouble) Review(_ context.Context, _ string, v types.CareerStructureReviewWrite) (*types.CareerStructure, error) {
	s.calls++
	s.review = v
	return &types.CareerStructure{}, s.err
}
func (s *structureServiceDouble) Revisions(context.Context, string, int, int) ([]*types.CareerStructureRevisionSummary, int64, error) {
	s.calls++
	return []*types.CareerStructureRevisionSummary{}, 0, s.err
}
func structureHTTP(t *testing.T, s *structureServiceDouble, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h := NewCareerStructureHandler(s)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) { c.Header("Vary", "Origin") })
	r.PUT("/structures/:structure_id", h.Review)
	r.GET("/structures/:structure_id", h.Get)
	r.GET("/structures/:structure_id/revisions", h.Revisions)
	r.POST("/resumes/:id/versions/:version_id/structures", h.GenerateResume)
	r.POST("/resumes/:id/versions/:version_id/diagnosis", h.DiagnoseResume)
	r.POST("/jobs/:id/versions/:version_id/structures", h.GenerateJob)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
	require.Contains(t, strings.Join(w.Header().Values("Vary"), ","), "Origin")
	return w
}
func TestCareerStructureStrictReviewJSON(t *testing.T) {
	id := uuid.NewString()
	claim := `{"id":"` + id + `","group_id":"` + id + `","kind":"skill","field":"skill_name","value":"合成😀�","status":"proposed","evidence":[{"start":0,"end":2}]}`
	valid := `{"expected_revision":1,"claims":[` + claim + `]}`
	tests := []struct{ name, body string }{
		{"missing claims", `{"expected_revision":1}`}, {"null claims", `{"expected_revision":1,"claims":null}`}, {"null revision", `{"expected_revision":null,"claims":[]}`},
		{"case alias revision", `{"expected_revision":1,"EXPECTED_REVISION":2,"claims":[]}`},
		{"case alias claim", strings.Replace(valid, `"kind":"skill"`, `"kind":"skill","Kind":"project"`, 1)},
		{"case alias range", strings.Replace(valid, `"start":0`, `"start":0,"START":1`, 1)},
		{"unicode folded alias", strings.Replace(valid, `"status":"proposed"`, `"status":"proposed","ſtatus":"confirmed"`, 1)},
		{"duplicate revision", `{"expected_revision":1,"expected_revision":2,"claims":[]}`}, {"duplicate escaped key", `{"expected_revision":1,"claims":[],"clai\u006ds":[]}`},
		{"unknown authority", strings.Replace(valid, `"status":"proposed"`, `"status":"proposed","origin":"source_literal"`, 1)},
		{"missing start", strings.Replace(valid, `"start":0,`, "", 1)}, {"null start", strings.Replace(valid, `"start":0`, `"start":null`, 1)},
		{"fractional offset", strings.Replace(valid, `"start":0`, `"start":0.2`, 1)}, {"null evidence", strings.Replace(valid, `[{"start":0,"end":2}]`, `null`, 1)},
		{"null claim", `{"expected_revision":1,"claims":[null]}`}, {"null value", strings.Replace(valid, `"合成😀�"`, `null`, 1)},
		{"lone high surrogate", strings.Replace(valid, `"合成😀�"`, `"\ud800"`, 1)}, {"lone low surrogate", strings.Replace(valid, `"合成😀�"`, `"\udc00"`, 1)},
		{"invalid pair", strings.Replace(valid, `"合成😀�"`, `"\ud800\u0061"`, 1)}, {"raw invalid utf8", strings.Replace(valid, "合成😀�", string([]byte{0xff}), 1)},
		{"trailing object", valid + ` {}`}, {"nonobject", `[]`}, {"nested duplicate", strings.Replace(valid, `"start":0`, `"start":0,"start":1`, 1)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := &structureServiceDouble{}
			w := structureHTTP(t, s, "PUT", "/structures/"+id, tc.body)
			require.Equal(t, 422, w.Code, w.Body.String())
			require.Zero(t, s.calls)
			require.NotContains(t, w.Body.String(), "合成")
		})
	}
	for _, body := range []string{valid, strings.Replace(valid, `"合成😀�"`, `"\ud83d\ude00\ufffd"`, 1), `{"expected_revision":1,"claims":[]}`} {
		s := &structureServiceDouble{}
		w := structureHTTP(t, s, "PUT", "/structures/"+id, body)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.Equal(t, 1, s.calls)
		require.NotNil(t, s.review.Claims)
	}
	s := &structureServiceDouble{}
	w := structureHTTP(t, s, "PUT", "/structures/"+id, `{"expected_revision":1,"claims":[],"padding":"`+strings.Repeat("x", types.CareerStructureMaxSnapshotBytes)+`"}`)
	require.Equal(t, 413, w.Code)
	require.Zero(t, s.calls)
}

func TestCareerResumeDiagnosisStrictBody(t *testing.T) {
	id := uuid.NewString()
	path := "/resumes/" + id + "/versions/" + id + "/diagnosis"
	for _, body := range []string{`{}`, `{"extraction_run_id":null}`, `{"extraction_run_id":"` + id + `","review":null}`, `{"extraction_run_id":"` + id + `","review":{"structure_id":"` + id + `"}}`, `{"extraction_run_id":"` + id + `","owner":"other"}`, `{"extraction_run_id":"` + id + `","extraction_run_id":"` + id + `"}`, `{"extraction_run_id":"` + id + `","review":{"structure_id":"` + id + `","revision":1,"owner":"other"}}`} {
		s := &structureServiceDouble{}
		w := structureHTTP(t, s, "POST", path, body)
		require.Equal(t, 422, w.Code, w.Body.String())
		require.Zero(t, s.calls)
	}
	s := &structureServiceDouble{}
	w := structureHTTP(t, s, "POST", path, `{"extraction_run_id":"`+id+`","review":{"structure_id":"`+id+`","revision":1}}`)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Equal(t, 1, s.calls)
}
func TestCareerStructureStrictGenerateAndSafeErrors(t *testing.T) {
	id := uuid.NewString()
	job := "/jobs/" + id + "/versions/" + id + "/structures"
	resume := "/resumes/" + id + "/versions/" + id + "/structures"
	for _, tc := range []struct{ path, body string }{{job, `{"idempotency_key":"` + id + `","extraction_run_id":null}`}, {resume, `{"idempotency_key":"` + id + `"}`}, {job, `{"idempotency_key":null}`}, {job, `{"idempotency_key":"` + id + `","tenant_id":11}`}} {
		s := &structureServiceDouble{}
		w := structureHTTP(t, s, "POST", tc.path, tc.body)
		require.Equal(t, 422, w.Code)
		require.Zero(t, s.calls)
	}
	s := &structureServiceDouble{}
	require.Equal(t, 201, structureHTTP(t, s, "POST", job, `{"idempotency_key":"`+id+`"}`).Code)
	for _, tc := range []struct {
		err    error
		status int
	}{{types.ErrCareerStructureLimit, 422}, {types.ErrCareerConflict, 409}, {types.ErrCareerForbidden, 403}, {types.ErrCareerNotFound, 404}, {errors.New("PRIVATE SQL SOURCE QUOTE"), 503}} {
		s := &structureServiceDouble{err: tc.err}
		w := structureHTTP(t, s, "GET", "/structures/"+id, "")
		require.Equal(t, tc.status, w.Code)
		require.NotContains(t, w.Body.String(), "PRIVATE")
	}
	for _, query := range []string{"?revision=0", "?revision=-1", "?revision=1&revision=2", "?revision=x"} {
		s := &structureServiceDouble{}
		w := structureHTTP(t, s, "GET", "/structures/"+id+query, "")
		require.Equal(t, 422, w.Code)
		require.Zero(t, s.calls)
	}
}
func TestCareerStructureJSONUnicodeGuard(t *testing.T) {
	for _, raw := range []string{`{"x":"\ud83d\ude00"}`, `{"x":"\\ud800"}`, `{"x":"\""}`, `{"x":"�"}`} {
		require.True(t, structureUnicode([]byte(raw)), raw)
		require.True(t, json.Valid([]byte(raw)))
	}
	for _, raw := range []string{`{"x":"\ud800"}`, `{"x":"\udc00"}`, `{"x":"\ud800\ud800"}`} {
		require.False(t, structureUnicode([]byte(raw)), raw)
	}
	require.False(t, structureUniqueJSON([]byte(strings.Repeat("[", 34)+"0"+strings.Repeat("]", 34))))
}
