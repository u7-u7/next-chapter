package handler

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/careercompositionmodel"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type consentServiceDouble struct {
	calls   int
	err     error
	options []types.CareerRewriteOptions
}

func (s *consentServiceDouble) Issue(_ context.Context, _ string, _ int, _ string, _ string, options ...types.CareerRewriteOptions) (*types.CareerGenerationIntentView, error) {
	s.calls++
	s.options = options
	return &types.CareerGenerationIntentView{Provider: "synthetic", Destination: "https://example.invalid"}, s.err
}
func (s *consentServiceDouble) GetIntent(context.Context, string) (*types.CareerGenerationIntentView, error) {
	s.calls++
	return &types.CareerGenerationIntentView{}, s.err
}
func (s *consentServiceDouble) Confirm(context.Context, string, bool, string) (*types.CareerGenerationRun, error) {
	s.calls++
	return &types.CareerGenerationRun{Status: "queued"}, s.err
}
func (s *consentServiceDouble) GetRun(context.Context, string) (*types.CareerGenerationRun, error) {
	s.calls++
	return &types.CareerGenerationRun{}, s.err
}
func (s *consentServiceDouble) Cancel(context.Context, string) (*types.CareerGenerationRun, error) {
	s.calls++
	return &types.CareerGenerationRun{Status: "cancelled", DeliveryMayHaveOccurred: true}, s.err
}
func consentHTTP(t *testing.T, s *consentServiceDouble, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	h := NewCareerGenerationConsentHandler(s)
	r.POST("/resume-compositions/:composition_id/generation-intents", h.Issue)
	r.GET("/generation-intents/:intent_id", h.GetIntent)
	r.POST("/generation-intents/:intent_id/confirm", h.Confirm)
	r.GET("/composition-generations/:run_id", h.GetRun)
	r.POST("/composition-generations/:run_id/cancel", h.Cancel)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
	return w
}
func TestCareerGenerationConsentHTTPStrictExplicitApproval(t *testing.T) {
	for _, body := range []string{`{}`, `null`, `{"approved":false,"idempotency_key":"x"}`, `{"approved":null,"idempotency_key":"x"}`, `{"approved":true,"idempotency_key":null}`, `{"approved":true,"approved":false,"idempotency_key":"x"}`, `{"approved":true,"idempotency_key":"x","owner_id":"mallory"}`, `{"approved":true,"idempotency_key":"x","model_digest":"pretend"}`} {
		s := &consentServiceDouble{}
		w := consentHTTP(t, s, "POST", "/generation-intents/x/confirm", body)
		require.Equal(t, 422, w.Code, w.Body.String())
		require.Zero(t, s.calls)
	}
	s := &consentServiceDouble{}
	w := consentHTTP(t, s, "POST", "/generation-intents/x/confirm", `{"approved":true,"idempotency_key":"stable-key"}`)
	require.Equal(t, 202, w.Code)
	require.Contains(t, w.Body.String(), "queued")
	require.Equal(t, 1, s.calls)
}
func TestCareerGenerationConsentHTTPPrepareAndErrors(t *testing.T) {
	for _, body := range []string{`{"expected_revision":2,"model_id":"x","raw_prompt":"secret"}`, `{"expected_revision":2,"model_id":null}`, `{"expected_revision":2,"model_id":"x","parent_run_id":null}`, `{"expected_revision":2,"model_id":"x","payload_digest":"forged"}`} {
		s := &consentServiceDouble{}
		w := consentHTTP(t, s, "POST", "/resume-compositions/x/generation-intents", body)
		require.Equal(t, 422, w.Code, w.Body.String())
		require.Zero(t, s.calls)
	}
	s := &consentServiceDouble{}
	require.Equal(t, 201, consentHTTP(t, s, "POST", "/resume-compositions/x/generation-intents", `{"expected_revision":2,"model_id":"x"}`).Code)
	for _, tc := range []struct {
		err  error
		code int
	}{{careercompositionmodel.Unavailable, 503}, {types.ErrCareerNotFound, 404}, {types.ErrCareerConflict, 409}, {types.ErrCareerGenerationLimit, 409}, {types.ErrCareerGenerationInvalid, 422}, {errors.New("private sql source payload"), 503}} {
		w := consentHTTP(t, &consentServiceDouble{err: tc.err}, "GET", "/generation-intents/x", "")
		require.Equal(t, tc.code, w.Code)
		require.NotContains(t, w.Body.String(), "private sql")
	}
	s = &consentServiceDouble{}
	require.Equal(t, 422, consentHTTP(t, s, "POST", "/composition-generations/x/cancel", `{"owner":"mallory"}`).Code)
	require.Zero(t, s.calls)
	w := consentHTTP(t, s, "POST", "/composition-generations/x/cancel", `{}`)
	require.Equal(t, 200, w.Code)
	require.Contains(t, w.Body.String(), `"delivery_may_have_occurred":true`)
}

func TestCareerGenerationConsentSlotErrorsAreActionableAndSafe(t *testing.T) {
	for _, tc := range []struct {
		err    error
		reason string
	}{
		{types.ErrCareerGenerationLegacyBlocked, "legacy_generation_history_blocked"},
		{types.ErrCareerGenerationDisclosureStale, "generation_disclosure_stale"},
	} {
		out := consentHTTP(t, &consentServiceDouble{err: tc.err}, "POST", "/generation-intents/id/confirm", `{"approved":true,"idempotency_key":"key"}`)
		require.Equal(t, 409, out.Code)
		require.Contains(t, out.Body.String(), tc.reason)
	}
}

func TestCareerGenerationConsentHTTPRewriteReasonOptIn(t *testing.T) {
	base := `{"expected_revision":2,"model_id":"synthetic","operation":"rewrite","rewrite_target_ids":["11111111-1111-4111-8111-111111111111"]`
	for _, suffix := range []string{"}", `,"include_rewrite_reason":false}`, `,"include_rewrite_reason":true}`} {
		service := &consentServiceDouble{}
		out := consentHTTP(t, service, "POST", "/resume-compositions/x/generation-intents", base+suffix)
		require.Equal(t, 201, out.Code, out.Body.String())
		require.Len(t, service.options, 1)
		require.Equal(t, strings.Contains(suffix, ":true"), service.options[0].IncludeRewriteReason)
	}
	for _, body := range []string{base + `,"include_rewrite_reason":null}`, base + `,"include_rewrite_reason":"true"}`, base + `,"include_rewrite_reason":true,"include_rewrite_reason":false}`, `{"expected_revision":2,"model_id":"synthetic","include_rewrite_reason":true}`, `{"expected_revision":2,"model_id":"synthetic","include_rewrite_reason":false}`} {
		service := &consentServiceDouble{}
		out := consentHTTP(t, service, "POST", "/resume-compositions/x/generation-intents", body)
		require.Equal(t, 422, out.Code, out.Body.String())
		require.Zero(t, service.calls)
	}
}
