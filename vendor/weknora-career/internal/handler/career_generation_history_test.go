package handler

import (
	"context"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"testing"
)

type generationHistoryServiceDouble struct {
	calls         int
	err           error
	limit, offset int
}

func (s *generationHistoryServiceDouble) List(_ context.Context, id string, limit, offset int, operations ...string) ([]*types.CareerGenerationRun, int64, error) {
	s.calls++
	s.limit = limit
	s.offset = offset
	return []*types.CareerGenerationRun{{ID: "run", CompositionID: id, BoundaryRevision: 2, Status: "unknown", DeliveryMayHaveOccurred: true, ModelDigest: "secret-model", PayloadDigest: "secret-payload", TenantID: 999, SubjectID: "secret-owner"}}, 21, s.err
}
func TestCareerGenerationHistoryHTTPStrictPrivatePage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := &generationHistoryServiceDouble{}
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	h := NewCareerGenerationHistoryHandler(s)
	r.GET("/resume-compositions/:composition_id/generations", h.List)
	for _, query := range []string{"?limit=0", "?limit=101", "?offset=-1", "?offset=10001", "?limit=x", "?limit=20&limit=20", "?owner=someone", "?parent_run_id=run", "?offset=", "?limit=20;offset=1"} {
		out := httptest.NewRecorder()
		r.ServeHTTP(out, httptest.NewRequest("GET", "/resume-compositions/id/generations"+query, nil))
		require.Equal(t, 422, out.Code)
		require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	}
	require.Zero(t, s.calls)
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest("GET", "/resume-compositions/id/generations?limit=20&offset=20", nil))
	require.Equal(t, 200, out.Code)
	require.Contains(t, out.Body.String(), `"total":21`)
	require.Contains(t, out.Body.String(), `"delivery_may_have_occurred":true`)
	require.NotContains(t, out.Body.String(), "secret-")
	require.Contains(t, out.Header().Get("Cache-Control"), "no-store")
	require.Equal(t, 20, s.offset)
	s.err = types.ErrCareerNotFound
	out = httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest("GET", "/resume-compositions/id/generations", nil))
	require.Equal(t, 404, out.Code)
	require.NotContains(t, out.Body.String(), "secret-")
}
