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

func TestCareerDiagnosisRoutesDenyMachineKeys(t *testing.T) {
	gin.SetMode(gin.TestMode)
	enabled := true
	r := gin.New()
	gate := middleware.NewAPIKeyRouteAuthorizer()
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(types.WithTenantAPIKeyScope(c.Request.Context(), types.TenantAPIKeyScope{FullAccess: true}))
		c.Next()
	})
	r.Use(gate.Middleware())
	RegisterCareerDiagnosisRoutes(r.Group("/api/v1"), &handler.CareerDiagnosisHandler{}, &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	for _, route := range []struct{ method, path string }{{"GET", "diagnosis-capabilities"}, {"POST", "resumes/r/versions/v/model-diagnoses"}, {"GET", "resumes/r/versions/v/model-diagnoses"}, {"GET", "model-diagnoses/r"}, {"POST", "model-diagnoses/r/calls/c/intents"}, {"GET", "diagnosis-intents/i"}, {"POST", "diagnosis-intents/i/confirm"}, {"POST", "model-diagnoses/r/cancel"}, {"GET", "model-diagnoses/r/findings"}, {"GET", "model-diagnoses/r/review"}, {"PUT", "model-diagnoses/r/review"}} {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			out := httptest.NewRecorder()
			r.ServeHTTP(out, httptest.NewRequest(route.method, "/api/v1/career/"+route.path, nil))
			require.Equal(t, 403, out.Code, out.Body.String())
		})
	}
}
