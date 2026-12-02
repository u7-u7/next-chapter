package handler

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Tencent/WeKnora/internal/application/careerroadmapmodel"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"strings"
	"testing"
)

type roadmapGenerationHTTPDouble struct {
	interfaces.CareerRoadmapGenerationService
	calls int
	err   error
	issue types.CareerRoadmapGenerationIntentWrite
}

func (s *roadmapGenerationHTTPDouble) Capabilities(context.Context) (*types.CareerRoadmapGenerationCapabilities, error) {
	s.calls++
	return &types.CareerRoadmapGenerationCapabilities{Reason: "disabled", Models: []types.CareerInterviewModelChoice{}}, s.err
}
func (s *roadmapGenerationHTTPDouble) IssueIntent(_ context.Context, _ string, in types.CareerRoadmapGenerationIntentWrite) (*types.CareerRoadmapGenerationIntent, error) {
	s.calls++
	s.issue = in
	return &types.CareerRoadmapGenerationIntent{AdjustmentTaskIDs: in.AdjustmentTaskIDs}, s.err
}
func (s *roadmapGenerationHTTPDouble) ConfirmIntent(context.Context, string, types.CareerRoadmapGenerationConfirmWrite) (*types.CareerRoadmapGenerationRun, error) {
	s.calls++
	return &types.CareerRoadmapGenerationRun{Status: "unknown", DeliveryUnknown: true}, s.err
}
func (s *roadmapGenerationHTTPDouble) CancelRun(context.Context, string) (*types.CareerRoadmapGenerationRun, error) {
	s.calls++
	return &types.CareerRoadmapGenerationRun{Status: "cancelled", DeliveryUnknown: true}, s.err
}
func roadmapGenerationHTTP(t *testing.T, s *roadmapGenerationHTTPDouble, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	h := NewCareerRoadmapGenerationHandler(s)
	r.GET("/capabilities", h.Capabilities)
	r.POST("/roadmaps/:roadmap_id/intents", h.Issue)
	r.POST("/intents/:intent_id/confirm", h.Confirm)
	r.POST("/runs/:run_id/cancel", h.Cancel)
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest(method, path, strings.NewReader(body)))
	require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	return out
}
func TestCareerRoadmapGenerationHTTPStrictRequests(t *testing.T) {
	for _, tc := range []struct{ path, body string }{
		{"/roadmaps/id/intents", `{"expected_revision":1,"model_id":"m","owner":"other"}`},
		{"/roadmaps/id/intents", `{"expected_revision":1,"model_id":"m","prompt":"private"}`},
		{"/roadmaps/id/intents", `{"expected_revision":1,"model_id":"m","destination":"https://example.invalid"}`},
		{"/roadmaps/id/intents", `{"expected_revision":1,"model_id":null}`},
		{"/roadmaps/id/intents", `{"expected_revision":1,"model_id":"m","model_id":"different"}`},
		{"/roadmaps/id/intents?owner=other", `{"expected_revision":1,"model_id":"m"}`},
		{"/intents/id/confirm", `{"approve_confirmed":false,"idempotency_key":"k"}`},
		{"/intents/id/confirm", `{"idempotency_key":"k"}`},
		{"/intents/id/confirm", `{"approve_confirmed":true,"idempotency_key":"k","model_id":"other"}`},
		{"/runs/id/cancel", `{"retry":true}`}, {"/runs/id/cancel", `null`},
	} {
		s := &roadmapGenerationHTTPDouble{}
		out := roadmapGenerationHTTP(t, s, "POST", tc.path, tc.body)
		require.Equal(t, 422, out.Code, tc.body)
		require.Zero(t, s.calls)
	}
	s := &roadmapGenerationHTTPDouble{}
	require.Equal(t, 201, roadmapGenerationHTTP(t, s, "POST", "/roadmaps/id/intents", `{"expected_revision":1,"model_id":"m"}`).Code)
	out := roadmapGenerationHTTP(t, s, "POST", "/intents/id/confirm", `{"approve_confirmed":true,"idempotency_key":"k"}`)
	require.Equal(t, 200, out.Code)
	require.Contains(t, out.Body.String(), `"delivery_unknown":true`)
	require.Equal(t, 200, roadmapGenerationHTTP(t, s, "POST", "/runs/id/cancel", `{}`).Code)
	require.Equal(t, 3, s.calls)
}
func TestCareerRoadmapGenerationHTTPSafeErrors(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code int
	}{{careerroadmapmodel.Unavailable, 503}, {careerroadmapmodel.Forbidden, 403}, {careerroadmapmodel.InvalidInput, 422}, {types.ErrCareerNotFound, 404}, {types.ErrCareerConflict, 409}, {errors.New("SYNTHETIC_PRIVATE_PROVIDER_ERROR"), 503}} {
		s := &roadmapGenerationHTTPDouble{err: tc.err}
		out := roadmapGenerationHTTP(t, s, "GET", "/capabilities", "")
		require.Equal(t, tc.code, out.Code)
		require.NotContains(t, out.Body.String(), "SYNTHETIC_PRIVATE_PROVIDER_ERROR")
	}
	s := &roadmapGenerationHTTPDouble{}
	require.Equal(t, 422, roadmapGenerationHTTP(t, s, "GET", "/capabilities?model_id=other", "").Code)
	require.Zero(t, s.calls)
}

func TestCareerRoadmapGenerationHTTPSelectionShape(t *testing.T) {
	a, b := uuid.NewString(), uuid.NewString()
	for _, ids := range []string{`null`, `[]`, `[null]`, `[1]`, `"task"`, `["invalid"]`, `["` + uuid.Nil.String() + `"]`, `["urn:uuid:` + a + `"]`, `["` + a + `","` + a + `"]`, `[` + strings.Repeat(`"`+a+`",`, types.CareerRoadmapMaxTasks) + `"` + b + `"]`} {
		s := &roadmapGenerationHTTPDouble{}
		out := roadmapGenerationHTTP(t, s, "POST", "/roadmaps/id/intents", `{"expected_revision":1,"model_id":"m","adjustment_task_ids":`+ids+`}`)
		require.Equal(t, 422, out.Code, ids)
		require.Zero(t, s.calls)
	}
	s := &roadmapGenerationHTTPDouble{}
	body := `{"expected_revision":1,"model_id":"m","adjustment_task_ids":["` + b + `","` + a + `"]}`
	out := roadmapGenerationHTTP(t, s, "POST", "/roadmaps/id/intents", body)
	require.Equal(t, 201, out.Code)
	require.Equal(t, []string{b, a}, s.issue.AdjustmentTaskIDs)
	var response struct {
		Data types.CareerRoadmapGenerationIntent `json:"data"`
	}
	require.NoError(t, json.Unmarshal(out.Body.Bytes(), &response))
	require.Equal(t, []string{b, a}, response.Data.AdjustmentTaskIDs)
	s = &roadmapGenerationHTTPDouble{}
	out = roadmapGenerationHTTP(t, s, "POST", "/roadmaps/id/intents", `{"expected_revision":1,"model_id":"m"}`)
	require.Equal(t, 201, out.Code)
	require.Nil(t, s.issue.AdjustmentTaskIDs)
	require.NotContains(t, out.Body.String(), "adjustment_task_ids")
}
