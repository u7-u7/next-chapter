package router

import (
	"context"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/mcpserver"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"testing"
)

func TestCareerDeletionImpactProductionRoutesAndDeniedPrivacy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("LOCAL_STORAGE_BASE_DIR", t.TempDir())
	t.Setenv("WEKNORA_WEB_DIR", "")
	r := NewRouter(RouterParams{Config: &config.Config{}, SystemHandler: &handler.SystemHandler{}, MCPServer: &mcpserver.Server{}, MCPEndpointService: &stubMCPEndpointServiceForRoutes{}, CareerDeletionImpactHandler: &handler.CareerDeletionImpactHandler{}, CareerInterviewContextHistoryHandler: &handler.CareerInterviewContextHistoryHandler{}})
	routes := map[string]bool{}
	for _, v := range r.Routes() {
		routes[v.Method+" "+v.Path] = true
	}
	for _, path := range []string{"POST /api/v1/career/deletion-impact-previews", "GET /api/v1/career/deletion-impact-previews/:preview_id", "POST /api/v1/career/deletion-impact-previews/:preview_id/apply", "GET /api/v1/career/interviews/:session_id/generation-history"} {
		require.True(t, routes[path], path)
	}
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest("GET", "/api/v1/career/deletion-impact-previews/id", nil))
	require.Equal(t, 401, out.Code)
	require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
}
func TestCareerDeletionImpactProductionRegistrationRejectsMachineKeys(t *testing.T) {
	enabled := true
	r := gin.New()
	r.Use(middleware.CareerPrivacy(), middleware.ErrorHandler(), middleware.NewAPIKeyRouteAuthorizer().Middleware())
	g := &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}}
	RegisterCareerDeletionImpactRoutes(r.Group("/api/v1"), &handler.CareerDeletionImpactHandler{}, g)
	RegisterCareerInterviewContextHistoryRoutes(r.Group("/api/v1"), &handler.CareerInterviewContextHistoryHandler{}, g)
	ctx := types.WithTenantAPIKeyScope(context.Background(), types.TenantAPIKeyScope{FullAccess: true})
	for _, v := range []struct{ method, path string }{{"POST", "/deletion-impact-previews"}, {"GET", "/deletion-impact-previews/id"}, {"POST", "/deletion-impact-previews/id/apply"}, {"GET", "/interviews/id/generation-history"}} {
		out := httptest.NewRecorder()
		r.ServeHTTP(out, httptest.NewRequest(v.method, "/api/v1/career"+v.path, nil).WithContext(ctx))
		require.Equal(t, 403, out.Code, out.Body.String())
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	}
}
