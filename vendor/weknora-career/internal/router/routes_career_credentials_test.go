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

func TestCareerCredentialsRoutesDenyMachineKeys(t *testing.T) {
	r := gin.New()
	r.Use(middleware.CareerPrivacy())
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(types.WithTenantAPIKeyScope(c.Request.Context(), types.TenantAPIKeyScope{FullAccess: true}))
		c.Next()
	})
	r.Use(middleware.NewAPIKeyRouteAuthorizer().Middleware())
	enabled := true
	RegisterCareerCredentialRoutes(r.Group("/api/v1"), &handler.CareerCredentialHandler{}, &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	for method, path := range map[string]string{"GET": "/api/v1/career/model-credentials", "PUT": "/api/v1/career/model-credentials/model"} {
		out := httptest.NewRecorder()
		r.ServeHTTP(out, httptest.NewRequest(method, path, nil))
		require.Equal(t, 403, out.Code)
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	}
}
