package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
)

func careerLogRouter(output *bytes.Buffer) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.ContextWithFallback = true
	log := logrus.New()
	log.SetOutput(output)
	log.SetFormatter(&logrus.JSONFormatter{})
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), types.LoggerContextKey, logrus.NewEntry(log)))
		c.Next()
	})
	router.Use(Logger(), Recovery())
	return router
}

func TestCareerLoggerNeverReadsOrBuffersPrivateBodies(t *testing.T) {
	for _, contentType := range []string{"application/json", "text/plain", "multipart/form-data; boundary=synthetic"} {
		t.Run(contentType, func(t *testing.T) {
			var logs bytes.Buffer
			router := careerLogRouter(&logs)
			payload := `{"text":"synthetic-private-source-not-for-logs"}`
			counter := &countingBody{Reader: strings.NewReader(payload)}
			router.POST("/api/v1/career/jobs/:id", func(c *gin.Context) {
				if counter.read != 0 {
					t.Fatalf("logger read %d private bytes before handler", counter.read)
				}
				if _, wrapped := c.Writer.(*loggerResponseBodyWriter); wrapped {
					t.Fatal("private response is being buffered")
				}
				body, err := io.ReadAll(c.Request.Body)
				if err != nil || string(body) != payload {
					t.Fatalf("handler body changed: %q (%v)", body, err)
				}
				_ = c.Error(errors.New("synthetic-private-error-not-for-logs"))
				c.Data(http.StatusBadGateway, "application/json", body)
			})
			request := httptest.NewRequest(http.MethodPost, "/api/v1/career/jobs/private-path?text=private-query", nil)
			request.Body = counter
			request.Header.Set("Content-Type", contentType)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != http.StatusBadGateway || response.Body.String() != payload {
				t.Fatalf("response changed: %d %q", response.Code, response.Body.String())
			}
			for _, forbidden := range []string{"synthetic-private", "private-path", "private-query", "request_body", "response_body"} {
				if strings.Contains(logs.String(), forbidden) {
					t.Fatalf("private data in access log: %s", forbidden)
				}
			}
			var fields map[string]any
			if err := json.Unmarshal(logs.Bytes(), &fields); err != nil {
				t.Fatalf("expected structured access metadata: %v", err)
			}
			if fields["path"] != "/api/v1/career/jobs/:id" || fields["status_code"] != float64(http.StatusBadGateway) {
				t.Fatalf("missing safe metadata: %#v", fields)
			}
			if _, leaked := fields["error"]; leaked {
				t.Fatal("raw private error logged")
			}
		})
	}
}

func TestCareerLoggerUnknownRoutesAndDownloadsRemainPrivate(t *testing.T) {
	for _, target := range []string{"/api/v1/career?text=private-query", "/api/v1/career/unknown-private-path?text=private-query", "/api/v1/career/resumes/one/download"} {
		t.Run(target, func(t *testing.T) {
			var logs bytes.Buffer
			router := careerLogRouter(&logs)
			router.GET("/api/v1/career/resumes/:id/download", func(c *gin.Context) {
				if _, wrapped := c.Writer.(*loggerResponseBodyWriter); wrapped {
					t.Fatal("private binary response buffered")
				}
				c.Data(http.StatusOK, "application/pdf", []byte("synthetic-private-file"))
			})
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, target, nil))
			for _, forbidden := range []string{"private-query", "unknown-private-path", "synthetic-private", "response_body"} {
				if strings.Contains(logs.String(), forbidden) {
					t.Fatalf("private URL/body in log: %s", forbidden)
				}
			}
		})
	}
}

func TestCareerRecoveryDoesNotEchoOrLogPanicContent(t *testing.T) {
	var logs bytes.Buffer
	router := careerLogRouter(&logs)
	router.GET("/api/v1/career/resumes/:id", func(c *gin.Context) {
		panic("synthetic-private-panic-content")
	})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/career/resumes/test", nil))
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d", response.Code)
	}
	if strings.Contains(response.Body.String()+logs.String(), "synthetic-private-panic-content") {
		t.Fatal("private panic value leaked")
	}
	if !strings.Contains(logs.String(), "stacktrace") || !strings.Contains(response.Body.String(), "Career request failed unexpectedly") {
		t.Fatal("safe recovery diagnostics missing")
	}
}

func TestCareerLogBoundaryDoesNotMatchSiblingRoutes(t *testing.T) {
	for _, path := range []string{"/api/v1/career-extra", "/api/v1/careers", "/career/profile"} {
		if isCareerRequest(path) {
			t.Fatalf("unrelated route matched: %q", path)
		}
	}
}
