package router

import (
	"context"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"testing"
)

func TestCareerGenerationRoutesDenyMachineKeys(t *testing.T) {
	gin.SetMode(gin.TestMode)
	enabled := true
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(types.WithTenantAPIKeyScope(c.Request.Context(), types.TenantAPIKeyScope{FullAccess: true}))
		c.Next()
	})
	r.Use(middleware.NewAPIKeyRouteAuthorizer().Middleware())
	RegisterCareerGenerationRoutes(r.Group("/api/v1"), &handler.CareerGenerationConsentHandler{}, &handler.CareerGenerationCapabilitiesHandler{}, &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}})
	for _, route := range []struct{ method, path string }{{"GET", "generation-capabilities"}, {"POST", "resume-compositions/id/generation-intents"}, {"GET", "generation-intents/id"}, {"POST", "generation-intents/id/confirm"}, {"GET", "composition-generations/id"}, {"POST", "composition-generations/id/cancel"}} {
		t.Run(route.method+route.path, func(t *testing.T) {
			out := httptest.NewRecorder()
			r.ServeHTTP(out, httptest.NewRequest(route.method, "/api/v1/career/"+route.path, nil))
			require.Equal(t, 403, out.Code, out.Body.String())
		})
	}
	queue, ok := types.QueueForTaskType(types.TypeCareerGeneration)
	require.True(t, ok)
	require.Equal(t, types.QueueDefault, queue)
}

func TestCareerGenerationTaskProjectionIsPrivate(t *testing.T) {
	for _, state := range []asynq.TaskState{asynq.TaskStatePending, asynq.TaskStateActive, asynq.TaskStateRetry, asynq.TaskStateArchived, asynq.TaskStateCompleted} {
		_, err := projectRuntimeTask(&asynq.TaskInfo{Type: types.TypeCareerGeneration, State: state, LastErr: "private"}, runtimeWorkerMetadata{})
		require.ErrorIs(t, err, asynq.ErrTaskNotFound)
	}
}

func TestCareerGenerationBypassesGenericObservation(t *testing.T) {
	observed, calls := 0, 0
	observer := func(next asynq.Handler) asynq.Handler {
		return asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error { observed++; return next.ProcessTask(ctx, task) })
	}
	h := withoutPrivateGenerationObservation(observer)(asynq.HandlerFunc(func(context.Context, *asynq.Task) error { calls++; return nil }))
	require.NoError(t, h.ProcessTask(context.Background(), asynq.NewTask(types.TypeCareerGeneration, []byte(`{"run_id":"private"}`))))
	require.Equal(t, 0, observed)
	require.Equal(t, 1, calls)
	require.NoError(t, h.ProcessTask(context.Background(), asynq.NewTask(types.TypeDocumentProcess, nil)))
	require.Equal(t, 1, observed)
	require.Equal(t, 2, calls)
}
