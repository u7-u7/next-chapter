package router

import (
	"github.com/Tencent/WeKnora/internal/application/careerinterviewruntime"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/hibiken/asynq"
)

// Async-only registration. Lite SyncTaskExecutor must never receive this handler.
func registerCareerInterviewTask(mux *asynq.ServeMux, runtime *careerinterviewruntime.Runtime) {
	if mux != nil && runtime != nil {
		mux.HandleFunc(types.TypeCareerInterviewGeneration, runtime.Handle)
	}
}
