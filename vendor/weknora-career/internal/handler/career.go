package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"unicode/utf8"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type CareerHandler struct{ service interfaces.CareerService }

func NewCareerHandler(service interfaces.CareerService) *CareerHandler {
	return &CareerHandler{service: service}
}

func (h *CareerHandler) Capabilities(c *gin.Context) {
	value, err := h.service.Capabilities(c.Request.Context())
	careerReply(c, http.StatusOK, value, err)
}
func (h *CareerHandler) GetProfile(c *gin.Context) {
	value, err := h.service.GetProfile(c.Request.Context())
	careerReply(c, http.StatusOK, value, err)
}
func (h *CareerHandler) PutProfile(c *gin.Context) {
	var input types.CareerProfileWrite
	if !careerDecode(c, &input) {
		return
	}
	value, err := h.service.PutProfile(c.Request.Context(), input)
	careerReply(c, http.StatusOK, value, err)
}
func (h *CareerHandler) ListGoals(c *gin.Context) {
	limit, err := careerIntegerQuery(c, "limit", 50)
	if err != nil {
		careerError(c, err)
		return
	}
	offset, err := careerIntegerQuery(c, "offset", 0)
	if err != nil {
		careerError(c, err)
		return
	}
	rows, total, err := h.service.ListGoals(c.Request.Context(), int(limit), int(offset))
	if err != nil {
		careerError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows, "total": total})
}
func (h *CareerHandler) CreateGoal(c *gin.Context) {
	var input types.CareerGoalFields
	if !careerDecode(c, &input) {
		return
	}
	value, err := h.service.CreateGoal(c.Request.Context(), input)
	careerReply(c, http.StatusCreated, value, err)
}
func (h *CareerHandler) UpdateGoal(c *gin.Context) {
	var input types.CareerGoalUpdate
	if !careerDecode(c, &input) {
		return
	}
	value, err := h.service.UpdateGoal(c.Request.Context(), c.Param("id"), input)
	careerReply(c, http.StatusOK, value, err)
}
func (h *CareerHandler) DeleteGoal(c *gin.Context) {
	revision, err := careerIntegerQuery(c, "expected_revision", 0)
	if err == nil {
		err = h.service.DeleteGoal(c.Request.Context(), c.Param("id"), revision)
	}
	if err != nil {
		careerError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}
func (h *CareerHandler) Dashboard(c *gin.Context) {
	value, err := h.service.Dashboard(c.Request.Context())
	careerReply(c, http.StatusOK, value, err)
}

// Reject owner injection, unknown properties, trailing values and oversized JSON.
// Decoder errors are intentionally not returned verbatim: they may contain user text.
func careerDecode(c *gin.Context, target any) bool {
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 64*1024))
	trimmed := bytes.TrimSpace(body)
	if err != nil || !utf8.Valid(body) || len(trimmed) == 0 || trimmed[0] != '{' {
		careerError(c, apperrors.NewValidationError("Expected a JSON object no larger than 64 KiB"))
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		careerError(c, apperrors.NewValidationError("Invalid or unknown JSON fields"))
		return false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		careerError(c, apperrors.NewValidationError("Expected one JSON object"))
		return false
	}
	return true
}
func careerIntegerQuery(c *gin.Context, key string, fallback int64) (int64, error) {
	values, ok := c.Request.URL.Query()[key]
	if !ok {
		return fallback, nil
	}
	if len(values) != 1 || values[0] == "" {
		return 0, apperrors.NewValidationError("Invalid " + key)
	}
	value, err := strconv.ParseInt(values[0], 10, 64)
	if err != nil {
		return 0, apperrors.NewValidationError("Invalid " + key)
	}
	return value, nil
}
func careerReply(c *gin.Context, status int, value any, err error) {
	if err != nil {
		careerError(c, err)
		return
	}
	c.JSON(status, gin.H{"success": true, "data": value})
}
func careerError(c *gin.Context, err error) {
	// New context sentinels are fixed-safe even if a collaborator wraps or joins
	// an AppError carrying private details. Preserve auth/not-found precedence.
	if safe := careerMemoryContextError(err); safe != nil {
		switch {
		case errors.Is(err, types.ErrCareerUnauthorized):
			safe = apperrors.NewUnauthorizedError(types.ErrCareerUnauthorized.Error())
		case errors.Is(err, types.ErrCareerForbidden):
			safe = apperrors.NewForbiddenError(types.ErrCareerForbidden.Error())
		case errors.Is(err, types.ErrCareerNotFound):
			safe = apperrors.NewNotFoundError(types.ErrCareerNotFound.Error())
		}
		_ = c.Error(safe)
		return
	}
	var appError *apperrors.AppError
	switch {
	case errors.As(err, &appError):
		_ = c.Error(appError)
	case errors.Is(err, types.ErrCareerUnauthorized):
		_ = c.Error(apperrors.NewUnauthorizedError(types.ErrCareerUnauthorized.Error()))
	case errors.Is(err, types.ErrCareerForbidden):
		_ = c.Error(apperrors.NewForbiddenError(types.ErrCareerForbidden.Error()))
	case errors.Is(err, types.ErrCareerNotFound):
		_ = c.Error(apperrors.NewNotFoundError(types.ErrCareerNotFound.Error()))
	case errors.Is(err, types.ErrCareerExtractionLimit):
		_ = c.Error(apperrors.NewConflictError(err.Error()).WithDetails(map[string]any{"reason": "extraction_capacity_exceeded", "max_active_runs": types.CareerExtractionMaxActive, "max_attempts": types.CareerExtractionMaxAttempts, "max_owner_runs": types.CareerExtractionMaxOwnerRuns, "max_output_bytes": types.CareerExtractionMaxOutputBytes}))
	case errors.Is(err, types.ErrCareerSourceLimit):
		_ = c.Error(apperrors.NewConflictError(err.Error()).WithDetails(map[string]any{"reason": "source_capacity_exceeded", "max_documents": types.CareerMaxDocuments, "max_versions": types.CareerMaxDocumentVersions, "max_source_bytes": types.CareerMaxStoredSourceBytes}))
	case errors.Is(err, types.ErrCareerConflict):
		_ = c.Error(apperrors.NewConflictError(err.Error()))
	default:
		// Never log/echo raw DB errors: they can include complete profile/resume fields.
		_ = c.Error(apperrors.NewServiceUnavailableError("Career data is temporarily unavailable; please retry"))
	}
}
