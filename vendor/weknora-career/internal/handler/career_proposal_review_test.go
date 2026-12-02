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

type proposalReviewServiceDouble struct {
	calls int
	err   error
}

func (s *proposalReviewServiceDouble) Review(context.Context, string, int, ...string) (*types.CareerProposalReviewView, error) {
	s.calls++
	return &types.CareerProposalReviewView{}, s.err
}
func (s *proposalReviewServiceDouble) SaveReview(context.Context, string, types.CareerProposalReviewWrite) (*types.CareerProposalReviewView, error) {
	s.calls++
	return &types.CareerProposalReviewView{}, s.err
}
func (s *proposalReviewServiceDouble) Approve(context.Context, string, types.CareerProposalApproveWrite) (*types.CareerApprovedComposition, error) {
	s.calls++
	return &types.CareerApprovedComposition{}, s.err
}
func (s *proposalReviewServiceDouble) Approved(context.Context, string, ...string) (*types.CareerApprovedComposition, error) {
	s.calls++
	return &types.CareerApprovedComposition{}, s.err
}
func (s *proposalReviewServiceDouble) ListApproved(context.Context, string, int, int, ...string) ([]*types.CareerApprovedComposition, int64, error) {
	s.calls++
	return []*types.CareerApprovedComposition{}, 0, s.err
}
func proposalReviewHTTP(t *testing.T, s *proposalReviewServiceDouble, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h := NewCareerProposalReviewHandler(s)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.GET("/composition-generations/:run_id/review", h.Review)
	r.PUT("/composition-generations/:run_id/review", h.SaveReview)
	r.POST("/composition-generations/:run_id/approved-versions", h.Approve)
	r.GET("/approved-versions/:approved_id", h.Approved)
	r.GET("/resume-compositions/:composition_id/approved-versions", h.ListApproved)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
	return w
}
func TestCareerProposalReviewHTTPStrictWrites(t *testing.T) {
	path := "/composition-generations/" + uuid.NewString() + "/review"
	body := `{"expected_review_revision":0,"decisions":[{"block_id":"` + uuid.NewString() + `","status":"accepted"}]}`
	s := &proposalReviewServiceDouble{}
	require.Equal(t, 200, proposalReviewHTTP(t, s, "PUT", path, body).Code)
	require.Equal(t, 1, s.calls)
	for _, bad := range []string{`{}`, `null`, body + `{}`, strings.Replace(body, `"expected_review_revision":0`, `"expected_review_revision":null`, 1), strings.Replace(body, `"expected_review_revision":0`, `"expected_review_revision":0,"owner":"mallory"`, 1), strings.Replace(body, `"status":"accepted"`, `"status":null`, 1), strings.Replace(body, `"status":"accepted"`, `"status":"accepted","text":"forged"`, 1), strings.Replace(body, `"status":"accepted"`, `"status":"accepted","status":"rejected"`, 1), strings.Replace(body, `"decisions":[`, `"decisions":null,"other":[`, 1)} {
		s := &proposalReviewServiceDouble{}
		w := proposalReviewHTTP(t, s, "PUT", path, bad)
		require.GreaterOrEqual(t, w.Code, 400, bad)
		require.Zero(t, s.calls, bad)
	}
	approvePath := strings.TrimSuffix(path, "review") + "approved-versions"
	approve := `{"review_revision":1,"explicit_confirm":true,"idempotency_key":"` + uuid.NewString() + `"}`
	s = &proposalReviewServiceDouble{}
	require.Equal(t, 201, proposalReviewHTTP(t, s, "POST", approvePath, approve).Code)
	for _, bad := range []string{strings.Replace(approve, `"explicit_confirm":true,`, "", 1), strings.Replace(approve, `"explicit_confirm":true`, `"explicit_confirm":null`, 1), strings.Replace(approve, `"review_revision":1`, `"review_revision":1,"order":[]`, 1), strings.Replace(approve, `"review_revision":1`, `"review_revision":1,"review_revision":2`, 1)} {
		s := &proposalReviewServiceDouble{}
		require.GreaterOrEqual(t, proposalReviewHTTP(t, s, "POST", approvePath, bad).Code, 400)
		require.Zero(t, s.calls)
	}
}
func TestCareerProposalReviewHTTPQueriesAndErrors(t *testing.T) {
	id := uuid.NewString()
	base := "/composition-generations/" + id + "/review"
	for _, path := range []string{base + "?revision=0", base + "?revision=51", base + "?revision=1&revision=2", base + "?owner=mallory", "/approved-versions/" + id + "?order=x", "/resume-compositions/" + id + "/approved-versions?limit=x"} {
		s := &proposalReviewServiceDouble{}
		require.GreaterOrEqual(t, proposalReviewHTTP(t, s, "GET", path, "").Code, 400)
		require.Zero(t, s.calls)
	}
	for _, path := range []string{base, base + "?revision=1", "/approved-versions/" + id, "/resume-compositions/" + id + "/approved-versions?limit=10&offset=0"} {
		s := &proposalReviewServiceDouble{}
		require.Equal(t, 200, proposalReviewHTTP(t, s, "GET", path, "").Code)
		require.Equal(t, 1, s.calls)
	}
	for _, tc := range []struct {
		err    error
		status int
	}{{types.ErrCareerConflict, 409}, {types.ErrCareerNotFound, 404}, {types.ErrCareerForbidden, 403}, {types.ErrCareerCompositionInvalid, 422}, {types.ErrCareerCompositionLimit, 422}} {
		s := &proposalReviewServiceDouble{err: tc.err}
		require.Equal(t, tc.status, proposalReviewHTTP(t, s, "GET", base, "").Code)
	}
}

func TestCareerProposalReviewHTTPMalformedQuery(t *testing.T) {
	for _, query := range []string{"revision=%ZZ", "revision=1;owner=other", "owner=%ZZ"} {
		s := &proposalReviewServiceDouble{}
		w := proposalReviewHTTP(t, s, "GET", "/composition-generations/"+uuid.NewString()+"/review?"+query, "")
		require.Equal(t, 422, w.Code)
		require.Zero(t, s.calls)
	}
}
