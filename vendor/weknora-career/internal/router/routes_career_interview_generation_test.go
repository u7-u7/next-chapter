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

func TestCareerInterviewGenerationRoutesPrivateAPIKeyDenied(t *testing.T) {
	gin.SetMode(gin.TestMode)
	enabled := true
	r := gin.New()
	r.Use(middleware.CareerPrivacy())
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(types.WithTenantAPIKeyScope(c.Request.Context(), types.TenantAPIKeyScope{FullAccess: true}))
		c.Next()
	})
	r.Use(middleware.NewAPIKeyRouteAuthorizer().Middleware())
	RegisterCareerInterviewGenerationRoutes(r.Group("/api/v1"), &handler.CareerInterviewGenerationHandler{}, &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	require.Len(t, r.Routes(), 9)
	for _, v := range []struct{ method, path string }{{"GET", "interview-generation-capabilities"}, {"POST", "interviews/id/generation-intents"}, {"GET", "interview-generation-intents/id"}, {"GET", "interviews/id/generation-intents/id/run"}, {"POST", "interview-generation-intents/id/confirm"}, {"GET", "interview-generations/id"}, {"GET", "interview-generations/id/output"}, {"POST", "interview-generations/id/cancel"}, {"GET", "interviews/id/generations"}} {
		out := httptest.NewRecorder()
		r.ServeHTTP(out, httptest.NewRequest(v.method, "/api/v1/career/"+v.path, nil))
		require.Equal(t, 403, out.Code)
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	}
}
