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

func TestCareerPreferencesRoutesDenyMachineKeys(t *testing.T) {
	r := gin.New()
	r.Use(middleware.CareerPrivacy())
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(types.WithTenantAPIKeyScope(c.Request.Context(), types.TenantAPIKeyScope{FullAccess: true}))
		c.Next()
	})
	r.Use(middleware.NewAPIKeyRouteAuthorizer().Middleware())
	enabled := true
	RegisterCareerPreferencesRoutes(r.Group("/api/v1"), &handler.CareerPreferencesHandler{}, &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	for _, method := range []string{"GET", "PUT"} {
		out := httptest.NewRecorder()
		r.ServeHTTP(out, httptest.NewRequest(method, "/api/v1/career/preferences", nil))
		require.Equal(t, 403, out.Code)
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	}
}
