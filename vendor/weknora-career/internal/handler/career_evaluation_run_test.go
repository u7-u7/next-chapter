package handler

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type evaluationRunHTTPDouble struct {
	interfaces.CareerEvaluationRunService
	calls int
}

func (s *evaluationRunHTTPDouble) Capabilities(context.Context) (*types.CareerEvaluationRunCapabilities, error) {
	s.calls++
	return &types.CareerEvaluationRunCapabilities{}, nil
}
func (s *evaluationRunHTTPDouble) Issue(context.Context, string, types.CareerEvaluationRunIssueWrite) (*types.CareerEvaluationRun, error) {
	s.calls++
	return &types.CareerEvaluationRun{}, nil
}
func (s *evaluationRunHTTPDouble) Get(context.Context, string) (*types.CareerEvaluationRun, error) {
	s.calls++
	return &types.CareerEvaluationRun{}, nil
}
func (s *evaluationRunHTTPDouble) Confirm(context.Context, string, types.CareerEvaluationRunConfirmWrite) (*types.CareerEvaluationRun, error) {
	s.calls++
	return &types.CareerEvaluationRun{}, nil
}
func (s *evaluationRunHTTPDouble) Cancel(context.Context, string) (*types.CareerEvaluationRun, error) {
	s.calls++
	return &types.CareerEvaluationRun{}, nil
}
func (s *evaluationRunHTTPDouble) List(context.Context, string, int, int) ([]types.CareerEvaluationRun, int64, error) {
	s.calls++
	return nil, 0, nil
}

func evaluationRunHTTP(t *testing.T, s *evaluationRunHTTPDouble, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	h := NewCareerEvaluationRunHandler(s)
	r.GET("/capabilities", h.Capabilities)
	r.POST("/datasets/:dataset_id/runs", h.Issue)
	r.GET("/datasets/:dataset_id/runs", h.List)
	r.GET("/runs/:run_id", h.Get)
	r.POST("/runs/:run_id/confirm", h.Confirm)
	r.POST("/runs/:run_id/cancel", h.Cancel)
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest(method, path, strings.NewReader(body)))
	require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	require.Equal(t, "nosniff", out.Header().Get("X-Content-Type-Options"))
	return out
}

func TestCareerEvaluationRunHTTPStrictDisclosureAndConfirmation(t *testing.T) {
	encode := func(v any) string { b, err := json.Marshal(v); require.NoError(t, err); return string(b) }
	issue := func() map[string]any {
		return map[string]any{"dataset_revision": 1, "purpose": "interview_practice", "k": 1, "projection_ids": []string{"projection"}}
	}
	s := &evaluationRunHTTPDouble{}
	require.Equal(t, 201, evaluationRunHTTP(t, s, "POST", "/datasets/id/runs", encode(issue())).Code)
	for _, mutate := range []func(map[string]any){
		func(v map[string]any) { v["query"] = "injected" },
		func(v map[string]any) { v["owner"] = "other" },
		func(v map[string]any) { v["recipient_digest"] = "forged" },
		func(v map[string]any) { v["projection_ids"] = nil },
		func(v map[string]any) { v["projection_ids"] = []any{nil} },
		func(v map[string]any) { v["dataset_revision"] = nil },
		func(v map[string]any) { delete(v, "k") },
	} {
		v := issue()
		mutate(v)
		s := &evaluationRunHTTPDouble{}
		require.Equal(t, 422, evaluationRunHTTP(t, s, "POST", "/datasets/id/runs", encode(v)).Code)
		require.Zero(t, s.calls)
	}
	for _, raw := range []string{
		`null`,
		`{"dataset_revision":1,"dataset_revision":2,"purpose":"interview_practice","k":1,"projection_ids":[]}`,
		`{"dataset_revision":1,"purpose":"\ud800","k":1,"projection_ids":[]}`,
	} {
		require.Equal(t, 422, evaluationRunHTTP(t, &evaluationRunHTTPDouble{}, "POST", "/datasets/id/runs", raw).Code)
	}
	require.Equal(t, 202, evaluationRunHTTP(t, s, "POST", "/runs/id/confirm", `{"approve_confirmed":true,"idempotency_key":"key"}`).Code)
	for _, raw := range []string{`{}`, `{"approve_confirmed":false,"idempotency_key":"key"}`, `{"approve_confirmed":true}`, `{"approve_confirmed":true,"idempotency_key":"key","auto_retry":true}`} {
		s := &evaluationRunHTTPDouble{}
		require.Equal(t, 422, evaluationRunHTTP(t, s, "POST", "/runs/id/confirm", raw).Code)
		require.Zero(t, s.calls)
	}
	require.Equal(t, 200, evaluationRunHTTP(t, s, "POST", "/runs/id/cancel", `{}`).Code)
	require.Equal(t, 422, evaluationRunHTTP(t, s, "POST", "/runs/id/cancel", `{"run_id":"other"}`).Code)
}

func TestCareerEvaluationRunHTTPReadShapeAndPaging(t *testing.T) {
	s := &evaluationRunHTTPDouble{}
	for _, path := range []string{"/capabilities?send=true", "/runs/id?owner=other", "/datasets/id/runs?limit=1&limit=2", "/datasets/id/runs?offset=-1"} {
		require.Equal(t, 422, evaluationRunHTTP(t, s, "GET", path, "").Code)
	}
	require.Zero(t, s.calls)
	out := evaluationRunHTTP(t, s, "GET", "/datasets/id/runs?limit=20&offset=0", "")
	require.Equal(t, 200, out.Code)
	require.JSONEq(t, `{"success":true,"data":{"items":[],"total":0,"limit":20,"offset":0}}`, out.Body.String())
	require.Equal(t, 200, evaluationRunHTTP(t, s, "GET", "/capabilities", "").Code)
}
