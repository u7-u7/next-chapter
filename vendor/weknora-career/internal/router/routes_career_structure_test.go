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

func TestCareerStructureRoutesDenyMachineKeys(t *testing.T) {
	gin.SetMode(gin.TestMode)
	enabled := true
	r := gin.New()
	gate := middleware.NewAPIKeyRouteAuthorizer()
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(types.WithTenantAPIKeyScope(c.Request.Context(), types.TenantAPIKeyScope{FullAccess: true}))
		c.Next()
	})
	r.Use(gate.Middleware())
	RegisterCareerStructureRoutes(r.Group("/api/v1"), &handler.CareerStructureHandler{}, &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	for _, route := range []struct{ method, path string }{{"POST", "resumes/id/versions/version/diagnosis"}, {"GET", "resumes/id/versions/version/structures"}, {"POST", "resumes/id/versions/version/structures"}, {"GET", "jobs/id/versions/version/structures"}, {"POST", "jobs/id/versions/version/structures"}, {"GET", "structures/set"}, {"PUT", "structures/set"}, {"GET", "structures/set/revisions"}} {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			out := httptest.NewRecorder()
			r.ServeHTTP(out, httptest.NewRequest(route.method, "/api/v1/career/"+route.path, nil))
			require.Equal(t, 403, out.Code, out.Body.String())
		})
	}
}
