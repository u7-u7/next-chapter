package handler

import (
	"context"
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

type interviewHTTPDouble struct {
	interfaces.CareerInterviewService
	calls int
}

func (s *interviewHTTPDouble) Create(context.Context, types.CareerInterviewCreateWrite) (*types.CareerInterviewView, error) {
	s.calls++
	return &types.CareerInterviewView{}, nil
}
func (s *interviewHTTPDouble) Answer(context.Context, string, types.CareerInterviewAnswerWrite) (*types.CareerInterviewAnswerResult, error) {
	s.calls++
	return &types.CareerInterviewAnswerResult{}, nil
}
func (s *interviewHTTPDouble) List(context.Context, string, string, int, int) ([]*types.CareerInterviewSession, int64, error) {
	s.calls++
	return []*types.CareerInterviewSession{}, 0, nil
}
func (s *interviewHTTPDouble) End(context.Context, string, int64) (*types.CareerInterviewSession, error) {
	s.calls++
	return &types.CareerInterviewSession{}, nil
}
func interviewHTTP(t *testing.T, s *interviewHTTPDouble, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.CareerPrivacy(), middleware.ErrorHandler())
	h := NewCareerInterviewHandler(s)
	r.POST("/api/v1/career/interviews", h.Create)
	r.GET("/api/v1/career/interviews", h.List)
	r.POST("/api/v1/career/interviews/:session_id/answers", h.Answer)
	r.POST("/api/v1/career/interviews/:session_id/end", h.End)
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest(method, "/api/v1/career/interviews"+path, strings.NewReader(body)))
	require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	return out
}
func TestCareerInterviewHTTPStrictJSONAndQuery(t *testing.T) {
	create := `{"mode":"tech","resume_structure_id":"` + uuid.NewString() + `","resume_revision":1,"job_structure_id":"` + uuid.NewString() + `","job_revision":1,"idempotency_key":"` + uuid.NewString() + `"}`
	s := &interviewHTTPDouble{}
	require.Equal(t, 201, interviewHTTP(t, s, "POST", "", create).Code)
	for _, bad := range []string{"null", "{}", create + "{}", strings.Replace(create, `"mode":"tech"`, `"mode":null`, 1), strings.Replace(create, `"mode":"tech"`, `"mode":"tech","mode":"hr"`, 1), strings.Replace(create, `"mode":"tech"`, `"mode":"tech","sources":[{"text":"forged"}]`, 1), strings.Replace(create, `"mode":"tech"`, `"mode":"tech","request_key":"forged"`, 1)} {
		s := &interviewHTTPDouble{}
		require.GreaterOrEqual(t, interviewHTTP(t, s, "POST", "", bad).Code, 400)
		require.Zero(t, s.calls)
	}
	answer := `{"expected_revision":2,"question_id":"` + uuid.NewString() + `","question_sequence":1,"text":"回答","skipped":false,"idempotency_key":"` + uuid.NewString() + `"}`
	s = &interviewHTTPDouble{}
	require.Equal(t, 201, interviewHTTP(t, s, "POST", "/id/answers", answer).Code)
	for _, bad := range []string{strings.Replace(answer, `"skipped":false`, `"skipped":null`, 1), strings.Replace(answer, `"text":"回答"`, `"text":"回答","text":"changed"`, 1), strings.Replace(answer, `"text":"回答"`, `"text":null`, 1), strings.Replace(answer, `"text":"回答"`, `"text":"回答","role":"assistant"`, 1)} {
		s := &interviewHTTPDouble{}
		require.GreaterOrEqual(t, interviewHTTP(t, s, "POST", "/id/answers", bad).Code, 400)
		require.Zero(t, s.calls)
	}
	for _, q := range []string{"?mode=tech&mode=hr", "?owner=x", "?status=%ZZ", "?limit="} {
		s := &interviewHTTPDouble{}
		require.Equal(t, 422, interviewHTTP(t, s, "GET", q, "").Code)
		require.Zero(t, s.calls)
	}
	for _, bad := range []string{`{}`, `{"expected_revision":null}`, `{"expected_revision":2,"score":4}`} {
		s := &interviewHTTPDouble{}
		require.GreaterOrEqual(t, interviewHTTP(t, s, "POST", "/id/end", bad).Code, 400)
		require.Zero(t, s.calls)
	}
	s = &interviewHTTPDouble{}
	require.Equal(t, 413, interviewHTTP(t, s, "POST", "", strings.Repeat(" ", 4097)).Code)
	require.Zero(t, s.calls)
}
