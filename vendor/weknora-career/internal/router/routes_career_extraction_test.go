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

func TestCareerExtractionRoutesDenyMachineKeys(t *testing.T) {
	gin.SetMode(gin.TestMode)
	enabled := true
	r := gin.New()
	gate := middleware.NewAPIKeyRouteAuthorizer()
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(types.WithTenantAPIKeyScope(c.Request.Context(), types.TenantAPIKeyScope{FullAccess: true}))
		c.Next()
	})
	r.Use(gate.Middleware())
	RegisterCareerExtractionRoutes(r.Group("/api/v1"), &handler.CareerExtractionHandler{}, &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	for _, route := range []struct{ method, path string }{{"GET", "extraction-capabilities"}, {"GET", "resumes/id/versions/version/extractions"}, {"POST", "resumes/id/versions/version/extractions"}, {"GET", "extractions/run"}, {"GET", "extractions/run/output"}, {"POST", "extractions/run/cancel"}, {"POST", "extractions/run/retry"}} {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			out := httptest.NewRecorder()
			r.ServeHTTP(out, httptest.NewRequest(route.method, "/api/v1/career/"+route.path, nil))
			require.Equal(t, 403, out.Code, out.Body.String())
		})
	}
	queue, ok := types.QueueForTaskType(types.TypeCareerExtraction)
	require.True(t, ok)
	require.Equal(t, types.QueueDefault, queue)
}
