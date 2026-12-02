package handler

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type retentionHTTPDouble struct {
	interfaces.CareerRetentionService
	calls int
	err   error
}

func (s *retentionHTTPDouble) Get(context.Context) (*types.CareerRetentionPage, error) {
	s.calls++
	return &types.CareerRetentionPage{}, s.err
}
func (s *retentionHTTPDouble) SetDisabled(context.Context, types.CareerRetentionSettingsWrite) (*types.CareerRetentionPage, error) {
	s.calls++
	return &types.CareerRetentionPage{}, s.err
}
func (s *retentionHTTPDouble) Preview(context.Context, types.CareerRetentionSettingsWrite) (*types.CareerRetentionPreview, error) {
	s.calls++
	return &types.CareerRetentionPreview{}, s.err
}
func (s *retentionHTTPDouble) Confirm(context.Context, string, types.CareerRetentionConfirmWrite) (*types.CareerRetentionConfirmation, error) {
	s.calls++
	return &types.CareerRetentionConfirmation{}, s.err
}

func retentionHTTP(s *retentionHTTPDouble, method, path, body string, machine bool) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		ctx := types.WithPrincipal(context.WithValue(c.Request.Context(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
		if machine {
			ctx = types.WithTenantAPIKeyScope(ctx, types.TenantAPIKeyScope{FullAccess: true})
		}
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	h := NewCareerRetentionHandler(s)
	r.GET("/policy", h.Get)
	r.PUT("/policy", h.SetDisabled)
	r.POST("/policy/previews", h.Preview)
	r.POST("/policy/previews/:preview_id/confirm", h.Confirm)
	out := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(out, req)
	return out
}

func TestCareerRetentionHTTPRejectsUnknownDuplicateNullAndQueryWithoutPrivateLookup(t *testing.T) {
	for _, body := range []string{`{"expected_revision":0,"resume_days":30,"job_days":0,"owner":"bob"}`, `{"expected_revision":0,"resume_days":30,"resume_days":1,"job_days":0}`, `{"expected_revision":null,"resume_days":30,"job_days":0}`, `{"expected_revision":0,"resume_days":30}`, `{"expected_revision":0,"resume_days":30,"job_days":0}{}`} {
		s := &retentionHTTPDouble{}
		out := retentionHTTP(s, "PUT", "/policy", body, false)
		require.Contains(t, []int{400, 422}, out.Code)
		require.Zero(t, s.calls)
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	}
	for _, request := range []struct{ method, path, body string }{{"GET", "/policy?owner=bob", ""}, {"GET", "/policy", "{}"}, {"POST", "/policy/previews/x/confirm", `{"expected_digest":"x","explicit_automatic_cascade_consent":null,"idempotency_key":"x"}`}} {
		s := &retentionHTTPDouble{}
		out := retentionHTTP(s, request.method, request.path, request.body, false)
		require.Contains(t, []int{400, 422}, out.Code)
		require.Zero(t, s.calls)
	}
}

func TestCareerRetentionHTTPPreservesSafeDenialsAndNeverEchoesJoinedPrivateErrors(t *testing.T) {
	for _, item := range []struct {
		err  error
		code int
	}{{types.ErrCareerForbidden, 403}, {types.ErrCareerNotFound, 404}, {types.ErrCareerRetentionPreviewStale, 409}, {types.ErrCareerRetentionLimit, 422}, {errors.New("driver"), 503}} {
		err := errors.Join(item.err, apperrors.NewBadRequestError("SYNTHETIC_PRIVATE_RETENTION_TITLE"))
		out := retentionHTTP(&retentionHTTPDouble{err: err}, "GET", "/policy", "", false)
		require.Equal(t, item.code, out.Code)
		require.NotContains(t, out.Body.String(), "SYNTHETIC_PRIVATE")
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	}
	s := &retentionHTTPDouble{}
	out := retentionHTTP(s, "GET", "/policy", "", true)
	require.Equal(t, 403, out.Code)
	require.Zero(t, s.calls)
}
