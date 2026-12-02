package router

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestCareerEvaluationRunRoutesDenyMachineKeys(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.CareerPrivacy())
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(types.WithTenantAPIKeyScope(c.Request.Context(), types.TenantAPIKeyScope{FullAccess: true}))
		c.Next()
	})
	r.Use(middleware.NewAPIKeyRouteAuthorizer().Middleware())
	enabled := true
	RegisterCareerEvaluationRunRoutes(r.Group("/api/v1"), &handler.CareerEvaluationRunHandler{}, &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	require.Len(t, r.Routes(), 7)
	for _, route := range r.Routes() {
		path := strings.NewReplacer(":dataset_id", "id", ":run_id", "id", ":case_id", "case").Replace(route.Path)
		out := httptest.NewRecorder()
		r.ServeHTTP(out, httptest.NewRequest(route.Method, path, nil))
		require.Equal(t, 403, out.Code)
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	}
}
