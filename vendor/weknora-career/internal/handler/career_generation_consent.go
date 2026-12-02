package handler

import (
	"context"
	"errors"
	"net/http"

	"github.com/Tencent/WeKnora/internal/application/careercompositionmodel"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

type CareerGenerationConsentService interface {
	Issue(context.Context, string, int, string, string, ...types.CareerRewriteOptions) (*types.CareerGenerationIntentView, error)
	GetIntent(context.Context, string) (*types.CareerGenerationIntentView, error)
	Confirm(context.Context, string, bool, string) (*types.CareerGenerationRun, error)
	GetRun(context.Context, string) (*types.CareerGenerationRun, error)
	Cancel(context.Context, string) (*types.CareerGenerationRun, error)
}
type CareerGenerationConsentHandler struct {
	service CareerGenerationConsentService
}

func NewCareerGenerationConsentHandler(s CareerGenerationConsentService) *CareerGenerationConsentHandler {
	return &CareerGenerationConsentHandler{service: s}
}
func generationConsentReply(c *gin.Context, status int, value any, err error) {
	switch {
	case errors.Is(err, types.ErrCareerGenerationLegacyBlocked):
		err = apperrors.NewConflictError("Legacy generation history requires review").WithDetails(map[string]any{"reason": "legacy_generation_history_blocked"})
	case errors.Is(err, types.ErrCareerGenerationDisclosureStale):
		err = apperrors.NewConflictError("Generation disclosure is stale; obtain a new preview").WithDetails(map[string]any{"reason": "generation_disclosure_stale"})
	case errors.Is(err, types.ErrCareerGenerationInvalid):
		err = apperrors.NewValidationError("Invalid private generation consent")
	case errors.Is(err, types.ErrCareerGenerationLimit):
		err = apperrors.NewConflictError("Private generation capacity exceeded")
	case errors.Is(err, careercompositionmodel.Unavailable):
		err = apperrors.NewServiceUnavailableError("Private generation is unavailable")
	case errors.Is(err, careercompositionmodel.Forbidden):
		err = types.ErrCareerForbidden
	}
	var app *apperrors.AppError
	if errors.As(err, &app) && app.Code == apperrors.ErrValidation && app.HTTPCode == http.StatusBadRequest {
		copied := *app
		copied.HTTPCode = http.StatusUnprocessableEntity
		err = &copied
	}
	careerReply(c, status, value, err)
}
func (h *CareerGenerationConsentHandler) Issue(c *gin.Context) {
	careerSourceHeaders(c)
	if !applicationQuery(c) {
		generationConsentReply(c, 0, nil, types.ErrCareerGenerationInvalid)
		return
	}
	var in struct {
		ExpectedRevision int    `json:"expected_revision"`
		ModelID          string `json:"model_id"`
		ParentRunID      string `json:"parent_run_id"`
		types.CareerRewriteOptions
	}
	raw, ok := structureDecode(c, &in, 4096)
	if !ok {
		return
	}
	if !structureKeys(raw, "expected_revision", "model_id", "parent_run_id", "operation", "rewrite_target_ids", "base_approved_id", "include_rewrite_reason") || !structureRequired(raw, "expected_revision") || !structureRequired(raw, "model_id") {
		generationConsentReply(c, 0, nil, types.ErrCareerGenerationInvalid)
		return
	}
	if _, exists := raw["parent_run_id"]; exists && !structureRequired(raw, "parent_run_id") {
		generationConsentReply(c, 0, nil, types.ErrCareerGenerationInvalid)
		return
	}
	if _, present := raw["include_rewrite_reason"]; present && !structureRequired(raw, "include_rewrite_reason") {
		generationConsentReply(c, 0, nil, types.ErrCareerGenerationInvalid)
		return
	}
	if in.Operation == "" {
		if _, present := raw["operation"]; present {
			generationConsentReply(c, 0, nil, types.ErrCareerGenerationInvalid)
			return
		}
		if _, present := raw["rewrite_target_ids"]; present {
			generationConsentReply(c, 0, nil, types.ErrCareerGenerationInvalid)
			return
		}
		if _, present := raw["include_rewrite_reason"]; present {
			generationConsentReply(c, 0, nil, types.ErrCareerGenerationInvalid)
			return
		}
		if _, present := raw["base_approved_id"]; present {
			generationConsentReply(c, 0, nil, types.ErrCareerGenerationInvalid)
			return
		}
		v, e := h.service.Issue(c.Request.Context(), c.Param("composition_id"), in.ExpectedRevision, in.ModelID, in.ParentRunID)
		generationConsentReply(c, http.StatusCreated, v, e)
		return
	}
	if in.Operation != types.CareerGenerationRewrite || !structureRequired(raw, "rewrite_target_ids") || in.RewriteTargetIDs == nil || len(in.RewriteTargetIDs) < 1 || len(in.RewriteTargetIDs) > 20 {
		generationConsentReply(c, 0, nil, types.ErrCareerGenerationInvalid)
		return
	}
	if _, present := raw["base_approved_id"]; present && (!structureRequired(raw, "base_approved_id") || in.BaseApprovedID == nil) {
		generationConsentReply(c, 0, nil, types.ErrCareerGenerationInvalid)
		return
	}
	v, err := h.service.Issue(c.Request.Context(), c.Param("composition_id"), in.ExpectedRevision, in.ModelID, in.ParentRunID, in.CareerRewriteOptions)
	generationConsentReply(c, http.StatusCreated, v, err)
}
func (h *CareerGenerationConsentHandler) GetIntent(c *gin.Context) {
	careerSourceHeaders(c)
	v, err := h.service.GetIntent(c.Request.Context(), c.Param("intent_id"))
	generationConsentReply(c, http.StatusOK, v, err)
}
func (h *CareerGenerationConsentHandler) Confirm(c *gin.Context) {
	careerSourceHeaders(c)
	var in struct {
		Approved       bool   `json:"approved"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	raw, ok := structureDecode(c, &in, 4096)
	if !ok {
		return
	}
	if !structureKeys(raw, "approved", "idempotency_key") || !structureRequired(raw, "approved") || !structureRequired(raw, "idempotency_key") || !in.Approved {
		generationConsentReply(c, 0, nil, types.ErrCareerGenerationInvalid)
		return
	}
	v, err := h.service.Confirm(c.Request.Context(), c.Param("intent_id"), in.Approved, in.IdempotencyKey)
	generationConsentReply(c, http.StatusAccepted, v, err)
}
func (h *CareerGenerationConsentHandler) GetRun(c *gin.Context) {
	careerSourceHeaders(c)
	v, err := h.service.GetRun(c.Request.Context(), c.Param("run_id"))
	generationConsentReply(c, http.StatusOK, v, err)
}
func (h *CareerGenerationConsentHandler) Cancel(c *gin.Context) {
	careerSourceHeaders(c)
	// An empty JSON object prevents ignored owner/model/proposal injection.
	var in struct{}
	raw, ok := structureDecode(c, &in, 128)
	if !ok {
		return
	}
	if len(raw) != 0 {
		generationConsentReply(c, 0, nil, types.ErrCareerGenerationInvalid)
		return
	}
	v, err := h.service.Cancel(c.Request.Context(), c.Param("run_id"))
	generationConsentReply(c, http.StatusOK, v, err)
}
