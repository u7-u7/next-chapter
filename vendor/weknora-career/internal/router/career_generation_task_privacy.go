package router

import (
	"context"
	"github.com/Tencent/WeKnora/internal/middleware/asynqdl"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/hibiken/asynq"
)

// Private generation has its own scoped durable state and safe error codes.
// Generic traces/dead-letter rows must not publish its run ID or payload.
func withoutPrivateGenerationObservation(middleware asynq.MiddlewareFunc) asynq.MiddlewareFunc {
	return func(next asynq.Handler) asynq.Handler {
		observed := middleware(next)
		return asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
			if task != nil && (task.Type() == types.TypeCareerGeneration || task.Type() == types.TypeCareerInterviewGeneration || task.Type() == types.TypeCareerDiagnosis) {
				return next.ProcessTask(ctx, task)
			}
			return observed.ProcessTask(ctx, task)
		})
	}
}

// Bypass the GENERIC recovering logger for this private task. It would otherwise
// swallow a panic and log its raw value before an outer private recover could run.
// Existing composition/non-private recovery behavior is deliberately unchanged.
func withoutPrivateInterviewRecovery(middleware asynq.MiddlewareFunc) asynq.MiddlewareFunc {
	return func(next asynq.Handler) asynq.Handler {
		observed := middleware(next)
		return asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) (err error) {
			if task == nil || (task.Type() != types.TypeCareerInterviewGeneration && task.Type() != types.TypeCareerDiagnosis) {
				return observed.ProcessTask(ctx, task)
			}
			defer func() {
				if recover() != nil {
					err = nil
				}
			}()
			return next.ProcessTask(ctx, task)
		})
	}
}

// One shared installation point prevents production and privacy tests from
// drifting in middleware order. Generic recovery is genuinely bypassed inside
// its position, before it can consume/log a private panic.
func installTaskObservationMiddleware(mux *asynq.ServeMux, deadLetter, trace asynq.MiddlewareFunc) {
	mux.Use(withoutPrivateGenerationObservation(deadLetter))
	mux.Use(withoutPrivateInterviewRecovery(asynqdl.RecoverMiddleware()))
	mux.Use(backgroundTaskMiddleware())
	mux.Use(withoutPrivateGenerationObservation(trace))
}
