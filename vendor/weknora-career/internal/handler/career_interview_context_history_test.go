package handler

import (
	"context"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"strings"
	"testing"
)

type contextHistoryDouble struct {
	calls int
	rows  []types.CareerInterviewRunHistoryItem
}

func (s *contextHistoryDouble) ListContextRuns(context.Context, string, int, int) ([]types.CareerInterviewRunHistoryItem, int64, error) {
	s.calls++
	return s.rows, int64(len(s.rows)), nil
}
func TestCareerInterviewContextHistoryStrictPagingAndTombstone(t *testing.T) {
	for _, query := range []string{"?limit=0", "?limit=2&limit=3", "?owner=x", "?offset=-1"} {
		s := &contextHistoryDouble{}
		r := gin.New()
		r.Use(middleware.ErrorHandler())
		r.GET("/sessions/:session_id/history", NewCareerInterviewContextHistoryHandler(s).List)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/sessions/id/history"+query, nil))
		require.Equal(t, 422, w.Code)
		require.Zero(t, s.calls)
	}
	for _, malformed := range []bool{false, true} {
		s := &contextHistoryDouble{rows: []types.CareerInterviewRunHistoryItem{{Kind: "tombstone", Tombstone: &types.CareerInterviewRunTombstone{ID: "opaque", Status: "unknown", Reason: "context_deleted", DeliveryMayHaveOccurred: true}}}}
		if malformed {
			s.rows[0].Run = &types.CareerInterviewRunRecord{ModelID: "SECRET"}
		}
		r := gin.New()
		r.Use(middleware.ErrorHandler())
		r.GET("/sessions/:session_id/history", NewCareerInterviewContextHistoryHandler(s).List)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/sessions/id/history", strings.NewReader("")))
		require.NotContains(t, w.Body.String(), "SECRET")
		if malformed {
			require.Equal(t, 409, w.Code)
		} else {
			require.Equal(t, 200, w.Code)
			require.Contains(t, w.Body.String(), `"kind":"tombstone"`)
			require.NotContains(t, w.Body.String(), `"model_id"`)
			require.Contains(t, w.Body.String(), `"limit":20`)
		}
	}
}
