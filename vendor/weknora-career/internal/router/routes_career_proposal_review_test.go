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

func TestCareerProposalReviewRoutesPrivate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	enabled := true
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(types.WithTenantAPIKeyScope(c.Request.Context(), types.TenantAPIKeyScope{FullAccess: true}))
		c.Next()
	})
	r.Use(middleware.NewAPIKeyRouteAuthorizer().Middleware())
	RegisterCareerProposalReviewRoutes(r.Group("/api/v1"), &handler.CareerProposalReviewHandler{}, &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	registered := map[string]bool{}
	for _, route := range r.Routes() {
		registered[route.Method+" "+route.Path] = true
	}
	for _, route := range []struct{ method, template, path string }{
		{"GET", "composition-generations/:run_id/review", "composition-generations/id/review"},
		{"PUT", "composition-generations/:run_id/review", "composition-generations/id/review"},
		{"POST", "composition-generations/:run_id/approved-versions", "composition-generations/id/approved-versions"},
		{"GET", "approved-versions/:approved_id", "approved-versions/id"},
		{"GET", "resume-compositions/:composition_id/approved-versions", "resume-compositions/id/approved-versions"},
	} {
		require.True(t, registered[route.method+" /api/v1/career/"+route.template])
		out := httptest.NewRecorder()
		r.ServeHTTP(out, httptest.NewRequest(route.method, "/api/v1/career/"+route.path, nil))
		require.Equal(t, 403, out.Code)
	}
}
