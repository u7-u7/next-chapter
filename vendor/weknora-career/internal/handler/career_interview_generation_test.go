package handler

import (
	"context"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"strings"
	"testing"
)

type interviewGenHTTPDouble struct {
	calls int
	err   error
}

func (s *interviewGenHTTPDouble) Capabilities(context.Context) (*types.CareerInterviewGenerationCapabilities, error) {
	s.calls++
	return &types.CareerInterviewGenerationCapabilities{Reason: "disabled", Models: []types.CareerInterviewModelChoice{}}, s.err
}
func (s *interviewGenHTTPDouble) Issue(context.Context, string, types.CareerInterviewIntentWrite) (*types.CareerInterviewIntentView, error) {
	s.calls++
	return &types.CareerInterviewIntentView{}, s.err
}
func (s *interviewGenHTTPDouble) GetIntent(context.Context, string) (*types.CareerInterviewIntentView, error) {
	s.calls++
	return &types.CareerInterviewIntentView{}, s.err
}
func (s *interviewGenHTTPDouble) Confirm(context.Context, string, types.CareerInterviewIntentConfirmWrite) (*types.CareerInterviewRunRecord, error) {
	s.calls++
	return &types.CareerInterviewRunRecord{Status: "queued", ModelDigest: "private-digest", ProtocolDigest: "private-protocol", LeaseToken: "private-lease"}, s.err
}
func (s *interviewGenHTTPDouble) GetRun(context.Context, string) (*types.CareerInterviewRunRecord, error) {
	s.calls++
	return &types.CareerInterviewRunRecord{Status: "unknown", DeliveryMayHaveOccurred: true}, s.err
}
func (s *interviewGenHTTPDouble) GetRunByIntent(ctx context.Context, _ string, id string) (*types.CareerInterviewRunRecord, error) {
	return s.GetRun(ctx, id)
}
func (s *interviewGenHTTPDouble) ListRuns(context.Context, string, int, int) ([]types.CareerInterviewRunRecord, int64, error) {
	s.calls++
	return []types.CareerInterviewRunRecord{{Status: "unknown", DeliveryMayHaveOccurred: true}}, 1, s.err
}
func (s *interviewGenHTTPDouble) Output(context.Context, string) (*types.CareerInterviewGenerationOutput, error) {
	s.calls++
	return &types.CareerInterviewGenerationOutput{}, s.err
}
func (s *interviewGenHTTPDouble) Cancel(context.Context, string) (*types.CareerInterviewRunRecord, error) {
	s.calls++
	return &types.CareerInterviewRunRecord{Status: "cancelled", DeliveryMayHaveOccurred: true}, s.err
}
func interviewGenHTTP(t *testing.T, s *interviewGenHTTPDouble, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	h := NewCareerInterviewGenerationHandler(s)
	r.GET("/interview-generation-capabilities", h.Capabilities)
	r.POST("/interviews/:session_id/generation-intents", h.Issue)
	r.GET("/interview-generation-intents/:intent_id", h.GetIntent)
	r.POST("/interview-generation-intents/:intent_id/confirm", h.Confirm)
	r.GET("/interview-generations/:run_id", h.GetRun)
	r.GET("/interview-generations/:run_id/output", h.Output)
	r.POST("/interview-generations/:run_id/cancel", h.Cancel)
	r.GET("/interviews/:session_id/generations", h.ListRuns)
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest(method, path, strings.NewReader(body)))
	require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	return out
}
func TestCareerInterviewGenerationHTTPStrictIssueAndExplicitConfirmation(t *testing.T) {
	for _, body := range []string{`{}`, `null`, `{"expected_revision":null,"operation":"question","model_id":"m"}`, `{"expected_revision":1,"operation":"question","model_id":"m","parent_run_id":"pretend"}`, `{"expected_revision":1,"operation":"question","model_id":"m","model_digest":"fake"}`, `{"expected_revision":1,"expected_revision":2,"operation":"question","model_id":"m"}`} {
		s := &interviewGenHTTPDouble{}
		out := interviewGenHTTP(t, s, "POST", "/interviews/id/generation-intents", body)
		require.Equal(t, 422, out.Code)
		require.Zero(t, s.calls)
	}
	for _, body := range []string{`{}`, `null`, `{"approve_confirmed":false,"idempotency_key":"x"}`, `{"approve_confirmed":null,"idempotency_key":"x"}`, `{"approve_confirmed":true,"idempotency_key":null}`, `{"approved":true,"idempotency_key":"x"}`, `{"approve_confirmed":true,"approve_confirmed":true,"idempotency_key":"x"}`, `{"approve_confirmed":true,"idempotency_key":"x","owner":"fake"}`} {
		s := &interviewGenHTTPDouble{}
		out := interviewGenHTTP(t, s, "POST", "/interview-generation-intents/id/confirm", body)
		require.Equal(t, 422, out.Code)
		require.Zero(t, s.calls)
	}
	s := &interviewGenHTTPDouble{}
	out := interviewGenHTTP(t, s, "POST", "/interview-generation-intents/id/confirm", `{"approve_confirmed":true,"idempotency_key":"00000000-0000-4000-8000-000000000001"}`)
	require.Equal(t, 202, out.Code)
	require.Contains(t, out.Body.String(), `"status":"queued"`)
	require.NotContains(t, out.Body.String(), "private-")
}
func TestCareerInterviewGenerationHTTPStrictReadCancelAndErrors(t *testing.T) {
	for _, body := range []string{`null`, `{"owner":"x"}`, `{"parent_run_id":"x"}`, `{"retry":true}`, `{} {}`} {
		s := &interviewGenHTTPDouble{}
		out := interviewGenHTTP(t, s, "POST", "/interview-generations/id/cancel", body)
		require.Equal(t, 422, out.Code)
		require.Zero(t, s.calls)
	}
	for _, path := range []string{"/interview-generation-capabilities?owner=x", "/interview-generation-intents/id?", "/interview-generations/id?model_id=x", "/interview-generations/id/output?owner=x", "/interviews/id/generations?limit=20&limit=20", "/interviews/id/generations?limit=0", "/interviews/id/generations?offset=10001"} {
		s := &interviewGenHTTPDouble{}
		out := interviewGenHTTP(t, s, "GET", path, "")
		require.Equal(t, 422, out.Code)
		require.Zero(t, s.calls)
	}
	s := &interviewGenHTTPDouble{}
	out := interviewGenHTTP(t, s, "POST", "/interview-generations/id/cancel", `{}`)
	require.Equal(t, 200, out.Code)
	require.Contains(t, out.Body.String(), `"delivery_may_have_occurred":true`)
	out = interviewGenHTTP(t, s, "GET", "/interviews/id/generations?limit=20&offset=0", "")
	require.Equal(t, 200, out.Code)
	require.Contains(t, out.Body.String(), `"total":1`)
	s.err = careerinterviewmodel.Unavailable
	out = interviewGenHTTP(t, s, "GET", "/interview-generation-capabilities", "")
	require.Equal(t, 503, out.Code)
	require.Contains(t, out.Body.String(), "interview_generation_unavailable")
	s.err = types.ErrCareerNotFound
	out = interviewGenHTTP(t, s, "GET", "/interview-generations/id/output", "")
	require.Equal(t, 404, out.Code)
}

func TestCareerInterviewGenerationHTTPSelectedMemoryShape(t *testing.T) {
	prefix := `{"expected_revision":1,"operation":"question","model_id":"m","selected_memories":`
	for _, selection := range []string{`null`, `[null]`, `[{"memory_id":"00000000-0000-4000-8000-000000000001","expected_revision":1,"content":"forged"}]`, `[{"memory_id":"00000000-0000-4000-8000-000000000001","expected_revision":null}]`, `[{"memory_id":"00000000-0000-4000-8000-000000000001","memory_id":"00000000-0000-4000-8000-000000000002","expected_revision":1}]`, `[{"memory_id":"bad","expected_revision":1}]`, `[{"memory_id":"00000000-0000-4000-8000-000000000001","expected_revision":1},{"memory_id":"00000000-0000-4000-8000-000000000001","expected_revision":1}]`} {
		s := &interviewGenHTTPDouble{}
		out := interviewGenHTTP(t, s, "POST", "/interviews/id/generation-intents", prefix+selection+`}`)
		require.Equal(t, 422, out.Code, out.Body.String())
		require.Zero(t, s.calls)
	}
	for _, body := range []string{`{"expected_revision":1,"operation":"question","model_id":"m"}`, prefix + `[]}`, prefix + `[{"memory_id":"00000000-0000-4000-8000-000000000001","expected_revision":1}]}`} {
		s := &interviewGenHTTPDouble{}
		out := interviewGenHTTP(t, s, "POST", "/interviews/id/generation-intents", body)
		require.Equal(t, 201, out.Code, out.Body.String())
		require.Equal(t, 1, s.calls)
	}
	s := &interviewGenHTTPDouble{}
	out := interviewGenHTTP(t, s, "POST", "/interviews/id/generation-intents", strings.Replace(prefix, `"question"`, `"review"`, 1)+`[{"memory_id":"00000000-0000-4000-8000-000000000001","expected_revision":1}]}`)
	require.Equal(t, 422, out.Code)
	require.Zero(t, s.calls)
}

func TestCareerInterviewGenerationHTTPRecallProofIsStrictReferenceOnly(t *testing.T) {
	prefix := `{"expected_revision":1,"operation":"question","model_id":"m","selected_memories":[{"memory_id":"00000000-0000-4000-8000-000000000001","expected_revision":2,"recall":`
	good := `{"query_id":"00000000-0000-4000-8000-000000000002","projection_id":"00000000-0000-4000-8000-000000000003"}`
	for _, proof := range []string{`null`, `{}`, `{"query_id":"00000000-0000-4000-8000-000000000002"}`, `{"query_id":null,"projection_id":"00000000-0000-4000-8000-000000000003"}`, `{"query_id":"bad","projection_id":"00000000-0000-4000-8000-000000000003"}`, strings.TrimSuffix(good, "}") + `,"content":"forged"}`, strings.TrimSuffix(good, "}") + `,"purpose":"interview_practice"}`, strings.TrimSuffix(good, "}") + `,"use_until":"2099-01-01T00:00:00Z"}`} {
		s := &interviewGenHTTPDouble{}
		out := interviewGenHTTP(t, s, "POST", "/interviews/id/generation-intents", prefix+proof+`}]}`)
		require.Equal(t, 422, out.Code, out.Body.String())
		require.Zero(t, s.calls)
	}
	s := &interviewGenHTTPDouble{}
	out := interviewGenHTTP(t, s, "POST", "/interviews/id/generation-intents", prefix+good+`}]}`)
	require.Equal(t, 201, out.Code, out.Body.String())
	require.Equal(t, 1, s.calls)
}
