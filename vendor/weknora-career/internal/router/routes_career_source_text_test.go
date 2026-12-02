package router

import (
	"context"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/mcpserver"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"testing"
)

type sourceTextRouteProbe struct{ calls int }

func (s *sourceTextRouteProbe) DOCX(context.Context, string) ([]byte, error) {
	s.calls++
	return []byte("synthetic-only"), nil
}
func TestCareerSourceTextProductionRouteRegistrationAndUnauthenticatedPrivacy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("LOCAL_STORAGE_BASE_DIR", t.TempDir())
	t.Setenv("WEKNORA_WEB_DIR", "")
	probe := &sourceTextRouteProbe{}
	r := NewRouter(RouterParams{Config: &config.Config{}, SystemHandler: &handler.SystemHandler{}, MCPServer: &mcpserver.Server{}, MCPEndpointService: &stubMCPEndpointServiceForRoutes{}, CareerSourceTextHandler: handler.NewCareerSourceTextHandler(probe)})
	found := false
	for _, route := range r.Routes() {
		if route.Method == "GET" && route.Path == "/api/v1/career/extractions/:run_id/text.docx" {
			found = true
		}
	}
	require.True(t, found)
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest("GET", "/api/v1/career/extractions/"+uuid.NewString()+"/text.docx", nil))
	require.Equal(t, 401, out.Code, out.Body.String())
	require.Zero(t, probe.calls)
	require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	require.Equal(t, "nosniff", out.Header().Get("X-Content-Type-Options"))
	require.Empty(t, out.Header().Get("Content-Disposition"))
}
func TestCareerSourceTextRegisteredRouteRealPrivacyAPIKeyAndViewerGuards(t *testing.T) {
	gin.SetMode(gin.TestMode)
	enabled := true
	for _, tc := range []struct {
		name         string
		role         types.TenantRole
		machine      bool
		rawMalformed bool
		status       int
	}{{"viewer", types.TenantRoleViewer, false, false, 200}, {"normalized-invalid-is-viewer", types.TenantRole("invalid"), false, false, 200}, {"malformed-raw-caller-defensive-rejection", types.TenantRole("invalid"), false, true, 403}, {"machine-fullaccess", types.TenantRoleOwner, true, false, 403}} {
		t.Run(tc.name, func(t *testing.T) {
			probe := &sourceTextRouteProbe{}
			r := gin.New()
			r.Use(middleware.CareerPrivacy(), middleware.ErrorHandler(), middleware.NewAPIKeyRouteAuthorizer().Middleware())
			RegisterCareerSourceTextRoutes(r.Group("/api/v1"), handler.NewCareerSourceTextHandler(probe), &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
			caller := types.Caller{TenantID: 11, UserID: "synthetic-viewer", Role: tc.role}
			ctx := types.WithCaller(context.Background(), caller)
			if tc.rawMalformed {
				// Defensive malformed context, not a value produced by real Auth:
				// WithCaller normalizes an unsupported role to the existing viewer fallback.
				ctx = context.WithValue(context.Background(), types.CallerContextKey, caller)
				require.Equal(t, types.TenantRole("invalid"), types.CallerFromContext(ctx).Role)
			} else if tc.role == types.TenantRole("invalid") {
				require.Equal(t, types.TenantRoleViewer, types.CallerFromContext(ctx).Role)
			}
			if tc.machine {
				ctx = types.WithTenantAPIKeyScope(ctx, types.TenantAPIKeyScope{FullAccess: true})
			}
			out := httptest.NewRecorder()
			r.ServeHTTP(out, httptest.NewRequest("GET", "/api/v1/career/extractions/"+uuid.NewString()+"/text.docx", nil).WithContext(ctx))
			require.Equal(t, tc.status, out.Code, out.Body.String())
			require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
			require.Equal(t, "nosniff", out.Header().Get("X-Content-Type-Options"))
			if tc.status == 200 {
				require.Equal(t, 1, probe.calls)
			} else {
				require.Zero(t, probe.calls)
				require.Empty(t, out.Header().Get("Content-Disposition"))
			}
		})
	}
}
