package handler

import (
	"errors"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

// Only fixed safe reasons; callers must establish owner before ContextDeleted.
func careerMemoryContextError(err error) *apperrors.AppError {
	if errors.Is(err, types.ErrCareerMemoryContextUnavailable) {
		return apperrors.NewServiceUnavailableError("Private memory context is unavailable").WithDetails(map[string]any{"reason": "memory_context_unavailable"})
	}
	for _, v := range []struct {
		target error
		reason string
	}{{types.ErrCareerCascadeConsentRequired, "requires_explicit_cascade_consent"}, {types.ErrCareerDeletionPreviewStale, "deletion_preview_stale"}, {types.ErrCareerMemoryContextChanged, "memory_context_changed"}, {types.ErrCareerMemoryDependencyCycle, "memory_dependency_cycle"}} {
		if errors.Is(err, v.target) {
			return apperrors.NewConflictError("Private context changed or explicit consent is required").WithDetails(map[string]any{"reason": v.reason})
		}
	}
	if errors.Is(err, types.ErrCareerContextDeleted) {
		return apperrors.NewNotFoundError("Private context is unavailable").WithDetails(map[string]any{"reason": "context_deleted"})
	}
	if errors.Is(err, types.ErrCareerMemoryContextLimit) {
		e := apperrors.NewValidationError("Private context capacity exceeded")
		e.HTTPCode = 422
		return e.WithDetails(map[string]any{"reason": "memory_context_limit"})
	}
	return nil
}
