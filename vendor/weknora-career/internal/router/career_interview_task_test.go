package router

import (
	"bytes"
	"context"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewruntime"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCareerInterviewTaskBypassesGenericObserversAndRecoverLogging(t *testing.T) {
	old := logger.GetLogger(context.Background()).Logger.Out
	var logs bytes.Buffer
	logger.SetOutput(&logs)
	t.Cleanup(func() { logger.SetOutput(old) })
	observed := 0
	observer := func(next asynq.Handler) asynq.Handler {
		return asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error { observed++; return next.ProcessTask(ctx, task) })
	}
	// This is the production order: dead-letter, safe recovery, background, trace.
	mux := asynq.NewServeMux()
	installTaskObservationMiddleware(mux, observer, observer)
	mux.HandleFunc(types.TypeCareerInterviewGeneration, func(context.Context, *asynq.Task) error { panic("SYNTHETIC_PRIVATE_SECRET") })
	mux.HandleFunc(types.TypeDocumentProcess, func(context.Context, *asynq.Task) error { panic("nonprivate-marker") })
	require.NoError(t, mux.ProcessTask(context.Background(), asynq.NewTask(types.TypeCareerInterviewGeneration, []byte(`{"run_id":"private"}`))))
	require.Zero(t, observed)
	require.NotContains(t, logs.String(), "SYNTHETIC_PRIVATE_SECRET")
	require.Empty(t, logs.String())
	err := mux.ProcessTask(context.Background(), asynq.NewTask(types.TypeDocumentProcess, nil))
	require.Error(t, err)
	require.Contains(t, err.Error(), "nonprivate-marker")
	require.Equal(t, 2, observed)
	require.Contains(t, logs.String(), "nonprivate-marker")
}
func TestCareerInterviewTaskAsyncRegistrationAndPrivateProjection(t *testing.T) {
	mux := asynq.NewServeMux()
	runtime := careerinterviewruntime.New(nil, nil, nil, nil, nil)
	registerCareerInterviewTask(mux, runtime)
	require.NoError(t, mux.ProcessTask(context.Background(), asynq.NewTask(types.TypeCareerInterviewGeneration, []byte(`{"run_id":"invalid"}`))))
	queue, ok := types.QueueForTaskType(types.TypeCareerInterviewGeneration)
	require.True(t, ok)
	require.Equal(t, types.QueueDefault, queue)
	for _, state := range []asynq.TaskState{asynq.TaskStatePending, asynq.TaskStateActive, asynq.TaskStateRetry, asynq.TaskStateArchived, asynq.TaskStateCompleted} {
		// Transport IDs are ordinary broker UUIDs; privacy must follow task type.
		_, err := projectRuntimeTask(&asynq.TaskInfo{ID: "8fbd6f5c-9914-40d2-87de-450fd091c811", Type: types.TypeCareerInterviewGeneration, State: state, LastErr: "private"}, runtimeWorkerMetadata{})
		require.ErrorIs(t, err, asynq.ErrTaskNotFound)
	}
}
