package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestCareerPrivacyAppliesBeforeAuthenticationAndKeepsExistingVary(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, status := range []int{http.StatusOK, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusServiceUnavailable} {
		router := gin.New()
		router.Use(func(c *gin.Context) { c.Header("Vary", "Origin"); c.Next() })
		router.Use(CareerPrivacy())
		// An Auth-like abort occurs before any domain handler executes.
		router.Use(func(c *gin.Context) { c.AbortWithStatus(status) })
		router.GET("/api/v1/career/profile", func(c *gin.Context) { t.Fatal("handler must not run") })
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/career/profile", nil))
		if response.Code != status || response.Header().Get("Cache-Control") != "private, no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("private cache boundary missing: %d %#v", response.Code, response.Header())
		}
		vary := strings.Join(response.Header().Values("Vary"), ",")
		for _, token := range []string{"Origin", "Authorization", "X-Tenant-ID"} {
			if !strings.Contains(vary, token) {
				t.Fatalf("missing Vary %s: %q", token, vary)
			}
		}
	}
}

func TestCareerPrivacyDoesNotChangeOtherResponseCaching(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(CareerPrivacy())
	router.GET("/api/v1/career-external", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/career-external", nil))
	if response.Header().Get("Cache-Control") != "" || response.Header().Get("Vary") != "" {
		t.Fatalf("unrelated response changed: %#v", response.Header())
	}
}
