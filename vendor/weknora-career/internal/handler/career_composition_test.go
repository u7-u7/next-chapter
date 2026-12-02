package handler

import (
	"context"
	"errors"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"strings"
	"testing"
)

type compositionServiceDouble struct {
	calls int
	err   error
}

func (s *compositionServiceDouble) Create(context.Context, types.CareerCompositionCreateWrite) (*types.CareerComposition, error) {
	s.calls++
	return &types.CareerComposition{}, s.err
}
func (s *compositionServiceDouble) Get(context.Context, string, int) (*types.CareerComposition, error) {
	s.calls++
	return &types.CareerComposition{}, s.err
}
func (s *compositionServiceDouble) List(context.Context, int, int) ([]*types.CareerCompositionSummary, int64, error) {
	s.calls++
	return []*types.CareerCompositionSummary{}, 0, s.err
}
func (s *compositionServiceDouble) Revisions(context.Context, string, int, int) ([]*types.CareerCompositionRevisionSummary, int64, error) {
	s.calls++
	return []*types.CareerCompositionRevisionSummary{}, 0, s.err
}
func (s *compositionServiceDouble) Delete(context.Context, string, int) error {
	s.calls++
	return s.err
}
func compositionHTTP(t *testing.T, s *compositionServiceDouble, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h := NewCareerCompositionHandler(s)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.POST("/resume-compositions", h.Create)
	r.PUT("/resume-compositions/:composition_id", h.Review)
	r.GET("/resume-compositions", h.List)
	r.GET("/resume-compositions/:composition_id", h.Get)
	r.GET("/resume-compositions/:composition_id/revisions", h.Revisions)
	r.DELETE("/resume-compositions/:composition_id", h.Delete)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
	return w
}
func TestCareerCompositionHTTPCreateQueriesAndErrors(t *testing.T) {
	id := uuid.NewString()
	body := `{"resume_structure_id":"` + id + `","resume_revision":1,"job_structure_id":"` + uuid.NewString() + `","job_revision":2,"idempotency_key":"` + uuid.NewString() + `"}`
	s := &compositionServiceDouble{}
	require.Equal(t, 201, compositionHTTP(t, s, "POST", "/resume-compositions", body).Code)
	for _, bad := range []string{strings.Replace(body, `"resume_revision":1`, `"resume_revision":null`, 1), strings.Replace(body, `"resume_revision":1`, `"resume_revision":1,"owner_id":"mallory"`, 1), strings.Replace(body, `"job_revision":2`, `"job_revision":2,"basis":{}`, 1)} {
		s := &compositionServiceDouble{}
		require.Equal(t, 422, compositionHTTP(t, s, "POST", "/resume-compositions", bad).Code)
		require.Zero(t, s.calls)
	}
	for _, path := range []string{"/resume-compositions/" + id + "?revision=0", "/resume-compositions/" + id + "?revision=1&revision=2", "/resume-compositions?limit=abc"} {
		s := &compositionServiceDouble{}
		w := compositionHTTP(t, s, "GET", path, "")
		require.True(t, w.Code >= 400)
		require.Zero(t, s.calls)
	}
	for _, path := range []string{"/resume-compositions/" + id, "/resume-compositions/" + id + "?expected_revision=0"} {
		s := &compositionServiceDouble{}
		require.Equal(t, 422, compositionHTTP(t, s, "DELETE", path, "").Code)
		require.Zero(t, s.calls)
	}
	for _, tc := range []struct {
		err    error
		status int
	}{{types.ErrCareerConflict, 409}, {types.ErrCareerNotFound, 404}, {types.ErrCareerForbidden, 403}, {types.ErrCareerCompositionInvalid, 422}, {types.ErrCareerCompositionLimit, 422}} {
		s := &compositionServiceDouble{err: tc.err}
		require.Equal(t, tc.status, compositionHTTP(t, s, "GET", "/resume-compositions/"+id, "").Code)
	}
}
func TestCareerCompositionHTTPBodyLimit(t *testing.T) {
	s := &compositionServiceDouble{}
	w := compositionHTTP(t, s, "POST", "/resume-compositions", strings.Repeat("x", 65537))
	require.Equal(t, 413, w.Code)
	require.Zero(t, s.calls)
}

func TestCareerCompositionHTTPStrictBaselineOnly(t *testing.T) {
	valid := `{"resume_structure_id":"` + uuid.NewString() + `","resume_revision":1,"job_structure_id":"` + uuid.NewString() + `","job_revision":1,"idempotency_key":"` + uuid.NewString() + `"}`
	for _, body := range []string{`{}`, `null`, valid + `{}`, strings.Replace(valid, `"resume_revision":1`, `"resume_revision":1,"resume_revision":2`, 1), strings.Replace(valid, `"resume_revision":1`, `"resume_revision":1,"Resume_revision":2`, 1), strings.Replace(valid, `"resume_revision":1`, `"resume_revision":1,"proposal":{}`, 1), strings.Replace(valid, `"resume_revision":1`, `"resume_revision":1,"generation_available":true`, 1)} {
		s := &compositionServiceDouble{}
		w := compositionHTTP(t, s, "POST", "/resume-compositions", body)
		require.Equal(t, 422, w.Code, w.Body.String())
		require.Zero(t, s.calls)
	}
}

func TestCareerCompositionHTTPDoesNotEchoRepositoryFailure(t *testing.T) {
	s := &compositionServiceDouble{err: errors.New("PRIVATE_RESUME_SQL_SENTINEL")}
	w := compositionHTTP(t, s, "GET", "/resume-compositions/"+uuid.NewString(), "")
	require.Equal(t, 503, w.Code)
	require.NotContains(t, w.Body.String(), "PRIVATE_RESUME_SQL_SENTINEL")
}

func (s *compositionServiceDouble) Review(context.Context, string, types.CareerCompositionReviewWrite) (*types.CareerComposition, error) {
	s.calls++
	return &types.CareerComposition{}, s.err
}
func TestCareerCompositionHTTPExplicitBoundaryShape(t *testing.T) {
	body := `{"expected_revision":1,"blocks":[{"id":"` + uuid.NewString() + `","group_ids":["` + uuid.NewString() + `"],"confirmed":false,"movable":false}]}`
	path := "/resume-compositions/" + uuid.NewString()
	s := &compositionServiceDouble{}
	require.Equal(t, 200, compositionHTTP(t, s, "PUT", path, body).Code)
	require.Equal(t, 1, s.calls)
	for _, bad := range []string{`{}`, `null`, body + `{}`, strings.Replace(body, `"expected_revision":1`, `"expected_revision":null`, 1), strings.Replace(body, `"blocks":`, `"owner_id":"mallory","blocks":`, 1), strings.Replace(body, `"blocks":`, `"resume_basis":{},"blocks":`, 1), strings.Replace(body, `"confirmed":false,`, ``, 1), strings.Replace(body, `"movable":false`, `"movable":null`, 1), strings.Replace(body, `"movable":false`, `"movable":false,"Movable":true`, 1), strings.Replace(body, `"movable":false`, `"movable":false,"proposal":{}`, 1), strings.Replace(body, `"confirmed":false`, `"confirmed":false,"confirmed":true`, 1)} {
		s := &compositionServiceDouble{}
		w := compositionHTTP(t, s, "PUT", path, bad)
		require.Equal(t, 422, w.Code, w.Body.String())
		require.Zero(t, s.calls)
	}
	for _, bad := range []string{`{"expected_revision":1,"blocks":[]}`, `{"expected_revision":1,"blocks":[null]}`, `{"expected_revision":1,"blocks":[{"id":"x","group_ids":[null],"confirmed":false,"movable":false}]}`} {
		s := &compositionServiceDouble{}
		require.Equal(t, 422, compositionHTTP(t, s, "PUT", path, bad).Code)
		require.Zero(t, s.calls)
	}
}
