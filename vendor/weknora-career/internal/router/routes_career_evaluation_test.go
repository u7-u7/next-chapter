package router

import (
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCareerEvaluationRoutesDenyFullAccessMachineKeys(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.CareerPrivacy())
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(types.WithTenantAPIKeyScope(c.Request.Context(), types.TenantAPIKeyScope{FullAccess: true}))
		c.Next()
	})
	r.Use(middleware.NewAPIKeyRouteAuthorizer().Middleware())
	enabled := true
	RegisterCareerEvaluationRoutes(r.Group("/api/v1"), &handler.CareerEvaluationHandler{}, &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	require.Len(t, r.Routes(), 11)
	for _, route := range r.Routes() {
		path := route.Path
		for _, placeholder := range []string{":dataset_id", ":observation_id", ":native_id", ":openviking_id"} {
			path = strings.ReplaceAll(path, placeholder, "id")
		}
		out := httptest.NewRecorder()
		r.ServeHTTP(out, httptest.NewRequest(route.Method, path, nil))
		require.Equal(t, 403, out.Code)
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	}
}
