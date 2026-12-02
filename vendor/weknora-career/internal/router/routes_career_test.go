package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// A full-access API key must still be denied BEFORE any personal handler runs.
func TestCareerRoutesDefaultDenyAPIKeys(t *testing.T) {
	gin.SetMode(gin.TestMode)
	enabled := true
	gate := middleware.NewAPIKeyRouteAuthorizer()
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(types.WithTenantAPIKeyScope(c.Request.Context(), types.TenantAPIKeyScope{FullAccess: true}))
		c.Next()
	})
	r.Use(gate.Middleware())
	RegisterCareerRoutes(r.Group("/api/v1"), &handler.CareerHandler{}, &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	for _, route := range []struct{ method, path string }{{"GET", "capabilities"}, {"GET", "profile"}, {"PUT", "profile"}, {"GET", "goals"}, {"POST", "goals"}, {"PUT", "goals/00000000-0000-0000-0000-000000000001"}, {"DELETE", "goals/00000000-0000-0000-0000-000000000001"}, {"GET", "dashboard"}} {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(route.method, "/api/v1/career/"+route.path, nil))
			require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
		})
	}
}
