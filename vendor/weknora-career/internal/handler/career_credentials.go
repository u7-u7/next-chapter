package handler

import (
	"errors"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type CareerCredentialHandler struct {
	service interfaces.CareerCredentialService
}

func NewCareerCredentialHandler(s interfaces.CareerCredentialService) *CareerCredentialHandler {
	return &CareerCredentialHandler{s}
}
func (h *CareerCredentialHandler) Get(c *gin.Context) {
	careerSourceHeaders(c)
	v, e := h.service.Get(c.Request.Context())
	credentialReply(c, v, e)
}
func (h *CareerCredentialHandler) Put(c *gin.Context) {
	careerSourceHeaders(c)
	var in types.CareerCredentialWrite
	raw, ok := structureDecode(c, &in, 8192)
	if !ok {
		return
	}
	keys := []string{"expected_revision", "mode", "api_key"}
	if !structureKeys(raw, keys...) {
		credentialReply(c, nil, types.ErrCareerCredentialInvalid)
		return
	}
	for _, key := range keys {
		if !structureRequired(raw, key) {
			credentialReply(c, nil, types.ErrCareerCredentialInvalid)
			return
		}
	}
	v, e := h.service.Put(c.Request.Context(), c.Param("model_id"), in)
	in.APIKey = ""
	credentialReply(c, v, e)
}
func credentialReply(c *gin.Context, v any, e error) {
	if errors.Is(e, types.ErrCareerCredentialInvalid) {
		e = &apperrors.AppError{Code: apperrors.ErrValidation, HTTPCode: 422, Message: "Invalid private model credential"}
	}
	if errors.Is(e, types.ErrCareerCredentialUnavailable) {
		e = &apperrors.AppError{Code: apperrors.ErrServiceUnavailable, HTTPCode: 503, Message: "Private model credential unavailable"}
	}
	careerReply(c, 200, v, e)
}
