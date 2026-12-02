package handler

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type resourceHTTPDouble struct {
	calls int
	err   error
}

func (s *resourceHTTPDouble) Capabilities(context.Context, string, int64) (*types.CareerRoadmapResourceCapabilities, error) {
	s.calls++
	return &types.CareerRoadmapResourceCapabilities{}, s.err
}
func (s *resourceHTTPDouble) Check(context.Context, string, types.CareerRoadmapResourceCheckWrite) (*types.CareerRoadmapResourceCheck, error) {
	s.calls++
	return &types.CareerRoadmapResourceCheck{}, s.err
}
func resourceHTTP(t *testing.T, s *resourceHTTPDouble, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	h := NewCareerRoadmapResourceHandler(s)
	r.GET("/roadmaps/:roadmap_id/resource-check-capabilities", h.Capabilities)
	r.POST("/roadmaps/:roadmap_id/resource-checks", h.Check)
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest(method, path, strings.NewReader(body)))
	require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	return out
}
func TestCareerRoadmapResourceHTTPStrictSelection(t *testing.T) {
	base := func() map[string]any {
		return map[string]any{"expected_revision": 1, "selection": map[string]any{"kind": "task", "task_id": "00000000-0000-4000-8000-000000000001", "resource_index": 0}, "explicit_confirm": true}
	}
	for name, mutate := range map[string]func(map[string]any){
		"caller URL":    func(b map[string]any) { b["url"] = "https://example.invalid" },
		"owner":         func(b map[string]any) { b["owner"] = "other" },
		"no consent":    func(b map[string]any) { b["explicit_confirm"] = false },
		"no revision":   func(b map[string]any) { delete(b, "expected_revision") },
		"null":          func(b map[string]any) { b["selection"] = nil },
		"missing index": func(b map[string]any) { delete(b["selection"].(map[string]any), "resource_index") },
		"injected headers": func(b map[string]any) {
			b["selection"].(map[string]any)["headers"] = map[string]string{"Cookie": "private"}
		},
		"mixed union":  func(b map[string]any) { b["selection"].(map[string]any)["kind"] = "generation_seed" },
		"unknown kind": func(b map[string]any) { b["selection"].(map[string]any)["kind"] = "external" },
	} {
		t.Run(name, func(t *testing.T) {
			b := base()
			mutate(b)
			raw, e := json.Marshal(b)
			require.NoError(t, e)
			s := &resourceHTTPDouble{}
			require.Equal(t, 422, resourceHTTP(t, s, "POST", "/roadmaps/id/resource-checks", string(raw)).Code)
			require.Zero(t, s.calls)
		})
	}
	for _, kind := range []string{"task", "generation_seed"} {
		b := base()
		if kind == "generation_seed" {
			b["selection"] = map[string]any{"kind": kind, "resource_index": 0}
		}
		raw, e := json.Marshal(b)
		require.NoError(t, e)
		s := &resourceHTTPDouble{}
		require.Equal(t, 200, resourceHTTP(t, s, "POST", "/roadmaps/id/resource-checks", string(raw)).Code)
		require.Equal(t, 1, s.calls)
	}
	for _, body := range []string{`null`, `{}`, `{"expected_revision":1,"expected_revision":2,"selection":{"kind":"generation_seed","resource_index":0},"explicit_confirm":true}`} {
		s := &resourceHTTPDouble{}
		require.Equal(t, 422, resourceHTTP(t, s, "POST", "/roadmaps/id/resource-checks", body).Code)
		require.Zero(t, s.calls)
	}
}
func TestCareerRoadmapResourceHTTPCapabilitiesAndSafeErrors(t *testing.T) {
	for _, query := range []string{"", "?expected_revision=0", "?expected_revision=01", "?expected_revision=1001", "?expected_revision=1&expected_revision=2", "?expected_revision=1&owner=other"} {
		s := &resourceHTTPDouble{}
		require.Equal(t, 422, resourceHTTP(t, s, "GET", "/roadmaps/id/resource-check-capabilities"+query, "").Code)
		require.Zero(t, s.calls)
	}
	s := &resourceHTTPDouble{}
	require.Equal(t, 200, resourceHTTP(t, s, "GET", "/roadmaps/id/resource-check-capabilities?expected_revision=1", "").Code)
	require.Equal(t, 1, s.calls)
	for _, v := range []struct {
		err    error
		status int
		reason string
	}{{types.ErrCareerResourceCheckUnavailable, 503, "resource_check_unavailable"}, {types.ErrCareerResourceCheckBusy, 429, "resource_check_busy"}, {context.Canceled, 408, "resource_check_interrupted"}, {context.DeadlineExceeded, 408, "resource_check_interrupted"}} {
		s := &resourceHTTPDouble{err: v.err}
		out := resourceHTTP(t, s, "GET", "/roadmaps/id/resource-check-capabilities?expected_revision=1", "")
		require.Equal(t, v.status, out.Code)
		require.Contains(t, out.Body.String(), v.reason)
	}
}
