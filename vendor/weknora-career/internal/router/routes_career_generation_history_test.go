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

func TestCareerGenerationHistoryRouteRejectsAPIKeys(t *testing.T) {
	gin.SetMode(gin.TestMode)
	enabled := true
	r := gin.New()
	r.Use(middleware.CareerPrivacy())
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(types.WithTenantAPIKeyScope(c.Request.Context(), types.TenantAPIKeyScope{FullAccess: true}))
		c.Next()
	})
	r.Use(middleware.NewAPIKeyRouteAuthorizer().Middleware())
	RegisterCareerGenerationHistoryRoutes(r.Group("/api/v1"), &handler.CareerGenerationHistoryHandler{}, &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	require.Len(t, r.Routes(), 1)
	require.Equal(t, "GET", r.Routes()[0].Method)
	require.Equal(t, "/api/v1/career/resume-compositions/:composition_id/generations", r.Routes()[0].Path)
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest("GET", "/api/v1/career/resume-compositions/id/generations", nil))
	require.Equal(t, 403, out.Code)
	require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
}
