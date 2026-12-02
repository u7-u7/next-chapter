package handler

import (
	"context"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"strings"
	"testing"
)

type memoryHTTPDouble struct {
	interfaces.CareerMemoryService
	calls int
}

func (s *memoryHTTPDouble) Create(context.Context, types.CareerMemoryCreateWrite) (*types.CareerMemoryView, error) {
	s.calls++
	return &types.CareerMemoryView{}, nil
}
func (s *memoryHTTPDouble) Confirm(context.Context, string, types.CareerMemoryConfirmWrite) (*types.CareerMemoryView, error) {
	s.calls++
	return &types.CareerMemoryView{}, nil
}
func (s *memoryHTTPDouble) List(context.Context, int, int) ([]types.CareerMemorySummary, int64, error) {
	s.calls++
	return nil, 0, nil
}
func memoryHTTP(t *testing.T, s *memoryHTTPDouble, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	h := NewCareerMemoryHandler(s)
	r.POST("/memories", h.Create)
	r.GET("/memories", h.List)
	r.POST("/memories/:memory_id/confirm", h.Confirm)
	r.PUT("/memories/:memory_id", h.Edit)
	r.GET("/memories/:memory_id", h.Get)
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest(method, path, strings.NewReader(body)))
	require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	return out
}
func TestCareerMemoryHTTPRejectsInjectedAndNullSources(t *testing.T) {
	for _, body := range []string{`null`, `{}`, `{"kind":"fact","content":"hello","source_refs":null,"idempotency_key":"k"}`, `{"kind":"fact","content":"hello","content":"other","source_refs":[],"idempotency_key":"k"}`, `{"kind":"fact","content":"hello","source_refs":[],"owner":"fake","idempotency_key":"k"}`, `{"kind":"fact","content":"hello","source_refs":[{"kind":"roadmap_checkin","roadmap_id":"id","revision":1,"checkin_id":"c","quote":"fake"}],"idempotency_key":"k"}`} {
		s := &memoryHTTPDouble{}
		require.Equal(t, 422, memoryHTTP(t, s, "POST", "/memories", body).Code)
		require.Zero(t, s.calls)
	}
	s := &memoryHTTPDouble{}
	require.Equal(t, 201, memoryHTTP(t, s, "POST", "/memories", `{"kind":"fact","content":"原文","source_refs":[],"idempotency_key":"k"}`).Code)
	require.Equal(t, 1, s.calls)
}
func TestCareerMemoryHTTPConfirmationAndImmutableSourceBody(t *testing.T) {
	for _, body := range []string{`{"expected_revision":1,"idempotency_key":"k"}`, `{"expected_revision":1,"explicit_confirm":false,"idempotency_key":"k"}`, `{"expected_revision":1,"explicit_confirm":null,"idempotency_key":"k"}`} {
		s := &memoryHTTPDouble{}
		require.Equal(t, 422, memoryHTTP(t, s, "POST", "/memories/id/confirm", body).Code)
		require.Zero(t, s.calls)
	}
	s := &memoryHTTPDouble{}
	require.Equal(t, 200, memoryHTTP(t, s, "POST", "/memories/id/confirm", `{"expected_revision":1,"explicit_confirm":true,"idempotency_key":"k"}`).Code)
	require.Equal(t, 422, memoryHTTP(t, s, "PUT", "/memories/id", `{"kind":"fact","content":"text","source_refs":[],"expected_revision":1,"idempotency_key":"k"}`).Code)
}
func TestCareerMemoryHTTPPaginationEnvelopeAndStrictQueries(t *testing.T) {
	s := &memoryHTTPDouble{}
	out := memoryHTTP(t, s, "GET", "/memories?limit=10&offset=0", "")
	require.Equal(t, 200, out.Code)
	require.JSONEq(t, `{"success":true,"data":{"items":[],"total":0,"limit":10,"offset":0}}`, out.Body.String())
	for _, q := range []string{"limit=1&limit=2", "owner=x", "offset=-1"} {
		require.Equal(t, 422, memoryHTTP(t, s, "GET", "/memories?"+q, "").Code)
	}
	for _, q := range []string{"revision=0", "revision=01", "revision=101", "revision=1&revision=2"} {
		require.Equal(t, 422, memoryHTTP(t, s, "GET", "/memories/id?"+q, "").Code)
	}
}

func TestCareerMemoryHTTPUsagePolicyOptionalStrictShape(t *testing.T) {
	prefix := `{"expected_revision":1,"explicit_confirm":true,"idempotency_key":"k","usage_policy":`
	for _, policy := range []string{`null`, `{}`, `{"purposes":null,"use_until":"2026-11-07T00:00:00Z"}`, `{"purposes":[null],"use_until":"2026-11-07T00:00:00Z"}`, `{"purposes":["interview_practice"],"use_until":null}`, `{"purposes":["interview_practice"],"use_until":"bad"}`, `{"purposes":["interview_practice"],"use_until":"2026-11-07T00:00:00Z","owner":"forged"}`, `{"purposes":["interview_practice"],"purposes":["career_coaching"],"use_until":"2026-11-07T00:00:00Z"}`} {
		server := &memoryHTTPDouble{}
		out := memoryHTTP(t, server, "POST", "/memories/id/confirm", prefix+policy+`}`)
		require.Equal(t, 422, out.Code, out.Body.String())
		require.Zero(t, server.calls)
	}
	server := &memoryHTTPDouble{}
	out := memoryHTTP(t, server, "POST", "/memories/id/confirm", prefix+`{"purposes":["interview_practice"],"use_until":"2026-11-07T08:00:00+08:00"}}`)
	require.Equal(t, 200, out.Code, out.Body.String())
	require.Equal(t, 1, server.calls)
}
