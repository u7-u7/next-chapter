package handler

import (
	"context"
	"errors"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"strings"
	"testing"
)

type diagnosisServiceDouble struct {
	calls int
	err   error
	patch types.CareerDiagnosisReviewWrite
}

func (s *diagnosisServiceDouble) Capabilities(context.Context) (*types.CareerDiagnosisCapabilities, error) {
	s.calls++
	return &types.CareerDiagnosisCapabilities{}, s.err
}
func (s *diagnosisServiceDouble) Create(context.Context, string, string, types.CareerDiagnosisCreateWrite) (*types.CareerDiagnosisReport, error) {
	s.calls++
	return &types.CareerDiagnosisReport{}, s.err
}
func (s *diagnosisServiceDouble) Get(context.Context, string) (*types.CareerDiagnosisReport, error) {
	s.calls++
	return &types.CareerDiagnosisReport{}, s.err
}
func (s *diagnosisServiceDouble) List(context.Context, string, string, int, int) ([]types.CareerDiagnosisReport, int64, error) {
	s.calls++
	return []types.CareerDiagnosisReport{}, 0, s.err
}
func (s *diagnosisServiceDouble) Issue(context.Context, string, string) (*types.CareerDiagnosisIntentView, error) {
	s.calls++
	return &types.CareerDiagnosisIntentView{}, s.err
}
func (s *diagnosisServiceDouble) Intent(context.Context, string) (*types.CareerDiagnosisIntentView, error) {
	s.calls++
	return &types.CareerDiagnosisIntentView{}, s.err
}
func (s *diagnosisServiceDouble) Confirm(context.Context, string, types.CareerDiagnosisConfirmWrite) (*types.CareerDiagnosisReport, error) {
	s.calls++
	return &types.CareerDiagnosisReport{}, s.err
}
func (s *diagnosisServiceDouble) Cancel(context.Context, string) (*types.CareerDiagnosisReport, error) {
	s.calls++
	return &types.CareerDiagnosisReport{}, s.err
}
func (s *diagnosisServiceDouble) Findings(context.Context, string, int, int) ([]types.CareerDiagnosisFinding, int64, error) {
	s.calls++
	return []types.CareerDiagnosisFinding{}, 0, s.err
}
func (s *diagnosisServiceDouble) GetReview(context.Context, string, int) (*types.CareerDiagnosisReview, error) {
	s.calls++
	return &types.CareerDiagnosisReview{}, s.err
}
func (s *diagnosisServiceDouble) Review(_ context.Context, _ string, v types.CareerDiagnosisReviewWrite) (*types.CareerDiagnosisReview, error) {
	s.calls++
	s.patch = v
	return &types.CareerDiagnosisReview{}, s.err
}
func diagnosisHTTP(s *diagnosisServiceDouble, method, path, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	h := NewCareerDiagnosisHandler(s)
	r.POST("/resumes/:id/versions/:version_id/model-diagnoses", h.Create)
	r.GET("/model-diagnoses/:report_id", h.Get)
	r.POST("/model-diagnoses/:report_id/calls/:call_id/intents", h.Issue)
	r.POST("/diagnosis-intents/:intent_id/confirm", h.Confirm)
	r.POST("/model-diagnoses/:report_id/cancel", h.Cancel)
	r.PUT("/model-diagnoses/:report_id/review", h.Review)
	r.GET("/model-diagnoses/:report_id/review", h.GetReview)
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest(method, path, strings.NewReader(body)))
	return out
}
func TestCareerDiagnosisHTTPStrictSourceAndApproval(t *testing.T) {
	for _, body := range []string{`null`, `{}`, `{"extraction_run_id":null,"model_id":"m","idempotency_key":"k"}`, `{"extraction_run_id":"r","model_id":"m","idempotency_key":"k","owner":"other"}`, `{"extraction_run_id":"r","model_id":"m","idempotency_key":"k","review":null}`, `{"extraction_run_id":"r","model_id":"m","idempotency_key":"k","review":{"structure_id":"s","revision":1,"raw_text":"forged"}}`, `{"extraction_run_id":"r","model_id":"m","model_id":"other","idempotency_key":"k"}`} {
		s := &diagnosisServiceDouble{}
		out := diagnosisHTTP(s, "POST", "/resumes/r/versions/v/model-diagnoses", body)
		require.Equal(t, 422, out.Code, out.Body.String())
		require.Zero(t, s.calls)
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	}
	for _, body := range []string{`{}`, `{"approved":false,"idempotency_key":"k"}`, `{"approved":null,"idempotency_key":"k"}`, `{"approved":true,"approved":false,"idempotency_key":"k"}`, `{"approved":true,"idempotency_key":"k","messages":[]}`} {
		s := &diagnosisServiceDouble{}
		out := diagnosisHTTP(s, "POST", "/diagnosis-intents/i/confirm", body)
		require.Equal(t, 422, out.Code, out.Body.String())
		require.Zero(t, s.calls)
	}
	s := &diagnosisServiceDouble{}
	require.Equal(t, 200, diagnosisHTTP(s, "POST", "/diagnosis-intents/i/confirm", `{"approved":true,"idempotency_key":"k"}`).Code)
	require.Equal(t, 1, s.calls)
}
func TestCareerDiagnosisHTTPReviewPatchAndSafeErrors(t *testing.T) {
	for _, body := range []string{`{"expected_review_revision":0,"decisions":null}`, `{"expected_review_revision":0,"decisions":[{"finding_id":"f","status":null}]}`, `{"expected_review_revision":0,"decisions":[{"finding_id":"f","status":"accepted","suggestion":"replace"}]}`, `{"expected_review_revision":0,"decisions":[{"finding_id":"f","status":"accepted","status":"dismissed"}]}`} {
		s := &diagnosisServiceDouble{}
		out := diagnosisHTTP(s, "PUT", "/model-diagnoses/r/review", body)
		require.Equal(t, 422, out.Code, out.Body.String())
		require.Zero(t, s.calls)
	}
	s := &diagnosisServiceDouble{}
	out := diagnosisHTTP(s, "PUT", "/model-diagnoses/r/review", `{"expected_review_revision":0,"decisions":[{"finding_id":"f","status":"pending"}]}`)
	require.Equal(t, 200, out.Code)
	require.Len(t, s.patch.Decisions, 1)
	require.Equal(t, "pending", s.patch.Decisions[0].Status)
	for _, tc := range []struct {
		err    error
		status int
	}{{types.ErrCareerDiagnosisUnavailable, 503}, {types.ErrCareerDiagnosisLimit, 422}, {types.ErrCareerNotFound, 404}, {types.ErrCareerConflict, 409}, {errors.New("secret provider body and key"), 503}} {
		out := diagnosisHTTP(&diagnosisServiceDouble{err: tc.err}, "GET", "/model-diagnoses/r", "")
		require.Equal(t, tc.status, out.Code, out.Body.String())
		require.NotContains(t, out.Body.String(), "secret provider")
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	}
}
func TestCareerDiagnosisHTTPNoAlternativePayloadInPrepareOrCancel(t *testing.T) {
	for _, path := range []string{"/model-diagnoses/r/calls/c/intents", "/model-diagnoses/r/cancel"} {
		s := &diagnosisServiceDouble{}
		require.Equal(t, 422, diagnosisHTTP(s, "POST", path, `{"owner":"other","approved":true}`).Code)
		require.Zero(t, s.calls)
		require.Equal(t, 422, diagnosisHTTP(s, "POST", path, `null`).Code)
		require.Zero(t, s.calls)
		require.Contains(t, []int{200, 201}, diagnosisHTTP(s, "POST", path, `{}`).Code)
		require.Equal(t, 1, s.calls)
	}
	for _, q := range []string{"?revision=0", "?revision=-1", "?revision=1&revision=2", "?revision="} {
		s := &diagnosisServiceDouble{}
		require.Equal(t, 422, diagnosisHTTP(s, "GET", "/model-diagnoses/r/review"+q, "").Code)
		require.Zero(t, s.calls)
	}
}
