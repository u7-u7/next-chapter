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

func TestCareerRetentionRoutesDenyMachineKeys(t *testing.T) {
	gin.SetMode(gin.TestMode)
	enabled := true
	r := gin.New()
	gate := middleware.NewAPIKeyRouteAuthorizer()
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(types.WithTenantAPIKeyScope(c.Request.Context(), types.TenantAPIKeyScope{FullAccess: true}))
		c.Next()
	})
	r.Use(gate.Middleware())
	RegisterCareerRetentionRoutes(r.Group("/api/v1"), &handler.CareerRetentionHandler{}, &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	for _, item := range []struct{ method, path string }{{"GET", ""}, {"PUT", ""}, {"POST", "/previews"}, {"GET", "/previews/p"}, {"POST", "/previews/p/confirm"}} {
		out := httptest.NewRecorder()
		r.ServeHTTP(out, httptest.NewRequest(item.method, "/api/v1/career/retention-policy"+item.path, nil))
		require.Equal(t, 403, out.Code)
	}
}
