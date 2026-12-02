package handler

import (
	"context"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"strings"
	"testing"
)

type roadmapHTTPDouble struct {
	interfaces.CareerRoadmapService
	calls int
}

func (s *roadmapHTTPDouble) Create(context.Context, types.CareerRoadmapCreateWrite) (*types.CareerRoadmapView, error) {
	s.calls++
	return &types.CareerRoadmapView{}, nil
}
func (s *roadmapHTTPDouble) Preview(context.Context, string, types.CareerRoadmapPreviewWrite) (*types.CareerRoadmapPreview, error) {
	s.calls++
	return &types.CareerRoadmapPreview{}, nil
}
func (s *roadmapHTTPDouble) Delete(context.Context, string, types.CareerRoadmapDeleteWrite) error {
	s.calls++
	return nil
}
func roadmapHTTP(t *testing.T, s *roadmapHTTPDouble, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	h := NewCareerRoadmapHandler(s)
	r.POST("/roadmaps", h.Create)
	r.POST("/roadmaps/:roadmap_id/reschedule-preview", h.Preview)
	r.GET("/roadmaps/:roadmap_id", h.Get)
	r.DELETE("/roadmaps/:roadmap_id", h.Delete)
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest(method, path, strings.NewReader(body)))
	require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	return out
}
func roadmapHTTPBody() map[string]any {
	return map[string]any{"confirmed_goal": map[string]any{"title": "手工学习目标", "target_role": "开发", "skills": []string{"Go"}, "user_confirmed": true}, "timezone": "Asia/Shanghai", "window_start": "2026-10-30", "daily_capacity_minutes": 60, "tasks": []any{map[string]any{"id": "00000000-0000-4000-8000-000000000001", "title": "阅读文档", "description": "自主记录", "skill_keys": []string{"Go"}, "estimate_minutes": 30, "scheduled_date": "2026-10-30", "dependency_ids": []string{}, "resources": []any{}, "source_refs": []any{}}}, "explicit_confirm": true, "idempotency_key": "00000000-0000-4000-8000-000000000002"}
}
func TestCareerRoadmapHTTPStrictNestedPlanShape(t *testing.T) {
	for _, mutate := range []func(map[string]any){func(m map[string]any) { delete(m, "timezone") }, func(m map[string]any) { m["owner"] = "fake" }, func(m map[string]any) { m["tasks"] = nil }, func(m map[string]any) { m["explicit_confirm"] = false }, func(m map[string]any) { m["confirmed_goal"].(map[string]any)["user_confirmed"] = false }, func(m map[string]any) { m["tasks"].([]any)[0].(map[string]any)["dependency_ids"] = nil }, func(m map[string]any) {
		m["tasks"].([]any)[0].(map[string]any)["resources"] = []any{map[string]any{"title": "课程", "url": "https://example.invalid", "verified": true}}
	}, func(m map[string]any) {
		m["tasks"].([]any)[0].(map[string]any)["source_refs"] = []any{map[string]any{"kind": "match_requirement", "report_id": "id", "revision": 1, "requirement_id": "req", "quote": "invented"}}
	}} {
		s := &roadmapHTTPDouble{}
		body := roadmapHTTPBody()
		mutate(body)
		raw, e := json.Marshal(body)
		require.NoError(t, e)
		require.Equal(t, 422, roadmapHTTP(t, s, "POST", "/roadmaps", string(raw)).Code)
		require.Zero(t, s.calls)
	}
	s := &roadmapHTTPDouble{}
	raw, e := json.Marshal(roadmapHTTPBody())
	require.NoError(t, e)
	require.Equal(t, 201, roadmapHTTP(t, s, "POST", "/roadmaps", string(raw)).Code)
	require.Equal(t, 1, s.calls)
	for _, body := range []string{`null`, `{}`, `{"tasks":[],"tasks":[]}`} {
		s := &roadmapHTTPDouble{}
		require.Equal(t, 422, roadmapHTTP(t, s, "POST", "/roadmaps", body).Code)
		require.Zero(t, s.calls)
	}
}
func TestCareerRoadmapHTTPPreviewDeleteAndRevisionStrict(t *testing.T) {
	for _, body := range []string{`{}`, `null`, `{"expected_revision":1,"window_start":"2026-10-30","daily_capacity_minutes":60,"owner":"x"}`, `{"expected_revision":1,"expected_revision":2,"window_start":"2026-10-30","daily_capacity_minutes":60}`} {
		s := &roadmapHTTPDouble{}
		require.Equal(t, 422, roadmapHTTP(t, s, "POST", "/roadmaps/id/reschedule-preview", body).Code)
		require.Zero(t, s.calls)
	}
	s := &roadmapHTTPDouble{}
	require.Equal(t, 200, roadmapHTTP(t, s, "POST", "/roadmaps/id/reschedule-preview", `{"expected_revision":1,"window_start":"2026-10-30","daily_capacity_minutes":60}`).Code)
	require.Equal(t, 422, roadmapHTTP(t, s, "DELETE", "/roadmaps/id", `{"expected_revision":1}`).Code)
	require.Equal(t, 200, roadmapHTTP(t, s, "DELETE", "/roadmaps/id", `{"expected_revision":1,"idempotency_key":"opaque"}`).Code)
	for _, query := range []string{"revision=0", "revision=01", "revision=1&revision=2", "revision=1001", "owner=x"} {
		require.Equal(t, 422, roadmapHTTP(t, s, "GET", "/roadmaps/id?"+query, "").Code)
	}
}

func TestCareerRoadmapHTTPGoalSeedStrictShape(t *testing.T) {
	seed := func() map[string]any {
		return map[string]any{"source_refs": []any{map[string]any{"kind": "match_requirement", "report_id": "00000000-0000-4000-8000-000000000003", "revision": 1, "requirement_id": "00000000-0000-4000-8000-000000000004"}}, "resources": []any{}}
	}
	for name, mutate := range map[string]func(map[string]any){
		"null":              func(m map[string]any) { m["generation_seed"] = nil },
		"unknown evidence":  func(m map[string]any) { m["generation_seed"].(map[string]any)["evidence"] = "invented" },
		"missing resources": func(m map[string]any) { delete(m["generation_seed"].(map[string]any), "resources") },
		"null sources":      func(m map[string]any) { m["generation_seed"].(map[string]any)["source_refs"] = nil },
		"source text": func(m map[string]any) {
			m["generation_seed"].(map[string]any)["source_refs"].([]any)[0].(map[string]any)["text"] = "client evidence"
		},
		"verified resource": func(m map[string]any) {
			m["generation_seed"].(map[string]any)["resources"] = []any{map[string]any{"title": "fixture", "url": "https://example.invalid", "verified": true}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			body := roadmapHTTPBody()
			body["tasks"], body["generation_seed"] = []any{}, seed()
			mutate(body)
			raw, e := json.Marshal(body)
			require.NoError(t, e)
			s := &roadmapHTTPDouble{}
			require.Equal(t, 422, roadmapHTTP(t, s, "POST", "/roadmaps", string(raw)).Code)
			require.Zero(t, s.calls)
		})
	}
	body := roadmapHTTPBody()
	body["tasks"], body["generation_seed"] = []any{}, seed()
	raw, e := json.Marshal(body)
	require.NoError(t, e)
	s := &roadmapHTTPDouble{}
	require.Equal(t, 201, roadmapHTTP(t, s, "POST", "/roadmaps", string(raw)).Code)
	require.Equal(t, 1, s.calls)
}
