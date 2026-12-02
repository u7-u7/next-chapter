package handler

import (
	"context"
	"errors"
	"fmt"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"strings"
	"testing"
)

type deletionHTTPDouble struct {
	calls int
	err   error
}

func (s *deletionHTTPDouble) Preview(context.Context, types.CareerDeletionPreviewWrite) (*types.CareerDeletionImpactPreview, error) {
	s.calls++
	return &types.CareerDeletionImpactPreview{}, s.err
}
func (s *deletionHTTPDouble) GetPreview(context.Context, string) (*types.CareerDeletionImpactPreview, error) {
	s.calls++
	return &types.CareerDeletionImpactPreview{}, s.err
}
func (s *deletionHTTPDouble) Apply(context.Context, string, types.CareerDeletionApplyWrite) (*types.CareerDeletionResult, error) {
	s.calls++
	return &types.CareerDeletionResult{Deleted: true, DatabaseState: "db_absence_verified", ExternalDeliveryState: "not_recalled"}, s.err
}
func deletionHTTP(s *deletionHTTPDouble, method, path, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	h := NewCareerDeletionImpactHandler(s)
	r.POST("/previews", h.Preview)
	r.GET("/previews/:preview_id", h.GetPreview)
	r.POST("/previews/:preview_id/apply", h.Apply)
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest(method, path, strings.NewReader(body)))
	return out
}
func TestCareerDeletionImpactHTTPStrictShapeAndNoMutationOnBadInput(t *testing.T) {
	for _, body := range []string{`null`, `{}`, `{"target":null}`, `{"target":{"kind":"memory","id":"id","expected_revision":1,"operation":"delete","owner":"fake"}}`, `{"target":{"kind":"memory","id":"id","expected_revision":1,"operation":"delete","operation":"reject"}}`, `{"target":{"kind":"memory","id":"id","expected_revision":null,"operation":"delete"}}`} {
		s := &deletionHTTPDouble{}
		w := deletionHTTP(s, "POST", "/previews", body)
		require.Equal(t, 422, w.Code, w.Body.String())
		require.Zero(t, s.calls)
	}
	for _, body := range []string{`{}`, `null`, `{"expected_digest":"digest","explicit_cascade_consent":false,"idempotency_key":"key"}`, `{"expected_digest":"digest","explicit_cascade_consent":null,"idempotency_key":"key"}`, `{"expected_digest":"digest","explicit_cascade_consent":true,"idempotency_key":"key","target":{"kind":"memory"}}`, `{"expected_digest":"digest","explicit_cascade_consent":true,"idempotency_key":"key","idempotency_key":"key2"}`} {
		s := &deletionHTTPDouble{}
		w := deletionHTTP(s, "POST", "/previews/id/apply", body)
		require.Equal(t, 422, w.Code, w.Body.String())
		require.Zero(t, s.calls)
	}
	for _, tc := range []struct{ path, body string }{{"/previews/id?", ""}, {"/previews/id?owner=x", ""}, {"/previews/id", "{}"}} {
		s := &deletionHTTPDouble{}
		w := deletionHTTP(s, "GET", tc.path, tc.body)
		require.Equal(t, 422, w.Code)
		require.Zero(t, s.calls)
	}
}
func TestCareerDeletionImpactHTTPFixedErrorsAndExplicitSuccess(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		reason string
	}{{types.ErrCareerCascadeConsentRequired, 409, "requires_explicit_cascade_consent"}, {types.ErrCareerDeletionPreviewStale, 409, "deletion_preview_stale"}, {types.ErrCareerContextDeleted, 404, "context_deleted"}, {types.ErrCareerMemoryContextChanged, 409, "memory_context_changed"}, {types.ErrCareerMemoryDependencyCycle, 409, "memory_dependency_cycle"}, {types.ErrCareerMemoryContextLimit, 422, "memory_context_limit"}, {types.ErrCareerMemoryContextUnavailable, 503, "memory_context_unavailable"}, {types.ErrCareerNotFound, 404, ""}, {types.ErrCareerForbidden, 403, ""}, {errors.New("SECRET transcript"), 503, ""}} {
		s := &deletionHTTPDouble{err: fmt.Errorf("SECRET transcript: %w", tc.err)}
		w := deletionHTTP(s, "GET", "/previews/id", "")
		require.Equal(t, tc.status, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "SECRET")
		if tc.reason != "" {
			require.Contains(t, w.Body.String(), tc.reason)
		}
		require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
	}
	s := &deletionHTTPDouble{}
	w := deletionHTTP(s, "POST", "/previews/id/apply", `{"expected_digest":"digest","explicit_cascade_consent":true,"idempotency_key":"key"}`)
	require.Equal(t, 200, w.Code)
	require.Contains(t, w.Body.String(), "not_recalled")
	require.Equal(t, 1, s.calls)
}

func TestCareerDeletionContextSentinelsCannotLeakWrappedAppError(t *testing.T) {
	private := apperrors.NewValidationError("SECRET body").WithDetails(map[string]any{"payload": "SECRET body"})
	for _, tc := range []struct {
		err    error
		status int
		reason string
	}{
		{errors.Join(private, types.ErrCareerCascadeConsentRequired), 409, "requires_explicit_cascade_consent"},
		{errors.Join(private, types.ErrCareerContextDeleted), 404, "context_deleted"},
		{errors.Join(private, types.ErrCareerContextDeleted, types.ErrCareerForbidden), 403, ""},
		{errors.Join(private, types.ErrCareerContextDeleted, types.ErrCareerNotFound), 404, ""},
	} {
		out := deletionHTTP(&deletionHTTPDouble{err: tc.err}, "GET", "/previews/id", "")
		require.Equal(t, tc.status, out.Code)
		require.NotContains(t, out.Body.String(), "SECRET")
		if tc.reason != "" {
			require.Contains(t, out.Body.String(), tc.reason)
		} else {
			require.NotContains(t, out.Body.String(), "context_deleted")
		}
	}
}
