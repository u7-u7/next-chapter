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

func TestCareerDocumentRoutesDefaultDenyAPIKeys(t *testing.T) {
	gin.SetMode(gin.TestMode)
	enabled := true
	gate := middleware.NewAPIKeyRouteAuthorizer()
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(types.WithTenantAPIKeyScope(c.Request.Context(), types.TenantAPIKeyScope{FullAccess: true}))
		c.Next()
	})
	r.Use(gate.Middleware())
	RegisterCareerDocumentRoutes(r.Group("/api/v1"), &handler.CareerDocumentHandler{}, &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	for _, route := range []struct{ method, path string }{{"GET", "resumes"}, {"POST", "resumes"}, {"GET", "resumes/id"}, {"DELETE", "resumes/id"}, {"POST", "resumes/id/versions"}, {"GET", "resumes/id/versions/version/download"}, {"GET", "jobs"}, {"POST", "jobs"}, {"GET", "jobs/id"}, {"PUT", "jobs/id"}, {"DELETE", "jobs/id"}, {"POST", "jobs/files"}, {"POST", "jobs/id/file-versions"}, {"GET", "jobs/id/versions/version/download"}} {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			r.ServeHTTP(response, httptest.NewRequest(route.method, "/api/v1/career/"+route.path, nil))
			require.Equal(t, 403, response.Code, response.Body.String())
		})
	}
}

func TestCareerJobFileStaticRouteIsNotDocumentID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	var matched string
	r.Use(func(c *gin.Context) { matched = c.FullPath(); c.AbortWithStatus(204) })
	enabled := true
	RegisterCareerDocumentRoutes(r.Group("/api/v1"), &handler.CareerDocumentHandler{}, &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	for _, tc := range []struct{ method, path, route string }{
		{"POST", "/api/v1/career/jobs/files", "/api/v1/career/jobs/files"},
		{"POST", "/api/v1/career/jobs/id/file-versions", "/api/v1/career/jobs/:id/file-versions"},
		{"GET", "/api/v1/career/jobs/id/versions/ver/download", "/api/v1/career/jobs/:id/versions/:version_id/download"},
	} {
		out := httptest.NewRecorder()
		r.ServeHTTP(out, httptest.NewRequest(tc.method, tc.path, nil))
		require.Equal(t, 204, out.Code)
		require.Equal(t, tc.route, matched)
	}
}
