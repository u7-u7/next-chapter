package handler

import (
	"errors"
	"net/http"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type CareerRetentionHandler struct {
	service interfaces.CareerRetentionService
}

func NewCareerRetentionHandler(s interfaces.CareerRetentionService) *CareerRetentionHandler {
	return &CareerRetentionHandler{service: s}
}

func retentionRequest(c *gin.Context) bool {
	careerSourceHeaders(c)
	if _, e := types.CareerScopeFromContext(c.Request.Context()); e != nil {
		retentionReply(c, 0, nil, e)
		return false
	}
	if !applicationQuery(c) {
		retentionReply(c, 0, nil, types.ErrCareerRetentionInvalid)
		return false
	}
	return true
}

func (h *CareerRetentionHandler) Get(c *gin.Context) {
	if !retentionRequest(c) {
		return
	}
	if !careerReadBodyEmpty(c) {
		retentionReply(c, 0, nil, types.ErrCareerRetentionInvalid)
		return
	}
	page, e := h.service.Get(c.Request.Context())
	retentionReply(c, http.StatusOK, page, e)
}

func retentionSettings(c *gin.Context) (types.CareerRetentionSettingsWrite, bool) {
	var in types.CareerRetentionSettingsWrite
	raw, ok := structureDecode(c, &in, 4096)
	if !ok {
		return in, false
	}
	keys := []string{"expected_revision", "resume_days", "job_days"}
	if !applicationShape(raw, keys, keys, nil, nil) {
		retentionReply(c, 0, nil, types.ErrCareerRetentionInvalid)
		return in, false
	}
	return in, true
}

func (h *CareerRetentionHandler) SetDisabled(c *gin.Context) {
	if !retentionRequest(c) {
		return
	}
	in, ok := retentionSettings(c)
	if !ok {
		return
	}
	page, e := h.service.SetDisabled(c.Request.Context(), in)
	retentionReply(c, http.StatusOK, page, e)
}

func (h *CareerRetentionHandler) Preview(c *gin.Context) {
	if !retentionRequest(c) {
		return
	}
	in, ok := retentionSettings(c)
	if !ok {
		return
	}
	preview, e := h.service.Preview(c.Request.Context(), in)
	retentionReply(c, http.StatusCreated, preview, e)
}

func (h *CareerRetentionHandler) GetPreview(c *gin.Context) {
	if !retentionRequest(c) {
		return
	}
	if !careerReadBodyEmpty(c) {
		retentionReply(c, 0, nil, types.ErrCareerRetentionInvalid)
		return
	}
	preview, e := h.service.GetPreview(c.Request.Context(), c.Param("preview_id"))
	retentionReply(c, http.StatusOK, preview, e)
}

func (h *CareerRetentionHandler) Confirm(c *gin.Context) {
	if !retentionRequest(c) {
		return
	}
	var in types.CareerRetentionConfirmWrite
	raw, ok := structureDecode(c, &in, 4096)
	if !ok {
		return
	}
	keys := []string{"expected_digest", "explicit_automatic_cascade_consent", "idempotency_key"}
	if !applicationShape(raw, keys, keys, nil, nil) {
		retentionReply(c, 0, nil, types.ErrCareerRetentionInvalid)
		return
	}
	result, e := h.service.Confirm(c.Request.Context(), c.Param("preview_id"), in)
	retentionReply(c, http.StatusOK, result, e)
}

func retentionReply(c *gin.Context, status int, value any, e error) {
	if e == nil {
		careerReply(c, status, value, nil)
		return
	}
	// No collaborator/driver error, including wrapped AppErrors, may leak the
	// graph, source title or SQL. These fixed sentinels preserve scope denials.
	switch {
	case errors.Is(e, types.ErrCareerUnauthorized):
		e = apperrors.NewUnauthorizedError(types.ErrCareerUnauthorized.Error())
	case errors.Is(e, types.ErrCareerForbidden):
		e = apperrors.NewForbiddenError(types.ErrCareerForbidden.Error())
	case errors.Is(e, types.ErrCareerNotFound):
		e = apperrors.NewNotFoundError(types.ErrCareerNotFound.Error())
	case errors.Is(e, types.ErrCareerRetentionPreviewStale):
		e = apperrors.NewConflictError("Retention preview changed or expired; prepare a new preview").WithDetails(map[string]any{"reason": "retention_preview_changed"})
	case errors.Is(e, types.ErrCareerConflict):
		e = apperrors.NewConflictError("Retention settings changed; reload before saving")
	case errors.Is(e, types.ErrCareerRetentionInvalid):
		e = &apperrors.AppError{Code: apperrors.ErrValidation, HTTPCode: 422, Message: "Invalid private retention settings"}
	case errors.Is(e, types.ErrCareerRetentionLimit), errors.Is(e, types.ErrCareerMemoryContextLimit):
		e = (&apperrors.AppError{Code: apperrors.ErrValidation, HTTPCode: 422, Message: "Private retention capacity exceeded; no partial cleanup was authorized"}).WithDetails(map[string]any{"reason": "retention_capacity_exceeded"})
	default:
		e = apperrors.NewServiceUnavailableError("Private retention maintenance is temporarily unavailable")
	}
	_ = c.Error(e)
}
