package handler

import (
	"context"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"strings"
	"testing"
)

type matchServiceDouble struct {
	calls int
	err   error
}

func (s *matchServiceDouble) Create(context.Context, types.CareerMatchCreateWrite) (*types.CareerMatchReport, error) {
	s.calls++
	return &types.CareerMatchReport{}, s.err
}
func (s *matchServiceDouble) Get(context.Context, string, int) (*types.CareerMatchReport, error) {
	s.calls++
	return &types.CareerMatchReport{}, s.err
}
func (s *matchServiceDouble) List(context.Context, int, int) ([]*types.CareerMatchSummary, int64, error) {
	s.calls++
	return []*types.CareerMatchSummary{}, 0, s.err
}
func (s *matchServiceDouble) Review(context.Context, string, types.CareerMatchReviewWrite) (*types.CareerMatchReport, error) {
	s.calls++
	return &types.CareerMatchReport{}, s.err
}
func (s *matchServiceDouble) Revisions(context.Context, string, int, int) ([]*types.CareerMatchRevisionSummary, int64, error) {
	s.calls++
	return []*types.CareerMatchRevisionSummary{}, 0, s.err
}
func (s *matchServiceDouble) Delete(context.Context, string, int) error { s.calls++; return s.err }
func matchHTTP(t *testing.T, s *matchServiceDouble, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h := NewCareerMatchHandler(s)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.POST("/matches", h.Create)
	r.GET("/matches", h.List)
	r.GET("/matches/:match_id", h.Get)
	r.PUT("/matches/:match_id", h.Review)
	r.GET("/matches/:match_id/revisions", h.Revisions)
	r.DELETE("/matches/:match_id", h.Delete)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
	return w
}
func TestCareerMatchHTTPRejectsAuthorityAndMalformedInputs(t *testing.T) {
	id := uuid.NewString()
	valid := `{"expected_revision":1,"assessments":[{"requirement_id":"` + id + `","weight":1,"status":"unknown","evidence_claim_ids":[],"reason":""}]}`
	for _, body := range []string{`{}`, `null`, strings.Replace(valid, `"weight":1`, `"weight":1,"score":100`, 1), strings.Replace(valid, `"weight":1`, `"weight":1,"Weight":5`, 1), strings.Replace(valid, `"weight":1`, `"weight":1,"weight":5`, 1), strings.Replace(valid, `"reason":""`, `"reason":"\ud800"`, 1), strings.Replace(valid, `"reason":""`, `"reason":null`, 1), strings.Replace(valid, `"evidence_claim_ids":[]`, `"evidence_claim_ids":[null]`, 1), strings.Replace(valid, `"evidence_claim_ids":[]`, `"evidence_claim_ids":null`, 1), strings.Replace(valid, `"status":"unknown"`, `"status":"unknown","ſtatus":"supported"`, 1), valid + `{}`} {
		s := &matchServiceDouble{}
		w := matchHTTP(t, s, "PUT", "/matches/"+id, body)
		require.Equal(t, 422, w.Code, w.Body.String())
		require.Zero(t, s.calls)
	}
	s := &matchServiceDouble{}
	require.Equal(t, 200, matchHTTP(t, s, "PUT", "/matches/"+id, valid).Code)
	require.Equal(t, 1, s.calls)
}
func TestCareerMatchHTTPCreateQueriesAndErrors(t *testing.T) {
	id := uuid.NewString()
	body := `{"resume_structure_id":"` + id + `","resume_revision":1,"job_structure_id":"` + uuid.NewString() + `","job_revision":2,"idempotency_key":"` + uuid.NewString() + `"}`
	s := &matchServiceDouble{}
	require.Equal(t, 201, matchHTTP(t, s, "POST", "/matches", body).Code)
	for _, bad := range []string{strings.Replace(body, `"resume_revision":1`, `"resume_revision":null`, 1), strings.Replace(body, `"resume_revision":1`, `"resume_revision":1,"owner_id":"mallory"`, 1), strings.Replace(body, `"job_revision":2`, `"job_revision":2,"basis":{}`, 1)} {
		s := &matchServiceDouble{}
		require.Equal(t, 422, matchHTTP(t, s, "POST", "/matches", bad).Code)
		require.Zero(t, s.calls)
	}
	for _, path := range []string{"/matches/" + id + "?revision=0", "/matches/" + id + "?revision=1&revision=2", "/matches?limit=abc"} {
		s := &matchServiceDouble{}
		w := matchHTTP(t, s, "GET", path, "")
		require.True(t, w.Code >= 400)
		require.Zero(t, s.calls)
	}
	for _, path := range []string{"/matches/" + id, "/matches/" + id + "?expected_revision=0"} {
		s := &matchServiceDouble{}
		require.Equal(t, 422, matchHTTP(t, s, "DELETE", path, "").Code)
		require.Zero(t, s.calls)
	}
	for _, tc := range []struct {
		err    error
		status int
	}{{types.ErrCareerConflict, 409}, {types.ErrCareerNotFound, 404}, {types.ErrCareerForbidden, 403}, {types.ErrCareerMatchInvalid, 422}, {types.ErrCareerMatchLimit, 422}} {
		s := &matchServiceDouble{err: tc.err}
		require.Equal(t, tc.status, matchHTTP(t, s, "GET", "/matches/"+id, "").Code)
	}
}
func TestCareerMatchHTTPBodyLimit(t *testing.T) {
	s := &matchServiceDouble{}
	w := matchHTTP(t, s, "PUT", "/matches/"+uuid.NewString(), strings.Repeat("x", types.CareerMatchMaxSnapshotBytes+1))
	require.Equal(t, 413, w.Code)
	require.Zero(t, s.calls)
}
