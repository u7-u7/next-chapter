package router

import (
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"testing"
)

func TestCareerKnowledgeRoutesDenyMachineKeys(t *testing.T) {
	r := gin.New()
	gate := middleware.NewAPIKeyRouteAuthorizer()
	r.Use(middleware.CareerPrivacy())
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(types.WithTenantAPIKeyScope(c.Request.Context(), types.TenantAPIKeyScope{FullAccess: true}))
		c.Next()
	})
	r.Use(gate.Middleware())
	enabled := true
	RegisterCareerKnowledgeRoutes(r.Group("/api/v1"), &handler.CareerKnowledgeHandler{}, &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	RegisterCareerEmbeddingRoutes(r.Group("/api/v1"), &handler.CareerEmbeddingHandler{}, &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	RegisterCareerVectorQueryRoutes(r.Group("/api/v1"), &handler.CareerVectorQueryHandler{}, &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	RegisterCareerAnswerRoutes(r.Group("/api/v1"), &handler.CareerAnswerHandler{}, &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	RegisterCareerAgentRoutes(r.Group("/api/v1"), &handler.CareerAgentHandler{}, &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	for _, route := range []struct{ method, path string }{{"GET", "capabilities"}, {"GET", "sources"}, {"POST", "sources"}, {"GET", "sources/id"}, {"DELETE", "sources/id"}, {"POST", "search"}, {"GET", "embedding/capabilities"}, {"POST", "embedding/intents"}, {"GET", "embedding/intents/id"}, {"POST", "embedding/intents/id/confirm"}, {"GET", "embedding/runs/id"}, {"GET", "embedding/sources/id/progress"}, {"GET", "queries/capabilities"}, {"GET", "queries"}, {"POST", "queries"}, {"GET", "queries/id"}, {"POST", "queries/id/confirm"}, {"GET", "queries/id/results"}, {"GET", "answers/capabilities"}, {"GET", "answers"}, {"POST", "answers"}, {"GET", "answers/id"}, {"POST", "answers/id/confirm"}, {"POST", "answers/id/cancel"}, {"DELETE", "answers/id"}} {
		out := httptest.NewRecorder()
		r.ServeHTTP(out, httptest.NewRequest(route.method, "/api/v1/career/knowledge/"+route.path, nil))
		require.Equal(t, 403, out.Code)
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	}
	for _, route := range []struct{ method, path string }{{"GET", ""}, {"POST", ""}, {"GET", "/capabilities"}, {"GET", "/id"}, {"POST", "/id/preview"}, {"POST", "/id/cancel"}, {"DELETE", "/id"}, {"GET", "/id/steps/step"}, {"POST", "/id/steps/step/confirm"}, {"POST", "/id/steps/step/resume"}} {
		out := httptest.NewRecorder()
		r.ServeHTTP(out, httptest.NewRequest(route.method, "/api/v1/career/knowledge/research"+route.path, nil))
		require.Equal(t, 403, out.Code)
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	}
}
